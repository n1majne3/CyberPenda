package execution

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"pentest/internal/store"
)

var ErrNotFound = errors.New("execution handle not found")
var ErrConflict = errors.New("execution handle lifecycle conflict")

func insertRecord(ctx context.Context, db *store.DB, record Record) error {
	var idempotency any
	if record.IdempotencyKey != "" {
		idempotency = record.IdempotencyKey
	}
	_, err := db.ExecContext(ctx, `INSERT INTO runtime_executions (
		id, owner_kind, owner_id, continuation_id, command, cwd, status,
		created_at, updated_at, artifact_path, timeout_seconds, idempotency_key
	) VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		record.ID, record.OwnerKind, record.OwnerID, record.ContinuationID, record.Command, record.Cwd, record.Status,
		record.CreatedAt, record.UpdatedAt, record.ArtifactPath, record.TimeoutSeconds, idempotency)
	if err != nil {
		return fmt.Errorf("insert execution handle: %w", err)
	}
	return nil
}

func getRecord(ctx context.Context, db *store.DB, id string) (Record, error) {
	row := db.QueryRowContext(ctx, `SELECT
		id, owner_kind, owner_id, continuation_id, command, cwd, status,
		created_at, started_at, ended_at, updated_at, exit_code, artifact_path,
		preview_text, output_bytes, output_truncated, cancel_requested_at, cancel_note,
		cleanup_status, cleanup_detail, supervisor_pid, command_pid, timeout_seconds,
		COALESCE(idempotency_key,'')
	FROM runtime_executions WHERE id=?`, id)
	return scanRecord(row)
}

func findByIdempotencyKey(ctx context.Context, db *store.DB, ownerKind, ownerID, continuationID, key string) (Record, bool, error) {
	if key == "" {
		return Record{}, false, nil
	}
	row := db.QueryRowContext(ctx, `SELECT
		id, owner_kind, owner_id, continuation_id, command, cwd, status,
		created_at, started_at, ended_at, updated_at, exit_code, artifact_path,
		preview_text, output_bytes, output_truncated, cancel_requested_at, cancel_note,
		cleanup_status, cleanup_detail, supervisor_pid, command_pid, timeout_seconds,
		COALESCE(idempotency_key,'')
	FROM runtime_executions WHERE owner_kind=? AND owner_id=? AND continuation_id=? AND idempotency_key=?`, ownerKind, ownerID, continuationID, key)
	record, err := scanRecord(row)
	if errors.Is(err, sql.ErrNoRows) || errors.Is(err, ErrNotFound) {
		return Record{}, false, nil
	}
	if err != nil {
		return Record{}, false, err
	}
	return record, true, nil
}

type scanner interface {
	Scan(dest ...any) error
}

func scanRecord(row scanner) (Record, error) {
	var record Record
	var exit sql.NullInt64
	var outputTruncated int
	err := row.Scan(
		&record.ID, &record.OwnerKind, &record.OwnerID, &record.ContinuationID,
		&record.Command, &record.Cwd, &record.Status, &record.CreatedAt, &record.StartedAt,
		&record.EndedAt, &record.UpdatedAt, &exit, &record.ArtifactPath, &record.Preview,
		&record.OutputBytes, &outputTruncated, &record.CancelRequestedAt, &record.CancelNote,
		&record.CleanupStatus, &record.CleanupDetail, &record.SupervisorPID, &record.CommandPID,
		&record.TimeoutSeconds, &record.IdempotencyKey,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, ErrNotFound
	}
	if err != nil {
		return Record{}, err
	}
	if exit.Valid {
		value := int(exit.Int64)
		record.ExitCode = &value
	}
	record.OutputTruncated = outputTruncated != 0
	return record, nil
}

func markStarted(ctx context.Context, db *store.DB, id string, input EventInput) (Record, error) {
	now := nowUTC()
	result, err := db.ExecContext(ctx, `UPDATE runtime_executions
		SET status=?, started_at=?, updated_at=?, supervisor_pid=?, command_pid=?
		WHERE id=? AND status=?`, StatusRunning, now, now, input.SupervisorPID, input.CommandPID, id, StatusQueued)
	if err != nil {
		return Record{}, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return getRecord(ctx, db, id)
	}
	return getRecord(ctx, db, id)
}

func finishRecord(ctx context.Context, db *store.DB, id string, input EventInput) (Record, error) {
	if !validTerminalUpdate(input.Status) {
		return Record{}, errInvalid("terminal execution status is invalid")
	}
	if input.CleanupStatus == CleanupUnconfirmed {
		input.Status = StatusOrphaned
	}
	now := nowUTC()
	truncated := 0
	if input.OutputTruncated {
		truncated = 1
	}
	var exit any
	if input.ExitCode != nil {
		exit = *input.ExitCode
	}
	result, err := db.ExecContext(ctx, `UPDATE runtime_executions
		SET status=?, ended_at=?, updated_at=?, exit_code=?, artifact_path=?, preview_text=?,
			output_bytes=?, output_truncated=?, cleanup_status=?, cleanup_detail=?
		WHERE id=? AND status IN (?,?,?)`,
		input.Status, now, now, exit, input.ArtifactPath, input.Preview, input.OutputBytes, truncated,
		input.CleanupStatus, input.CleanupDetail, id, StatusQueued, StatusRunning, StatusOrphaned)
	if err != nil {
		return Record{}, err
	}
	if rows, _ := result.RowsAffected(); rows == 0 {
		return Record{}, ErrConflict
	}
	return getRecord(ctx, db, id)
}

func requestCancelRecord(ctx context.Context, db *store.DB, id, note string) (Record, bool, error) {
	now := nowUTC()
	result, err := db.ExecContext(ctx, `UPDATE runtime_executions
		SET cancel_requested_at=?, cancel_note=?, updated_at=?
		WHERE id=? AND status IN (?,?)`, now, note, now, id, StatusQueued, StatusRunning)
	if err != nil {
		return Record{}, false, err
	}
	rows, _ := result.RowsAffected()
	record, err := getRecord(ctx, db, id)
	if err != nil {
		return Record{}, false, err
	}
	return record, rows > 0, nil
}

func markOrphanedRecord(ctx context.Context, db *store.DB, id, detail string) error {
	now := nowUTC()
	_, err := db.ExecContext(ctx, `UPDATE runtime_executions
		SET status=?, ended_at=?, updated_at=?, cleanup_status=?, cleanup_detail=?
		WHERE id=? AND status IN (?,?)`, StatusOrphaned, now, now, CleanupUnconfirmed, detail, id, StatusQueued, StatusRunning)
	return err
}

type activeRecord struct {
	ID             string
	ContinuationID string
	Status         string
}

func reconcileInterruptedRecords(ctx context.Context, db *store.DB) (int, error) {
	now := nowUTC()
	result, err := db.ExecContext(ctx, `UPDATE runtime_executions
		  SET status=?, ended_at=?, updated_at=?, cleanup_status=?, cleanup_detail=?
		  WHERE status IN (?,?)`,
		StatusOrphaned, now, now, CleanupUnconfirmed,
		"daemon restarted before execution cleanup was confirmed",
		StatusQueued, StatusRunning)
	if err != nil {
		return 0, err
	}
	affected, err := result.RowsAffected()
	return int(affected), err
}

func activeRecordsForOwner(ctx context.Context, db *store.DB, ownerKind, ownerID string) ([]activeRecord, error) {
	rows, err := db.QueryContext(ctx, `SELECT id, continuation_id, status FROM runtime_executions
		WHERE owner_kind=? AND owner_id=? AND status IN (?,?)`, ownerKind, ownerID, StatusQueued, StatusRunning)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []activeRecord{}
	for rows.Next() {
		var item activeRecord
		if err := rows.Scan(&item.ID, &item.ContinuationID, &item.Status); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

func countUnfinishedForTask(ctx context.Context, db *store.DB, taskID string) (int, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runtime_executions
		WHERE owner_kind='task' AND owner_id=? AND status IN (?,?,?)`, taskID, StatusQueued, StatusRunning, StatusOrphaned).Scan(&count)
	return count, err
}

func continuationSealed(ctx context.Context, db *store.DB, ownerKind, ownerID, continuationID string) (bool, error) {
	var count int
	err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM runtime_execution_cleanups
		WHERE owner_kind=? AND owner_id=? AND continuation_id=? AND sealed_at<>''`, ownerKind, ownerID, continuationID).Scan(&count)
	return count > 0, err
}

func sealContinuation(ctx context.Context, db *store.DB, ownerKind, ownerID, continuationID string) error {
	now := nowUTC()
	_, err := db.ExecContext(ctx, `INSERT INTO runtime_execution_cleanups
		(owner_kind, owner_id, continuation_id, sealed_at, status, detail, updated_at)
		VALUES (?,?,?,?,?,?,?)
		ON CONFLICT(owner_kind, owner_id, continuation_id) DO UPDATE SET updated_at=excluded.updated_at`,
		ownerKind, ownerID, continuationID, now, "sealed", "", now)
	return err
}

func writeCleanupReport(ctx context.Context, db *store.DB, report CleanupReport) error {
	now := nowUTC()
	_, err := db.ExecContext(ctx, `UPDATE runtime_execution_cleanups
		SET status=?, detail=?, updated_at=?
		WHERE owner_kind=? AND owner_id=? AND continuation_id=?`,
		report.Status, report.Detail, now, report.OwnerKind, report.OwnerID, report.ContinuationID)
	return err
}
