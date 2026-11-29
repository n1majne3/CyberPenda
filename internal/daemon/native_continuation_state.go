package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

func (server *Server) recordContinuationNativeRecovery(ctx context.Context, ownerKind, ownerID, continuationID, provider string, state runtime.PiNativeRecoveryState) error {
	ownerKind = strings.TrimSpace(ownerKind)
	ownerID = strings.TrimSpace(ownerID)
	continuationID = strings.TrimSpace(continuationID)
	provider = strings.TrimSpace(provider)
	if ownerKind == "" || ownerID == "" || continuationID == "" || provider == "" {
		return fmt.Errorf("native continuation recovery requires owner, continuation, and provider identity")
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Format(time.RFC3339Nano)
	captured := state.CapturedAt.UTC().Format(time.RFC3339Nano)
	if state.CapturedAt.IsZero() {
		captured = now
	}
	_, err = server.db.ExecContext(ctx, `INSERT INTO runtime_continuation_native_states (continuation_id,owner_kind,owner_id,provider,state_json,captured_at,updated_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(continuation_id) DO UPDATE SET owner_kind=excluded.owner_kind,owner_id=excluded.owner_id,provider=excluded.provider,state_json=excluded.state_json,captured_at=excluded.captured_at,updated_at=excluded.updated_at`,
		continuationID, ownerKind, ownerID, provider, string(encoded), captured, now)
	return err
}

func (server *Server) continuationNativeRecovery(ctx context.Context, continuationID string) (runtime.PiNativeRecoveryState, bool, error) {
	var encoded string
	err := server.db.QueryRowContext(ctx, `SELECT state_json FROM runtime_continuation_native_states WHERE continuation_id=?`, strings.TrimSpace(continuationID)).Scan(&encoded)
	if errors.Is(err, sql.ErrNoRows) {
		return runtime.PiNativeRecoveryState{}, false, nil
	}
	if err != nil {
		return runtime.PiNativeRecoveryState{}, false, err
	}
	var state runtime.PiNativeRecoveryState
	if err := json.Unmarshal([]byte(encoded), &state); err != nil {
		return runtime.PiNativeRecoveryState{}, false, err
	}
	return state, true, nil
}

func (server *Server) continuationNativeRecoveryJSON(continuationID string) json.RawMessage {
	state, ok, err := server.continuationNativeRecovery(context.Background(), continuationID)
	if err != nil || !ok {
		return nil
	}
	encoded, err := json.Marshal(state)
	if err != nil {
		return nil
	}
	return encoded
}

func (server *Server) applyPiNativeRecovery(ctx context.Context, ownerKind, ownerID, continuationID, provider string, providerSession runtime.ProviderSession, launchGoal string) (string, error) {
	if provider != string(runtimeprofile.ProviderPi) {
		return launchGoal, nil
	}
	reporter, ok := providerSession.(runtime.ProviderSessionNativeRecoveryReporter)
	if !ok {
		return launchGoal, nil
	}
	queryCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	state, err := reporter.NativeRecoveryState(queryCtx)
	if err != nil {
		return launchGoal, err
	}
	if err := server.recordContinuationNativeRecovery(ctx, ownerKind, ownerID, continuationID, provider, state); err != nil {
		return launchGoal, err
	}
	if notice := piNativeRecoveryNotice(state); notice != "" {
		return strings.TrimRight(launchGoal, "\n") + "\n\n" + notice, nil
	}
	return launchGoal, nil
}

func observePiNativeRecovery(adapter *runtime.ProviderSessionRunAdapter, ownerKind, ownerID string, server *Server, providerSession runtime.ProviderSession) {
	if adapter == nil {
		return
	}
	adapter.SetEventObserver(func(kind task.EventKind, payload task.EventPayload) {
		if piTerminalRecoveryEvent(kind, payload) {
			go server.capturePiNativeRecoveryForOwner(ownerKind, ownerID, providerSession)
		}
	})
}

func piTerminalRecoveryEvent(kind task.EventKind, payload task.EventPayload) bool {
	if payload["provider"] != "pi" {
		return false
	}
	outcome, _ := payload["outcome"].(string)
	return outcome == "completed" || outcome == "settled" || outcome == "failed"
}

func (server *Server) capturePiNativeRecoveryForOwner(ownerKind, ownerID string, providerSession runtime.ProviderSession) {
	reporter, ok := providerSession.(runtime.ProviderSessionNativeRecoveryReporter)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	state, err := reporter.NativeRecoveryState(ctx)
	if err != nil {
		return
	}
	var continuationID string
	switch ownerKind {
	case "task":
		if continuation, err := server.tasks.ActiveContinuation(ownerID); err == nil && continuation != nil {
			continuationID = continuation.ID
		}
	case "session":
		if continuation, err := server.sessions.ActiveContinuation(ownerID); err == nil && continuation != nil {
			continuationID = continuation.ID
		}
	}
	if continuationID == "" {
		return
	}
	_ = server.recordContinuationNativeRecovery(context.Background(), ownerKind, ownerID, continuationID, string(runtimeprofile.ProviderPi), state)
}

func piNativeRecoveryNotice(state runtime.PiNativeRecoveryState) string {
	if len(state.InterruptedToolCalls) == 0 {
		return ""
	}
	var lines []string
	lines = append(lines, "Interrupted Pi Tool Calls:")
	for _, call := range state.InterruptedToolCalls {
		action := strings.TrimSpace(call.ActionPreview)
		if action == "" {
			action = "provider-native arguments omitted"
		}
		lines = append(lines, fmt.Sprintf("- %s (%s): %s", call.ToolCallID, call.ToolName, action))
	}
	lines = append(lines,
		"These calls were interrupted before Pi persisted a tool result. Each command may already have run. Verify the resulting state before deciding whether to run it again.",
	)
	return strings.Join(lines, "\n")
}
