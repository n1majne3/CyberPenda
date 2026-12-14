package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
)

func TestCodexProviderSessionSteersTheExpectedActiveTurn(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/steer": {Result: json.RawMessage(`{"turnId":"turn-live"}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-live",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptTurn: true,
			InterruptThenReplace: true, InTurnSteer: true,
		},
	})

	result, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{
		RequestID:                "steer-1",
		Message:                  "focus on the auth path",
		ProviderTurnID:           "turn-live",
		Model:                    "must-not-be-sent",
		RequestedReasoningEffort: "must-not-be-sent",
	}, nil)
	if err != nil {
		t.Fatalf("steer active turn: %v", err)
	}
	if result.Mode != ProviderSessionModeInTurnSteer || result.ProviderTurnID != "turn-live" || result.Outcome != "acknowledged" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "turn/steer" {
		t.Fatalf("wire requests = %#v", requests)
	}
	var params map[string]any
	if err := json.Unmarshal(requests[0].Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["threadId"] != "thread-1" || params["expectedTurnId"] != "turn-live" || params["clientUserMessageId"] != "steer-1" {
		t.Fatalf("steer params = %#v", params)
	}
	input, ok := params["input"].([]any)
	if !ok || len(input) != 1 {
		t.Fatalf("steer input = %#v", params["input"])
	}
	item, ok := input[0].(map[string]any)
	if !ok || item["type"] != "text" || item["text"] != "focus on the auth path" {
		t.Fatalf("steer input item = %#v", input[0])
	}
	for _, forbidden := range []string{"turnId", "model", "effort", "approvalPolicy", "sandboxPolicy", "cwd"} {
		if _, exists := params[forbidden]; exists {
			t.Fatalf("turn/steer sent forbidden %q in %#v", forbidden, params)
		}
	}
	if !session.TurnBusy() {
		t.Fatal("same-turn steer cleared active Runtime Turn")
	}
}

func TestCodexProviderSessionRejectsMissingExpectedTurnFence(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/steer": {Result: json.RawMessage(`{"turnId":"turn-live"}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-live",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InTurnSteer: true},
	})
	_, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{RequestID: "steer-no-fence", Message: "focus"}, nil)
	if !errors.Is(err, ErrInvalidProviderSessionRequest) {
		t.Fatalf("steer error = %v, want invalid request", err)
	}
	if requests := transport.snapshot(); len(requests) != 0 {
		t.Fatalf("missing fence reached provider transport: %#v", requests)
	}
}

func TestCodexProviderSessionMapsStructuredNonSteerableError(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/steer": {Error: json.RawMessage(`{"code":-32000,"message":"provider detail must stay private","data":{"reason":"activeTurnNotSteerable","turnKind":"review"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-review",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InterruptThenReplace: true, InTurnSteer: true},
	})
	_, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{
		RequestID: "steer-review", Message: "focus", ProviderTurnID: "turn-review",
	}, nil)
	if !errors.Is(err, ErrProviderTurnNotSteerable) {
		t.Fatalf("steer error = %v, want active Turn not steerable", err)
	}
	if requests := transport.snapshot(); len(requests) != 1 || requests[0].Method != "turn/steer" {
		t.Fatalf("requests = %#v, want only turn/steer", requests)
	}
	if strings.Contains(err.Error(), "provider detail") {
		t.Fatalf("typed error leaked provider message: %v", err)
	}
}

func TestCodexProviderSessionFallsBackAfterSteerMethodNotFound(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/steer":     {Error: json.RawMessage(`{"code":-32601,"message":"Method not found"}`)},
		"turn/interrupt": {Result: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-live"}`)},
		"turn/start":     {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-replacement"}}`)},
	}, notifications: map[string]SandboxBridgeEvent{
		"turn/interrupt": {Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-live","status":"interrupted"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-live",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InterruptThenReplace: true, InTurnSteer: true},
	})
	bindFakeProviderEvents(transport, session)
	var emits []task.EventPayload
	result, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{
		RequestID: "steer-old-server", Message: "focus", ProviderTurnID: "turn-live", TurnKind: RuntimeTurnKindControl,
	}, func(_ task.EventKind, payload task.EventPayload) { emits = append(emits, payload) })
	if err != nil {
		t.Fatalf("steer fallback: %v", err)
	}
	if result.Mode != ProviderSessionModeInterruptThenReplace || result.RequestID != "steer-old-server" || result.ProviderTurnID != "turn-replacement" {
		t.Fatalf("fallback result = %#v", result)
	}
	if kind, ok := session.ResolveProviderSessionTurnKind("steer-old-server", "turn-replacement"); !ok || kind != RuntimeTurnKindWork {
		t.Fatalf("fallback replacement Turn kind = %q, ok=%v, want work", kind, ok)
	}
	if session.Capabilities().InTurnSteer {
		t.Fatal("turn/steer capability remained enabled after method-not-found")
	}
	requests := transport.snapshot()
	if len(requests) != 3 || requests[0].Method != "turn/steer" || requests[1].Method != "turn/interrupt" || requests[2].Method != "turn/start" {
		t.Fatalf("fallback requests = %#v", requests)
	}
	for _, event := range emits {
		if event["outcome"] == "failed" {
			t.Fatalf("safe fallback projected a failed event: %#v", emits)
		}
		if event["request_id"] != "steer-old-server" {
			t.Fatalf("fallback event lost public request identity: %#v", event)
		}
	}
	replayed, replayErr := session.SteerInTurn(context.Background(), ProviderSessionRequest{
		RequestID: "steer-old-server", Message: "focus", ProviderTurnID: "turn-live", TurnKind: RuntimeTurnKindControl,
	}, nil)
	if replayErr != nil || replayed.Mode != ProviderSessionModeInterruptThenReplace || replayed.ProviderTurnID != "turn-replacement" {
		t.Fatalf("fallback replay = %#v, err=%v", replayed, replayErr)
	}
	if got := len(transport.snapshot()); got != 3 {
		t.Fatalf("fallback replay sent %d wire requests, want 3 total", got)
	}
}

func TestCodexProviderSessionSteerResponseDoesNotResurrectCompletedTurn(t *testing.T) {
	var session *CodexProviderSession
	transport := &fakeProviderTransport{send: func(_ context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		if request.Method != "turn/steer" {
			return SandboxBridgeResponse{}, errors.New("unexpected method " + request.Method)
		}
		session.HandleEvent(SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-live","status":"completed"}}`)}, nil)
		return SandboxBridgeResponse{Result: json.RawMessage(`{"turnId":"turn-live"}`)}, nil
	}}
	session = NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-live",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptTurn: true,
			InterruptThenReplace: true, InTurnSteer: true,
		},
	})

	if _, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{
		RequestID: "steer-race", ProviderTurnID: "turn-live", Message: "one more check",
	}, nil); err != nil {
		t.Fatalf("steer active turn: %v", err)
	}
	if session.TurnBusy() {
		t.Fatal("turn/steer response resurrected a provider Turn completed before the response")
	}
}

func TestCodexProviderSessionRejectsSteerWithoutTheExpectedActiveTurn(t *testing.T) {
	tests := []struct {
		name       string
		activeTurn string
		expected   string
		wantErr    error
	}{
		{name: "no active turn", expected: "turn-finished", wantErr: ErrProviderTurnUnavailable},
		{name: "target changed", activeTurn: "turn-new", expected: "turn-old", wantErr: ErrProviderTurnChanged},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			transport := &fakeProviderTransport{}
			session := NewCodexProviderSession(CodexProviderSessionConfig{
				Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: test.activeTurn,
				Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InTurnSteer: true},
			})
			_, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{
				RequestID: "steer-target", ProviderTurnID: test.expected, Message: "continue",
			}, nil)
			if !errors.Is(err, test.wantErr) {
				t.Fatalf("error = %v, want %v", err, test.wantErr)
			}
			if calls := transport.snapshot(); len(calls) != 0 {
				t.Fatalf("invalid target sent provider request: %#v", calls)
			}
		})
	}
}

func TestCodexProviderSessionSteerPreservesTheActiveWorkTurnLineage(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/start": {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-live"}}`)},
		"turn/steer": {Result: json.RawMessage(`{"turnId":"turn-live"}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptTurn: true,
			InterruptThenReplace: true, InTurnSteer: true,
		},
	})
	if _, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID: "work-1", Message: "inspect", TurnKind: RuntimeTurnKindWork,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if _, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{
		RequestID: "steer-control", ProviderTurnID: "turn-live", Message: "focus", TurnKind: RuntimeTurnKindControl,
	}, nil); err != nil {
		t.Fatal(err)
	}
	if kind, ok := session.ResolveProviderSessionTurnKind("", "turn-live"); !ok || kind != RuntimeTurnKindWork {
		t.Fatalf("active provider Turn kind = %q, ok=%v", kind, ok)
	}
	lineage, ok := session.ResolveProviderSessionTurnLineage("", "turn-live")
	if !ok || lineage.RequestID != "work-1" || lineage.ProviderTurnID != "turn-live" {
		t.Fatalf("active provider Turn lineage = %#v, ok=%v", lineage, ok)
	}
}

func TestCodexProviderSessionRejectsSteerResponseForAnotherTurn(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/steer": {Result: json.RawMessage(`{"turnId":"turn-other"}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-live",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InTurnSteer: true},
	})
	_, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{
		RequestID: "steer-response-mismatch", ProviderTurnID: "turn-live", Message: "continue",
	}, nil)
	if !errors.Is(err, ErrProviderTurnChanged) {
		t.Fatalf("error = %v, want provider Turn changed", err)
	}
	if state := session.TurnState(); state.ActiveTurnID != "turn-live" {
		t.Fatalf("mismatched response changed active Turn: %#v", state)
	}
}

func TestCodexReplacementCannotInterruptANewerTurn(t *testing.T) {
	transport := &fakeProviderTransport{err: errors.New("unexpected wire call")}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, ThreadID: "thread", ActiveTurnID: "new",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InterruptThenReplace: true},
	})
	_, err := session.InterruptThenReplace(t.Context(), ProviderSessionRequest{
		RequestID: "replace", ProviderTurnID: "old", Message: "only for old",
	}, nil)
	if !errors.Is(err, ErrProviderTurnChanged) || len(transport.snapshot()) != 0 {
		t.Fatalf("stale replacement sent %d wire calls, err=%v", len(transport.snapshot()), err)
	}
}
