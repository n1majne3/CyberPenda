package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestOpenInstallsExecutionTablesInBaseline(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name IN ('runtime_executions','runtime_execution_cleanups')`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Fatalf("execution table count = %d, want 2", count)
	}
}

func TestOpenRefusesStoreMissingExecutionTables(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	db, err := Open(path)
	if err != nil {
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
	if _, err := Open(path); !errors.Is(err, ErrUnsupportedStoreSchema) {
		t.Fatalf("open store without execution tables error = %v, want ErrUnsupportedStoreSchema", err)
	}
}
