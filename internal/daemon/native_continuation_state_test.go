package daemon

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"pentest/internal/runtime"
	"pentest/internal/runtimeprofile"
)

func TestApplyPiNativeRecoveryPersistsCoordinatesAndAnnotatesGoal(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "test.db"), RuntimeRoot: t.TempDir(), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer server.Close()

	entries := []map[string]any{
		{"type": "message", "id": "m1", "message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "toolCall", "id": "call-1", "name": "bash", "arguments": map[string]any{"command": "curl http://target"}}}}},
		{"type": "compaction", "id": "compact-1", "firstKeptEntryId": "m1", "tokensBefore": 99},
	}
	entriesResult, _ := json.Marshal(map[string]any{"data": map[string]any{"entries": entries, "leafId": "compact-1"}})
	treeResult, _ := json.Marshal(map[string]any{"data": map[string]any{"tree": []any{map[string]any{}}, "leafId": "compact-1"}})
	transport := &scriptedRecoveryTransport{responses: map[string]json.RawMessage{
		"pi/get_entries": entriesResult,
		"pi/get_tree":    treeResult,
	}}
	providerSession := runtime.NewPiProviderSession(runtime.PiProviderSessionConfig{Transport: transport, SessionID: "pi-session"})
	boundSession := &productionBoundSession{ProviderSession: providerSession}
	if _, ok := interface{}(boundSession).(runtime.ProviderSessionEventSink); !ok {
		t.Fatal("production bound Pi session does not forward the event sink")
	}
	goal, err := server.applyPiNativeRecovery(context.Background(), "task", "task-1", "continuation-1", string(runtimeprofile.ProviderPi), boundSession, "TASK GOAL")
	if err != nil {
		t.Fatalf("apply native recovery: %v", err)
	}
	if !strings.Contains(goal, "Interrupted Pi Tool Calls:") || !strings.Contains(goal, "curl http://target") || !strings.Contains(goal, "may already have run") {
		t.Fatalf("annotated goal = %q", goal)
	}
	state, ok, err := server.continuationNativeRecovery(context.Background(), "continuation-1")
	if err != nil || !ok {
		t.Fatalf("read native recovery state ok=%v err=%v", ok, err)
	}
	if state.LeafEntryID != "compact-1" || state.Compaction == nil || state.Compaction.EntryID != "compact-1" || len(state.InterruptedToolCalls) != 1 {
		t.Fatalf("persisted state = %#v", state)
	}
	if state.CapturedAt.After(time.Now().UTC().Add(time.Second)) {
		t.Fatalf("captured_at is in the future: %v", state.CapturedAt)
	}
	if exposed := server.continuationNativeRecoveryJSON("continuation-1"); len(exposed) == 0 || !strings.Contains(string(exposed), "interrupted_tool_calls") {
		t.Fatalf("continuation native recovery JSON = %s", exposed)
	}
}

type scriptedRecoveryTransport struct {
	responses map[string]json.RawMessage
}

func (t *scriptedRecoveryTransport) Send(_ context.Context, request runtime.SandboxBridgeRequest) (runtime.SandboxBridgeResponse, error) {
	if response, ok := t.responses[request.Method]; ok {
		return runtime.SandboxBridgeResponse{ID: request.ID, Result: response}, nil
	}
	return runtime.SandboxBridgeResponse{ID: request.ID, Result: json.RawMessage(`{"ok":true}`)}, nil
}

func (t *scriptedRecoveryTransport) Close(context.Context) error { return nil }
