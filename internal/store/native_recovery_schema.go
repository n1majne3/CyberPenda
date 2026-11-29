package store

import (
	"database/sql"
	"fmt"
)

func ensureNativeRecoverySchema(db *sql.DB) error {
	if _, err := db.Exec(`CREATE TABLE IF NOT EXISTS runtime_continuation_native_states (
		continuation_id TEXT PRIMARY KEY,
		owner_kind TEXT NOT NULL CHECK (owner_kind IN ('task','session')),
		owner_id TEXT NOT NULL,
		provider TEXT NOT NULL,
		state_json TEXT NOT NULL,
		captured_at TEXT NOT NULL,
		updated_at TEXT NOT NULL
	)`); err != nil {
		return fmt.Errorf("prepare native recovery schema: %w", err)
	}
	return nil
}
