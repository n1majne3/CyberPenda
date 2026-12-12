package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func TestOpenMigratesURIStyledRelativePath(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("colons in relative filenames are not portable")
	}
	t.Chdir(t.TempDir())
	path := "file:canonical-v3.db"
	writePreReportCanonicalStore(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("open URI-styled relative migration path: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close URI-styled relative migrated store: %v", err)
	}
	backups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema-*")
	if err != nil {
		t.Fatalf("inspect URI-styled path migration backups: %v", err)
	}
	if len(backups) != 1 {
		t.Fatalf("URI-styled path migration backup count = %d, want 1", len(backups))
	}
}

func TestOpenMigratesPathWithGlobSyntax(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "canonical-[.db")
	writePreReportCanonicalStore(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("open migration path containing glob syntax: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close migrated store with glob syntax path: %v", err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("inspect glob syntax migration backups: %v", err)
	}
	var backups int
	prefix := "canonical-[.db.pre-canonical-v3-report-schema-"
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), prefix) {
			backups++
		}
	}
	if backups != 1 {
		t.Fatalf("glob syntax path migration backup count = %d, want 1", backups)
	}
}

func TestOpenMigratesWhenBackupDirectoryIsNotListable(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory execute-only permissions are not portable")
	}
	dir := t.TempDir()
	path := filepath.Join(dir, "canonical-v3.db")
	writePreReportCanonicalStore(t, path)
	if err := os.Chmod(dir, 0o300); err != nil {
		t.Fatalf("make backup directory unlistable: %v", err)
	}
	defer func() {
		if err := os.Chmod(dir, 0o700); err != nil {
			t.Fatalf("restore backup directory permissions: %v", err)
		}
	}()

	db, err := Open(path)
	if err != nil {
		t.Fatalf("open migration path in unlistable backup directory: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close migrated store in unlistable backup directory: %v", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		t.Fatalf("restore backup directory permissions: %v", err)
	}
	backups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema-*")
	if err != nil {
		t.Fatalf("inspect unlistable directory migration backups: %v", err)
	}
	if len(backups) != 1 {
		t.Fatalf("unlistable directory migration backup count = %d, want 1", len(backups))
	}
}

func TestOpenMigrationBackupCapturesRollbackRetry(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration-retry-backup.db")
	writePreReportCanonicalStore(t, path)
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open first migration fixture: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close first migrated store: %v", err)
	}
	firstBackups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema-*")
	if err != nil || len(firstBackups) != 1 {
		t.Fatalf("first migration backups = %d, error %v; want 1", len(firstBackups), err)
	}
	backupBytes, err := os.ReadFile(firstBackups[0])
	if err != nil {
		t.Fatalf("read first migration backup: %v", err)
	}
	for _, sidecar := range []string{path + "-wal", path + "-shm"} {
		if err := os.Remove(sidecar); err != nil && !os.IsNotExist(err) {
			t.Fatalf("remove rollback sidecar: %v", err)
		}
	}
	if err := os.WriteFile(path, backupBytes, 0o600); err != nil {
		t.Fatalf("restore first migration backup: %v", err)
	}
	resumed, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open rolled-back store: %v", err)
	}
	if _, err := resumed.Exec(
		`INSERT INTO project_findings (id, project_id, title, status, severity, created_by_kind, updated_by_kind, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"finding-2", "project-1", "Post-rollback finding", "open", "medium", "operator", "operator", "2026-12-12T00:00:00Z", "2026-12-12T00:00:00Z",
	); err != nil {
		_ = resumed.Close()
		t.Fatalf("write post-rollback finding: %v", err)
	}
	if err := resumed.Close(); err != nil {
		t.Fatalf("close rolled-back store: %v", err)
	}

	migrated, err := Open(path)
	if err != nil {
		t.Fatalf("open rollback retry migration: %v", err)
	}
	if err := migrated.Close(); err != nil {
		t.Fatalf("close rollback retry migrated store: %v", err)
	}
	backups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema-*")
	if err != nil {
		t.Fatalf("inspect rollback retry backups: %v", err)
	}
	if len(backups) != 2 {
		t.Fatalf("rollback retry backup count = %d, want 2", len(backups))
	}
	counts := map[int]int{}
	for _, backupPath := range backups {
		counts[countMigrationBackupFindings(t, backupPath)]++
	}
	if counts[1] != 1 || counts[2] != 1 {
		t.Fatalf("rollback retry backup finding counts = %v, want one backup with 1 and one with 2", counts)
	}
}

func countMigrationBackupFindings(t *testing.T, path string) int {
	t.Helper()
	backup, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open migration backup %s: %v", filepath.Base(path), err)
	}
	defer backup.Close()
	var count int
	if err := backup.QueryRow(`SELECT COUNT(*) FROM project_findings`).Scan(&count); err != nil {
		t.Fatalf("count migration backup findings %s: %v", filepath.Base(path), err)
	}
	return count
}
