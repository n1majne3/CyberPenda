package store

import (
	"database/sql"
	"fmt"
)

func ensureSessionRunControlsSchema(db *sql.DB) error {
	if err := ensureTableColumn(db, "sessions", "no_progress_recovery_seconds", "no_progress_recovery_seconds INTEGER NOT NULL DEFAULT 0 CHECK (no_progress_recovery_seconds >= 0)"); err != nil {
		return fmt.Errorf("prepare Session Run Controls schema: %w", err)
	}
	return nil
}
