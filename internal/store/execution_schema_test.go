package store

import (
	"path/filepath"
	"testing"
)

func TestOpenAddsExecutionTablesToExistingBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var checksum string
	if err := db.QueryRow(`SELECT checksum FROM schema_migrations`).Scan(&checksum); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"runtime_executions", "runtime_execution_cleanups"} {
		if _, err := db.Exec(`DROP TABLE ` + table); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("open baseline without execution tables: %v", err)
	}
	defer reopened.Close()
	var got string
	if err := reopened.QueryRow(`SELECT checksum FROM schema_migrations`).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != checksum {
		t.Fatalf("baseline checksum changed: %s -> %s", checksum, got)
	}
	var count int
	if err := reopened.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('runtime_executions','runtime_execution_cleanups')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("execution table count = %d, want 2", count)
	}
}
