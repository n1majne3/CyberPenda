package daemon

import (
	"context"
	"database/sql"
	"fmt"
	"strconv"
	"strings"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/steering"
	"pentest/internal/task"
	"pentest/internal/transcript"
)

const (
	noProgressRecoveryMaxAttempts   = 2
	noProgressRecoveryRequestPrefix = "runtime-no-progress-"
	noProgressRecoveryMessage       = "This Runtime stayed busy but made no forward progress. Treat this control input as a Harness no-progress recovery. Reconcile current accepted state and local artifacts, then continue the current Task Goal. Do not repeat work already proven by accepted Facts."
)

type noProgressRecoveryState struct {
	cursor         int
	lastProgressAt time.Time
	busySince      time.Time
	nextAttemptAt  time.Time
	attempts       int
	requestSeq     int
	exhausted      bool
}

func (server *Server) startNoProgressRecoveryMonitor() {
	ctx, cancel := context.WithCancel(context.Background())
	server.noProgressCancel = cancel
	server.noProgressWG.Add(1)
	go func() {
		defer server.noProgressWG.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				server.scanNoProgressRecoveryTasks(ctx, time.Now())
			}
		}
	}()
}

func (server *Server) scanNoProgressRecoveryTasks(ctx context.Context, now time.Time) {
	server.noProgressMu.Lock()
	defer server.noProgressMu.Unlock()
	if server.noProgressStates == nil {
		server.noProgressStates = map[string]*noProgressRecoveryState{}
	}
	tasks, err := server.tasks.ListRunningNoProgressRecoveryTasks()
	if err != nil {
		server.logger.Printf("no-progress recovery scan: %v", err)
		return
	}
	active := map[string]bool{}
	for _, found := range tasks {
		active[found.ID] = true
		state := server.noProgressStates[found.ID]
		if state == nil {
			window, err := server.tasks.HistoryEventWindow(found.ID, task.EventWindowQuery{Projection: task.EventProjectionTranscript, Limit: 1})
			if err != nil {
				server.logger.Printf("no-progress recovery initialize %s: %v", found.ID, err)
				continue
			}
			state = &noProgressRecoveryState{cursor: window.Cursor, lastProgressAt: now}
			server.noProgressStates[found.ID] = state
		}
		progress, err := server.consumeNoProgressTranscriptEvents(found.ID, state)
		if err != nil {
			server.logger.Printf("no-progress recovery transcript %s: %v", found.ID, err)
			continue
		}
		if progress {
			state.lastProgressAt = now
			state.attempts = 0
			state.exhausted = false
		}
		activity := server.computeRuntimeActivity(found)
		liveBusy := activity.Liveness == runtimeLivenessLive && activity.TurnActivity != "" && activity.TurnActivity != runtimeTurnIdle
		if !liveBusy {
			state.busySince = time.Time{}
			continue
		}
		if state.busySince.IsZero() {
			state.busySince = now
		}
		threshold := time.Duration(found.RunControls.NoProgressRecoverySeconds) * time.Second
		if threshold <= 0 || now.Sub(state.lastProgressAt) < threshold || now.Sub(state.busySince) < threshold || now.Before(state.nextAttemptAt) {
			continue
		}
		if state.attempts >= noProgressRecoveryMaxAttempts {
			if !state.exhausted {
				server.logger.Printf("no-progress recovery %s: recovery budget exhausted", found.ID)
				state.exhausted = true
			}
			continue
		}
		inflight, err := server.hasNonTerminalNoProgressSteering(found.ID)
		if err != nil {
			server.logger.Printf("no-progress recovery steering scan %s: %v", found.ID, err)
			continue
		}
		if inflight {
			continue
		}
		state.requestSeq++
		state.nextAttemptAt = now.Add(threshold)
		if err := server.acceptNoProgressRecoverySteering(ctx, found, state); err != nil {
			state.attempts++
			server.logger.Printf("no-progress recovery %s attempt %d/%d failed before acceptance: %v", found.ID, state.attempts, noProgressRecoveryMaxAttempts, err)
			continue
		}
		state.attempts++
		server.logger.Printf("no-progress recovery %s attempt %d/%d accepted", found.ID, state.attempts, noProgressRecoveryMaxAttempts)
	}
	for taskID := range server.noProgressStates {
		if !active[taskID] {
			delete(server.noProgressStates, taskID)
		}
	}
}

func (server *Server) consumeNoProgressTranscriptEvents(taskID string, state *noProgressRecoveryState) (bool, error) {
	progress, cursor, err := server.scanTranscriptProgressAfter(taskID, state.cursor, 8)
	if err != nil {
		return false, err
	}
	state.cursor = cursor
	return progress, nil
}

func (server *Server) scanTranscriptProgressAfter(taskID string, after int, maxPages int) (bool, int, error) {
	progress := false
	for page := 0; maxPages == 0 || page < maxPages; page++ {
		window, err := server.tasks.HistoryEventWindow(taskID, task.EventWindowQuery{
			Projection: task.EventProjectionTranscript, AfterSet: true, After: after, Limit: 64,
		})
		if err != nil {
			return false, after, err
		}
		if len(window.Events) == 0 {
			return progress, after, nil
		}
		events := make([]transcript.Event, 0, len(window.Events))
		for _, event := range window.Events {
			events = append(events, transcript.Event{ID: event.ID, Seq: event.Seq, Kind: string(event.Kind), Payload: event.Payload, CreatedAt: event.CreatedAt})
		}
		entries := transcript.BuildWindow(transcript.Subject{}, events, transcript.WindowContext{Continuation: window.PriorContinuation, Adapter: window.PriorTranscriptAdapter})
		for _, entry := range entries {
			if transcript.IsForwardProgress(entry) {
				progress = true
				break
			}
		}
		after = window.ScanCursor
		if !window.HasNewer {
			return progress, after, nil
		}
	}
	return progress, after, nil
}

func noProgressRecoveryCursor(requestID string) (int, bool) {
	if !strings.HasPrefix(requestID, noProgressRecoveryRequestPrefix) {
		return 0, false
	}
	parts := strings.Split(requestID, "-")
	if len(parts) != 6 {
		return 0, false
	}
	cursor, err := strconv.Atoi(parts[5])
	return cursor, err == nil
}

func (server *Server) hasNonTerminalNoProgressSteering(taskID string) (bool, error) {
	records, err := server.steering.NonTerminal()
	if err != nil {
		return false, err
	}
	for _, record := range records {
		if record.OwnerKind == owner.KindTask && record.OwnerID == taskID && strings.HasPrefix(record.RequestID, noProgressRecoveryRequestPrefix) {
			return true, nil
		}
	}
	return false, nil
}

func (server *Server) activeTurnSelectionForRecovery(found task.Task) (runtime.ProviderSessionRequest, error) {
	convSelection, convAt, convOK := server.latestAppliedConversationTurnSelectionTimed(found.ID)
	var version *task.RuntimeConfigVersion
	active, err := server.tasks.ActiveContinuation(found.ID)
	if err != nil {
		return runtime.ProviderSessionRequest{}, err
	}
	if active != nil && active.RuntimeConfigVersionID != "" {
		version, err = server.tasks.RuntimeConfigVersion(found.ID, active.RuntimeConfigVersionID)
	} else {
		version, err = server.tasks.LatestRuntimeConfig(found.ID)
	}
	if err != nil {
		return runtime.ProviderSessionRequest{}, err
	}
	configSelection, configAt, err := selectionFromRuntimeConfigVersion(version)
	if err != nil {
		if convOK {
			return convSelection, nil
		}
		return runtime.ProviderSessionRequest{}, err
	}
	if convOK && !convAt.IsZero() && (configAt.IsZero() || convAt.After(configAt)) {
		return convSelection, nil
	}
	return configSelection, nil
}

func (server *Server) acceptNoProgressRecoverySteering(ctx context.Context, found task.Task, state *noProgressRecoveryState) error {
	boundSession, bound := server.providerSessions.get(found.ID)
	if !bound || boundSession == nil {
		return fmt.Errorf("provider session is unavailable")
	}
	selection, err := server.activeTurnSelectionForRecovery(found)
	if err != nil {
		return err
	}
	runtimeProfile, err := server.resolveTaskRuntimeProfile(found)
	if err != nil {
		return err
	}
	settlement := server.taskConclusionSettlementForID(found.ID)
	prepared, forceErr := prepareAcceptedNativeSteerForProvider(ctx, boundSession, runtimeProfile.Provider, false, true, settlement)
	if forceErr != nil {
		fallback, fallbackErr := prepareAcceptedNativeSteerForProvider(ctx, boundSession, runtimeProfile.Provider, false, false, settlement)
		if fallbackErr != nil {
			return forceErr
		}
		prepared = fallback
	}
	if nativeSteerOperation(boundSession, prepared.Mode) == nil {
		return fmt.Errorf("provider session does not support native steer")
	}
	requestID := fmt.Sprintf("%s%d-%d-%d", noProgressRecoveryRequestPrefix, time.Now().UnixNano(), state.requestSeq, state.cursor)
	conversationPayload := task.EventPayload{
		"role": "user", "text": noProgressRecoveryMessage, "request_id": requestID,
		"delivery": "native_steer", "outcome": "pending", "mode": string(prepared.Mode),
		"session_id": boundSession.SessionID(), "submitted_by": "runtime-no-progress-watchdog",
		"model_provider_id": selection.ModelProviderID, "model": selection.Model,
		"requested_reasoning_effort": selection.RequestedReasoningEffort,
	}
	if prepared.ExpectedProviderTurnID != "" {
		conversationPayload["provider_turn_id"] = prepared.ExpectedProviderTurnID
	}
	release := server.steering.AcquireRequest(owner.KindTask, found.ID, requestID)
	defer release()
	_, _, err = server.acceptSteeringOrReplay(ctx, taskSteeringAdapter(server, found.ID, settlement), steering.AcceptRequest{
		RequestID:                requestID,
		ClientSelectionIdentity:  canonicalSteeringClientSelectionIdentity(selection.ModelProviderID, selection.Model, selection.RequestedReasoningEffort),
		OperatorMessage:          noProgressRecoveryMessage,
		Message:                  noProgressRecoveryMessage,
		Mode:                     owner.SteeringMode(prepared.Mode),
		ModelProviderID:          selection.ModelProviderID,
		Model:                    selection.Model,
		RequestedReasoningEffort: selection.RequestedReasoningEffort,
		SessionID:                boundSession.SessionID(),
		ExpectedProviderTurnID:   prepared.ExpectedProviderTurnID,
	}, func(tx *sql.Tx) (string, error) {
		event, eventErr := server.tasks.AppendEventTx(tx, found.ID, task.EventKindConversation, conversationPayload)
		if eventErr != nil {
			return "", eventErr
		}
		return event.ID, nil
	})
	return err
}
