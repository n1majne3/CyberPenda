package finding

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

func (s *Service) AppendEvidence(ctx context.Context, projectID, findingID string, input EvidenceInput, origin Origin) (Finding, error) {
	return s.AppendEvidenceWithHook(ctx, projectID, findingID, input, origin, nil)
}

func (s *Service) AppendEvidenceWithHook(ctx context.Context, projectID, findingID string, input EvidenceInput, origin Origin, beforeCommit func(context.Context, EvidenceInput) error) (Finding, error) {
	if err := s.prepareWrite(ctx, projectID, origin); err != nil {
		return Finding{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return Finding{}, err
	}
	defer tx.Rollback()
	if _, err := tx.ExecContext(ctx, `UPDATE project_findings SET updated_at=updated_at WHERE project_id=? AND id=?`, projectID, findingID); err != nil {
		return Finding{}, fmt.Errorf("lock Finding evidence append: %w", err)
	}
	existing, err := readFinding(ctx, tx, projectID, findingID)
	if errors.Is(err, sql.ErrNoRows) {
		return Finding{}, ErrNotFound
	}
	if err != nil {
		return Finding{}, err
	}
	inputs := inputsFromEvidence(existing.Evidence)
	duplicate := false
	for index, item := range inputs {
		if item.ID != input.ID {
			continue
		}
		if !evidenceInputEqual(existing.Evidence[index], input) {
			return Finding{}, ErrImmutableEvidence
		}
		duplicate = true
	}
	if duplicate {
		if beforeCommit != nil {
			if err := beforeCommit(ctx, input); err != nil {
				return Finding{}, err
			}
		}
		_ = tx.Rollback()
		return s.Get(ctx, projectID, findingID)
	}
	inputs = append(inputs, input)
	if err := validateEvidenceInputs(inputs); err != nil {
		return Finding{}, err
	}
	now := time.Now().UTC()
	kind, actor, taskID, continuationID := originFields(origin)
	existing.UpdatedByKind, existing.UpdatedByActorID, existing.UpdatedTaskID, existing.UpdatedContinuationID = kind, actor, taskID, continuationID
	existing.UpdatedAt = stamp(now)
	evidence := evidenceRows(projectID, findingID, inputs, now)
	existingEvidence := map[string]Evidence{}
	for _, item := range existing.Evidence {
		existingEvidence[item.ID] = item
	}
	for index, item := range evidence {
		if prior, ok := existingEvidence[item.ID]; ok {
			evidence[index].CreatedAt = prior.CreatedAt
		}
	}
	if beforeCommit != nil {
		if err := beforeCommit(ctx, input); err != nil {
			return Finding{}, err
		}
	}
	if err := updateFindingTx(ctx, tx, existing); err != nil {
		return Finding{}, fmt.Errorf("store Finding evidence append: %w", err)
	}
	if err := replaceEvidenceTx(ctx, tx, projectID, findingID, evidence); err != nil {
		return Finding{}, err
	}
	if err := tx.Commit(); err != nil {
		return Finding{}, err
	}
	return s.Get(ctx, projectID, findingID)
}
