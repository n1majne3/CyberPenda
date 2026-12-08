package orchestration

import (
	"context"
	"database/sql"
)

func addAttentionTx(ctx context.Context, tx *sql.Tx, projectID, kind, sourceID, title, summary string) error {
	var open int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM orchestration_attention_items WHERE project_id=? AND status='open'`, projectID).Scan(&open); err != nil {
		return err
	}
	if open >= 100 {
		return ErrConflict
	}
	t := now()
	_, err := tx.ExecContext(ctx, `INSERT INTO orchestration_attention_items (`+attentionCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, newID(), projectID, kind, sourceID, title, summary, "open", t, t, "", "")
	return err
}
func resolveAttentionTx(ctx context.Context, tx *sql.Tx, kind, sourceID, resolution string) error {
	t := now()
	_, err := tx.ExecContext(ctx, `UPDATE orchestration_attention_items SET status='resolved',resolved_at=?,updated_at=?,resolution=? WHERE kind=? AND source_id=? AND status='open'`, t, t, resolution, kind, sourceID)
	return err
}

// AttentionKindAuditorHint marks a read-only Auditor hint. Hints never change
// Blackboard state and never dispatch work.
const AttentionKindAuditorHint = "auditor_hint"

// RecordAuditorHint stores one Auditor hint unless an item with the same
// source already exists. It reports whether a new item was created.
func (s *Service) RecordAuditorHint(ctx context.Context, projectID, sourceID, title, summary string) (bool, error) {
	title = clean(title)
	sourceID = clean(sourceID)
	if title == "" || sourceID == "" {
		return false, ErrInvalidInput
	}
	var open int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orchestration_attention_items WHERE project_id=? AND status='open'`, projectID).Scan(&open); err != nil {
		return false, err
	}
	if open >= 100 {
		return false, ErrConflict
	}
	t := now()
	result, err := s.db.ExecContext(ctx, `INSERT OR IGNORE INTO orchestration_attention_items (`+attentionCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, newID(), projectID, AttentionKindAuditorHint, sourceID, title, clean(summary), "open", t, t, "", "")
	if err != nil {
		return false, err
	}
	created, err := result.RowsAffected()
	return created > 0, err
}

func (s *Service) ListAttention(ctx context.Context, projectID, status string) ([]AttentionItem, error) {
	if status == "" {
		status = "open"
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+attentionCols+` FROM orchestration_attention_items WHERE project_id=? AND status=? ORDER BY created_at`, projectID, status)
	if err != nil {
		return nil, err
	}
	items, err := queryRows(rows, scanAttention)
	if err != nil {
		return nil, err
	}
	for i := range items {
		if items[i].Kind == "gate_decision" {
			if gate, e := s.GetGate(ctx, projectID, items[i].SourceID); e == nil {
				items[i].Gate = &gate
			}
		} else if items[i].Kind == "message_reply" {
			if message, e := s.GetMessage(ctx, projectID, items[i].SourceID); e == nil {
				items[i].Message = &message
			}
		}
	}
	return items, nil
}
func (s *Service) DismissAttention(ctx context.Context, projectID, id string) (AttentionItem, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+attentionCols+` FROM orchestration_attention_items WHERE project_id=? AND id=?`, projectID, id)
	if err != nil {
		return AttentionItem{}, err
	}
	items, err := queryRows(rows, scanAttention)
	if err != nil {
		return AttentionItem{}, err
	}
	if len(items) == 0 {
		return AttentionItem{}, ErrNotFound
	}
	x := items[0]
	if x.Status != "open" {
		return x, ErrConflict
	}
	t := now()
	if _, err = s.db.ExecContext(ctx, `UPDATE orchestration_attention_items SET status='dismissed',updated_at=?,resolved_at=?,resolution='dismissed' WHERE id=?`, t, t, id); err != nil {
		return x, err
	}
	rows, err = s.db.QueryContext(ctx, `SELECT `+attentionCols+` FROM orchestration_attention_items WHERE id=?`, id)
	if err != nil {
		return x, err
	}
	items, err = queryRows(rows, scanAttention)
	if len(items) > 0 {
		x = items[0]
	}
	return x, err
}
func (s *Service) OpenAttentionCount(ctx context.Context, projectID string) (int, error) {
	var n int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orchestration_attention_items WHERE project_id=? AND status='open'`, projectID).Scan(&n)
	return n, err
}
