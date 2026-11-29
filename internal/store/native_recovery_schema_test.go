package store

import (
	"path/filepath"
	"testing"
)

func TestOpenAddsNativeRecoveryTableToExistingBaseline(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var checksum string
	if err := db.QueryRow(`SELECT checksum FROM schema_migrations`).Scan(&checksum); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE runtime_continuation_native_states`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("open baseline without native recovery table: %v", err)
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
	if err := reopened.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='runtime_continuation_native_states'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("native recovery table is missing")
	}
}
