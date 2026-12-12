package blackboardv2

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// SessionEntityRecord is the Session Blackboard Entity shape. A Session has
// no Project scope, so scope_status is intentionally absent from this DTO.
type SessionEntityRecord struct {
	Status        string `json:"status"`
	Kind          string `json:"kind"`
	Name          string `json:"name"`
	Locator       string `json:"locator,omitempty"`
	Description   string `json:"description,omitempty"`
	CredentialRef string `json:"credential_ref,omitempty"`
}

type SessionEntityPatch struct {
	Kind          *string `json:"kind,omitempty"`
	Name          *string `json:"name,omitempty"`
	Locator       *string `json:"locator,omitempty"`
	Description   *string `json:"description,omitempty"`
	CredentialRef *string `json:"credential_ref,omitempty"`
}

// SessionFactRecord is a Session Fact. The name is deliberate: it does not
// fabricate Project scope or imply a Project-owned conclusion.
type SessionFactRecord struct {
	Category   string `json:"category"`
	Summary    string `json:"summary"`
	Body       string `json:"body,omitempty"`
	Confidence string `json:"confidence"`
}

type SessionFactPatch struct {
	Category *string `json:"category,omitempty"`
	Summary  *string `json:"summary,omitempty"`
	Body     *string `json:"body,omitempty"`
}

// SessionContinuationSnapshot is the immutable launch or mutable working
// snapshot bound to one trusted Session Continuation.
type SessionContinuationSnapshot struct {
	Schema   string `json:"schema"`
	Revision int    `json:"revision"`
	Bytes    []byte `json:"bytes"`
	SHA256   string `json:"sha256"`
}

// SessionContinuationPin binds exactly one Session owner to one launch pin.
// The launch snapshot never changes; successful owner writes advance only the
// Working snapshot.
type SessionContinuationPin struct {
	ContinuationID string                      `json:"continuation_id"`
	SessionID      string                      `json:"-"`
	Launch         SessionContinuationSnapshot `json:"launch"`
	Working        SessionContinuationSnapshot `json:"working"`
}

func ensureSessionExists(ctx context.Context, tx *sql.Tx, sessionID string) error {
	if strings.TrimSpace(sessionID) == "" {
		return semanticError("not_found", "session not found", "session", nil)
	}
	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM sessions WHERE id=?)`, sessionID).Scan(&exists); err != nil {
		return fmt.Errorf("check Session Blackboard owner: %w", err)
	}
	if exists == 0 {
		return semanticError("not_found", "session not found", "session", nil)
	}
	return nil
}

func ensureSessionState(ctx context.Context, tx *sql.Tx, sessionID string) (string, error) {
	var lifecycle string
	if err := tx.QueryRowContext(ctx, `SELECT lifecycle FROM sessions WHERE id=?`, sessionID).Scan(&lifecycle); errors.Is(err, sql.ErrNoRows) {
		return "", semanticError("not_found", "session not found", "session", nil)
	} else if err != nil {
		return "", fmt.Errorf("read Session Blackboard owner: %w", err)
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO blackboard_v2_session_state(session_id, revision) VALUES (?, 0)
		ON CONFLICT(session_id) DO NOTHING`, sessionID); err != nil {
		return "", fmt.Errorf("ensure Session Blackboard state: %w", err)
	}
	return lifecycle, nil
}

func sessionCurrentRevision(ctx context.Context, tx *sql.Tx, sessionID string) (int, error) {
	var revision int
	if err := tx.QueryRowContext(ctx, `SELECT revision FROM blackboard_v2_session_state WHERE session_id=?`, sessionID).Scan(&revision); err != nil {
		return 0, fmt.Errorf("read Session Blackboard revision: %w", err)
	}
	return revision, nil
}

func sessionCurrentRevisionOrZero(ctx context.Context, tx *sql.Tx, sessionID string) (int, error) {
	revision, err := sessionCurrentRevision(ctx, tx, sessionID)
	if errors.Is(err, sql.ErrNoRows) {
		return 0, nil
	}
	return revision, err
}

func sessionIncrementRevision(ctx context.Context, tx *sql.Tx, sessionID string, current int) (int, error) {
	next := current + 1
	result, err := tx.ExecContext(ctx, `UPDATE blackboard_v2_session_state SET revision=? WHERE session_id=? AND revision=?`, next, sessionID, current)
	if err != nil {
		return 0, fmt.Errorf("advance Session Blackboard revision: %w", err)
	}
	if affected, err := result.RowsAffected(); err != nil {
		return 0, fmt.Errorf("count Session Blackboard revision advance: %w", err)
	} else if affected != 1 {
		return 0, semanticError("version_conflict", "Session Blackboard revision changed", "revision", nil)
	}
	return next, nil
}

func loadSessionCurrentRecord(ctx context.Context, tx *sql.Tx, sessionID, key string) (storedRecord, error) {
	var found storedRecord
	var raw string
	err := tx.QueryRowContext(ctx, `
		SELECT key, type, version, record_json
		FROM blackboard_v2_session_records WHERE session_id=? AND key=?`, sessionID, key).Scan(&found.key, &found.typ, &found.version, &raw)
	if err != nil {
		return storedRecord{}, err
	}
	record, err := decodeStoredRecord(found.typ, raw)
	if err != nil {
		return storedRecord{}, fmt.Errorf("decode Session Blackboard record: %w", err)
	}
	found.record = record
	return found, nil
}
