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
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/steering"
	"pentest/internal/task"
	"pentest/internal/transcript"
)

const (
	noProgressRecoveryMaxAttempts   = 2
	noProgressRecoveryRequestPrefix = "runtime-no-progress-"
	noProgressRecoveryMessage       = "This Runtime stayed busy but made no forward progress. Treat this control input as a Harness no-progress recovery. Reconcile current accepted state and local artifacts, then continue the current objective. Do not repeat work already proven by accepted Facts."
)

type noProgressOwnerKey struct {
	kind owner.Kind
	id   string
}

type noProgressRecoveryState struct {
	cursor         int
	lastProgressAt time.Time
	busySince      time.Time
	nextAttemptAt  time.Time
	attempts       int
	requestSeq     int
	exhausted      bool
}

type noProgressOwnerTarget struct {
	key              noProgressOwnerKey
	thresholdSeconds int
	liveBusy         bool
	initialCursor    func() (int, error)
	consume          func(*noProgressRecoveryState) (bool, error)
	accept           func(context.Context, *noProgressRecoveryState) error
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
				server.scanNoProgressRecoveryOwners(ctx, time.Now())
			}
		}
	}()
}

func (server *Server) noProgressOwnerTargets() []noProgressOwnerTarget {
	targets := make([]noProgressOwnerTarget, 0)
	tasks, err := server.tasks.ListRunningNoProgressRecoveryTasks()
	if err != nil {
		server.logger.Printf("no-progress recovery Task scan: %v", err)
	} else {
		for _, item := range tasks {
			found := item
			key := noProgressOwnerKey{kind: owner.KindTask, id: found.ID}
			activity := server.computeRuntimeActivity(found)
			targets = append(targets, noProgressOwnerTarget{
				key:              key,
				thresholdSeconds: found.RunControls.NoProgressRecoverySeconds,
				liveBusy:         activity.Liveness == runtimeLivenessLive && activity.TurnActivity != "" && activity.TurnActivity != runtimeTurnIdle,
				initialCursor: func() (int, error) {
					window, err := server.tasks.HistoryEventWindow(found.ID, task.EventWindowQuery{Projection: task.EventProjectionTranscript, Limit: 1})
					return window.Cursor, err
				},
				consume: func(state *noProgressRecoveryState) (bool, error) {
					return server.consumeNoProgressTranscriptEvents(owner.KindTask, found.ID, state)
				},
				accept: func(ctx context.Context, state *noProgressRecoveryState) error {
					return server.acceptTaskNoProgressRecoverySteering(ctx, found, state)
				},
			})
		}
	}
	sessions, err := server.sessions.ListOpenNoProgressRecoverySessions()
	if err != nil {
		server.logger.Printf("no-progress recovery Session scan: %v", err)
	} else {
		for _, item := range sessions {
			found := item
			key := noProgressOwnerKey{kind: owner.KindSession, id: found.ID}
			active, activeErr := server.sessions.ActiveContinuation(found.ID)
			if activeErr != nil {
				server.logger.Printf("no-progress recovery Session continuation %s: %v", found.ID, activeErr)
				continue
			}
			activity := server.computeSessionRuntimeActivity(found.ID, active)
			targets = append(targets, noProgressOwnerTarget{
				key:              key,
				thresholdSeconds: found.RunControls.NoProgressRecoverySeconds,
				liveBusy:         activity.Liveness == runtimeLivenessLive && activity.TurnActivity != "" && activity.TurnActivity != runtimeTurnIdle,
				initialCursor: func() (int, error) {
					window, err := server.sessions.HistoryEventWindow(found.ID, session.EventWindowQuery{Projection: session.EventProjectionTranscript, Limit: 1})
					return window.Cursor, err
				},
				consume: func(state *noProgressRecoveryState) (bool, error) {
					return server.consumeNoProgressTranscriptEvents(owner.KindSession, found.ID, state)
				},
				accept: func(ctx context.Context, state *noProgressRecoveryState) error {
					return server.acceptSessionNoProgressRecoverySteering(ctx, found, state)
				},
			})
		}
	}
	return targets
}

func (server *Server) scanNoProgressRecoveryOwners(ctx context.Context, now time.Time) {
	server.noProgressMu.Lock()
	defer server.noProgressMu.Unlock()
	if server.noProgressStates == nil {
		server.noProgressStates = map[noProgressOwnerKey]*noProgressRecoveryState{}
	}
	active := map[noProgressOwnerKey]bool{}
	for _, target := range server.noProgressOwnerTargets() {
		active[target.key] = true
		state := server.noProgressStates[target.key]
		if state == nil {
			cursor, err := target.initialCursor()
			if err != nil {
				server.logger.Printf("no-progress recovery initialize %s/%s: %v", target.key.kind, target.key.id, err)
				continue
			}
			state = &noProgressRecoveryState{cursor: cursor, lastProgressAt: now}
			server.noProgressStates[target.key] = state
		}
		progress, err := target.consume(state)
		if err != nil {
			server.logger.Printf("no-progress recovery transcript %s/%s: %v", target.key.kind, target.key.id, err)
			continue
		}
		if progress {
			state.lastProgressAt = now
			state.attempts = 0
			state.exhausted = false
		}
		if !target.liveBusy {
			state.busySince = time.Time{}
			continue
		}
		if state.busySince.IsZero() {
			state.busySince = now
		}
		threshold := time.Duration(target.thresholdSeconds) * time.Second
		if threshold <= 0 || now.Sub(state.lastProgressAt) < threshold || now.Sub(state.busySince) < threshold || now.Before(state.nextAttemptAt) {
			continue
		}
		if state.attempts >= noProgressRecoveryMaxAttempts {
			if !state.exhausted {
				server.logger.Printf("no-progress recovery %s/%s: recovery budget exhausted", target.key.kind, target.key.id)
				state.exhausted = true
			}
			continue
		}
		inflight, err := server.hasNonTerminalNoProgressSteering(target.key.kind, target.key.id)
		if err != nil {
			server.logger.Printf("no-progress recovery steering scan %s/%s: %v", target.key.kind, target.key.id, err)
			continue
		}
		if inflight {
			continue
		}
		state.requestSeq++
		state.nextAttemptAt = now.Add(threshold)
		if err := target.accept(ctx, state); err != nil {
			state.attempts++
			server.logger.Printf("no-progress recovery %s/%s attempt %d/%d failed before acceptance: %v", target.key.kind, target.key.id, state.attempts, noProgressRecoveryMaxAttempts, err)
			continue
		}
		state.attempts++
		server.logger.Printf("no-progress recovery %s/%s attempt %d/%d accepted", target.key.kind, target.key.id, state.attempts, noProgressRecoveryMaxAttempts)
	}
	for key := range server.noProgressStates {
		if !active[key] {
			delete(server.noProgressStates, key)
		}
	}
}

func (server *Server) consumeNoProgressTranscriptEvents(kind owner.Kind, ownerID string, state *noProgressRecoveryState) (bool, error) {
	progress, cursor, err := server.scanTranscriptProgressAfter(kind, ownerID, state.cursor, 8)
	if err != nil {
		return false, err
	}
	state.cursor = cursor
	return progress, nil
}

func (server *Server) scanTranscriptProgressAfter(kind owner.Kind, ownerID string, after int, maxPages int) (bool, int, error) {
	progress := false
	for page := 0; maxPages == 0 || page < maxPages; page++ {
		var events []transcript.Event
		var scanCursor int
		var hasNewer bool
		var context transcript.WindowContext
		switch kind {
		case owner.KindTask:
			window, err := server.tasks.HistoryEventWindow(ownerID, task.EventWindowQuery{
				Projection: task.EventProjectionTranscript, AfterSet: true, After: after, Limit: 64,
			})
			if err != nil {
				return false, after, err
			}
			for _, event := range window.Events {
				events = append(events, transcript.Event{ID: event.ID, Seq: event.Seq, Kind: string(event.Kind), Payload: event.Payload, CreatedAt: event.CreatedAt})
			}
			scanCursor, hasNewer = window.ScanCursor, window.HasNewer
			context = transcript.WindowContext{Continuation: window.PriorContinuation, Adapter: window.PriorTranscriptAdapter}
		case owner.KindSession:
			window, err := server.sessions.HistoryEventWindow(ownerID, session.EventWindowQuery{
				Projection: session.EventProjectionTranscript, AfterSet: true, After: after, Limit: 64,
			})
			if err != nil {
				return false, after, err
			}
			for _, event := range window.Events {
				events = append(events, transcript.Event{ID: event.ID, Seq: event.Seq, Kind: string(event.Kind), Payload: event.Payload, CreatedAt: event.CreatedAt})
			}
			scanCursor, hasNewer = window.ScanCursor, window.HasNewer
			context = transcript.WindowContext{Continuation: window.PriorContinuation, Adapter: window.PriorTranscriptAdapter}
		default:
			return false, after, fmt.Errorf("invalid no-progress Runtime Owner kind %q", kind)
		}
		if len(events) == 0 {
			return progress, after, nil
		}
		entries := transcript.BuildWindow(transcript.Subject{}, events, context)
		for _, entry := range entries {
			if transcript.IsForwardProgress(entry) {
				progress = true
				break
			}
		}
		after = scanCursor
		if !hasNewer {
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

func (server *Server) hasNonTerminalNoProgressSteering(kind owner.Kind, ownerID string) (bool, error) {
	records, err := server.steering.NonTerminal()
	if err != nil {
		return false, err
	}
	for _, record := range records {
		if record.OwnerKind == kind && record.OwnerID == ownerID && strings.HasPrefix(record.RequestID, noProgressRecoveryRequestPrefix) {
			return true, nil
		}
	}
	return false, nil
}

func (server *Server) activeTurnSelectionForRecovery(found task.Task, sessionID, turnID string) (runtime.ProviderSessionRequest, error) {
	applied, err := server.steering.AppliedWorkTurn(owner.KindTask, found.ID, sessionID, turnID)
	if err != nil {
		return runtime.ProviderSessionRequest{}, err
	}
	if applied != nil {
		return runtime.ProviderSessionRequest{
			ModelProviderID: applied.ModelProviderID, Model: applied.Model,
			RequestedReasoningEffort: applied.RequestedReasoningEffort,
		}, nil
	}
	convSelection, convAt, convOK := server.latestAppliedConversationTurnSelectionTimed(found.ID, server.runtimeProviderForTaskSelection(found))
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

func (server *Server) acceptTaskNoProgressRecoverySteering(ctx context.Context, found task.Task, state *noProgressRecoveryState) error {
	boundSession, bound := server.providerSessions.get(found.ID)
	if !bound || boundSession == nil {
		return fmt.Errorf("provider session is unavailable")
	}
	runtimeProfile, err := server.resolveTaskRuntimeProfile(found)
	if err != nil {
		return err
	}
	settlement := server.taskWorkingGraphSettlementForID(found.ID)
	prepared, err := prepareNoProgressRecoverySteer(ctx, boundSession, runtimeProfile.Provider, settlement)
	if err != nil {
		return err
	}
	selection, err := server.activeTurnSelectionForRecovery(found, boundSession.SessionID(), prepared.ExpectedProviderTurnID)
	if err != nil {
		return err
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

func prepareNoProgressRecoverySteer(ctx context.Context, boundSession runtime.ProviderSession, provider runtimeprofile.Provider, settlement providerControlSettlement) (nativeSteerPreparation, error) {
	prepared, forceErr := prepareAcceptedNativeSteerForProvider(ctx, boundSession, provider, false, true, settlement)
	if forceErr == nil {
		return prepared, nil
	}
	fallback, fallbackErr := prepareAcceptedNativeSteerForProvider(ctx, boundSession, provider, false, false, settlement)
	if fallbackErr != nil {
		return nativeSteerPreparation{}, forceErr
	}
	return fallback, nil
}
