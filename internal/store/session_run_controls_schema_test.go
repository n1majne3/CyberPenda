package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestSessionRunControlsAreBaselineColumns(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer db.Close()
	if _, err := db.Exec(`INSERT INTO sessions (id,title,lifecycle,workdir,created_at,updated_at,last_activity_at,no_progress_recovery_seconds,container_cli,sandbox_network,sandbox_vpn_tun) VALUES ('session-controls','controls','open','/tmp/session-controls','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z',30,'docker','vpn',1)`); err != nil {
		t.Fatalf("insert Session Run Controls: %v", err)
	}
	var seconds, vpn int
	var cli, network string
	if err := db.QueryRow(`SELECT no_progress_recovery_seconds,container_cli,sandbox_network,sandbox_vpn_tun FROM sessions WHERE id='session-controls'`).Scan(&seconds, &cli, &network, &vpn); err != nil {
		t.Fatalf("read Session Run Controls: %v", err)
	}
	if seconds != 30 || cli != "docker" || network != "vpn" || vpn != 1 {
		t.Fatalf("Session Run Controls = %d %q %q %d", seconds, cli, network, vpn)
	}
}

func TestOpenRefusesStoreMissingSessionRunControlColumn(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pentest.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	if _, err := db.Exec(`ALTER TABLE sessions DROP COLUMN no_progress_recovery_seconds`); err != nil {
		_ = db.Close()
		t.Fatalf("simulate missing Run Control column: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close simulated store: %v", err)
	}
	if _, err := Open(path); !errors.Is(err, ErrUnsupportedStoreSchema) {
		t.Fatalf("reopen store missing Run Control column error = %v, want ErrUnsupportedStoreSchema", err)
	}
}
