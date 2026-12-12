package report

import (
	"context"
	"database/sql"
	"errors"
	"time"
)

func parseSnapshotTime(value string) (time.Time, error) {
	return time.Parse(time.RFC3339Nano, value)
}

const snapshotColumns = `id,project_id,revision,document_sha256,status,renderer,error,artifact_dir,created_by_kind,created_by_actor_id,created_task_id,created_continuation_id,created_at`

func scanSnapshot(row interface{ Scan(...any) error }) (Snapshot, error) {
	var snapshot Snapshot
	var created string
	err := row.Scan(&snapshot.ID, &snapshot.ProjectID, &snapshot.Revision, &snapshot.DocumentSHA256, &snapshot.Status,
		&snapshot.Renderer, &snapshot.Error, &snapshot.ArtifactDir, &snapshot.CreatedByKind, &snapshot.CreatedByActorID,
		&snapshot.CreatedTaskID, &snapshot.CreatedContinuationID, &created)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot.CreatedAt, err = parseSnapshotTime(created)
	return snapshot, err
}

func (s *Service) insertSnapshot(ctx context.Context, snapshot *Snapshot) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var revision int
	if err := tx.QueryRowContext(ctx, `SELECT COALESCE(MAX(revision),0)+1 FROM project_report_snapshots WHERE project_id=?`, snapshot.ProjectID).Scan(&revision); err != nil {
		return err
	}
	snapshot.Revision = revision
	_, err = tx.ExecContext(ctx, `INSERT INTO project_report_snapshots
		(id,project_id,revision,document_sha256,status,renderer,error,artifact_dir,created_by_kind,created_by_actor_id,created_task_id,created_continuation_id,created_at)
		VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		snapshot.ID, snapshot.ProjectID, snapshot.Revision, snapshot.DocumentSHA256, snapshot.Status, snapshot.Renderer, snapshot.Error,
		snapshot.ArtifactDir, snapshot.CreatedByKind, snapshot.CreatedByActorID, snapshot.CreatedTaskID, snapshot.CreatedContinuationID,
		snapshot.CreatedAt.UTC().Format(time.RFC3339Nano))
	if err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Service) snapshotByHash(ctx context.Context, projectID, hash string) (Snapshot, error) {
	snapshot, err := scanSnapshot(s.db.QueryRowContext(ctx, `SELECT `+snapshotColumns+` FROM project_report_snapshots WHERE project_id=? AND document_sha256=? ORDER BY revision DESC LIMIT 1`, projectID, hash))
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrSnapshotNotFound
	}
	return snapshot, err
}

func (s *Service) GetSnapshot(ctx context.Context, projectID, snapshotID string) (Snapshot, error) {
	snapshot, err := scanSnapshot(s.db.QueryRowContext(ctx, `SELECT `+snapshotColumns+` FROM project_report_snapshots WHERE project_id=? AND id=?`, projectID, snapshotID))
	if errors.Is(err, sql.ErrNoRows) {
		return Snapshot{}, ErrSnapshotNotFound
	}
	return snapshot, err
}

func (s *Service) ListSnapshots(ctx context.Context, projectID string) ([]Snapshot, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+snapshotColumns+` FROM project_report_snapshots WHERE project_id=? ORDER BY revision DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Snapshot{}
	for rows.Next() {
		snapshot, err := scanSnapshot(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, snapshot)
	}
	return items, rows.Err()
}
