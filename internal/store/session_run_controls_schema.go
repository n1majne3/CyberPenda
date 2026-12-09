package store

import (
	"database/sql"
	"fmt"
)

func ensureSessionRunControlsSchema(db *sql.DB) error {
	for _, column := range []struct {
		name       string
		definition string
	}{
		{"no_progress_recovery_seconds", "no_progress_recovery_seconds INTEGER NOT NULL DEFAULT 0 CHECK (no_progress_recovery_seconds >= 0)"},
		{"container_cli", "container_cli TEXT NOT NULL DEFAULT ''"},
		{"sandbox_network", "sandbox_network TEXT NOT NULL DEFAULT ''"},
		{"sandbox_vpn_tun", "sandbox_vpn_tun INTEGER NOT NULL DEFAULT 0 CHECK (sandbox_vpn_tun IN (0,1))"},
	} {
		if err := ensureTableColumn(db, "sessions", column.name, column.definition); err != nil {
			return fmt.Errorf("prepare Session Run Controls schema: %w", err)
		}
	}
	return nil
}
