package store

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
)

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
	if err := after.Close(); err != nil {
		t.Fatalf("close failed migration inspection: %v", err)
	}
	tempBackups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema.tmp-*")
	if err != nil {
		t.Fatalf("inspect temporary migration backups: %v", err)
	}
	if len(tempBackups) != 0 {
		t.Fatalf("temporary migration backup count = %d, want 0", len(tempBackups))
	}
	backups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema-*")
	if err != nil || len(backups) != 1 {
		t.Fatalf("failed migration backups = %d, error %v; want 1", len(backups), err)
	}
	if _, retryErr := Open(path); retryErr == nil {
		t.Fatal("retrying the failed migration succeeded")
	}
	retryBackups, err := filepath.Glob(path + ".pre-canonical-v3-report-schema-*")
	if err != nil {
		t.Fatalf("inspect retry migration backups: %v", err)
	}
	if len(retryBackups) != 1 || retryBackups[0] != backups[0] {
		t.Fatalf("retry migration backups = %v, want only %q", retryBackups, backups[0])
	}
}

func TestOpenMigrationRefusesDriftedFindingSchema(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration-finding-drift.db")
	writePreReportCanonicalStore(t, path)
	drifting, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open drifting finding schema fixture: %v", err)
	}
	driftedTable := strings.Replace(
		testPreReportFindingsTable,
		"category TEXT NOT NULL DEFAULT '',",
		"category TEXT NOT NULL DEFAULT 'drift',",
		1,
	)
	if driftedTable == testPreReportFindingsTable {
		t.Fatal("drifted finding table fixture is unchanged")
	}
	for _, statement := range []string{
		`DROP TABLE project_findings`,
		driftedTable,
		preReportCanonicalFindingsIndex,
	} {
		if _, err := drifting.Exec(statement); err != nil {
			_ = drifting.Close()
			t.Fatalf("write drifting finding schema fixture: %v", err)
		}
	}
	if err := drifting.Close(); err != nil {
		t.Fatalf("close drifting finding schema fixture: %v", err)
	}

	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "pre-report table project_findings does not match") {
		t.Fatalf("open drifting finding schema error = %v, want pre-report table mismatch", err)
	}
	after, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("inspect drifted finding schema failure: %v", err)
	}
	defer after.Close()
	var reportTables int
	if err := after.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='project_report_snapshots'`).Scan(&reportTables); err != nil {
		t.Fatalf("inspect report tables after finding schema refusal: %v", err)
	}
	if reportTables != 0 {
		t.Fatalf("report table count after finding schema refusal = %d, want 0", reportTables)
	}
}

func TestOpenMigrationRollsBackForeignKeyViolations(t *testing.T) {
	path := filepath.Join(t.TempDir(), "migration-foreign-key.db")
	writePreReportCanonicalStore(t, path)
	drifting, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("open foreign-key migration fixture: %v", err)
	}
	if _, err := drifting.Exec(
		`INSERT INTO project_finding_fact_anchors (project_id, finding_id, fact_key, fact_version, created_at) VALUES (?, ?, ?, ?, ?)`,
		"project-1", "missing-finding", "fact-orphan", 1, "2026-12-12T00:00:00Z",
	); err != nil {
		_ = drifting.Close()
		t.Fatalf("write orphan finding anchor fixture: %v", err)
	}
	if err := drifting.Close(); err != nil {
		t.Fatalf("close foreign-key migration fixture: %v", err)
	}

	if _, err := Open(path); err == nil || !strings.Contains(err.Error(), "foreign keys") {
		t.Fatalf("open foreign-key violation error = %v, want foreign key failure", err)
	}
	after, err := sql.Open("sqlite", "file:"+path)
	if err != nil {
		t.Fatalf("inspect foreign-key migration failure: %v", err)
	}
	defer after.Close()
	var version int
	if err := after.QueryRow(`SELECT version FROM store_schema_state WHERE id=1`).Scan(&version); err != nil {
		t.Fatalf("read marker after foreign-key migration failure: %v", err)
	}
	if version != 3 {
		t.Fatalf("version after foreign-key migration failure = %d, want 3", version)
	}
	var reportTables int
	if err := after.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='project_report_snapshots'`).Scan(&reportTables); err != nil {
		t.Fatalf("inspect report tables after foreign-key failure: %v", err)
	}
	if reportTables != 0 {
		t.Fatalf("report table count after foreign-key failure = %d, want 0", reportTables)
	}
}
