package runtime_test

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

func interactiveCapabilities() runtimeplugin.Capabilities {
	return runtimeplugin.Capabilities{
		PersistentSession:    true,
		SendTurn:             true,
		InterruptTurn:        true,
		InterruptThenReplace: true,
		InTurnSteer:          true,
		PermissionResponse:   true,
		ResumeSession:        true,
	}
}

func TestProviderSessionFakeEmitsBoundedObservations(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", ActiveTurnID: "turn-1",
	})
	var observed []runtime.ProviderSessionObservation
	session.SetObservationSink(func(observation runtime.ProviderSessionObservation) {
		observed = append(observed, observation)
	})

	for _, observation := range []runtime.ProviderSessionObservation{
		{Kind: runtime.ProviderSessionObservationToolUse, RequestID: "request-1", ToolCallID: "call-1", ToolName: "curl"},
		{Kind: runtime.ProviderSessionObservationToolResult, RequestID: "request-1", ToolCallID: "call-1", ToolName: "curl", Status: "succeeded"},
		{Kind: runtime.ProviderSessionObservationTurnCompleted, RequestID: "request-1", Status: "completed"},
	} {
		if err := session.EmitObservation(observation); err != nil {
			t.Fatalf("emit observation: %v", err)
		}
	}

	if len(observed) != 3 {
		t.Fatalf("observations = %#v", observed)
	}
	for _, observation := range observed {
		if observation.SessionID != "session-1" || observation.ProviderTurnID != "turn-1" {
			t.Fatalf("observation lost bounded correlation: %#v", observation)
		}
	}
}

func TestProviderSessionFakeInTurnSteerPreservesWorkTurnLineage(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID:    "session-1",
		Capabilities: runtimeplugin.Capabilities{SendTurn: true, InTurnSteer: true},
	})
	work, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{
		RequestID: "work-1", Message: "inspect", TurnKind: runtime.RuntimeTurnKindWork,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	before, ok := session.ResolveProviderSessionTurnLineage("", work.ProviderTurnID)
	if !ok || before.RequestID != "work-1" || before.Kind != runtime.RuntimeTurnKindWork {
		t.Fatalf("work lineage before steer = %#v ok=%v", before, ok)
	}
	steered, err := session.SteerInTurn(context.Background(), runtime.ProviderSessionRequest{
		RequestID: "steer-1", Message: "focus", ProviderTurnID: work.ProviderTurnID, TurnKind: runtime.RuntimeTurnKindControl,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if steered.ProviderTurnID != work.ProviderTurnID {
		t.Fatalf("steered Turn = %q, want %q", steered.ProviderTurnID, work.ProviderTurnID)
	}
	after, ok := session.ResolveProviderSessionTurnLineage("", work.ProviderTurnID)
	if !ok || after != before {
		t.Fatalf("work lineage after steer = %#v ok=%v, want %#v", after, ok, before)
	}
}

func TestProviderSessionFakeRejectsChangedInTurnTarget(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", ActiveTurnID: "turn-live",
		Capabilities: runtimeplugin.Capabilities{InTurnSteer: true},
	})
	_, err := session.SteerInTurn(context.Background(), runtime.ProviderSessionRequest{
		RequestID: "steer-1", Message: "focus", ProviderTurnID: "turn-old",
	}, nil)
	if !errors.Is(err, runtime.ErrProviderTurnChanged) {
		t.Fatalf("steer error = %v, want provider Turn changed", err)
	}
}

func TestProviderSessionFakeTurnBusyTracksActiveRuntimeTurn(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1",
		Capabilities: runtimeplugin.Capabilities{
			SendTurn: true,
		},
	})
	result, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "send-1", Message: "inspect"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if session.ControlBusy() {
		t.Fatal("ControlBusy remained true after SendTurn returned")
	}
	if !session.TurnBusy() {
		t.Fatal("TurnBusy = false while fake Runtime Turn is active")
	}
	if err := session.EmitObservation(runtime.ProviderSessionObservation{
		Kind:           runtime.ProviderSessionObservationTurnCompleted,
		SessionID:      "session-1",
		ProviderTurnID: result.ProviderTurnID,
		RequestID:      "send-1",
		Status:         "completed",
	}); err != nil {
		t.Fatal(err)
	}
	if session.TurnBusy() {
		t.Fatal("TurnBusy = true after matching fake terminal observation")
	}
}

func TestProviderSessionFakeRejectsMalformedObservations(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{SessionID: "session-1", ActiveTurnID: "turn-1"})
	for _, observation := range []runtime.ProviderSessionObservation{
		{Kind: "raw_output"},
		{Kind: runtime.ProviderSessionObservationToolUse, ToolCallID: "call-1"},
		{Kind: runtime.ProviderSessionObservationToolResult, ToolCallID: "call-1", ToolName: "curl"},
		{Kind: runtime.ProviderSessionObservationTurnCompleted, Status: "completed", ToolName: "curl"},
		{Kind: runtime.ProviderSessionObservationToolUse, ToolCallID: "call-1", ToolName: strings.Repeat("x", 257)},
	} {
		if err := session.EmitObservation(observation); !errors.Is(err, runtime.ErrInvalidProviderSessionObservation) {
			t.Fatalf("observation %#v error = %v", observation, err)
		}
	}
}

func TestProviderSessionFakeDefaultsRequestTurnKindToWork(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", Capabilities: runtimeplugin.Capabilities{SendTurn: true},
	})
	if _, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "request-1", Message: "inspect"}, nil); err != nil {
		t.Fatal(err)
	}
	requests := session.LastRequests()
	if len(requests) != 1 || requests[0].TurnKind != runtime.RuntimeTurnKindWork {
		t.Fatalf("requests = %#v", requests)
	}
	if kind, ok := session.ResolveProviderSessionTurnKind("request-1", ""); !ok || kind != runtime.RuntimeTurnKindWork {
		t.Fatalf("Harness Turn lineage = %q, resolved=%v", kind, ok)
	}
}

func TestProviderSessionFakeFreezesCompleteTurnLineage(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", Capabilities: runtimeplugin.Capabilities{SendTurn: true},
	})
	request := runtime.ProviderSessionRequest{
		RequestID: "control-1", Message: "conclude prior work", TurnKind: runtime.RuntimeTurnKindControl,
		ModelProviderID: "provider-1", Model: "model-1", RequestedReasoningEffort: "high",
		EffectiveReasoningEffort: "medium",
	}
	result, err := session.SendTurn(context.Background(), request, nil)
	if err != nil {
		t.Fatal(err)
	}

	want := runtime.ProviderSessionTurnLineage{
		RequestID: "control-1", ProviderTurnID: result.ProviderTurnID,
		Kind:            runtime.RuntimeTurnKindControl,
		ModelProviderID: "provider-1", Model: "model-1", RequestedReasoningEffort: "high",
		EffectiveReasoningEffort: "medium",
	}
	for _, correlation := range []struct {
		requestID, providerTurnID string
	}{
		{requestID: "control-1"},
		{providerTurnID: result.ProviderTurnID},
		{requestID: "control-1", providerTurnID: "provider-spoofed-turn"},
	} {
		got, ok := session.ResolveProviderSessionTurnLineage(correlation.requestID, correlation.providerTurnID)
		if !ok || got != want {
			t.Fatalf("lineage for request=%q turn=%q = %#v, %v; want %#v", correlation.requestID, correlation.providerTurnID, got, ok, want)
		}
	}
}

func TestProviderSessionFakeMintsNewTurnAfterValidatedCompletion(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", ActiveTurnID: "work-turn-1",
		Capabilities: runtimeplugin.Capabilities{SendTurn: true},
	})
	work, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{
		RequestID: "work-1", Message: "inspect", TurnKind: runtime.RuntimeTurnKindWork,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := session.EmitObservation(runtime.ProviderSessionObservation{
		Kind: runtime.ProviderSessionObservationTurnCompleted, RequestID: "work-1",
		ProviderTurnID: work.ProviderTurnID, Status: "completed",
	}); err != nil {
		t.Fatal(err)
	}
	control, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{
		RequestID: "control-1", Message: "conclude", TurnKind: runtime.RuntimeTurnKindControl,
	}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if control.ProviderTurnID == "" || control.ProviderTurnID == work.ProviderTurnID {
		t.Fatalf("control Turn ID = %q, want distinct from completed work Turn %q", control.ProviderTurnID, work.ProviderTurnID)
	}
	if lineage, ok := session.ResolveProviderSessionTurnLineage("", control.ProviderTurnID); !ok || lineage.Kind != runtime.RuntimeTurnKindControl {
		t.Fatalf("control lineage = %#v, %v", lineage, ok)
	}
}

type sessionEventRecorder struct {
	mu     sync.Mutex
	events []task.EventPayload
}

func (r *sessionEventRecorder) emit(_ task.EventKind, payload task.EventPayload) {
	r.mu.Lock()
	defer r.mu.Unlock()
	copy := task.EventPayload{}
	for key, value := range payload {
		copy[key] = value
	}
	r.events = append(r.events, copy)
}

func (r *sessionEventRecorder) snapshot() []task.EventPayload {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]task.EventPayload(nil), r.events...)
}

func waitForSessionEvents(t *testing.T, recorder *sessionEventRecorder, count int) {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(recorder.snapshot()) >= count {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d session events; got %#v", count, recorder.snapshot())
}

func TestProviderSessionFakeInterruptThenReplaceWaitsForAcknowledgement(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID:         "session-1",
		ActiveTurnID:      "turn-1",
		Capabilities:      interactiveCapabilities(),
		ManualAcknowledge: true,
	})
	recorder := &sessionEventRecorder{}

	result := make(chan runtime.ProviderSessionResult, 1)
	errs := make(chan error, 1)
	go func() {
		got, err := session.InterruptThenReplace(context.Background(), runtime.ProviderSessionRequest{
			RequestID: "request-1",
			Message:   "focus on the admin surface",
		}, recorder.emit)
		result <- got
		errs <- err
	}()

	waitForSessionEvents(t, recorder, 1)
	select {
	case got := <-result:
		t.Fatalf("replacement completed before provider acknowledgement: %#v", got)
	default:
	}
	if err := session.Acknowledge("request-1"); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}

	got := <-result
	if err := <-errs; err != nil {
		t.Fatalf("interrupt then replace: %v", err)
	}
	if got.SessionID != "session-1" || got.ProviderTurnID == "" || got.ProviderTurnID == "turn-1" {
		t.Fatalf("replacement result = %#v", got)
	}

	events := recorder.snapshot()
	wantOutcomes := []string{"requested", "acknowledged", "settled", "started"}
	if len(events) != len(wantOutcomes) {
		t.Fatalf("events = %#v", events)
	}
	for i, want := range wantOutcomes {
		if events[i]["request_id"] != "request-1" || events[i]["session_id"] != "session-1" ||
			events[i]["provider_turn_id"] == "" || events[i]["mode"] != "interrupt_then_replace" ||
			events[i]["outcome"] != want {
			t.Fatalf("event %d = %#v, want outcome %q with stable correlation fields", i, events[i], want)
		}
	}
}

func TestProviderSessionFakeRejectsUnsupportedCapability(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID:    "session-1",
		ActiveTurnID: "turn-1",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true},
	})
	_, err := session.InterruptThenReplace(context.Background(), runtime.ProviderSessionRequest{RequestID: "request-1", Message: "redirect"}, nil)
	var unsupported *runtime.UnsupportedProviderSessionCapabilityError
	if !errors.As(err, &unsupported) {
		t.Fatalf("error = %v, want typed unsupported capability error", err)
	}
	if unsupported.Capability != runtime.ProviderSessionCapabilityInterruptThenReplace {
		t.Fatalf("capability = %q", unsupported.Capability)
	}
}

func TestProviderSessionFakeDuplicateRequestIsIdempotent(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID:    "session-1",
		ActiveTurnID: "turn-1",
		Capabilities: interactiveCapabilities(),
	})
	recorder := &sessionEventRecorder{}
	req := runtime.ProviderSessionRequest{RequestID: "request-1", Message: "redirect"}
	first, err := session.InterruptThenReplace(context.Background(), req, recorder.emit)
	if err != nil {
		t.Fatalf("first request: %v", err)
	}
	second, err := session.InterruptThenReplace(context.Background(), req, recorder.emit)
	if err != nil {
		t.Fatalf("duplicate request: %v", err)
	}
	if first != second {
		t.Fatalf("duplicate result = %#v, want %#v", second, first)
	}
	if len(recorder.snapshot()) != 4 {
		t.Fatalf("duplicate emitted events: %#v", recorder.snapshot())
	}
}

func TestProviderSessionFakeLocalTimeoutCanRetrySameRequest(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID:         "session-1",
		ActiveTurnID:      "turn-1",
		Capabilities:      interactiveCapabilities(),
		ManualAcknowledge: true,
	})
	request := runtime.ProviderSessionRequest{RequestID: "request-1", Message: "redirect"}
	recorder := &sessionEventRecorder{}

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, err := session.InterruptThenReplace(ctx, request, recorder.emit); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("first request error = %v, want deadline", err)
	}

	result := make(chan runtime.ProviderSessionResult, 1)
	errs := make(chan error, 1)
	go func() {
		got, err := session.InterruptThenReplace(context.Background(), request, recorder.emit)
		result <- got
		errs <- err
	}()
	waitForSessionEvents(t, recorder, 2)
	if err := session.Acknowledge(request.RequestID); err != nil {
		t.Fatalf("acknowledge retry: %v", err)
	}
	if err := <-errs; err != nil {
		t.Fatalf("retry request: %v", err)
	}
	if got := <-result; got.Outcome != "started" {
		t.Fatalf("retry result = %#v", got)
	}
}

func TestProviderSessionFakeSerializesConcurrentControls(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID:         "session-1",
		ActiveTurnID:      "turn-1",
		Capabilities:      interactiveCapabilities(),
		ManualAcknowledge: true,
	})
	recorder := &sessionEventRecorder{}
	done := make(chan error, 1)
	go func() {
		_, err := session.InterruptThenReplace(context.Background(), runtime.ProviderSessionRequest{RequestID: "request-1", Message: "redirect"}, recorder.emit)
		done <- err
	}()
	waitForSessionEvents(t, recorder, 1)

	_, err := session.InterruptTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "request-2"}, recorder.emit)
	if !errors.Is(err, runtime.ErrProviderSessionControlConflict) {
		t.Fatalf("concurrent control error = %v", err)
	}
	if err := session.Close(context.Background()); !errors.Is(err, runtime.ErrProviderSessionControlConflict) {
		t.Fatalf("concurrent close error = %v", err)
	}
	if err := session.Acknowledge("request-1"); err != nil {
		t.Fatalf("acknowledge: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("first control: %v", err)
	}
}

func TestProviderSessionFakeBindsRequestIDToOneOperation(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", Capabilities: interactiveCapabilities(),
	})
	if _, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "request-1", Message: "continue"}, nil); err != nil {
		t.Fatalf("send turn: %v", err)
	}
	if _, err := session.InterruptTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "request-1"}, nil); !errors.Is(err, runtime.ErrProviderSessionControlConflict) {
		t.Fatalf("reused request id error = %v", err)
	}
}

func TestProviderSessionFakePermissionResponseAndTypedFailure(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID:    "session-1",
		ActiveTurnID: "turn-1",
		Capabilities: interactiveCapabilities(),
		Failures: map[runtime.ProviderSessionMode]error{
			runtime.ProviderSessionModeInTurnSteer: errors.New("provider rejected steer"),
		},
	})
	recorder := &sessionEventRecorder{}
	permission, err := session.RespondPermission(context.Background(), runtime.ProviderSessionRequest{
		RequestID:           "permission-response-1",
		ProviderTurnID:      "turn-1",
		PermissionRequestID: "permission-1",
		PermissionDecision:  "allow",
	}, recorder.emit)
	if err != nil {
		t.Fatalf("permission response: %v", err)
	}
	if permission.Outcome != "acknowledged" {
		t.Fatalf("permission result = %#v", permission)
	}

	_, err = session.SteerInTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "steer-1", Message: "redirect", ProviderTurnID: "turn-1"}, recorder.emit)
	var failed *runtime.ProviderSessionOperationError
	if !errors.As(err, &failed) || failed.Mode != runtime.ProviderSessionModeInTurnSteer {
		t.Fatalf("steer error = %v, want typed operation error", err)
	}
	events := recorder.snapshot()
	last := events[len(events)-1]
	if last["request_id"] != "steer-1" || last["session_id"] != "session-1" ||
		last["provider_turn_id"] != "turn-1" || last["mode"] != "in_turn_steer" || last["outcome"] != "failed" {
		t.Fatalf("failure event = %#v", last)
	}
	if _, leaked := last["message"]; leaked {
		t.Fatalf("failure event leaked user/provider data: %#v", last)
	}
}

func TestProviderSessionFakeCloseClearsActiveTurn(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", ActiveTurnID: "turn-live",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true},
	})
	if err := session.Close(context.Background()); err != nil {
		t.Fatal(err)
	}
	if session.TurnBusy() || session.TurnState().ActiveTurnID != "" {
		t.Fatalf("closed fake session retained active Turn: %#v", session.TurnState())
	}
}
