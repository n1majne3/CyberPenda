package store_test

import (
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"pentest/internal/store"
)

func TestOpenCreatesBaselineSchemaMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pentest.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open empty store: %v", err)
	}
	var version int
	var name string
	if err := db.QueryRow(`SELECT version, name FROM store_schema_state`).Scan(&version, &name); err != nil {
		_ = db.Close()
		t.Fatalf("read baseline marker: %v", err)
	}
	if version != 3 || name != "baseline_blackboard_v2" {
		_ = db.Close()
		t.Fatalf("baseline marker = %d %q, want version 3 baseline_blackboard_v2", version, name)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	reopened, err := store.Open(path)
	if err != nil {
		t.Fatalf("reopen baseline store: %v", err)
	}
	defer reopened.Close()
}

func TestOpenRefusesLegacyReferenceMigrationSourceVersion(t *testing.T) {
	path := filepath.Join(t.TempDir(), "pre-migration.db")
	db, err := store.Open(path)
	if err != nil {
		t.Fatalf("open baseline store: %v", err)
	}
	if _, err := db.Exec(`UPDATE store_schema_state SET version=?`, 1); err != nil {
		_ = db.Close()
		t.Fatalf("set pre-migration marker: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close baseline store: %v", err)
	}

	if _, err := store.Open(path); !errors.Is(err, store.ErrUnsupportedStoreSchema) {
		t.Fatalf("reopen pre-migration store error = %v, want ErrUnsupportedStoreSchema", err)
	}
}

func TestOpenRefusesSchemaWithoutBaselineMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "legacy.db")
	legacy, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open legacy fixture: %v", err)
	}
	if _, err := legacy.Exec(`CREATE TABLE projects (id TEXT PRIMARY KEY)`); err != nil {
		_ = legacy.Close()
		t.Fatalf("create legacy schema: %v", err)
	}
	if err := legacy.Close(); err != nil {
		t.Fatalf("close legacy fixture: %v", err)
	}

	if _, err := store.Open(path); !errors.Is(err, store.ErrUnsupportedStoreSchema) {
		t.Fatalf("open unsupported schema error = %v, want ErrUnsupportedStoreSchema", err)
	}

	after, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("reopen legacy fixture: %v", err)
	}
	defer after.Close()
	var tables int
	if err := after.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='projects'`).Scan(&tables); err != nil {
		t.Fatalf("inspect legacy schema after refusal: %v", err)
	}
	if tables != 1 {
		t.Fatalf("refusal changed the legacy schema, projects table count = %d", tables)
	}
}
