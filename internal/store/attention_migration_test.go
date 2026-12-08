package store_test

import (
	"path/filepath"
	"testing"

	"pentest/internal/store"
)

// TestOpenWidensLegacyAttentionKindConstraint proves that databases created
// before auditor hints existed migrate in place: existing rows survive and the
// new kind becomes insertable.
func TestOpenWidensLegacyAttentionKindConstraint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pentest.db")
	created, err := store.Open(path)
	if err != nil {
		t.Fatalf("create database: %v", err)
	}
	// Downgrade the attention table to the pre-auditor shape, as an older
	// release would have left it.
	for _, statement := range []string{
		`DROP TABLE orchestration_attention_items`,
		`CREATE TABLE orchestration_attention_items (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('gate_decision','message_reply')), source_id TEXT NOT NULL,
	title TEXT NOT NULL, summary TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('open','resolved','dismissed')),
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, resolved_at TEXT NOT NULL DEFAULT '', resolution TEXT NOT NULL DEFAULT '',
	UNIQUE(kind,source_id)
)`,
		`INSERT INTO orchestration_attention_items (id,project_id,kind,source_id,title,summary,status,created_at,updated_at) VALUES ('legacy-id','project-1','gate_decision','gate-1','Gate decision','', 'open','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`,
	} {
		if _, err := created.Exec(statement); err != nil {
			t.Fatalf("prepare legacy attention table: %v", err)
		}
	}
	if err := created.Close(); err != nil {
		t.Fatalf("close legacy database: %v", err)
	}

	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open migrated database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	var legacyRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM orchestration_attention_items WHERE id='legacy-id'`).Scan(&legacyRows); err != nil {
		t.Fatalf("read legacy attention row: %v", err)
	}
	if legacyRows != 1 {
		t.Fatalf("legacy attention rows = %d, want 1", legacyRows)
	}
	if _, err := db.Exec(`INSERT INTO orchestration_attention_items (id,project_id,kind,source_id,title,summary,status,created_at,updated_at) VALUES ('new-id','project-1','auditor_hint','auditor:src','Auditor hint','','open','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatalf("insert auditor hint after migration: %v", err)
	}
	var indexRows int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name='idx_orchestration_attention_project'`).Scan(&indexRows); err != nil {
		t.Fatalf("read attention index: %v", err)
	}
	if indexRows != 1 {
		t.Fatalf("attention project index rows = %d, want 1", indexRows)
	}
}
