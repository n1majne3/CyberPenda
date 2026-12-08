package orchestration

import (
	"context"
	"database/sql"
	"errors"
)

func bumpRevisionTx(ctx context.Context, tx *sql.Tx, projectID string) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO orchestration_project_revisions(project_id,revision) VALUES(?,1) ON CONFLICT(project_id) DO UPDATE SET revision=revision+1`, projectID)
	return err
}

func (s *Service) Revision(ctx context.Context, projectID string) (int, error) {
	if err := s.project(ctx, projectID); err != nil {
		return 0, err
	}
	var revision int
	err := s.db.QueryRowContext(ctx, `SELECT revision FROM orchestration_project_revisions WHERE project_id=?`, projectID).Scan(&revision)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return revision, err
}
