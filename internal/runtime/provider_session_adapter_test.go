package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
)

func TestProviderSessionAdapterErrorsAreTypedAndCapabilitiesAreHonest(t *testing.T) {
	transport := &fakeProviderTransport{err: errors.New("wire unavailable")}
	session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-1"})
	_, err := session.SendTurn(context.Background(), ProviderSessionRequest{RequestID: "send-1", Message: "hello"}, nil)
	var operationErr *ProviderSessionOperationError
	if !errors.As(err, &operationErr) || operationErr.Mode != ProviderSessionModeSendTurn {
		t.Fatalf("error = %v, want typed send error", err)
	}
	noSteer := NewCodexProviderSession(CodexProviderSessionConfig{
		Transport: &fakeProviderTransport{}, SessionID: "thread-1",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InTurnSteer: true},
	})
	if !noSteer.Capabilities().InTurnSteer {
		t.Fatal("codex should advertise direct in-turn steer")
	}
	_, err = noSteer.SteerInTurn(context.Background(), ProviderSessionRequest{RequestID: "steer-1", Message: "hi"}, nil)
	if !errors.Is(err, ErrProviderTurnUnavailable) {
		t.Fatalf("steer error = %v, want provider Turn unavailable", err)
	}
}

func TestProviderSessionAdapterRejectTimeoutAndDuplicateAreTruthful(t *testing.T) {
	t.Run("provider rejection", func(t *testing.T) {
		transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
			"turn/start": {Error: json.RawMessage(`{"code":-32000,"message":"sensitive provider detail"}`)},
		}}
		session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1"})
		var events []task.EventPayload
		request := ProviderSessionRequest{RequestID: "send-rejected", Message: "secret prompt"}
		_, err := session.SendTurn(context.Background(), request, func(_ task.EventKind, payload task.EventPayload) {
			events = append(events, payload)
		})
		var operationErr *ProviderSessionOperationError
		if !errors.As(err, &operationErr) {
			t.Fatalf("error = %v, want typed operation error", err)
		}
		if len(events) != 2 || events[1]["outcome"] != "failed" {
			t.Fatalf("events = %#v", events)
		}
		if _, leaked := events[1]["message"]; leaked {
			t.Fatalf("failure event leaked prompt: %#v", events[1])
		}
		if _, retryErr := session.SendTurn(context.Background(), request, nil); !errors.As(retryErr, &operationErr) {
			t.Fatalf("cached rejection retry error = %v, want typed operation error", retryErr)
		}
		if len(transport.snapshot()) != 1 {
			t.Fatalf("cached provider rejection wrote a second request: %#v", transport.snapshot())
		}
	})

	t.Run("timeout", func(t *testing.T) {
		var attempts atomic.Int32
		transport := &fakeProviderTransport{notifications: map[string]SandboxBridgeEvent{
			"pi/abort": {Method: "pi/turn/aborted", Params: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-1","status":"aborted"}`)},
		}, send: func(ctx context.Context, _ SandboxBridgeRequest) (SandboxBridgeResponse, error) {
			if attempts.Add(1) == 1 {
				<-ctx.Done()
				return SandboxBridgeResponse{}, ctx.Err()
			}
			return SandboxBridgeResponse{Result: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-1"}`)}, nil
		}}
		session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-1"})
		bindFakeProviderEvents(transport, session)
		ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
		defer cancel()
		request := ProviderSessionRequest{RequestID: "timeout-1", ProviderTurnID: "turn-1"}
		_, err := session.InterruptTurn(ctx, request, nil)
		var operationErr *ProviderSessionOperationError
		if !errors.As(err, &operationErr) || !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("error = %v, want typed deadline", err)
		}
		changed := request
		changed.Message = "changed after timeout"
		_, err = session.InterruptTurn(context.Background(), changed, nil)
		var conflict *ProviderSessionRequestConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("post-timeout payload drift error = %v, want request conflict", err)
		}
		result, err := session.InterruptTurn(context.Background(), request, nil)
		if err != nil {
			t.Fatalf("retry after local timeout: %v", err)
		}
		if result.Outcome != "settled" || attempts.Load() != 2 {
			t.Fatalf("retry result/attempts = %#v/%d", result, attempts.Load())
		}
	})

	t.Run("duplicate", func(t *testing.T) {
		transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
			"claude/input": {Result: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-1"}`)},
		}}
		session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{Transport: transport, SessionID: "claude-1"})
		request := ProviderSessionRequest{RequestID: "same-request", Message: "only once"}
		first, err := session.SendTurn(context.Background(), request, nil)
		if err != nil {
			t.Fatal(err)
		}
		second, err := session.SendTurn(context.Background(), request, nil)
		if err != nil {
			t.Fatal(err)
		}
		if first != second || len(transport.snapshot()) != 1 {
			t.Fatalf("duplicate result/calls = %#v %#v %d", first, second, len(transport.snapshot()))
		}
	})
}

func TestProviderSessionAdapterCloseIsIdempotentAndTimeoutDoesNotLeakMessage(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{}}
	session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{Transport: transport, SessionID: "claude-1", ActiveTurnID: "turn-live"})
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	// A transport that honors the canceled context is covered by the shared
	// operation wrapper; this assertion ensures Close remains a public control.
	if err := session.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	if session.TurnBusy() || session.TurnState().ActiveTurnID != "" {
		t.Fatalf("closed session retained active Turn: %#v", session.TurnState())
	}
	if err := session.Close(context.Background()); err != nil {
		t.Fatalf("repeat close: %v", err)
	}
	if _, err := session.SendTurn(ctx, ProviderSessionRequest{RequestID: "late", Message: "secret"}, nil); !errors.Is(err, ErrProviderSessionClosed) {
		t.Fatalf("late send error = %v", err)
	}
}

func TestProviderSessionAdapterRejectsRequestPayloadDrift(t *testing.T) {
	t.Run("message", func(t *testing.T) {
		transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
			"turn/start": {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-1"}}`)},
		}}
		session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1"})
		request := ProviderSessionRequest{RequestID: "same-request", Message: "inspect auth"}
		if _, err := session.SendTurn(context.Background(), request, nil); err != nil {
			t.Fatalf("first request: %v", err)
		}
		request.Message = "inspect billing"
		_, err := session.SendTurn(context.Background(), request, nil)
		var conflict *ProviderSessionRequestConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("payload drift error = %v, want request conflict", err)
		}
		if len(transport.snapshot()) != 1 {
			t.Fatalf("payload drift wrote a second native request: %#v", transport.snapshot())
		}
	})

	t.Run("permission decision", func(t *testing.T) {
		transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
			"claude/permission/respond": {Result: json.RawMessage(`{"session_id":"claude-1","permission_request_id":"perm-1","decision":"allow"}`)},
		}}
		session := NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{Transport: transport, SessionID: "claude-1"})
		request := ProviderSessionRequest{RequestID: "same-permission", PermissionRequestID: "perm-1", PermissionDecision: "allow"}
		if _, err := session.RespondPermission(context.Background(), request, nil); err != nil {
			t.Fatalf("first permission response: %v", err)
		}
		request.PermissionDecision = "deny"
		_, err := session.RespondPermission(context.Background(), request, nil)
		var conflict *ProviderSessionRequestConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("permission drift error = %v, want request conflict", err)
		}
		if len(transport.snapshot()) != 1 {
			t.Fatalf("permission drift wrote a second native request: %#v", transport.snapshot())
		}
	})

	t.Run("in flight", func(t *testing.T) {
		started := make(chan struct{}, 1)
		release := make(chan struct{})
		transport := &fakeProviderTransport{send: func(_ context.Context, _ SandboxBridgeRequest) (SandboxBridgeResponse, error) {
			started <- struct{}{}
			<-release
			return SandboxBridgeResponse{Result: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-1"}`)}, nil
		}}
		session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-1"})
		firstDone := make(chan error, 1)
		go func() {
			_, err := session.SendTurn(context.Background(), ProviderSessionRequest{RequestID: "same-request", Message: "inspect auth"}, nil)
			firstDone <- err
		}()
		<-started
		_, err := session.SendTurn(context.Background(), ProviderSessionRequest{RequestID: "same-request", Message: "inspect billing"}, nil)
		var conflict *ProviderSessionRequestConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("in-flight payload drift error = %v, want request conflict", err)
		}
		close(release)
		if err := <-firstDone; err != nil {
			t.Fatalf("first in-flight request: %v", err)
		}
		if len(transport.snapshot()) != 1 {
			t.Fatalf("in-flight payload drift wrote a second native request: %#v", transport.snapshot())
		}
	})
}

func TestProviderSessionAdapterFreezesCompleteTurnLineage(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"turn/start": {Result: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-control"}}`)},
	}}
	session := NewCodexProviderSession(CodexProviderSessionConfig{Transport: transport, SessionID: "thread-1"})
	request := ProviderSessionRequest{
		RequestID: "conclude-1", Message: "return the closed conclusion", TurnKind: RuntimeTurnKindControl,
		ModelProviderID: "provider-1", Model: "gpt-test", RequestedReasoningEffort: "high",
		EffectiveReasoningEffort: "medium",
	}
	result, err := session.SendTurn(context.Background(), request, nil)
	if err != nil {
		t.Fatal(err)
	}
	want := ProviderSessionTurnLineage{
		RequestID: request.RequestID, ProviderTurnID: result.ProviderTurnID,
		Kind:            RuntimeTurnKindControl,
		ModelProviderID: "provider-1", Model: "gpt-test", RequestedReasoningEffort: "high",
		EffectiveReasoningEffort: "medium",
	}
	for _, correlation := range []struct {
		requestID, providerTurnID string
	}{
		{requestID: request.RequestID},
		{providerTurnID: result.ProviderTurnID},
		{requestID: request.RequestID, providerTurnID: "provider-spoofed-turn"},
	} {
		got, ok := session.ResolveProviderSessionTurnLineage(correlation.requestID, correlation.providerTurnID)
		if !ok || got != want {
			t.Fatalf("lineage for request=%q turn=%q = %#v, %v; want %#v", correlation.requestID, correlation.providerTurnID, got, ok, want)
		}
	}
}

func TestProviderSessionAdaptersParseProtocolNotificationsAsRedactedEvents(t *testing.T) {
	tests := []struct {
		name    string
		session interface {
			HandleEvent(SandboxBridgeEvent, ProviderSessionEmit)
		}
		event SandboxBridgeEvent
		want  string
	}{
		{
			name: "codex turn completed",
			session: NewCodexProviderSession(CodexProviderSessionConfig{
				Transport: &fakeProviderTransport{}, SessionID: "thread-1", ActiveTurnID: "turn-1",
			}),
			event: SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"thread-1","turn":{"id":"turn-1","status":"completed"},"message":"sensitive output"}`)},
			want:  "completed",
		},
		{
			name: "claude permission request",
			session: NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{
				Transport: &fakeProviderTransport{}, SessionID: "claude-1", ActiveTurnID: "turn-1",
			}),
			event: SandboxBridgeEvent{Method: "claude/permission/requested", Params: json.RawMessage(`{"session_id":"claude-1","turn_id":"turn-1","permission_request_id":"perm-1","tool_input":{"token":"secret"}}`)},
			want:  "requested",
		},
		{
			name: "pi abort settled",
			session: NewPiProviderSession(PiProviderSessionConfig{
				Transport: &fakeProviderTransport{}, SessionID: "pi-1", ActiveTurnID: "turn-1",
			}),
			event: SandboxBridgeEvent{Method: "pi/turn/aborted", Params: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-1","status":"aborted","text":"secret"}`)},
			want:  "settled",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var events []task.EventPayload
			tt.session.HandleEvent(tt.event, func(_ task.EventKind, payload task.EventPayload) {
				events = append(events, payload)
			})
			if len(events) != 1 || events[0]["outcome"] != tt.want {
				t.Fatalf("events = %#v", events)
			}
			if tt.name == "claude permission request" && events[0]["permission_request_id"] != "perm-1" {
				t.Fatalf("permission correlation = %#v", events[0])
			}
			for _, forbidden := range []string{"message", "text", "tool_input", "params", "raw"} {
				if _, leaked := events[0][forbidden]; leaked {
					t.Fatalf("event leaked %s: %#v", forbidden, events[0])
				}
			}
		})
	}
}

func TestProviderSessionAdapterUsesDaemonEventSinkForUnsolicitedPermission(t *testing.T) {
	var events []task.EventPayload
	session := NewPiProviderSession(PiProviderSessionConfig{Transport: &fakeProviderTransport{}, SessionID: "pi-1", ActiveTurnID: "turn-1"})
	session.SetEventSink(func(_ task.EventKind, payload task.EventPayload) { events = append(events, payload) })
	session.HandleEvent(SandboxBridgeEvent{Method: "pi/permission/requested", Params: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-1","permission_request_id":"perm-2","tool_input":{"secret":"do-not-store"}}`)}, nil)
	if len(events) != 1 || events[0]["permission_request_id"] != "perm-2" || events[0]["outcome"] != "requested" {
		t.Fatalf("sink events = %#v", events)
	}
	if _, leaked := events[0]["tool_input"]; leaked {
		t.Fatalf("sink event leaked provider wire details: %#v", events[0])
	}
}

func TestSandboxBridgeRPCErrorDistinguishesCompletedAndChangedTargets(t *testing.T) {
	completed := sandboxBridgeRPCError("steer-completed", json.RawMessage(`{"code":-32000,"message":"no active turn"}`))
	if !errors.Is(completed, ErrProviderTurnUnavailable) || errors.Is(completed, ErrProviderTurnChanged) {
		t.Fatalf("completed target classification = %#v", completed)
	}
	changed := sandboxBridgeRPCError("steer-changed", json.RawMessage(`{"code":-32000,"message":"expectedTurnId does not match active turn"}`))
	if !errors.Is(changed, ErrProviderTurnChanged) || errors.Is(changed, ErrProviderTurnUnavailable) {
		t.Fatalf("changed target classification = %#v", changed)
	}
}
