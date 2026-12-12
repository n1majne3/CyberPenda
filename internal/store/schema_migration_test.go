package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testPreReportSchemaChecksum = "d8a4813ae64b3101695e180b97bf69ecbcae559d2148aaa094a6dfb0228e37fb"

const testPreReportFindingsTable = `CREATE TABLE project_findings (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	title TEXT NOT NULL,
	status TEXT NOT NULL CHECK(status IN ('draft','open','confirmed','fixed','retested','dismissed')),
	severity TEXT NOT NULL CHECK(severity IN ('critical','high','medium','low','info')),
	category TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	proof TEXT NOT NULL DEFAULT '',
	impact TEXT NOT NULL DEFAULT '',
	recommendation TEXT NOT NULL DEFAULT '',
	cvss_version TEXT NOT NULL DEFAULT '',
	cvss_vector TEXT NOT NULL DEFAULT '',
	created_by_kind TEXT NOT NULL,
	created_by_actor_id TEXT NOT NULL DEFAULT '',
	created_task_id TEXT NOT NULL DEFAULT '',
	created_continuation_id TEXT NOT NULL DEFAULT '',
	updated_by_kind TEXT NOT NULL,
	updated_by_actor_id TEXT NOT NULL DEFAULT '',
	updated_task_id TEXT NOT NULL DEFAULT '',
	updated_continuation_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
)`

func writePreReportCanonicalStore(t *testing.T, path string) {
	t.Helper()
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open migration fixture baseline: %v", err)
	}
	for _, statement := range []string{
		`DROP TABLE project_report_snapshots`,
		`DROP TABLE project_report_documents`,
		`DROP TABLE project_findings`,
		testPreReportFindingsTable,
		`CREATE INDEX project_findings_project_status ON project_findings(project_id,status,severity,title)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatalf("write migration fixture schema: %v", err)
		}
	}
	if _, err := db.Exec(
		`UPDATE store_schema_state SET version=?, checksum=? WHERE id=1`,
		3, testPreReportSchemaChecksum,
	); err != nil {
		_ = db.Close()
		t.Fatalf("write migration fixture marker: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO project_findings (id, project_id, title, status, severity, created_by_kind, updated_by_kind, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"finding-1", "project-1", "Migrated finding", "open", "high", "operator", "operator", "2026-12-12T00:00:00Z", "2026-12-12T00:00:00Z",
	); err != nil {
		_ = db.Close()
		t.Fatalf("write migration fixture finding: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO project_finding_fact_anchors (project_id, finding_id, fact_key, fact_version, created_at) VALUES (?, ?, ?, ?, ?)`,
		"project-1", "finding-1", "fact-1", 1, "2026-12-12T00:00:00Z",
	); err != nil {
		_ = db.Close()
		t.Fatalf("write migration fixture finding anchor: %v", err)
	}
	var objects int
	if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE lower(name) NOT GLOB 'sqlite_*'`).Scan(&objects); err != nil {
		_ = db.Close()
		t.Fatalf("count migration fixture objects: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close migration fixture: %v", err)
	}
	if objects != 120 {
		t.Fatalf("migration fixture object count = %d, want 120", objects)
	}
}

func TestSchemaMigrationRegistryConvergesToCurrentSchema(t *testing.T) {
	current := currentSchemaIdentity()
	migrations := knownSchemaMigrations()
	if len(migrations) == 0 {
		t.Fatal("schema migration registry is empty")
	}
	sources := map[schemaIdentity]bool{}
	for _, migration := range migrations {
		if migration.from.checksum == "" || migration.to.checksum == "" {
			t.Fatalf("migration %s has an empty schema checksum", migration.name)
		}
		if sources[migration.from] {
			t.Fatalf("migration %s duplicates a source schema identity", migration.name)
		}
		sources[migration.from] = true
		if migration.to.version <= migration.from.version {
			t.Fatalf("migration %s moves from version %d to %d", migration.name, migration.from.version, migration.to.version)
		}
		if migration.to == current {
			continue
		}
		if _, ok := findSchemaMigration(migrations, migration.to); !ok {
			t.Fatalf("migration %s targets version %d checksum %q without a follow-up migration", migration.name, migration.to.version, migration.to.checksum)
		}
	}
}

func TestOpenMigratesCanonicalV3PreReportSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canonical-v3.db")
	writePreReportCanonicalStore(t, path)

	db, err := Open(path)
	if err != nil {
		t.Fatalf("open pre-report canonical store: %v", err)
	}
	var version int
	var checksum string
	if err := db.QueryRow(`SELECT version, checksum FROM store_schema_state WHERE id=1`).Scan(&version, &checksum); err != nil {
		_ = db.Close()
		t.Fatalf("read migrated schema marker: %v", err)
	}
	if version != baselineSchemaVersion || checksum != baselineSchemaChecksum() {
		_ = db.Close()
		t.Fatalf("migrated schema marker = version %d checksum %q, want version %d checksum %q", version, checksum, baselineSchemaVersion, baselineSchemaChecksum())
	}
	var title, status, sourceKey, sourceSnapshot, reproductionSteps, references string
	if err := db.QueryRow(
		`SELECT title, status, source_key, source_snapshot_json, reproduction_steps, references_json FROM project_findings WHERE id=?`,
		"finding-1",
	).Scan(&title, &status, &sourceKey, &sourceSnapshot, &reproductionSteps, &references); err != nil {
		_ = db.Close()
		t.Fatalf("read migrated finding: %v", err)
	}
	if title != "Migrated finding" || status != "open" || sourceKey != "" || sourceSnapshot != "{}" || reproductionSteps != "" || references != "[]" {
		_ = db.Close()
		t.Fatalf("migrated finding = %q %q source %q snapshot %q steps %q references %q", title, status, sourceKey, sourceSnapshot, reproductionSteps, references)
	}
	for _, table := range []string{"project_report_documents", "project_report_snapshots"} {
		var count int
		if err := db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?`, table).Scan(&count); err != nil {
			_ = db.Close()
			t.Fatalf("inspect migrated report table: %v", err)
		}
		if count != 1 {
			_ = db.Close()
			t.Fatalf("migrated report table %s count = %d, want 1", table, count)
		}
	}
	var anchors int
	if err := db.QueryRow(`SELECT COUNT(*) FROM project_finding_fact_anchors WHERE finding_id=?`, "finding-1").Scan(&anchors); err != nil {
		_ = db.Close()
		t.Fatalf("read migrated finding anchors: %v", err)
	}
	if anchors != 1 {
		_ = db.Close()
		t.Fatalf("migrated finding anchor count = %d, want 1", anchors)
	}
	var foreignKeyViolations int
	if err := db.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&foreignKeyViolations); err != nil {
		_ = db.Close()
		t.Fatalf("check migrated foreign keys: %v", err)
	}
	if foreignKeyViolations != 0 {
		_ = db.Close()
		t.Fatalf("migration left %d foreign key violations", foreignKeyViolations)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close migrated store: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen migrated store: %v", err)
	}
	if err := reopened.Close(); err != nil {
		t.Fatalf("close reopened migrated store: %v", err)
	}
	backups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema-*")
	if err != nil {
		t.Fatalf("inspect migration backups: %v", err)
	}
	if len(backups) != 1 {
		t.Fatalf("migration backup count = %d, want 1", len(backups))
	}
	backup, err := sql.Open("sqlite", "file:"+backups[0])
	if err != nil {
		t.Fatalf("open migration backup: %v", err)
	}
	defer backup.Close()
	var backupVersion int
	var backupChecksum string
	if err := backup.QueryRow(`SELECT version, checksum FROM store_schema_state WHERE id=1`).Scan(&backupVersion, &backupChecksum); err != nil {
		t.Fatalf("read migration backup marker: %v", err)
	}
	if backupVersion != 3 || backupChecksum != testPreReportSchemaChecksum {
		t.Fatalf("migration backup marker = version %d checksum %q, want version 3 source checksum", backupVersion, backupChecksum)
	}
	var backupFindings int
	if err := backup.QueryRow(`SELECT COUNT(*) FROM project_findings WHERE id='finding-1'`).Scan(&backupFindings); err != nil {
		t.Fatalf("read migration backup finding: %v", err)
	}
	if backupFindings != 1 {
		t.Fatalf("migration backup finding count = %d, want 1", backupFindings)
	}
	backupInfo, err := os.Stat(backups[0])
	if err != nil {
		t.Fatalf("stat migration backup: %v", err)
	}
	if backupInfo.Mode().Perm() != 0o600 {
		t.Fatalf("migration backup permissions = %o, want 600", backupInfo.Mode().Perm())
	}
}

func TestOpenMigratesCanonicalV3CurrentSchemaMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canonical-v3-current.db")
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open current schema fixture: %v", err)
	}
	if _, err := db.Exec(`UPDATE store_schema_state SET version=? WHERE id=1`, 3); err != nil {
		_ = db.Close()
		t.Fatalf("write current schema v3 marker: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close current schema fixture: %v", err)
	}

	migrated, err := Open(path)
	if err != nil {
		t.Fatalf("open current schema with v3 marker: %v", err)
	}
	var version int
	if err := migrated.QueryRow(`SELECT version FROM store_schema_state WHERE id=1`).Scan(&version); err != nil {
		_ = migrated.Close()
		t.Fatalf("read marker-only migration version: %v", err)
	}
	if version != baselineSchemaVersion {
		_ = migrated.Close()
		t.Fatalf("marker-only migration version = %d, want %d", version, baselineSchemaVersion)
	}
	if err := migrated.Close(); err != nil {
		t.Fatalf("close marker-only migrated store: %v", err)
	}
}

func TestOpenMigrationFailureRestoresPreReportSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration-failure.db")
	writePreReportCanonicalStore(t, path)
	drifting, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open drifting migration fixture: %v", err)
	}
	for _, statement := range []string{
		`DROP TABLE blackboard_read_state`,
		`CREATE TABLE blackboard_read_state (id INTEGER PRIMARY KEY CHECK(id=1))`,
	} {
		if _, err := drifting.Exec(statement); err != nil {
			_ = drifting.Close()
			t.Fatalf("create drifting schema object: %v", err)
		}
	}
	if err := drifting.Close(); err != nil {
		t.Fatalf("close drifting migration fixture: %v", err)
	}

	var migrationErr error
	if _, migrationErr = Open(path); migrationErr == nil {
		t.Fatal("open migration fixture with drifting schema object succeeded")
	}
	if !strings.Contains(migrationErr.Error(), "validate Store schema migration") {
		t.Fatalf("migration failure = %v, want final schema validation failure", migrationErr)
	}

	after, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("inspect failed migration: %v", err)
	}
	defer after.Close()
	for _, check := range []struct {
		name  string
		query string
		want  int
	}{
		{name: "project_findings", query: `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='project_findings'`, want: 1},
		{name: "migration residue", query: `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='project_findings_migration_old'`, want: 0},
		{name: "migrated finding", query: `SELECT COUNT(*) FROM project_findings WHERE id='finding-1'`, want: 1},
		{name: "report snapshots", query: `SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='project_report_snapshots'`, want: 0},
	} {
		var got int
		if err := after.QueryRow(check.query).Scan(&got); err != nil {
			t.Fatalf("inspect %s after failed migration: %v", check.name, err)
		}
		if got != check.want {
			t.Fatalf("%s count after failed migration = %d, want %d", check.name, got, check.want)
		}
	}
	var version int
	var checksum string
	if err := after.QueryRow(`SELECT version, checksum FROM store_schema_state WHERE id=1`).Scan(&version, &checksum); err != nil {
		t.Fatalf("read marker after failed migration: %v", err)
	}
	if version != 3 || checksum != testPreReportSchemaChecksum {
		t.Fatalf("marker after failed migration = version %d checksum %q, want version 3 source checksum", version, checksum)
	}
	tempBackups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema.tmp-*")
	if err != nil {
		t.Fatalf("inspect temporary migration backups: %v", err)
	}
	if len(tempBackups) != 0 {
		t.Fatalf("temporary migration backup count = %d, want 0", len(tempBackups))
	}
}

func TestOpenMigratesURIStyledRelativePath(t *testing.T) {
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
