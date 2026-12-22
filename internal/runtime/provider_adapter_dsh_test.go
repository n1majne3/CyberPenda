package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
	"pentest/internal/transcript"
)

func dshTestCapabilities() runtimeplugin.Capabilities {
	return runtimeplugin.Capabilities{
		PersistentSession: true, SendTurn: true, InterruptTurn: true, InterruptThenReplace: true,
		InTurnSteer: true, PermissionResponse: true, ResumeSession: true,
	}
}

func TestDSHProviderSessionProjectsSelectionBeforePrompt(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"dsh/set_config_option": {Result: json.RawMessage(`{"status":"acknowledged"}`)},
		"dsh/prompt":            {Result: json.RawMessage(`{"session_id":"session-1","turn_id":"send-1","status":"started"}`)},
	}}
	session := NewDSHProviderSession(DSHProviderSessionConfig{
		Transport: transport, SessionID: "session-1", Capabilities: dshTestCapabilities(),
	})

	result, err := session.SendTurn(context.Background(), ProviderSessionRequest{
		RequestID: "send-1", Message: "inspect target", ModelProviderID: "provider-a", Model: "deepseek-chat", RequestedReasoningEffort: "high",
	}, nil)
	if err != nil {
		t.Fatalf("send turn: %v", err)
	}
	if result.ProviderTurnID != "send-1" || result.Outcome != "started" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 3 {
		t.Fatalf("wire requests = %#v", requests)
	}
	if requests[0].Method != "dsh/set_config_option" || requests[1].Method != "dsh/set_config_option" || requests[2].Method != "dsh/prompt" {
		t.Fatalf("wire methods = %#v", requests)
	}
	var modelParams, effortParams, promptParams map[string]any
	if err := json.Unmarshal(requests[0].Params, &modelParams); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(requests[1].Params, &effortParams); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(requests[2].Params, &promptParams); err != nil {
		t.Fatal(err)
	}
	if modelParams["config_id"] != "model" || modelParams["value"] != `["provider-a","deepseek-chat"]` {
		t.Fatalf("model params = %#v", modelParams)
	}
	if effortParams["config_id"] != "reasoning_effort" || effortParams["value"] != "high" {
		t.Fatalf("effort params = %#v", effortParams)
	}
	if promptParams["session_id"] != "session-1" || promptParams["message"] != "inspect target" {
		t.Fatalf("prompt params = %#v", promptParams)
	}
}

func TestDSHSelectionRejectionReachesTranscript(t *testing.T) {
	for _, field := range []string{"model", "reasoning effort"} {
		t.Run(field, func(t *testing.T) {
			transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
				"dsh/set_config_option": {Error: json.RawMessage(`{"message":"Invalid params: unknown reasoning effort for example/chat: max secret-value"}`)},
			}}
			session := NewDSHProviderSession(DSHProviderSessionConfig{
				Transport: transport, SessionID: "session-1", Capabilities: dshTestCapabilities(),
			})
			req := ProviderSessionRequest{RequestID: "send-1", Message: "Hello", RequestedReasoningEffort: "max"}
			if field == "model" {
				req.Model = "chat"
			}
			var events []transcript.Event
			_, err := session.SendTurn(context.Background(), req, func(kind task.EventKind, payload task.EventPayload) {
				events = append(events, transcript.Event{ID: "event", Seq: 1, Kind: string(kind), Payload: payload})
			})
			entries := transcript.Build(transcript.Subject{}, events)
			if err == nil || len(transport.snapshot()) != 1 || len(entries) != 1 || entries[0].Kind != transcript.KindError {
				t.Fatalf("expected a single visible error before the prompt, got %v, %v", err, entries)
			}
			if !strings.Contains(entries[0].Text, field) || strings.Contains(entries[0].Text, "secret-value") {
				t.Fatalf("unsafe or missing diagnostic: %v", entries[0])
			}
		})
	}
}

func TestDSHProviderSessionDoesNotAdvertiseInTurnSteer(t *testing.T) {
	session := NewDSHProviderSession(DSHProviderSessionConfig{
		Transport: &fakeProviderTransport{}, SessionID: "session-1", Capabilities: dshTestCapabilities(),
	})
	if session.Capabilities().InTurnSteer {
		t.Fatal("DSH adapter advertised in-turn steering")
	}
	_, err := session.SteerInTurn(context.Background(), ProviderSessionRequest{RequestID: "steer-1", Message: "focus", ProviderTurnID: "turn-1"}, nil)
	var unsupported *UnsupportedProviderSessionCapabilityError
	if !errors.As(err, &unsupported) {
		t.Fatalf("steer error = %v, want unsupported capability", err)
	}
}

func TestDSHProviderSessionInterruptWaitsForCancelledNotification(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"dsh/cancel": {Result: json.RawMessage(`{"session_id":"session-1","turn_id":"turn-1","status":"acknowledged"}`)},
	}, notifications: map[string]SandboxBridgeEvent{
		"dsh/cancel": {Method: "dsh/turn_cancelled", Params: json.RawMessage(`{"session_id":"session-1","turn_id":"turn-1","request_id":"turn-1","stop_reason":"cancelled"}`)},
	}}
	session := NewDSHProviderSession(DSHProviderSessionConfig{
		Transport: transport, SessionID: "session-1", ActiveTurnID: "turn-1", Capabilities: dshTestCapabilities(),
	})
	bindFakeProviderEvents(transport, session)

	result, err := session.InterruptTurn(context.Background(), ProviderSessionRequest{RequestID: "interrupt-1", ProviderTurnID: "turn-1"}, nil)
	if err != nil {
		t.Fatalf("interrupt: %v", err)
	}
	if result.Outcome != "settled" || result.ProviderTurnID != "turn-1" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "dsh/cancel" {
		t.Fatalf("wire requests = %#v", requests)
	}
	var params map[string]any
	if err := json.Unmarshal(requests[0].Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["turn_id"] != "turn-1" || params["session_id"] != "session-1" {
		t.Fatalf("cancel params = %#v", params)
	}
}

func TestDSHProviderSessionPermissionResponseUsesPermissionMethod(t *testing.T) {
	transport := &fakeProviderTransport{responses: map[string]SandboxBridgeResponse{
		"dsh/permission/respond": {Result: json.RawMessage(`{"status":"acknowledged"}`)},
	}}
	session := NewDSHProviderSession(DSHProviderSessionConfig{
		Transport: transport, SessionID: "session-1", ActiveTurnID: "turn-1", Capabilities: dshTestCapabilities(),
	})
	result, err := session.RespondPermission(context.Background(), ProviderSessionRequest{
		RequestID: "permission-1", PermissionRequestID: "call-1", PermissionDecision: "allow", ProviderTurnID: "turn-1",
	}, nil)
	if err != nil {
		t.Fatalf("permission response: %v", err)
	}
	if result.Outcome != "acknowledged" {
		t.Fatalf("result = %#v", result)
	}
	requests := transport.snapshot()
	if len(requests) != 1 || requests[0].Method != "dsh/permission/respond" {
		t.Fatalf("wire requests = %#v", requests)
	}
	var params map[string]any
	if err := json.Unmarshal(requests[0].Params, &params); err != nil {
		t.Fatal(err)
	}
	if params["permission_request_id"] != "call-1" || params["permission_decision"] != "allow" {
		t.Fatalf("permission params = %#v", params)
	}
}

func TestDSHProviderSessionForwardsRuntimeOutputWithoutMutation(t *testing.T) {
	session := NewDSHProviderSession(DSHProviderSessionConfig{
		Transport: &fakeProviderTransport{}, SessionID: "session-1", ActiveTurnID: "turn-1", Capabilities: dshTestCapabilities(),
	})
	var got []task.EventPayload
	session.SetEventSink(func(_ task.EventKind, payload task.EventPayload) { got = append(got, payload) })
	text := `{"type":"dsh_acp_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hello"}}}`
	session.HandleEvent(SandboxBridgeEvent{Method: "dsh/runtime_output", Params: json.RawMessage(`{"session_id":"session-1","turn_id":"turn-1","stream":"dsh_acp","text":` + jsonString(text) + `}`)}, nil)
	if len(got) != 1 {
		t.Fatalf("emitted payloads = %#v", got)
	}
	payload := got[0]
	if payload["provider"] != "dsh" || payload["provider_event"] != "dsh/runtime_output" || payload["stream"] != "dsh_acp" || payload["text"] != text {
		t.Fatalf("payload = %#v", payload)
	}
}

func TestDSHProviderSessionSurfacesFailedFollowUpInTranscript(t *testing.T) {
	secret := "opaque-materialized-credential-value"
	session := NewDSHProviderSession(DSHProviderSessionConfig{
		Transport: &fakeProviderTransport{}, SessionID: "session-1", ActiveTurnID: "steer-1",
		Capabilities: dshTestCapabilities(), SecretValues: []string{secret},
	})
	var events []transcript.Event
	session.SetEventSink(func(kind task.EventKind, payload task.EventPayload) {
		events = append(events, transcript.Event{ID: "failed-1", Seq: 1, Kind: string(kind), Payload: payload})
	})
	session.HandleEvent(SandboxBridgeEvent{
		Method: "dsh/turn_failed",
		Params: json.RawMessage(`{"session_id":"session-1","turn_id":"steer-1","request_id":"steer-1","stop_reason":"error","error":"provider rejected credential ` + secret + `"}`),
	}, nil)

	entries := transcript.Build(transcript.Subject{}, events)
	if len(entries) != 1 || entries[0].Kind != transcript.KindError {
		t.Fatalf("failed follow-up must be visible as an error, got %#v", entries)
	}
	if entries[0].Text != "provider rejected credential [REDACTED]" {
		t.Fatalf("failure reason must survive with secrets redacted, got %q", entries[0].Text)
	}
}

func jsonString(value string) string {
	raw, _ := json.Marshal(value)
	return string(raw)
}

type offlineDSHTransport struct {
	fakeProviderTransport
	closed     chan struct{}
	terminated chan struct{}
}

func (t *offlineDSHTransport) Close(ctx context.Context) error {
	_ = t.fakeProviderTransport.Close(ctx)
	close(t.closed)
	return nil
}
func (t *offlineDSHTransport) Closed() <-chan struct{}     { return t.closed }
func (t *offlineDSHTransport) Terminated() <-chan struct{} { return t.terminated }

func TestDSHProviderSessionDistinguishesCloseFromUnexpectedOffline(t *testing.T) {
	transport := &offlineDSHTransport{closed: make(chan struct{}), terminated: make(chan struct{})}
	session := NewDSHProviderSession(DSHProviderSessionConfig{Transport: transport, SessionID: "session-1", Capabilities: dshTestCapabilities()})
	if session.SessionOffline() || session.SessionUnexpectedOffline() {
		t.Fatal("new session unexpectedly offline")
	}
	close(transport.terminated)
	if !session.SessionOffline() || !session.SessionUnexpectedOffline() {
		t.Fatal("terminated transport was not reported as unexpected offline")
	}

	explicitTransport := &offlineDSHTransport{closed: make(chan struct{}), terminated: make(chan struct{})}
	explicit := NewDSHProviderSession(DSHProviderSessionConfig{Transport: explicitTransport, SessionID: "session-2", Capabilities: dshTestCapabilities()})
	if err := explicit.Close(context.Background()); err != nil {
		t.Fatalf("close: %v", err)
	}
	if !explicit.SessionOffline() {
		t.Fatal("explicit close was not offline")
	}
	if explicit.SessionUnexpectedOffline() {
		t.Fatal("explicit close must not be unexpected offline")
	}
}

func TestDSHProviderSessionRedactsMaterializedSecretsFromRuntimeOutputEvents(t *testing.T) {
	secret := "opaque-materialized-credential-value"
	session := NewDSHProviderSession(DSHProviderSessionConfig{
		Transport: &fakeProviderTransport{}, SessionID: "session-1", Capabilities: dshTestCapabilities(), SecretValues: []string{secret},
	})
	var got []task.EventPayload
	session.SetEventSink(func(_ task.EventKind, payload task.EventPayload) { got = append(got, payload) })
	text := `{"type":"dsh_acp_update","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"token ` + secret + `"}}}`
	session.HandleEvent(SandboxBridgeEvent{Method: "dsh/runtime_output", Params: json.RawMessage(`{"session_id":"session-1","turn_id":"turn-1","stream":"dsh_acp","text":` + jsonString(text) + `}`)}, nil)
	if len(got) != 1 {
		t.Fatalf("emitted payloads = %#v", got)
	}
	gotText, _ := got[0]["text"].(string)
	if strings.Contains(gotText, secret) {
		t.Fatalf("runtime output leaked materialized secret: %#v", got[0])
	}
	if !strings.Contains(gotText, "[REDACTED]") {
		t.Fatalf("runtime output missing redaction marker: %#v", got[0])
	}
}
