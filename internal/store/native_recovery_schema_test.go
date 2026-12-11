package store

import (
	"errors"
	"path/filepath"
	"testing"
)

func TestOpenInstallsNativeRecoveryTableInBaseline(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "store.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var count int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='runtime_continuation_native_states'`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatal("native recovery table is missing")
	}
}

func TestOpenRefusesStoreMissingNativeRecoveryTable(t *testing.T) {
	path := filepath.Join(t.TempDir(), "store.db")
	db, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`DROP TABLE runtime_continuation_native_states`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); !errors.Is(err, ErrUnsupportedStoreSchema) {
		t.Fatalf("open store without native recovery table error = %v, want ErrUnsupportedStoreSchema", err)
	}
}
