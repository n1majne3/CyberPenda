package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
)

type DSHProviderSessionConfig struct {
	Transport    ProviderSessionTransport
	SessionID    string
	ActiveTurnID string
	Capabilities runtimeplugin.Capabilities
	SecretValues []string
}

type DSHProviderSession struct {
	*providerSessionAdapter
}

func NewDSHProviderSession(config DSHProviderSessionConfig) *DSHProviderSession {
	methods := providerWireMethods{
		send: "dsh/prompt", interrupt: "dsh/cancel", permission: "dsh/permission/respond",
		params:      providerParams,
		prepareSend: dshPrepareSendSelection,
		turnID:      func(record map[string]any) string { return providerJSONValue(record, "turn_id", "turnId", "id") },
		sessionID:   identitySession,
	}
	capabilities := providerCapabilities(config.Capabilities)
	capabilities.InTurnSteer = false
	adapter := newProviderSessionAdapter("dsh", config.Transport, config.SessionID, config.ActiveTurnID, capabilities, methods)
	adapter.setRedactorSecrets(config.SecretValues)
	return &DSHProviderSession{providerSessionAdapter: adapter}
}

func dshPrepareSendSelection(ctx context.Context, transport ProviderSessionTransport, wireBaseID, sessionID, turnID string, request ProviderSessionRequest) error {
	if transport == nil {
		return errors.New("provider session transport is required")
	}
	providerID := strings.TrimSpace(request.ModelProviderID)
	model := strings.TrimSpace(request.Model)
	if model != "" {
		if providerID == "" {
			providerID = "custom"
		}
		encodedModel, err := json.Marshal([]string{providerID, model})
		if err != nil {
			return err
		}
		params := map[string]any{
			"session_id": sessionID, "turn_id": turnID,
			"config_id": "model", "value": string(encodedModel),
		}
		raw, err := json.Marshal(params)
		if err != nil {
			return err
		}
		response, err := transport.Send(ctx, SandboxBridgeRequest{ID: wireBaseID + ":set_model", Method: "dsh/set_config_option", Params: raw})
		if err != nil {
			return err
		}
		if len(response.Error) > 0 && string(response.Error) != "null" {
			return &SandboxBridgeRPCError{RequestID: wireBaseID + ":set_model", Kind: SandboxBridgeRPCErrorModelRejected}
		}
	}
	if effort := strings.TrimSpace(request.RequestedReasoningEffort); effort != "" {
		params := map[string]any{
			"session_id": sessionID, "turn_id": turnID,
			"config_id": "reasoning_effort", "value": effort,
		}
		raw, err := json.Marshal(params)
		if err != nil {
			return err
		}
		response, err := transport.Send(ctx, SandboxBridgeRequest{ID: wireBaseID + ":set_reasoning_effort", Method: "dsh/set_config_option", Params: raw})
		if err != nil {
			return err
		}
		if len(response.Error) > 0 && string(response.Error) != "null" {
			return &SandboxBridgeRPCError{RequestID: wireBaseID + ":set_reasoning_effort", Kind: SandboxBridgeRPCErrorEffortRejected}
		}
	}
	return nil
}

func (s *DSHProviderSession) HandleEvent(event SandboxBridgeEvent, emit ProviderSessionEmit) {
	if strings.EqualFold(strings.TrimSpace(event.Method), "dsh/runtime_output") {
		params := map[string]any{}
		if len(event.Params) == 0 || json.Unmarshal(event.Params, &params) != nil {
			return
		}
		text := providerJSONValue(params, "text")
		if text == "" {
			return
		}
		if emit == nil {
			s.mu.Lock()
			emit = s.eventSink
			s.mu.Unlock()
		}
		if emit == nil {
			return
		}
		sessionID := providerJSONValue(params, "session_id", "sessionId")
		if sessionID == "" {
			sessionID = s.SessionID()
		}
		turnID := providerJSONValue(params, "turn_id", "turnId")
		if turnID == "" {
			turnID = s.currentTurn()
		}
		emit(task.EventKindRuntimeOutput, s.redactEventPayload(task.EventPayload{
			"provider": s.provider, "provider_event": event.Method,
			"session_id": sessionID, "provider_turn_id": turnID,
			"stream": providerJSONValue(params, "stream"), "text": text,
		}))
		return
	}
	s.providerSessionAdapter.HandleEvent(event, emit)
}

var _ ProviderSession = (*DSHProviderSession)(nil)
var _ ProviderSessionEventHandler = (*DSHProviderSession)(nil)
