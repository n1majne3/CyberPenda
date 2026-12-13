package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"pentest/internal/task"
	"pentest/internal/transcript"
)

func TestCodexProviderSessionMapsTurnStartAndInterrupt(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/start":     {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-2"}}`)},
		"turn/interrupt": {Result: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-2"}`)},
	}, notifications: map[string]SandboxBridgeEvent{
		"turn/interrupt": {Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-2","status":"interrupted"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1"})
	bindFakeProviderEvents(transport, session)
	emits := []task.EventPayload{}
	emit := func(_ task.EventKind, payload task.EventPayload) { emits = append(emits, payload) }

	started, err := session.SendTurn(context.Background(), ProviderSessionRequest{RequestID: "send-1", Message: "inspect the target"}, emit)
	if err != nil {
		t.Fatalf("send turn: %v", err)
	}
	if started.SessionID != "thread-1" || started.ProviderTurnID != "turn-2" || started.Outcome != "started" {
		t.Fatalf("started result = %#v", started)
	}
	interrupted, err := session.InterruptTurn(context.Background(), ProviderSessionRequest{RequestID: "interrupt-1", ProviderTurnID: "turn-2"}, emit)
	if err != nil {
		t.Fatalf("interrupt turn: %v", err)
	}
	if interrupted.ProviderTurnID != "turn-2" || interrupted.Outcome != "settled" {
		t.Fatalf("interrupt result = %#v", interrupted)
	}
	requests := transport.snapshot()
	if len(requests) != 2 || requests[0].Method != "turn/start" || requests[1].Method != "turn/interrupt" {
		t.Fatalf("wire requests = %#v", requests)
	}
	var startParams map[string]any
	if err := json.Unmarshal(requests[0].Params, &startParams); err != nil {
		t.Fatal(err)
	}
	input, ok := startParams["input"].([]any)
	if startParams["threadId"] != "thread-1" || !ok || len(input) != 1 {
		t.Fatalf("start params = %#v", startParams)
	}
	inputItem, ok := input[0].(map[string]any)
	if !ok || inputItem["type"] != "text" || inputItem["text"] != "inspect the target" {
		t.Fatalf("structured start input = %#v", input)
	}
	if len(emits) < 4 || emits[0]["outcome"] != "requested" || emits[len(emits)-1]["outcome"] != "settled" {
		t.Fatalf("events = %#v", emits)
	}
	for _, event := range emits {
		if _, leaked := event["message"]; leaked {
			t.Fatalf("event leaked message: %#v", event)
		}
	}
}

func TestProviderSessionTurnBusyTracksActiveRuntimeTurn(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/start": {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-1"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1"})

	result, err := session.SendTurn(context.Background(), ProviderSessionRequest{RequestID: "send-busy", Message: "inspect"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if session.ControlBusy() {
		t.Fatal("ControlBusy remained true after turn/start returned")
	}
	if !session.TurnBusy() {
		t.Fatal("TurnBusy = false while provider Runtime Turn is active")
	}
	if state := session.TurnState(); state.SessionID != "thread-1" || state.ActiveTurnID != "turn-1" || !state.TurnBusy() {
		t.Fatalf("active Turn state = %#v", state)
	}

	session.HandleEvent(SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-1","status":"completed"}}`)}, nil)
	if session.TurnBusy() {
		t.Fatalf("TurnBusy = true after matching terminal event for %q", result.ProviderTurnID)
	}
	if state := session.TurnState(); state.ActiveTurnID != "" || state.TurnBusy() {
		t.Fatalf("completed Turn state = %#v", state)
	}
}

func TestProviderSessionTurnBusyConsumesTerminalNotificationBeforeTurnStartResponse(t *testing.T) {
	var session *CodexProviderSession
	transport := &fakeProviderTransport{send: func(_ context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		if request.Method != "turn/start" {
			return SandboxBridgeResponse{}, errors.New("unexpected method " + request.Method)
		}
		session.HandleEvent(SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-fast","status":"completed"}}`)}, nil)
		return SandboxBridgeResponse{Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-fast"}}`)}, nil
	}}
	session = NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1"})

	result, err := session.SendTurn(context.Background(), ProviderSessionRequest{RequestID: "send-fast", Message: "finish quickly"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if result.ProviderTurnID != "turn-fast" {
		t.Fatalf("provider turn = %q, want turn-fast", result.ProviderTurnID)
	}
	if session.TurnBusy() {
		t.Fatal("TurnBusy = true after terminal notification raced before turn/start response")
	}
}

func TestCodexProviderSessionMapsModelAndRequestedReasoningEffortOnTurnStart(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/start": {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-effort"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1"})
	bindFakeProviderEvents(transport, session)

	_, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID:                "send-effort",
		Message:                  "inspect the target",
		ModelProviderID:          "primary",
		Model:                    "gpt-test",
		RequestedReasoningEffort: "xhigh",
	}, nil)
	if err != nil {
		t.Fatalf("send turn: %v", err)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "turn/start" {
		t.Fatalf("wire requests = %#v", requests)
	}
	var startParams map[string]any
	if err := json.Unmarshal(requests[0].Params, &startParams); err != nil {
		t.Fatal(err)
	}
	if startParams["threadId"] != "thread-1" {
		t.Fatalf("threadId = %#v, want thread-1 (same Codex thread)", startParams["threadId"])
	}
	if startParams["model"] != "gpt-test" {
		t.Fatalf("model param = %#v, want gpt-test", startParams["model"])
	}
	if startParams["effort"] != "xhigh" {
		t.Fatalf("effort param = %#v, want xhigh", startParams["effort"])
	}
}

func TestCodexProviderSessionAppliesNonInteractiveSandboxOnTurnStart(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/start": {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-sandbox"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1"})
	bindFakeProviderEvents(transport, session)

	if _, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID: "send-sandbox", Message: "list challenges",
	}, nil); err != nil {
		t.Fatalf("send turn: %v", err)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "turn/start" {
		t.Fatalf("wire requests = %#v", requests)
	}
	var startParams map[string]any
	if err := json.Unmarshal(requests[0].Params, &startParams); err != nil {
		t.Fatal(err)
	}
	if startParams["approvalPolicy"] != "never" {
		t.Fatalf("approvalPolicy = %#v", startParams["approvalPolicy"])
	}
	policy, _ := startParams["sandboxPolicy"].(map[string]any)
	if policy["type"] != "dangerFullAccess" {
		t.Fatalf("sandboxPolicy = %#v", startParams["sandboxPolicy"])
	}
}

func TestCodexProviderSessionInterruptThenReplaceMapsModelAndEffortOnSameThread(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/interrupt": {Result: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-old"}`)},
		"turn/start":     {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-new"}}`)},
	}, notifications: map[string]SandboxBridgeEvent{
		"turn/interrupt": {Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-old","status":"interrupted"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-old",
	})
	bindFakeProviderEvents(transport, session)

	result, err := session.InterruptThenReplace(context.Background(), ProviderSessionRequest{
		RequestID:                "replace-effort",
		Message:                  "switch model mid-task",
		ModelProviderID:          "primary",
		Model:                    "gpt-strong",
		RequestedReasoningEffort: "max",
	}, nil)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if result.SessionID != "thread-1" {
		t.Fatalf("session moved to %q; want same thread", result.SessionID)
	}
	requests := transport.snapshot()
	if len(requests) != 2 || requests[0].Method != "turn/interrupt" || requests[1].Method != "turn/start" {
		t.Fatalf("requests = %#v", requests)
	}
	var startParams map[string]any
	if err := json.Unmarshal(requests[1].Params, &startParams); err != nil {
		t.Fatal(err)
	}
	if startParams["threadId"] != "thread-1" {
		t.Fatalf("replacement threadId = %#v", startParams["threadId"])
	}
	if startParams["model"] != "gpt-strong" || startParams["effort"] != "max" {
		t.Fatalf("replacement selection = %#v", startParams)
	}
}

func TestCodexProviderSessionSurfacesUnsupportedEffortWithoutRewriting(t *testing.T) {
	transport := &fakeProviderTransport{send: func(_ context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		if request.Method != "turn/start" {
			return SandboxBridgeResponse{}, errors.New("unexpected method")
		}
		var params map[string]any
		if err := json.Unmarshal(request.Params, &params); err != nil {
			t.Fatal(err)
		}
		if params["effort"] != "max" {
			t.Fatalf("effort rewritten before provider saw it: %#v", params["effort"])
		}
		return SandboxBridgeResponse{}, errors.New("unsupported reasoning effort: max")
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1"})
	_, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID:                "effort-reject",
		Message:                  "try max",
		Model:                    "gpt-test",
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

func TestCodexProviderSessionInterruptThenReplaceUsesSameThread(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/interrupt": {Result: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-old"}`)},
		"turn/start":     {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-new"}}`)},
	}, notifications: map[string]SandboxBridgeEvent{
		"turn/interrupt": {Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-old","status":"interrupted"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-old"})
	bindFakeProviderEvents(transport, session)
	result, err := session.InterruptThenReplace(context.Background(), ProviderSessionRequest{RequestID: "replace-1", Message: "stop and focus on auth"}, nil)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if result.SessionID != "thread-1" || result.ProviderTurnID != "turn-new" || result.Outcome != "started" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 2 || requests[0].Method != "turn/interrupt" || requests[1].Method != "turn/start" {
		t.Fatalf("requests = %#v", requests)
	}
}

func TestProviderSessionInterruptThenReplaceWaitsForMatchingTerminalNotification(t *testing.T) {
	interruptAcknowledged := make(chan struct{})
	releaseInterruptResponse := make(chan struct{})
	transport := &fakeProviderTransport{send: func(_ context.Context, request SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		switch request.Method {
		case "turn/interrupt":
			close(interruptAcknowledged)
			<-releaseInterruptResponse
			return SandboxBridgeResponse{Result: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-old"}`)}, nil
		case "turn/start":
			return SandboxBridgeResponse{Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-new"}}`)}, nil
		default:
			return SandboxBridgeResponse{}, errors.New("unexpected method")
		}
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-old"})
	done := make(chan error, 1)
	go func() {
		_, err := session.InterruptThenReplace(context.Background(), ProviderSessionRequest{RequestID: "replace-wait", Message: "new direction"}, nil)
		done <- err
	}()
	<-interruptAcknowledged

	// A terminal event may race ahead of the interrupt response. Events for a
	// different provider session or turn must not release the replacement.
	session.HandleEvent(SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-other","turn":{"id":"turn-old","status":"interrupted"}}`)}, nil)
	session.HandleEvent(SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-other","status":"interrupted"}}`)}, nil)
	close(releaseInterruptResponse)
	select {
	case err := <-done:
		t.Fatalf("replacement completed before matching settlement: %v", err)
	case <-time.After(10 * time.Millisecond):
	}
	if requests := transport.snapshot(); len(requests) != 1 || requests[0].Method != "turn/interrupt" {
		t.Fatalf("replacement started before matching settlement: %#v", requests)
	}

	session.HandleEvent(SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-old","status":"interrupted"}}`)}, nil)
	if err := <-done; err != nil {
		t.Fatalf("replacement after settlement: %v", err)
	}
	if requests := transport.snapshot(); len(requests) != 2 || requests[1].Method != "turn/start" {
		t.Fatalf("replacement requests = %#v", requests)
	}
}

func TestCodexProviderSessionRetryableErrorFollowedByCompletionEmitsNoFailure(t *testing.T) {
	session := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: &fakeProviderTransport{}, SessionID: "thread-1", ThreadID: "thread-1", ActiveTurnID: "turn-1",
	})
	var events []transcript.Event
	var payloads []task.EventPayload
	session.SetEventSink(func(kind task.EventKind, payload task.EventPayload) {
		payloads = append(payloads, payload)
		events = append(events, transcript.Event{ID: "ev-" + string(rune('1'+len(events))), Seq: len(events) + 1, Kind: string(kind), Payload: payload})
	})

	session.HandleEvent(SandboxBridgeEvent{
		Method: "error",
		Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-1","willRetry":true,"error":{"message":"Reconnecting... 1/5"}}`),
	}, nil)

	if !session.TurnBusy() || session.TurnState().ActiveTurnID != "turn-1" {
		t.Fatalf("retryable error cleared active Turn: %#v", session.TurnState())
	}
	for _, payload := range payloads {
		if payload["outcome"] == "failed" || payload["phase"] == "provider_turn_failed" {
			t.Fatalf("retryable error emitted failure lifecycle: %#v", payload)
		}
	}

	session.HandleEvent(SandboxBridgeEvent{
		Method: "turn/completed",
		Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-1","status":"completed"}}`),
	}, nil)

	if session.TurnBusy() {
		t.Fatalf("completed Turn remained busy: %#v", session.TurnState())
	}
	entries := transcript.Build(transcript.Subject{}, events)
	for _, entry := range entries {
		if entry.Kind == transcript.KindError {
			t.Fatalf("successful turn after retryable error must not show failure row: %#v", entries)
		}
	}
}

func TestCodexProviderSessionSurfacesStructuredTerminalErrorReasonsInTranscript(t *testing.T) {
	secret := "opaque-codex-credential-value"
	tests := []struct {
		name     string
		turnID   string
		event    SandboxBridgeEvent
		wantText string
	}{
		{
			name:   "terminal error notification",
			turnID: "turn-err",
			event: SandboxBridgeEvent{
				Method: "error",
				Params: json.RawMessage(`{"threadId":"thread-1","turnId":"turn-err","willRetry":false,"error":{"message":"context window exceeded for ` + secret + ` and sk-live1234567890abcdef"}}`),
			},
			wantText: "context window exceeded for [REDACTED] and sk-[REDACTED]",
		},
		{
			name:   "failed turn completed notification",
			turnID: "turn-fail",
			event: SandboxBridgeEvent{
				Method: "turn/completed",
				Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-fail","status":"failed","error":{"message":"model context limit exceeded (` + secret + `)"}}}`),
			},
			wantText: "model context limit exceeded ([REDACTED])",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			session := NewCodexProviderSession(CodexProviderSessionConfig{
				Transport:    &fakeProviderTransport{},
				SessionID:    "thread-1",
				ThreadID:     "thread-1",
				ActiveTurnID: tt.turnID,
				SecretValues: []string{secret},
			})
			var events []transcript.Event
			session.SetEventSink(func(kind task.EventKind, payload task.EventPayload) {
				events = append(events, transcript.Event{ID: "ev-1", Seq: 1, Kind: string(kind), Payload: payload})
			})

			session.HandleEvent(tt.event, nil)

			if session.TurnBusy() {
				t.Fatalf("terminal error left Turn busy: %#v", session.TurnState())
			}
			entries := transcript.Build(transcript.Subject{}, events)
			if len(entries) != 1 || entries[0].Kind != transcript.KindError {
				t.Fatalf("terminal Codex failure must appear as one error entry, got %#v", entries)
			}
			if entries[0].Text != tt.wantText {
				t.Fatalf("error text = %q, want %q", entries[0].Text, tt.wantText)
			}
			if strings.Contains(entries[0].Text, secret) || strings.Contains(entries[0].Text, "sk-live1234567890abcdef") {
				t.Fatalf("error text leaked secret: %q", entries[0].Text)
			}
		})
	}
}
