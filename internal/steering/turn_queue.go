package steering

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"pentest/internal/owner"
	"time"
)

func (s *Service) OldestTurnControl(kind owner.Kind, ownerID string) (*owner.SteeringRecord, error) {
	return s.oldestPending(kind, ownerID, true)
}

func (s *Service) AppliedWorkTurn(kind owner.Kind, ownerID, sessionID, turnID string) (*owner.SteeringRecord, error) {
	if sessionID == "" || turnID == "" {
		return nil, nil
	}
	record, err := scanSteeringRecord(s.db.QueryRow(`SELECT `+steeringRecordColumns+`
		FROM accepted_steering WHERE owner_kind=? AND owner_id=? AND session_id=?
		AND state='applied' AND mode IN ('send_turn','interrupt_then_replace')
		AND json_extract(result_json,'$.provider_turn_id')=?
		ORDER BY queue_order DESC LIMIT 1`, kind, ownerID, sessionID, turnID))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load applied work turn: %w", err)
	}
	return record, nil
}

func (s *Service) oldestPending(kind owner.Kind, ownerID string, controlOnly bool) (*owner.SteeringRecord, error) {
	record, err := scanSteeringRecord(s.db.QueryRow(`SELECT `+steeringRecordColumns+`
		FROM accepted_steering WHERE owner_kind=? AND owner_id=? AND state=?
		AND (NOT ? OR mode <> 'send_turn') ORDER BY queue_order ASC LIMIT 1`,
		string(kind), ownerID, string(owner.SteeringPending), controlOnly))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("load pending Accepted Steering: %w", err)
	}
	return record, nil
}

func (s *Service) Deliveries(kind owner.Kind, ownerID string) ([]owner.SteeringDelivery, error) {
	rows, err := s.db.Query(`WITH recent AS (
		SELECT id FROM accepted_steering WHERE owner_kind=? AND owner_id=?
		ORDER BY queue_order DESC LIMIT 8
	)
	SELECT id, request_id, substr(operator_message, 1, 240), state, mode, error_code, error_message,
		model_provider_id, model, requested_reasoning_effort
	FROM accepted_steering WHERE owner_kind=? AND owner_id=?
	AND (state IN ('pending','dispatch_started') OR id IN (SELECT id FROM recent))
	ORDER BY queue_order`, kind, ownerID, kind, ownerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var deliveries []owner.SteeringDelivery
	for rows.Next() {
		var d owner.SteeringDelivery
		if err := rows.Scan(&d.ID, &d.RequestID, &d.Text, &d.State, &d.Mode, &d.ErrorCode, &d.Error,
			&d.ModelProviderID, &d.Model, &d.ReasoningEffort); err != nil {
			return nil, err
		}
		deliveries = append(deliveries, d)
	}
	return deliveries, rows.Err()
}

func (s *Service) ChangeQueued(ctx context.Context, id string, mode owner.SteeringMode, turnID string) (*owner.SteeringRecord, error) {
	return s.transition(ctx, id, func(tx *sql.Tx, current *owner.SteeringRecord) error {
		if current.State != owner.SteeringPending || current.Mode != owner.SteeringModeSendTurn {
			return ErrQueueChanged
		}
		switch mode {
		case "cancel":
			current.State = owner.SteeringFailed
			current.ErrorCode = owner.SteeringReasonOperatorCanceled
			current.ErrorMessage = "Canceled before delivery."
		case owner.SteeringModeInTurnSteer, owner.SteeringModeInterruptThenReplace:
			if turnID == "" {
				return ErrQueueChanged
			}
			current.Mode = mode
			current.ExpectedProviderTurnID = turnID
		default:
			return ErrQueueChanged
		}
		current.UpdatedAt = time.Now().UTC()
		_, err := tx.ExecContext(ctx, `UPDATE accepted_steering
			SET state=?, mode=?, expected_provider_turn_id=?, error_code=?, error_message=?, updated_at=? WHERE id=?`,
			current.State, current.Mode, current.ExpectedProviderTurnID, current.ErrorCode, current.ErrorMessage,
			current.UpdatedAt.Format(time.RFC3339Nano), current.ID)
		return err
	})
}

var ErrQueueChanged = errors.New("queued message or target turn changed")
