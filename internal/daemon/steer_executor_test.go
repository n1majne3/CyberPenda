package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/task"
)

func TestRunNativeSteerTurnDefersAppliedProjectionUntilDurableSettlement(t *testing.T) {
	var persisted []task.EventPayload
	execution := runNativeSteerTurn(context.Background(), steerExecutionSpec{
		operation: func(_ context.Context, request runtime.ProviderSessionRequest, _ runtime.ProviderSessionEmit) (runtime.ProviderSessionResult, error) {
			return runtime.ProviderSessionResult{
				RequestID: request.RequestID, SessionID: "session-1", ProviderTurnID: "turn-1",
				Mode: runtime.ProviderSessionModeInTurnSteer, Outcome: "acknowledged",
			}, nil
		},
		request: runtime.ProviderSessionRequest{RequestID: "steer-1", Message: "focus"},
		mode:    runtime.ProviderSessionModeInTurnSteer, providerSessionID: "session-1",
		initialContinuationID: "continuation-1", vocabulary: taskSteerEventVocabulary,
		persistEvent: func(_ string, _ task.EventKind, payload task.EventPayload) {
			persisted = append(persisted, payload)
		},
	})
	if execution.state != owner.SteeringApplied {
		t.Fatalf("execution = %#v", execution)
	}
	for _, payload := range persisted {
		if payload["outcome"] == "applied" {
			t.Fatalf("applied projection preceded durable settlement: %#v", persisted)
		}
	}
}

func TestSteerEmitProtocolAdvancesForInterruptFallbackMode(t *testing.T) {
	advanced := false
	protocol := newSteerEmitProtocol("continuation-1", steerEmitProtocolSpec{
		advanceOnSettled: true,
		persistEvent:     func(string, task.EventKind, task.EventPayload) {},
		advance: func(current string, _ runtime.ProviderSessionRequest) (string, error) {
			advanced = true
			if current != "continuation-1" {
				t.Fatalf("current continuation = %q", current)
			}
			return "continuation-2", nil
		},
	}, runtime.ProviderSessionRequest{})
	protocol.emit(task.EventKindSteering, task.EventPayload{
		"mode":    string(runtime.ProviderSessionModeInterruptThenReplace),
		"outcome": "settled",
	})
	if !advanced || protocol.currentID() != "continuation-2" {
		t.Fatalf("fallback continuation = %q, advanced=%v", protocol.currentID(), advanced)
	}
}

type scriptedSteerExecutorTransport struct {
	onSend func(context.Context, runtime.SandboxBridgeRequest) (runtime.SandboxBridgeResponse, error)
}

func (t *scriptedSteerExecutorTransport) Send(ctx context.Context, req runtime.SandboxBridgeRequest) (runtime.SandboxBridgeResponse, error) {
	return t.onSend(ctx, req)
}

func (t *scriptedSteerExecutorTransport) Close(context.Context) error { return nil }

func TestRunNativeSteerTurnAbortsReplacementSendWhenAdvanceFails(t *testing.T) {
	var methods []string
	var sess *runtime.CodexProviderSession
	tr := &scriptedSteerExecutorTransport{onSend: func(_ context.Context, req runtime.SandboxBridgeRequest) (runtime.SandboxBridgeResponse, error) {
		methods = append(methods, req.Method)
		if req.Method == "turn/interrupt" {
			sess.HandleEvent(runtime.SandboxBridgeEvent{
				Method: "turn/completed",
				Params: json.RawMessage(`{"threadId":"sess-1","turnId":"turn-1"}`),
			}, nil)
			return runtime.SandboxBridgeResponse{Result: json.RawMessage(`{"threadId":"sess-1","turnId":"turn-1"}`)}, nil
		}
		return runtime.SandboxBridgeResponse{Result: json.RawMessage(`{"threadId":"sess-1","turnId":"turn-2"}`)}, nil
	}}
	sess = runtime.NewCodexProviderSession(runtime.CodexProviderSessionConfig{
		Transport: tr, ThreadID: "sess-1", ActiveTurnID: "turn-1",
	})
	failClosedCalled := false
	execution := runNativeSteerTurn(context.Background(), steerExecutionSpec{
		operation:             sess.InterruptThenReplace,
		request:               runtime.ProviderSessionRequest{RequestID: "steer-adv-fail", Message: "replace", ProviderTurnID: "turn-1"},
		mode:                  runtime.ProviderSessionModeInterruptThenReplace,
		providerSessionID:     "sess-1",
		initialContinuationID: "continuation-1",
		advanceOnSettled:      true,
		vocabulary:            taskSteerEventVocabulary,
		persistEvent:          func(string, task.EventKind, task.EventPayload) {},
		advance: func(string, runtime.ProviderSessionRequest) (string, error) {
			return "", errors.New("advance continuation failed")
		},
		failClosed: func(string) { failClosedCalled = true },
	})
	if execution.state != owner.SteeringFailed || execution.reason != owner.SteeringReasonContinuationUnavailable {
		t.Fatalf("execution = %#v", execution)
	}
	if !failClosedCalled {
		t.Fatal("expected failClosed to be called")
	}
	if len(methods) != 1 || methods[0] != "turn/interrupt" {
		t.Fatalf("methods = %v, want only [turn/interrupt] (replacement turn/start must not be sent after advance failure)", methods)
	}
}
