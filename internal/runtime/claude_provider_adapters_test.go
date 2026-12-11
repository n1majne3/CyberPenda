package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pentest/internal/runtimeplugin"
)

func TestClaudeProviderSessionMapsInputInterruptAndPermission(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"claude/input":              {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-1"}`)},
		"claude/interrupt":          {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-1"}`)},
		"claude/permission/respond": {Result: json.RawMessage(`{"session_id":"claude-1","permission_request_id":"perm-1","decision":"allow"}`)},
	}, notifications: map[string]SandboxBridgeEvent{
		"claude/interrupt": {Method: "claude/turn/completed", Params: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-1","status":"interrupted"}`)},
	}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{Transport: transport, SessionID: "claude-1", ActiveTurnID: "turn-1"})
	bindFakeProviderEvents(transport, session)
	if _, err := session.SendTurn(context.Background(), ProviderSessionRequest{RequestID: "send-1", Message: "continue"}, nil); err != nil {
		t.Fatalf("send: %v", err)
	}
	if _, err := session.InterruptTurn(context.Background(), ProviderSessionRequest{RequestID: "interrupt-1"}, nil); err != nil {
		t.Fatalf("interrupt: %v", err)
	}
	if _, err := session.RespondPermission(context.Background(), ProviderSessionRequest{RequestID: "permission-1", PermissionRequestID: "perm-1", PermissionDecision: "allow"}, nil); err != nil {
		t.Fatalf("permission: %v", err)
	}
	requests := transport.snapshot()
	if len(requests) != 3 || requests[0].Method != "claude/input" || requests[1].Method != "claude/interrupt" || requests[2].Method != "claude/permission/respond" {
		t.Fatalf("requests = %#v", requests)
	}
}

func TestClaudeProviderSessionMapsModelProviderModelAndEffortOnInput(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"claude/input": {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-effort"}`)},
	}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{Transport: transport, SessionID: "claude-1", ActiveTurnID: "turn-live"})
	bindFakeProviderEvents(transport, session)

	_, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID:                "send-effort",
		Message:                  "inspect auth",
		ModelProviderID:          "anthropic-primary",
		Model:                    "claude-opus-strong",
		RequestedReasoningEffort: "xhigh",
	}, nil)
	if err != nil {
		t.Fatalf("send turn: %v", err)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "claude/input" {
		t.Fatalf("wire requests = %#v", requests)
	}
	var params map[string]any
	if err := json.Unmarshal(requests[0].Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["session_id"] != "claude-1" {
		t.Fatalf("session_id = %#v, want claude-1 (same Query session)", params["session_id"])
	}
	if params["message"] != "inspect auth" {
		t.Fatalf("message = %#v", params["message"])
	}
	if params["model_provider_id"] != "anthropic-primary" {
		t.Fatalf("model_provider_id = %#v, want anthropic-primary", params["model_provider_id"])
	}
	if params["model"] != "claude-opus-strong" {
		t.Fatalf("model = %#v, want claude-opus-strong", params["model"])
	}
	if params["requested_reasoning_effort"] != "xhigh" {
		t.Fatalf("requested_reasoning_effort = %#v, want xhigh", params["requested_reasoning_effort"])
	}
	if _, exists := params["turn_kind"]; exists {
		t.Fatalf("turn_kind is harness-owned and must not enter the provider wire params: %#v", params["turn_kind"])
	}
	// Effective effort is never inferred onto the wire from the request.
	if _, ok := params["effective_reasoning_effort"]; ok {
		t.Fatalf("must not send effective_reasoning_effort: %#v", params)
	}
}

func TestClaudeProviderSessionInterruptThenReplaceMapsSelectionOnSameSession(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"claude/interrupt": {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-old"}`)},
		"claude/input":     {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-new"}`)},
	}, notifications: map[string]SandboxBridgeEvent{
		"claude/interrupt": {Method: "claude/turn/completed", Params: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-old","status":"interrupted"}`)},
	}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{
		Transport: transport, SessionID: "claude-1", ActiveTurnID: "turn-old",
	})
	bindFakeProviderEvents(transport, session)

	result, err := session.InterruptThenReplace(context.Background(), ProviderSessionRequest{
		RequestID:                "replace-effort",
		Message:                  "switch model mid-task",
		ModelProviderID:          "anthropic-primary",
		Model:                    "claude-sonnet-fast",
		RequestedReasoningEffort: "max",
	}, nil)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if result.SessionID != "claude-1" {
		t.Fatalf("session moved to %q; want same Query session", result.SessionID)
	}
	requests := transport.snapshot()
	if len(requests) != 2 || requests[0].Method != "claude/interrupt" || requests[1].Method != "claude/input" {
		t.Fatalf("requests = %#v", requests)
	}
	var params map[string]any
	if err := json.Unmarshal(requests[1].Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["session_id"] != "claude-1" {
		t.Fatalf("replacement session_id = %#v", params["session_id"])
	}
	if params["model_provider_id"] != "anthropic-primary" || params["model"] != "claude-sonnet-fast" || params["requested_reasoning_effort"] != "max" {
		t.Fatalf("replacement selection = %#v", params)
	}
}

// Idle Claude sessions (no active turn) must not call claude/interrupt.
// After a completed Work or Conclude turn the SDK bridge has activeTurnID="",
// and interrupt_then_replace should degrade to a plain send on the same Query.
func TestClaudeProviderSessionInterruptThenReplaceWhenIdleSkipsInterrupt(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"claude/input": {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-followup"}`)},
	}, send: func(_ context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		if request.Method == "claude/interrupt" {
			return SandboxBridgeResponse{}, errors.New("Claude active turn identity mismatch")
		}
		if request.Method == "claude/input" {
			return SandboxBridgeResponse{Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-followup"}`)}, nil
		}
		return SandboxBridgeResponse{}, errors.New("unexpected method " + request.Method)
	}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{
		Transport: transport, SessionID: "claude-1",
	})

	result, err := session.InterruptThenReplace(context.Background(), ProviderSessionRequest{
		RequestID: "idle-followup",
		Message:   "continue after conclusion",
	}, nil)
	if err != nil {
		t.Fatalf("idle replace: %v", err)
	}
	if result.SessionID != "claude-1" || result.ProviderTurnID != "turn-followup" || result.Outcome != "started" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "claude/input" {
		t.Fatalf("idle replace must send only; requests=%#v", requests)
	}
}

// Completing a turn clears the active turn so a later operator message on a
// live·idle Runtime uses the idle path instead of interrupting a finished turn.
func TestClaudeProviderSessionClearsActiveTurnOnCompletionThenIdleReplace(t *testing.T) {
	transport := &fakeProviderTransport{send: func(_ context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		switch request.Method {
		case "claude/input":
			var params map[string]any
			_ = json.Unmarshal(request.Params, &params)
			if strings.Contains(request.ID, "work") || strings.HasSuffix(request.ID, "work-1") {
				return SandboxBridgeResponse{Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"work-1"}`)}, nil
			}
			return SandboxBridgeResponse{Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"follow-1"}`)}, nil
		case "claude/interrupt":
			return SandboxBridgeResponse{}, errors.New("Claude active turn identity mismatch")
		default:
			return SandboxBridgeResponse{}, errors.New("unexpected method " + request.Method)
		}
	}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{
		Transport: transport, SessionID: "claude-1",
	})
	if _, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID: "work-1", Message: "do work",
	}, nil); err != nil {
		t.Fatalf("work turn: %v", err)
	}
	session.HandleEvent(SandboxBridgeEvent{
		Method: "claude/turn/completed",
		Params: json.RawMessage(`{"request_id":"work-1","session_id":"claude-1","turn_id":"work-1","status":"completed"}`),
	}, nil)

	result, err := session.InterruptThenReplace(context.Background(), ProviderSessionRequest{
		RequestID: "follow-1", Message: "next phase",
	}, nil)
	if err != nil {
		t.Fatalf("post-completion replace: %v", err)
	}
	if result.ProviderTurnID != "follow-1" {
		t.Fatalf("result = %#v", result)
	}
	var interruptCalls int
	for _, req := range transport.snapshot() {
		if req.Method == "claude/interrupt" {
			interruptCalls++
		}
	}
	if interruptCalls != 0 {
		t.Fatalf("completed turn left interrupt path active; interrupts=%d requests=%#v", interruptCalls, transport.snapshot())
	}
}

func TestClaudeProviderSessionSurfacesUnsupportedEffortWithoutRewriting(t *testing.T) {
	transport := &fakeProviderTransport{send: func(_ context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		if request.Method != "claude/input" {
			return SandboxBridgeResponse{}, errors.New("unexpected method")
		}
		var params map[string]any
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Fatal(err)
		}
		if params["requested_reasoning_effort"] != "max" {
			t.Fatalf("effort rewritten before provider saw it: %#v", params["requested_reasoning_effort"])
		}
		if params["model"] != "claude-haiku" {
			t.Fatalf("model rewritten: %#v", params["model"])
		}
		return SandboxBridgeResponse{}, errors.New("unsupported reasoning effort: max")
	}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{Transport: transport, SessionID: "claude-1"})
	_, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID:                "effort-reject",
		Message:                  "try max",
		ModelProviderID:          "anthropic-primary",
		Model:                    "claude-haiku",
		RequestedReasoningEffort: "max",
	}, nil)
	if err == nil {
		t.Fatal("expected provider effort rejection")
	}
	var opErr *ProviderSessionOperationError
	if !errors.As(err, &opErr) {
		t.Fatalf("error type = %T (%v), want ProviderSessionOperationError", err, err)
	}
	if !strings.Contains(opErr.Cause.Error(), "unsupported reasoning effort") {
		t.Fatalf("cause = %v", opErr.Cause)
	}
}

func TestClaudeProviderSessionEmitsAssistedObservationsAndValidatedControlResult(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"claude/input": {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"control-1"}`)},
	}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{
		Transport: transport, SessionID: "claude-1",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptTurn: true,
			InterruptThenReplace: true, PermissionResponse: true, ResumeSession: true,
		},
	})
	var observations []ProviderSessionObservation
	session.SetObservationSink(func(observation ProviderSessionObservation) {
		observations = append(observations, observation)
	})

	_, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID: "control-1", Message: "conclude", TurnKind: RuntimeTurnKindControl,
		ModelProviderID: "anthropic-primary", Model: "claude-sonnet", RequestedReasoningEffort: "high",
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	session.HandleEvent(SandboxBridgeEvent{Method: "claude/tool/used", Params: json.RawMessage(
		`{"request_id":"control-1","session_id":"claude-1","turn_id":"control-1","tool_call_id":"tool-1","tool_name":"Read","input":{"secret":"never-store"}}`,
	)}, nil)
	session.HandleEvent(SandboxBridgeEvent{Method: "claude/tool/result", Params: json.RawMessage(
		`{"request_id":"control-1","session_id":"claude-1","turn_id":"control-1","tool_call_id":"tool-1","tool_name":"Read","status":"succeeded","content":"never-store"}`,
	)}, nil)
	session.HandleEvent(SandboxBridgeEvent{Method: "claude/turn/completed", Params: json.RawMessage(
		`{"request_id":"control-1","session_id":"claude-1","turn_id":"control-1","status":"completed"}`,
	)}, nil)

	wantKinds := []ProviderSessionObservationKind{
		ProviderSessionObservationToolUse,
		ProviderSessionObservationToolResult,
		ProviderSessionObservationTurnCompleted,
	}
	if len(observations) != len(wantKinds) {
		t.Fatalf("observations = %#v", observations)
	}
	for index, wantKind := range wantKinds {
		if observations[index].Kind != wantKind || observations[index].RequestID != "control-1" ||
			observations[index].SessionID != "claude-1" || observations[index].ProviderTurnID != "control-1" {
			t.Fatalf("observation %d = %#v", index, observations[index])
		}
	}

}
