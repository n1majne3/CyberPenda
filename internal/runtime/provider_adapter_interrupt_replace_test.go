package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"pentest/internal/task"
)

func TestPiInterruptThenReplaceBaselineCoversTerminalAfterActiveTurnRead(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"pi/abort":  {Result: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-old"}`)},
		"pi/prompt": {Result: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-new"}`)},
	}}
	session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-1", ActiveTurnID: "turn-old"})
	emit := func(_ task.EventKind, payload task.EventPayload) {
		if payload["outcome"] == "requested" {
			reenactTerminalAfterActiveTurnRead(session, "pi-1", "turn-old")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	result, err := session.InterruptThenReplace(ctx, ProviderSessionRequest{RequestID: "replace-race", Message: "replace with new evidence"}, emit)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if result.SessionID != "pi-1" || result.ProviderTurnID != "turn-new" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 2 || requests[0].Method != "pi/abort" || requests[1].Method != "pi/prompt" {
		t.Fatalf("requests = %#v", requests)
	}
}

func TestPiInterruptTurnBaselineCoversTerminalAfterOperationStart(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"pi/abort": {Result: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-old"}`)},
	}}
	session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-1", ActiveTurnID: "turn-old"})
	emit := func(_ task.EventKind, payload task.EventPayload) {
		if payload["outcome"] == "requested" {
			session.recordProviderTurnEvent("pi-1", "turn-old", true)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	result, err := session.InterruptTurn(ctx, ProviderSessionRequest{RequestID: "interrupt-race", ProviderTurnID: "turn-old"}, emit)
	if err != nil {
		t.Fatalf("interrupt: %v", err)
	}
	if result.SessionID != "pi-1" || result.ProviderTurnID != "turn-old" || result.Outcome != "settled" {
		t.Fatalf("result = %#v", result)
	}
}

func TestPiInterruptThenReplaceAfterTerminalSkipsAbort(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"pi/prompt": {Result: json.RawMessage(`{"session_id":"pi-1","turn_id":"turn-new"}`)},
	}}
	session := NewPiProviderSession(PiProviderSessionConfig{Transport: transport, SessionID: "pi-1", ActiveTurnID: "turn-old"})
	session.recordProviderTurnEvent("pi-1", "turn-old", true)
	result, err := session.InterruptThenReplace(context.Background(), ProviderSessionRequest{RequestID: "replace-idle", Message: "replace after terminal"}, nil)
	if err != nil {
		t.Fatalf("replace: %v", err)
	}
	if result.SessionID != "pi-1" || result.ProviderTurnID != "turn-new" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "pi/prompt" {
		t.Fatalf("requests = %#v", requests)
	}
}

func reenactTerminalAfterActiveTurnRead(session *PiProviderSession, sessionID, turnID string) {
	session.recordProviderTurnEvent(sessionID, turnID, true)
	session.mu.Lock()
	session.activeTurnID = turnID
	session.mu.Unlock()
}

func TestInterruptDoesNotResurrectTerminatedTurn(t *testing.T) {
	type runtimeSession interface {
		ProviderSession
		HandleEvent(SandboxBridgeEvent, ProviderSessionEmit)
		TurnState() ProviderSessionTurnState
	}
	type runtimeCase struct {
		name            string
		interruptMethod string
		sendMethod      string
		terminalEvent   SandboxBridgeEvent
		newSession      func(ProviderSessionTransport) runtimeSession
	}
	cases := []runtimeCase{
		{
			name:            "codex",
			interruptMethod: "turn/interrupt",
			sendMethod:      "turn/start",
			terminalEvent:   SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"sess-1","turnId":"turn-1"}`)},
			newSession: func(tr ProviderSessionTransport) runtimeSession {
				return NewCodexProviderSession(CodexProviderSessionConfig{Transport: tr, ThreadID: "sess-1", ActiveTurnID: "turn-1"})
			},
		},
		{
			name:            "claude_code",
			interruptMethod: "claude/interrupt",
			sendMethod:      "claude/input",
			terminalEvent:   SandboxBridgeEvent{Method: "claude/turn/completed", Params: json.RawMessage(`{"session_id":"sess-1","turn_id":"turn-1"}`)},
			newSession: func(tr ProviderSessionTransport) runtimeSession {
				return NewClaudeCodeProviderSession(ClaudeCodeProviderSessionConfig{Transport: tr, SessionID: "sess-1", ActiveTurnID: "turn-1"})
			},
		},
		{
			name:            "dsh",
			interruptMethod: "dsh/cancel",
			sendMethod:      "dsh/prompt",
			terminalEvent:   SandboxBridgeEvent{Method: "dsh/turn_cancelled", Params: json.RawMessage(`{"session_id":"sess-1","turn_id":"turn-1"}`)},
			newSession: func(tr ProviderSessionTransport) runtimeSession {
				return NewDSHProviderSession(DSHProviderSessionConfig{Transport: tr, SessionID: "sess-1", ActiveTurnID: "turn-1"})
			},
		},
		{
			name:            "pi",
			interruptMethod: "pi/abort",
			sendMethod:      "pi/prompt",
			terminalEvent:   SandboxBridgeEvent{Method: "pi/agent_end", Params: json.RawMessage(`{"session_id":"sess-1","turn_id":"turn-1"}`)},
			newSession: func(tr ProviderSessionTransport) runtimeSession {
				return NewPiProviderSession(PiProviderSessionConfig{Transport: tr, SessionID: "sess-1", ActiveTurnID: "turn-1"})
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name+"/interrupt_turn", func(t *testing.T) {
			var sess runtimeSession
			tr := &scriptedInterruptTransport{onSend: func(_ context.Context, req SandboxBridgeRequest) (SandboxBridgeResponse, error) {
				if req.Method == tc.interruptMethod {
					sess.HandleEvent(tc.terminalEvent, nil)
					return SandboxBridgeResponse{Result: json.RawMessage(`{"session_id":"sess-1","threadId":"sess-1","turn_id":"turn-1","turnId":"turn-1"}`)}, nil
				}
				return SandboxBridgeResponse{}, errors.New("unexpected method: " + req.Method)
			}}
			sess = tc.newSession(tr)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := sess.InterruptTurn(ctx, ProviderSessionRequest{RequestID: "int-1", ProviderTurnID: "turn-1"}, nil); err != nil {
				t.Fatalf("InterruptTurn: %v", err)
			}
			if active := sess.TurnState().ActiveTurnID; active != "" {
				t.Fatalf("%s resurrected terminated turn %q after InterruptTurn", tc.name, active)
			}
		})

		t.Run(tc.name+"/interrupt_then_replace_send_fails", func(t *testing.T) {
			var sess runtimeSession
			tr := &scriptedInterruptTransport{onSend: func(_ context.Context, req SandboxBridgeRequest) (SandboxBridgeResponse, error) {
				if req.Method == tc.interruptMethod {
					sess.HandleEvent(tc.terminalEvent, nil)
					return SandboxBridgeResponse{Result: json.RawMessage(`{"session_id":"sess-1","threadId":"sess-1","turn_id":"turn-1","turnId":"turn-1"}`)}, nil
				}
				if req.Method == tc.sendMethod {
					return SandboxBridgeResponse{}, errors.New("replace send failed")
				}
				return SandboxBridgeResponse{}, errors.New("unexpected method: " + req.Method)
			}}
			sess = tc.newSession(tr)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := sess.InterruptThenReplace(ctx, ProviderSessionRequest{RequestID: "itr-1", Message: "replace", ProviderTurnID: "turn-1"}, nil); err == nil {
				t.Fatalf("expected replace send failure")
			}
			if active := sess.TurnState().ActiveTurnID; active != "" {
				t.Fatalf("%s resurrected terminated turn %q after InterruptThenReplace send failure", tc.name, active)
			}
		})
	}
}

func TestInterruptThenReplaceAbortsSendWhenContextCanceledOnSettled(t *testing.T) {
	var methods []string
	var sess *CodexProviderSession
	tr := &scriptedInterruptTransport{onSend: func(_ context.Context, req SandboxBridgeRequest) (SandboxBridgeResponse, error) {
		methods = append(methods, req.Method)
		if req.Method == "turn/interrupt" {
			sess.HandleEvent(SandboxBridgeEvent{Method: "turn/completed", Params: json.RawMessage(`{"threadId":"sess-1","turnId":"turn-1"}`)}, nil)
			return SandboxBridgeResponse{Result: json.RawMessage(`{"threadId":"sess-1","turnId":"turn-1"}`)}, nil
		}
		return SandboxBridgeResponse{Result: json.RawMessage(`{"threadId":"sess-1","turnId":"turn-2"}`)}, nil
	}}
	sess = NewCodexProviderSession(CodexProviderSessionConfig{Transport: tr, ThreadID: "sess-1", ActiveTurnID: "turn-1"})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	_, err := sess.InterruptThenReplace(ctx, ProviderSessionRequest{
		RequestID: "itr-cancel", Message: "replace", ProviderTurnID: "turn-1",
	}, func(_ task.EventKind, payload task.EventPayload) {
		if payload["outcome"] == "settled" {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if len(methods) != 1 || methods[0] != "turn/interrupt" {
		t.Fatalf("methods = %v, want only [turn/interrupt]", methods)
	}
}

type scriptedInterruptTransport struct {
	onSend func(context.Context, SandboxBridgeRequest) (SandboxBridgeResponse, error)
}

func (t *scriptedInterruptTransport) Send(ctx context.Context, req SandboxBridgeRequest) (SandboxBridgeResponse, error) {
	return t.onSend(ctx, req)
}

func (t *scriptedInterruptTransport) Close(context.Context) error { return nil }
