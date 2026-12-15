package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/session"
	"pentest/internal/steering"
	"pentest/internal/task"
)

// Accepted Steering is the durable Runtime Harness responsibility for both Task
// and Session owners. The conversation event is a projection; the
// accepted_steering record is the dispatch source of truth. Requests dispatch
// first-in, first-out per owner with a durable send-start fence: a pre-fence
// request may be sent after recovery, while a post-fence request with no
// durable outcome becomes action_required and is never replayed.

type steeringExecution struct {
	state   owner.SteeringState
	reason  owner.SteeringFailureReason
	message string
	result  map[string]any
	mode    runtime.ProviderSessionMode
	// continuationID is the writable Continuation after provider settlement.
	// Applied Timeline projection is deferred until the durable record commits.
	continuationID string
	// failOwner marks the Task owner failed when a required Continuation
	// transition fails after the provider accepted the steer.
	failOwner bool
}

type steeringControlProjection struct {
	requestID   string
	state       string
	errorCode   string
	error       string
	nonTerminal bool
}

func (server *Server) latestSteeringControl(kind owner.Kind, ownerID string) (steeringControlProjection, error) {
	record, err := server.steering.Latest(kind, ownerID)
	if err != nil || record == nil {
		return steeringControlProjection{}, err
	}
	return steeringControlProjection{
		requestID:   record.RequestID,
		state:       steeringOutcomeFromRecord(record),
		errorCode:   string(record.ErrorCode),
		error:       record.ErrorMessage,
		nonTerminal: record.BlocksSteering(),
	}, nil
}

// steeringAdapter binds one Runtime Owner to the owner-neutral Accepted
// Steering dispatcher. Owner-specific persistence and execution stay behind
// these callbacks; the state machine and fencing decisions are shared.
type steeringAdapter struct {
	kind       owner.Kind
	id         string
	settlement providerControlSettlement
	// resolveContinuation revalidates the durable owner and returns the
	// writable Runtime Continuation for delivery. fresh reports a Continuation
	// created by this resolution so the executor does not advance it again.
	resolveContinuation func(context.Context) (string, bool, error)
	// execute delivers the accepted request against the resolved Continuation
	// and returns the terminal outcome. fresh reports that the Continuation was
	// created during this dispatch.
	execute func(context.Context, *owner.SteeringRecord, string, bool) steeringExecution
	// project appends the owner-local Timeline projection of one terminal
	// settlement (used by settlement and recovery paths that did not dispatch).
	project func(record owner.SteeringRecord, state owner.SteeringState, reason owner.SteeringFailureReason, message string)
	// projectApplied runs only after the durable record reached applied.
	projectApplied func(record owner.SteeringRecord, continuationID string, result map[string]any)
}

func isQueuedTurn(record *owner.SteeringRecord) bool {
	var intent steeringClientSelectionIdentity
	return json.Unmarshal([]byte(record.ClientSelectionIdentity), &intent) == nil && intent.NextTurn
}

func (adapter *steeringAdapter) providerRequest(record *owner.SteeringRecord) runtime.ProviderSessionRequest {
	return runtime.ProviderSessionRequest{
		RequireSameTurn:          record.Mode == owner.SteeringModeInTurnSteer && isQueuedTurn(record),
		RequestID:                record.RequestID,
		Message:                  record.Message,
		ModelProviderID:          record.ModelProviderID,
		Model:                    record.Model,
		RequestedReasoningEffort: record.RequestedReasoningEffort,
		ProviderTurnID:           record.ExpectedProviderTurnID,
	}
}

func taskSteeringAdapter(server *Server, taskID string, settlement providerControlSettlement) *steeringAdapter {
	adapter := &steeringAdapter{
		kind:       owner.KindTask,
		id:         taskID,
		settlement: settlement,
		project: func(record owner.SteeringRecord, state owner.SteeringState, reason owner.SteeringFailureReason, message string) {
			projectTaskSteeringSettlement(server, record, state, reason, message)
		},
		projectApplied: func(record owner.SteeringRecord, continuationID string, result map[string]any) {
			projectTaskSteeringApplied(server, record, continuationID, result)
		},
	}
	adapter.resolveContinuation = func(ctx context.Context) (string, bool, error) {
		found, err := server.tasks.Get(taskID)
		if err != nil {
			return "", false, err
		}
		if found.Status == task.StatusStopped || found.Status == task.StatusCompleted || found.Status == task.StatusFailed {
			return "", false, errSteeringOwnerNotActive
		}
		boundSession, bound := server.providerSessions.get(taskID)
		if !bound || boundSession == nil {
			return "", false, errSteeringSessionUnavailable
		}
		active, err := server.tasks.ActiveContinuation(taskID)
		if err != nil {
			return "", false, err
		}
		if active != nil {
			return active.ID, false, nil
		}
		fresh, err := server.createWritableContinuationForLiveSession(found, boundSession)
		if err != nil {
			if errors.Is(err, errNoContinuationToContinue) {
				return "", false, errSteeringContinuationUnavailable
			}
			return "", false, err
		}
		return fresh.ID, true, nil
	}
	adapter.execute = func(ctx context.Context, record *owner.SteeringRecord, continuationID string, fresh bool) steeringExecution {
		found, err := server.tasks.Get(taskID)
		if err != nil {
			return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonOwnerStateChanged, message: err.Error()}
		}
		boundSession, bound := server.providerSessions.get(taskID)
		if !bound || boundSession == nil || (record.SessionID != "" && record.SessionID != boundSession.SessionID()) {
			return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonSessionClosed, message: "provider session is unavailable"}
		}
		mode := runtime.ProviderSessionMode(record.Mode)
		operation := nativeSteerOperation(boundSession, mode)
		if operation == nil {
			return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonProviderControlUnavailable, message: "provider session does not support the accepted steer mode"}
		}
		conversation := task.Event{ID: record.ConversationEventID}
		return server.executeNativeSteerOperation(ctx, found, boundSession, mode, operation,
			adapter.providerRequest(record), conversation, continuationID, fresh)
	}
	return adapter
}

func sessionSteeringAdapter(server *Server, sessionID string, settlement providerControlSettlement) *steeringAdapter {
	adapter := &steeringAdapter{
		kind:       owner.KindSession,
		id:         sessionID,
		settlement: settlement,
		project: func(record owner.SteeringRecord, state owner.SteeringState, reason owner.SteeringFailureReason, message string) {
			projectSessionSteeringSettlement(server, record, state, reason, message)
		},
		projectApplied: func(record owner.SteeringRecord, continuationID string, result map[string]any) {
			projectSessionSteeringApplied(server, record, continuationID, result)
		},
	}
	adapter.resolveContinuation = func(ctx context.Context) (string, bool, error) {
		found, err := server.sessions.Get(sessionID)
		if err != nil {
			return "", false, err
		}
		if found.Lifecycle != session.LifecycleOpen {
			return "", false, errSteeringOwnerNotActive
		}
		boundSession, bound := server.sessionProviderSessions.get(sessionID)
		if !bound || boundSession == nil {
			return "", false, errSteeringSessionUnavailable
		}
		active, err := server.sessions.ActiveContinuation(sessionID)
		if err != nil {
			return "", false, err
		}
		if active == nil {
			return "", false, errSteeringContinuationUnavailable
		}
		return active.ID, false, nil
	}
	adapter.execute = func(ctx context.Context, record *owner.SteeringRecord, continuationID string, fresh bool) steeringExecution {
		boundSession, bound := server.sessionProviderSessions.get(sessionID)
		if !bound || boundSession == nil || (record.SessionID != "" && record.SessionID != boundSession.SessionID()) {
			return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonSessionClosed, message: "provider session is unavailable"}
		}
		mode := runtime.ProviderSessionMode(record.Mode)
		operation := nativeSteerOperation(boundSession, mode)
		if operation == nil {
			return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonProviderControlUnavailable, message: "provider session does not support the accepted steer mode"}
		}
		return server.executeSessionNativeSteerOperation(ctx, sessionID, boundSession, mode, operation,
			adapter.providerRequest(record), continuationID, isQueuedTurn(record))
	}
	return adapter
}

var (
	errSteeringOwnerNotActive          = errors.New("accepted steering owner is no longer active")
	errSteeringSessionUnavailable      = errors.New("accepted steering provider session is unavailable")
	errSteeringContinuationUnavailable = errors.New("accepted steering continuation is unavailable")
)

// defaultAcceptedSteeringDispatchTimeout bounds one provider delivery. A timed-out
// dispatch is delivery-ambiguous (post-fence, no durable outcome) and settles
// action_required instead of being replayed.
const defaultAcceptedSteeringDispatchTimeout = 30 * time.Second

// acceptAcceptedSteering durably records one native steer request together with
// its conversation projection, then enqueues its owner-neutral dispatch. The
// record is committed before this returns, so a 202 Accepted is returned only
// after the request and its settlement responsibility are durable.
func (server *Server) acceptSteeringDurably(ctx context.Context, adapter *steeringAdapter, input steering.AcceptRequest, project func(tx *sql.Tx) (string, error)) (*owner.SteeringRecord, error) {
	if adapter.kind == owner.KindSession {
		if err := server.sessions.FlushRuntimeOutputs(adapter.id); err != nil {
			return nil, err
		}
	}

	record, err := server.steering.Accept(ctx, adapter.kind, adapter.id, input, project)
	if err != nil {
		return nil, err
	}
	server.enqueueAcceptedSteeringDispatch(adapter)
	return record, nil
}

func (server *Server) enqueueAcceptedSteeringDispatch(adapter *steeringAdapter) {
	server.enqueueProviderTaskControlWithSettlement(adapter.id, false, adapter.settlement, func(ctx context.Context) {
		server.dispatchAcceptedSteering(ctx, adapter)
	})
}

func (server *Server) dispatchAcceptedSteering(ctx context.Context, adapter *steeringAdapter) {
	for {
		record, err := server.steering.OldestPending(adapter.kind, adapter.id)
		if err != nil {
			server.logger.Printf("Accepted Steering dispatch: %v", err)
			return
		}
		if record == nil || ctx.Err() != nil {
			return
		}
		provider, bound := server.steeringProvider(adapter.kind, adapter.id)
		if !bound || sessionOffline(provider) || sessionHealthUnknown(provider) || (record.SessionID != "" && record.SessionID != provider.SessionID()) {
			server.settleSteeringRecord(ctx, adapter, *record, owner.SteeringFailed, owner.SteeringReasonSessionClosed, "The original Runtime is unavailable. The message was not sent.")
			continue
		}
		if record.Mode == owner.SteeringModeSendTurn && providerSessionTurnState(provider).TurnBusy() {
			server.waitForIdleTurn(ctx, adapter, provider)
			record, err = server.steering.OldestTurnControl(adapter.kind, adapter.id)
			if err != nil {
				server.logger.Printf("Accepted Steering control: %v", err)
				return
			}
			if record == nil {
				return
			}
			if record.SessionID != "" && record.SessionID != provider.SessionID() {
				server.settleSteeringRecord(ctx, adapter, *record, owner.SteeringFailed, owner.SteeringReasonSessionClosed, "The target Runtime changed before delivery.")
				continue
			}
		}
		continuationID, freshContinuation, resolveErr := adapter.resolveContinuation(ctx)
		if resolveErr != nil {
			reason := owner.SteeringReasonContinuationUnavailable
			if errors.Is(resolveErr, errSteeringOwnerNotActive) {
				reason = owner.SteeringReasonOwnerStateChanged
			} else if errors.Is(resolveErr, errSteeringSessionUnavailable) {
				reason = owner.SteeringReasonSessionClosed
			}
			server.settleSteeringRecord(ctx, adapter, *record, owner.SteeringFailed, reason, resolveErr.Error())
			continue
		}
		fenced, err := server.steering.MarkDispatchStarted(ctx, record.ID, continuationID, time.Now().UTC())
		if err != nil {
			if !errors.Is(err, steering.ErrNotFound) {
				server.logger.Printf("Accepted Steering fence: %v", err)
			}
			return
		}
		if fenced.State != owner.SteeringDispatchStarted {
			continue
		}
		if fenced.ExpectedProviderTurnID != "" {
			turn := providerSessionTurnState(provider)
			if turn.ActiveTurnID != fenced.ExpectedProviderTurnID {
				reason := owner.SteeringReasonTargetTurnChanged
				if turn.ActiveTurnID == "" {
					reason = owner.SteeringReasonTargetTurnCompleted
				}
				server.settleSteeringRecord(ctx, adapter, *fenced, owner.SteeringActionRequired, reason, "The target turn ended or changed before delivery.")
				continue
			}
		}
		if execution, blocked := server.noProgressRecoveryPrecondition(adapter.kind, adapter.id, fenced.RequestID); blocked {
			server.settleSteeringRecord(ctx, adapter, *fenced, execution.state, execution.reason, execution.message)
			continue
		}
		// Each provider delivery is bounded so a hung steer operation cannot
		// leave the owner queue blocked or the record permanently dispatch_started.
		runCtx, cancel := context.WithTimeout(ctx, server.steeringDispatchTimeout)
		execution := adapter.execute(runCtx, fenced, continuationID, freshContinuation)
		cancel()
		commitCtx := context.WithoutCancel(ctx)
		switch execution.state {
		case owner.SteeringApplied:
			effectiveMode := owner.SteeringMode(execution.mode)
			if effectiveMode == "" {
				effectiveMode = fenced.Mode
			}
			updated, err := server.commitSteeringDelivery(commitCtx, adapter, fenced, effectiveMode, execution)
			if err != nil && !errors.Is(err, steering.ErrNotFound) {
				server.logger.Printf("Accepted Steering applied: %v", err)
				server.settleSteeringRecord(commitCtx, adapter, *fenced, owner.SteeringActionRequired, owner.SteeringReasonDeliveryAmbiguous, "The provider accepted the message but its outcome could not be saved.")
				return
			}
			if err == nil && updated != nil && updated.State == owner.SteeringApplied && adapter.projectApplied != nil {
				adapter.projectApplied(*updated, execution.continuationID, execution.result)
			}
		case owner.SteeringFailed:
			server.settleSteeringRecord(commitCtx, adapter, *fenced, owner.SteeringFailed, execution.reason, execution.message)
			if execution.failOwner {
				server.failSteeringOwner(adapter)
			}
		case owner.SteeringActionRequired:
			server.settleSteeringRecord(commitCtx, adapter, *fenced, owner.SteeringActionRequired, execution.reason, execution.message)
		default:
			// The dispatch was canceled without a provider outcome. The record
			// stays fenced; Stop/Finish settlement or restart recovery resolves
			// it as delivery-ambiguous, never as a replayed request.
			return
		}
	}
}

func (server *Server) noProgressRecoveryPrecondition(kind owner.Kind, ownerID, requestID string) (steeringExecution, bool) {
	cursor, ok := noProgressRecoveryCursor(requestID)
	if !ok {
		return steeringExecution{}, false
	}
	if kind == owner.KindSession {
		if err := server.sessions.FlushRuntimeOutputs(ownerID); err != nil {
			return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonProviderControlUnavailable, message: err.Error()}, true
		}
	}
	progress, _, err := server.scanTranscriptProgressAfter(kind, ownerID, cursor, 0)
	if err != nil {
		return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonProviderControlUnavailable, message: err.Error()}, true
	}
	if progress {
		return steeringExecution{state: owner.SteeringFailed, reason: owner.SteeringReasonRecoveryPreconditionChanged, message: "forward progress resumed before no-progress recovery dispatch"}, true
	}
	return steeringExecution{}, false
}

// settleSteeringRecord marks one record terminal and projects the owner-local
// Timeline event. The record state is the source of truth; the event is the
// projection.
func (server *Server) settleSteeringRecord(ctx context.Context, adapter *steeringAdapter, record owner.SteeringRecord, state owner.SteeringState, reason owner.SteeringFailureReason, message string) {
	var updated *owner.SteeringRecord
	var err error
	if state == owner.SteeringActionRequired {
		updated, err = server.steering.MarkActionRequired(ctx, record.ID, reason, message)
	} else {
		updated, err = server.steering.MarkFailed(ctx, record.ID, reason, message)
	}
	if err != nil {
		if !errors.Is(err, steering.ErrNotFound) {
			server.logger.Printf("Accepted Steering settle %s: %v", state, err)
		}
		return
	}
	if updated.State == state && updated.ErrorCode == reason {
		adapter.project(*updated, state, reason, message)
	}
}

// failSteeringOwner marks the Task failed after an accepted steer's required
// Continuation transition failed (the provider already holds the steer).
func (server *Server) failSteeringOwner(adapter *steeringAdapter) {
	if adapter.kind != owner.KindTask {
		return
	}
	_ = server.closeProviderSession(adapter.id)
	if current, err := server.tasks.ActiveContinuation(adapter.id); err == nil && current != nil {
		_, _ = server.tasks.UpdateContinuationStatus(current.ID, task.StatusFailed)
	}
	_, _ = server.tasks.UpdateStatus(adapter.id, task.StatusFailed)
}

// settleOwnerAcceptedSteering settles every queued Accepted Steering record for
// one owner with truthful terminal outcomes. Pending requests become failed
// with the given reason; post-fence requests become action_required because
// delivery is ambiguous. Stop, Task Finish, Session Stop, and permanent Runtime
// loss all call this instead of discarding queued work.
func (server *Server) settleOwnerAcceptedSteering(adapter *steeringAdapter, reason owner.SteeringFailureReason, message string) {
	ctx := context.Background()
	records, err := server.steering.SettleOwner(ctx, adapter.kind, adapter.id, reason, message)
	if err != nil {
		server.logger.Printf("Accepted Steering settle owner %s %s: %v", adapter.kind, adapter.id, err)
		return
	}
	for _, record := range records {
		adapter.project(record, record.State, record.ErrorCode, record.ErrorMessage)
	}
}

// settleTaskAcceptedSteering settles every queued Accepted Steering request of
// one Task with a truthful terminal outcome (Stop, Task Finish, permanent
// Runtime loss).
func (server *Server) settleTaskAcceptedSteering(taskID string, reason owner.SteeringFailureReason, message string) {
	server.settleOwnerAcceptedSteering(taskSteeringAdapter(server, taskID, nil), reason, message)
}

// settleSessionAcceptedSteering settles every queued Accepted Steering request
// of one Session with a truthful terminal outcome (Stop, archive).
func (server *Server) settleSessionAcceptedSteering(sessionID string, reason owner.SteeringFailureReason, message string) {
	server.settleOwnerAcceptedSteering(sessionSteeringAdapter(server, sessionID, nil), reason, message)
}
