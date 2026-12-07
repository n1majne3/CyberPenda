package store

import (
	"path/filepath"
	"testing"
)

func TestSessionRunControlsSchemaIsAdditiveForExistingStores(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pentest.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open initial store: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO sessions (id,title,lifecycle,workdir,created_at,updated_at,last_activity_at) VALUES ('session-existing','existing','open','/tmp/session-existing','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		_ = db.Close()
		t.Fatalf("seed pre-control Session: %v", err)
	}
	if _, err := db.Exec(`ALTER TABLE sessions DROP COLUMN no_progress_recovery_seconds`); err != nil {
		_ = db.Close()
		t.Fatalf("simulate pre-control schema: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close simulated store: %v", err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen existing store: %v", err)
	}
	defer func() { _ = reopened.Close() }()
	var value int
	if err := reopened.QueryRow(`SELECT no_progress_recovery_seconds FROM sessions WHERE id=?`, "session-existing").Scan(&value); err != nil {
		t.Fatalf("read additive Run Control column: %v", err)
	}
	if value != 0 {
		t.Fatalf("existing Session recovery control = %d, want default 0", value)
	}
}
