package daemon

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"

	"pentest/internal/owner"
	"pentest/internal/runtimeprofile"
	"pentest/internal/steering"
)

type steeringReplayIdentity struct {
	requestID                string
	operatorMessage          string
	clientSelectionIdentity  string
	modelProviderID          string
	model                    string
	requestedReasoningEffort string
}

type steeringClientSelectionIdentity struct {
	ModelProviderID          string `json:"model_provider_id"`
	Model                    string `json:"model"`
	RequestedReasoningEffort string `json:"requested_reasoning_effort"`
}

func canonicalSteeringClientSelectionIdentity(modelProviderID, model, requestedReasoningEffort string) string {
	effort := strings.TrimSpace(requestedReasoningEffort)
	if effort != "" {
		if normalized, err := runtimeprofile.NormalizeReasoningEffort(effort); err == nil {
			effort = string(normalized)
		}
	}
	encoded, _ := json.Marshal(steeringClientSelectionIdentity{
		ModelProviderID:          strings.TrimSpace(modelProviderID),
		Model:                    strings.TrimSpace(model),
		RequestedReasoningEffort: effort,
	})
	return string(encoded)
}

func steeringReplayIdentityFromAccept(input steering.AcceptRequest) steeringReplayIdentity {
	operatorMessage := input.OperatorMessage
	if strings.TrimSpace(operatorMessage) == "" {
		operatorMessage = input.Message
	}
	return steeringReplayIdentity{
		requestID:                input.RequestID,
		operatorMessage:          operatorMessage,
		clientSelectionIdentity:  input.ClientSelectionIdentity,
		modelProviderID:          input.ModelProviderID,
		model:                    input.Model,
		requestedReasoningEffort: input.RequestedReasoningEffort,
	}
}

func steeringConflictMessage(record *owner.SteeringRecord, identity steeringReplayIdentity) string {
	recordedMessage := record.OperatorMessage
	if strings.TrimSpace(recordedMessage) == "" {
		recordedMessage = record.Message
	}
	if strings.TrimSpace(recordedMessage) != strings.TrimSpace(identity.operatorMessage) {
		return "steer request id already belongs to a different message"
	}
	if record.ClientSelectionIdentity != "" {
		if record.ClientSelectionIdentity != identity.clientSelectionIdentity {
			return "steer request id already belongs to a different turn selection"
		}
		return ""
	}
	if value := strings.TrimSpace(identity.modelProviderID); value != "" && value != strings.TrimSpace(record.ModelProviderID) {
		return "steer request id already belongs to a different turn selection"
	}
	if value := strings.TrimSpace(identity.model); value != "" && value != strings.TrimSpace(record.Model) {
		return "steer request id already belongs to a different turn selection"
	}
	if value := strings.TrimSpace(identity.requestedReasoningEffort); value != "" && value != strings.TrimSpace(record.RequestedReasoningEffort) {
		return "steer request id already belongs to a different turn selection"
	}
	return ""
}

type steeringRequestConflictError struct{ message string }

func (err *steeringRequestConflictError) Error() string { return err.message }

func (server *Server) findAcceptedSteeringReplayByIdentity(adapter *steeringAdapter, identity steeringReplayIdentity) (*owner.SteeringRecord, bool, error) {
	record, err := server.steering.ByRequestID(adapter.kind, adapter.id, identity.requestID)
	if errors.Is(err, steering.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if conflict := steeringConflictMessage(record, identity); conflict != "" {
		return nil, false, &steeringRequestConflictError{message: conflict}
	}
	return record, true, nil
}

func (server *Server) findAcceptedSteeringReplay(adapter *steeringAdapter, input steering.AcceptRequest) (*owner.SteeringRecord, bool, error) {
	return server.findAcceptedSteeringReplayByIdentity(adapter, steeringReplayIdentityFromAccept(input))
}
func (server *Server) acceptSteeringOrReplay(ctx context.Context, adapter *steeringAdapter, input steering.AcceptRequest, project func(*sql.Tx) (string, error)) (*owner.SteeringRecord, bool, error) {
	if record, replayed, err := server.findAcceptedSteeringReplay(adapter, input); err != nil || replayed {
		return record, replayed, err
	}
	record, err := server.acceptSteeringDurably(ctx, adapter, input, project)
	if !errors.Is(err, steering.ErrDuplicateRequest) {
		return record, false, err
	}
	replayed, found, replayErr := server.findAcceptedSteeringReplay(adapter, input)
	if replayErr != nil {
		return nil, false, replayErr
	}
	if !found {
		return nil, false, steering.ErrDuplicateRequest
	}
	return replayed, true, nil
}
