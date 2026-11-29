package runtime

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"pentest/internal/task"
)

func TestPiNativeRecoveryStateDerivesCoordinatesAndInterruptedTools(t *testing.T) {
	entries := []map[string]any{
		{"type": "message", "id": "old", "parentId": nil, "message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "toolCall", "id": "old-call", "name": "bash", "arguments": map[string]any{"command": "old"}}}}},
		{"type": "message", "id": "m1", "parentId": "old", "message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "toolCall", "id": "done", "name": "bash", "arguments": map[string]any{"command": "touch done"}}}}},
		{"type": "message", "id": "m2", "parentId": "m1", "message": map[string]any{"role": "toolResult", "toolCallId": "done"}},
		{"type": "compaction", "id": "compact-1", "parentId": "m2", "firstKeptEntryId": "m2", "tokensBefore": 1234},
		{"type": "message", "id": "abandoned", "parentId": "m2", "message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "toolCall", "id": "abandoned-call", "name": "bash", "arguments": map[string]any{"command": "false"}}}}},
		{"type": "message", "id": "m3", "parentId": "compact-1", "message": map[string]any{"role": "assistant", "content": []map[string]any{{"type": "toolCall", "id": "pending", "name": "bash", "arguments": map[string]any{"command": "nmap -sV target"}}}}},
	}
	entriesResult, err := json.Marshal(map[string]any{"data": map[string]any{"entries": entries, "leafId": "m3"}})
	if err != nil {
		t.Fatal(err)
	}
	treeResult, err := json.Marshal(map[string]any{"data": map[string]any{"tree": []any{map[string]any{}}, "leafId": "m3"}})
	if err != nil {
		t.Fatal(err)
	}
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"pi/get_entries": {Result: entriesResult},
		"pi/get_tree":    {Result: treeResult},
	}}
	session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-session"})
	state, err := session.NativeRecoveryState(context.Background())
	if err != nil {
		t.Fatalf("native recovery state: %v", err)
	}
	if state.LeafEntryID != "m3" || state.EntriesCursor != "m3" || state.EntryCount != 6 || state.TreeRootCount != 1 {
		t.Fatalf("coordinates = %#v", state)
	}
	if state.Compaction == nil || state.Compaction.EntryID != "compact-1" || state.Compaction.FirstKeptEntryID != "m2" || state.Compaction.TokensBefore != 1234 {
		t.Fatalf("compaction coordinate = %#v", state.Compaction)
	}
	if len(state.InterruptedToolCalls) != 1 {
		t.Fatalf("interrupted calls = %#v", state.InterruptedToolCalls)
	}
	call := state.InterruptedToolCalls[0]
	if call.ToolCallID != "pending" || call.ToolName != "bash" || call.EntryID != "m3" || !strings.Contains(call.ActionPreview, "nmap -sV target") {
		t.Fatalf("interrupted call = %#v", call)
	}
	if _, err := session.NativeRecoveryState(context.Background()); err != nil {
		t.Fatalf("second native recovery state: %v", err)
	}
	requests := transport.snapshot()
	if len(requests) != 4 || requests[0].Method != "pi/get_entries" || requests[1].Method != "pi/get_tree" {
		t.Fatalf("native recovery requests = %#v", requests)
	}
	if requests[0].ID == requests[2].ID || requests[1].ID == requests[3].ID {
		t.Fatalf("native recovery reused idempotent request ids = %#v", requests)
	}
}

func TestProviderSessionRunAdapterObservesNormalizedHarnessEvents(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{}}
	session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-session"})
	adapter := NewProviderSessionRunAdapter(session, make(chan struct{}))
	adapter.BindContinuation("continuation-1")
	adapter.emit = func(task.EventKind, task.EventPayload) {}
	var observed []task.EventPayload
	adapter.SetEventObserver(func(_ task.EventKind, payload task.EventPayload) {
		observed = append(observed, payload)
	})
	adapter.HandleBridgeEvent(SandboxBridgeEvent{Method: "agent_end", Params: json.RawMessage(`{"session_id":"pi-session","turn_id":"turn-1"}`)})
	if len(observed) != 1 || observed[0]["outcome"] != "completed" {
		t.Fatalf("observed payloads = %#v", observed)
	}
}

func TestBridgeResponseDiscardEvictsOneShotNativeRecoveryReplies(t *testing.T) {
	completion := bridgeCompletion{response: SandboxBridgeResponse{Result: json.RawMessage(`{"large":true}`)}}
	sandbox := &SandboxSessionBridge{completed: map[string]bridgeCompletion{"one-shot": completion}, requests: map[string][32]byte{"one-shot": {}}, pending: map[string]*bridgePending{}}
	sandbox.DiscardResponse("one-shot")
	if len(sandbox.completed) != 0 || len(sandbox.requests) != 0 {
		t.Fatalf("sandbox cache retains discarded response: %#v", sandbox.completed)
	}
	host := &HostSessionBridge{completed: map[string]bridgeCompletion{"one-shot": completion}, requests: map[string][32]byte{"one-shot": {}}, pending: map[string]*bridgePending{}}
	host.DiscardResponse("one-shot")
	if len(host.completed) != 0 || len(host.requests) != 0 {
		t.Fatalf("host cache retains discarded response: %#v", host.completed)
	}
}
