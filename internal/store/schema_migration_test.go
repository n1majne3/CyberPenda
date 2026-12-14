package store

import (
	"database/sql"
	"os"
	"path/filepath"
	"runtime"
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
		`INSERT INTO project_findings (
			id, project_id, title, status, severity, category, summary, description, proof, impact, recommendation,
			cvss_version, cvss_vector, created_by_kind, created_by_actor_id, created_task_id, created_continuation_id,
			updated_by_kind, updated_by_actor_id, updated_task_id, updated_continuation_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"finding-1", "project-1", "Migrated finding", "open", "high", "web", "finding summary", "finding description", "finding proof", "finding impact", "fix it",
		"3.1", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", "operator", "operator-1", "task-1", "continuation-1",
		"operator", "operator-2", "task-2", "continuation-2", "2026-12-12T00:00:00Z", "2026-12-12T00:00:00Z",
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
	if _, err := db.Exec(
		`INSERT INTO project_finding_assets (project_id, finding_id, asset_id, asset_type, asset_value, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"project-1", "finding-1", "asset-1", "host", "example.test", "2026-12-12T00:00:00Z",
	); err != nil {
		_ = db.Close()
		t.Fatalf("write migration fixture finding asset: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO project_finding_evidence (project_id, finding_id, evidence_id, artifact_type, summary, created_at) VALUES (?, ?, ?, ?, ?, ?)`,
		"project-1", "finding-1", "evidence-1", "raw-output", "evidence summary", "2026-12-12T00:00:00Z",
	); err != nil {
		_ = db.Close()
		t.Fatalf("write migration fixture finding evidence: %v", err)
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
	names := map[string]bool{}
	for _, migration := range migrations {
		if migration.name == "" || names[migration.name] {
			t.Fatalf("migration name %q is empty or duplicated", migration.name)
		}
		names[migration.name] = true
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
	var copiedFields string
	if err := db.QueryRow(
		`SELECT category || '|' || summary || '|' || description || '|' || proof || '|' || impact || '|' || recommendation || '|' ||
			cvss_version || '|' || cvss_vector || '|' || created_by_kind || '|' || created_by_actor_id || '|' || created_task_id || '|' || created_continuation_id || '|' ||
			updated_by_kind || '|' || updated_by_actor_id || '|' || updated_task_id || '|' || updated_continuation_id
		FROM project_findings WHERE id=?`,
		"finding-1",
	).Scan(&copiedFields); err != nil {
		_ = db.Close()
		t.Fatalf("read migrated finding fields: %v", err)
	}
	wantCopiedFields := "web|finding summary|finding description|finding proof|finding impact|fix it|3.1|CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H|operator|operator-1|task-1|continuation-1|operator|operator-2|task-2|continuation-2"
	if copiedFields != wantCopiedFields {
		_ = db.Close()
		t.Fatalf("migrated finding copied fields = %q, want %q", copiedFields, wantCopiedFields)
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
	for _, childTable := range []string{"project_finding_fact_anchors", "project_finding_assets", "project_finding_evidence"} {
		var children int
		if err := db.QueryRow(`SELECT COUNT(*) FROM `+childTable+` WHERE finding_id=?`, "finding-1").Scan(&children); err != nil {
			_ = db.Close()
			t.Fatalf("read migrated finding children from %s: %v", childTable, err)
		}
		if children != 1 {
			_ = db.Close()
			t.Fatalf("migrated finding child count in %s = %d, want 1", childTable, children)
		}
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
	if runtime.GOOS != "windows" && backupInfo.Mode().Perm() != 0o600 {
		t.Fatalf("migration backup permissions = %o, want 600", backupInfo.Mode().Perm())
	}
}

func TestOpenMigratesCanonicalV3CurrentSchemaMarker(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canonical-v3-current.db")
	writeCanonicalV4Store(t, path)
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open v4 fixture raw: %v", err)
	}
	if _, err := raw.Exec(`UPDATE store_schema_state SET version=? WHERE id=1`, 3); err != nil {
		_ = raw.Close()
		t.Fatalf("write v4 schema v3 marker: %v", err)
	}
	if err := raw.Close(); err != nil {
		t.Fatalf("close v4 schema fixture: %v", err)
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
