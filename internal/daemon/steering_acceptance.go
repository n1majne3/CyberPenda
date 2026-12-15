package daemon

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"pentest/internal/owner"
	"pentest/internal/runtimeprofile"
	"pentest/internal/steering"
)

type steeringReplayIdentity struct {
	requestID               string
	operatorMessage         string
	clientSelectionIdentity string
}

type steeringClientSelectionIdentity struct {
	ModelProviderID          string                       `json:"model_provider_id"`
	Model                    string                       `json:"model"`
	RequestedReasoningEffort string                       `json:"requested_reasoning_effort"`
	NextTurn                 bool                         `json:"next_turn,omitempty"`
	Attachments              []steeringAttachmentIdentity `json:"attachments,omitempty"`
}

type steeringAttachmentIdentity struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
}

func canonicalSteeringClientSelectionIdentity(modelProviderID, model, requestedReasoningEffort string) string {
	return steeringClientSelection(modelProviderID, model, requestedReasoningEffort).canonical()
}

func steeringClientSelection(modelProviderID, model, requestedReasoningEffort string) steeringClientSelectionIdentity {
	effort := strings.TrimSpace(requestedReasoningEffort)
	if effort != "" {
		if normalized, err := runtimeprofile.NormalizeReasoningEffort(effort); err == nil {
			effort = string(normalized)
		}
	}
	return steeringClientSelectionIdentity{
		ModelProviderID:          strings.TrimSpace(modelProviderID),
		Model:                    strings.TrimSpace(model),
		RequestedReasoningEffort: effort,
	}
}

func (identity steeringClientSelectionIdentity) canonical() string {
	encoded, _ := json.Marshal(identity)
	return string(encoded)
}

func (identity *steeringClientSelectionIdentity) bindAttachments(uploads []uploadedAttachment) error {
	for _, file := range uploads {
		reader, err := file.open()
		if err != nil {
			return err
		}
		hash := sha256.New()
		_, err = io.Copy(hash, reader)
		_ = reader.Close()
		if err != nil {
			return err
		}
		identity.Attachments = append(identity.Attachments, steeringAttachmentIdentity{
			Name: file.filename, SHA256: hex.EncodeToString(hash.Sum(nil)),
		})
	}
	return nil
}

func steeringReplayIdentityFromAccept(input steering.AcceptRequest) steeringReplayIdentity {
	operatorMessage := input.OperatorMessage
	if strings.TrimSpace(operatorMessage) == "" {
		operatorMessage = input.Message
	}
	return steeringReplayIdentity{
		requestID:               input.RequestID,
		operatorMessage:         operatorMessage,
		clientSelectionIdentity: input.ClientSelectionIdentity,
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
	if record.ClientSelectionIdentity == "" {
		recordID := strings.TrimSpace(record.ID)
		if recordID == "" {
			recordID = strings.TrimSpace(record.RequestID)
		}
		return fmt.Sprintf("accepted steering %s has no client selection identity", recordID)
	}
	if record.ClientSelectionIdentity != identity.clientSelectionIdentity {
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
