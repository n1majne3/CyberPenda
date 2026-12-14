package daemon

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"strings"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/steering"
	"pentest/internal/task"
)

func addQueueActions(deliveries []owner.SteeringDelivery, provider runtime.ProviderSession, plugin runtimeprofile.Provider, current task.TurnSelection) {
	if len(deliveries) == 0 {
		return
	}
	state := providerSessionTurnState(provider)
	if state.ActiveTurnID == "" || state.ActiveTurnKind != runtime.RuntimeTurnKindWork || state.ControlBusy {
		return
	}
	caps := provider.Capabilities()
	for index := range deliveries {
		d := &deliveries[index]
		if d.State != owner.SteeringPending || d.Mode != owner.SteeringModeSendTurn || d.ModelProviderID != current.ModelProviderID || strings.HasPrefix(d.RequestID, noProgressRecoveryRequestPrefix) {
			continue
		}
		if caps.InTurnSteer && plugin != runtimeprofile.ProviderPi && d.Model == current.Model && d.ReasoningEffort == current.ReasoningEffort {
			d.PromoteMode = owner.SteeringModeInTurnSteer
		} else if caps.InterruptThenReplace {
			d.PromoteMode = owner.SteeringModeInterruptThenReplace
		} else {
			continue
		}
		d.TargetTurnID = state.ActiveTurnID
	}
}

func (server *Server) queueControlView(w http.ResponseWriter, r *http.Request) ([]owner.SteeringDelivery, bool) {
	id := r.PathValue("id")
	if taskID := r.PathValue("task_id"); taskID != "" {
		if !server.requireProject(w, id) {
			return nil, false
		}
		found, err := server.tasks.Get(taskID)
		if err != nil {
			writeTaskError(w, err)
			return nil, false
		}
		if found.ProjectID != id {
			writeError(w, http.StatusNotFound, "task not found")
			return nil, false
		}
		detail, err := server.taskDetail(taskID)
		if err != nil {
			writeTaskError(w, err)
			return nil, false
		}
		return detail.RuntimeControls.Deliveries, true
	}
	found, err := server.sessions.Get(id)
	if err != nil {
		writeSessionError(w, err)
		return nil, false
	}
	detail, err := server.decorateSession(found)
	if err != nil {
		writeSessionError(w, err)
		return nil, false
	}
	return detail.RuntimeControls.Deliveries, true
}

func (server *Server) handleQueueControl(w http.ResponseWriter, r *http.Request) {
	var input struct {
		RequestID      string             `json:"request_id"`
		Action         owner.SteeringMode `json:"action"`
		ExpectedTurnID string             `json:"expected_turn_id"`
	}
	if err := decodeOptionalJSON(r, &input); err != nil {
		writeRequestBodyError(w, err)
		return
	}
	if strings.TrimSpace(input.RequestID) == "" || strings.HasPrefix(input.RequestID, noProgressRecoveryRequestPrefix) || input.Action == "" {
		writeError(w, http.StatusBadRequest, "queued message and action are required")
		return
	}
	deliveries, ok := server.queueControlView(w, r)
	if !ok {
		return
	}
	for _, d := range deliveries {
		if d.RequestID != input.RequestID {
			continue
		}
		if input.Action == "cancel" && d.ErrorCode == owner.SteeringReasonOperatorCanceled {
			writeJSON(w, http.StatusOK, map[string]string{"request_id": d.RequestID, "outcome": "canceled"})
			return
		}
		if input.Action != "cancel" && (d.PromoteMode != input.Action || d.TargetTurnID != input.ExpectedTurnID) {
			break
		}
		record, err := server.steering.ChangeQueued(r.Context(), d.ID, input.Action, input.ExpectedTurnID)
		if errors.Is(err, steering.ErrQueueChanged) || errors.Is(err, steering.ErrNotFound) {
			break
		}
		if err != nil {
			writeError(w, http.StatusInternalServerError, "could not update queued message")
			return
		}
		adapter := server.steeringAdapterFor(*record)
		if input.Action == "cancel" {
			adapter.project(*record, record.State, record.ErrorCode, record.ErrorMessage)
			writeJSON(w, http.StatusOK, map[string]string{"request_id": record.RequestID, "outcome": "canceled"})
			return
		}
		server.enqueueAcceptedSteeringDispatch(adapter)
		writeTaskAcceptedSteering(w, record, "")
		return
	}
	writeError(w, http.StatusConflict, steering.ErrQueueChanged.Error())
}

func (server *Server) steeringProvider(kind owner.Kind, id string) (runtime.ProviderSession, bool) {
	if kind == owner.KindSession {
		return server.sessionProviderSessions.get(id)
	}
	return server.providerSessions.get(id)
}

func (server *Server) waitForIdleTurn(ctx context.Context, adapter *steeringAdapter, provider runtime.ProviderSession) {
	server.controlMu.Lock()
	if server.closing || server.waitingForIdle[adapter.id] || server.providerTaskContexts[adapter.id] != ctx {
		server.controlMu.Unlock()
		return
	}
	server.waitingForIdle[adapter.id] = true
	server.providerControlWG.Add(1)
	server.controlMu.Unlock()
	go func() {
		defer server.providerControlWG.Done()
		ticker := time.NewTicker(150 * time.Millisecond)
		defer ticker.Stop()
		for providerSessionTurnState(provider).TurnBusy() && !sessionOffline(provider) && !sessionHealthUnknown(provider) {
			select {
			case <-ctx.Done():
			case <-ticker.C:
				bound, ok := server.steeringProvider(adapter.kind, adapter.id)
				if ok && bound.SessionID() == provider.SessionID() {
					continue
				}
			}
			break
		}
		server.controlMu.Lock()
		if server.providerTaskContexts[adapter.id] != ctx {
			server.controlMu.Unlock()
			return
		}
		delete(server.waitingForIdle, adapter.id)
		server.controlMu.Unlock()
		server.enqueueProviderTaskControlWithSettlement(adapter.id, true, adapter.settlement, func(current context.Context) {
			if current == ctx {
				server.dispatchAcceptedSteering(ctx, adapter)
			}
		})
	}()
}

func (server *Server) commitSteeringDelivery(ctx context.Context, adapter *steeringAdapter, record *owner.SteeringRecord, mode owner.SteeringMode, execution steeringExecution) (*owner.SteeringRecord, error) {
	queuedReplacement := mode == owner.SteeringModeInterruptThenReplace && isQueuedTurn(record)
	if adapter.kind != owner.KindSession || (mode != owner.SteeringModeSendTurn && !queuedReplacement) {
		return server.steering.MarkApplied(ctx, record.ID, mode, execution.result)
	}
	version, err := server.sessions.LatestRuntimeConfig(adapter.id)
	if err != nil || version == nil {
		return nil, errSteeringContinuationUnavailable
	}
	current, _, err := selectionFromRuntimeConfigSnapshot(version.Config, version.CreatedAt)
	if err != nil {
		return nil, err
	}
	selection := adapter.providerRequest(record)
	if queuedReplacement {
		replacement, err := server.sessions.Continuation(execution.continuationID)
		if err != nil || replacement.SessionID != adapter.id || replacement.ID == record.ContinuationID {
			return nil, errSteeringContinuationUnavailable
		}
		pinned, err := server.sessions.RuntimeConfigVersion(adapter.id, replacement.RuntimeConfigID)
		if err != nil || pinned == nil {
			return nil, errSteeringContinuationUnavailable
		}
		previous, _, err := selectionFromRuntimeConfigSnapshot(pinned.Config, pinned.CreatedAt)
		if err != nil {
			return nil, err
		}
		if !sameProviderTurnSelection(previous, selection) {
			return server.commitReplacementSelection(ctx, replacement, pinned, selection, record.ID, execution.result)
		}
	}
	if sameProviderTurnSelection(current, selection) {
		return server.steering.MarkApplied(ctx, record.ID, mode, execution.result)
	}
	config, err := server.sessionTurnSelectionConfigFromSnapshot(version.Config, selection)
	if err != nil {
		return nil, err
	}
	return server.steering.MarkAppliedWithProjection(ctx, record.ID, mode, execution.result, func(tx *sql.Tx) error {
		_, err := server.sessions.RecordRuntimeConfigTx(tx, adapter.id, version.RuntimeProfileID, config)
		return err
	})
}

func (server *Server) commitReplacementSelection(ctx context.Context, replacement session.Continuation, pinned *session.RuntimeConfigVersion, selection runtime.ProviderSessionRequest, recordID string, result map[string]any) (*owner.SteeringRecord, error) {
	config, err := server.sessionTurnSelectionConfigFromSnapshot(pinned.Config, selection)
	if err != nil {
		return nil, err
	}
	return server.steering.MarkAppliedWithProjection(ctx, recordID, owner.SteeringModeInterruptThenReplace, result, func(tx *sql.Tx) error {
		return server.sessions.RecordReplacementConfigTx(tx, replacement, config)
	})
}
