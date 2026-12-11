package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestOpenInstallsPerformanceIndexesInBaseline(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	for _, name := range []string{"idx_session_events_permissions", "idx_session_events_session_kind_seq"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='index' AND name=?`, name).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Fatalf("performance index %s is missing", name)
		}
	}
}

func TestOpenRefusesStoreMissingPerformanceIndexes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"idx_session_events_permissions", "idx_session_events_session_kind_seq"} {
		if _, err := db.Exec(`DROP INDEX ` + name); err != nil {
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); !errors.Is(err, ErrUnsupportedStoreSchema) {
		t.Fatalf("open store without performance indexes error = %v, want ErrUnsupportedStoreSchema", err)
	}
}

func TestOpenRefusesStoreWithExtraSchemaObject(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE unexpected_schema_object (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); !errors.Is(err, ErrUnsupportedStoreSchema) {
		t.Fatalf("open store with extra schema object error = %v, want ErrUnsupportedStoreSchema", err)
	}
}
