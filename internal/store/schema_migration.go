package store

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const legacyBaselineSchemaName = "baseline_blackboard_v2"
const preReportCanonicalV3Checksum = "d8a4813ae64b3101695e180b97bf69ecbcae559d2148aaa094a6dfb0228e37fb"
const canonicalV4Checksum = "2d1b9a5c2fec6f3e6d142463b8daf77e1ec6a70bfad9858e5ba62be57b5076f1"
const canonicalV5Checksum = "c80c4b92c76a317293bec7ed0c16160b84126c156349d3f2a34345598c8f9b2d"

const preReportCanonicalFindingsTable = `CREATE TABLE project_findings (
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

const preReportCanonicalFindingsIndex = `CREATE INDEX project_findings_project_status ON project_findings(project_id,status,severity,title)`

var errSchemaMigrationSourceChanged = errors.New("schema migration source changed")

const canonicalV4FindingsTable = `CREATE TABLE project_findings (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	title TEXT NOT NULL,
	source_key TEXT NOT NULL DEFAULT '',
	source_snapshot_json TEXT NOT NULL DEFAULT '{}',
	status TEXT NOT NULL CHECK(status IN ('draft','open','confirmed','fixed','retested','dismissed')),
	severity TEXT NOT NULL CHECK(severity IN ('critical','high','medium','low','info')),
	category TEXT NOT NULL DEFAULT '',
	summary TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	proof TEXT NOT NULL DEFAULT '',
	impact TEXT NOT NULL DEFAULT '',
	recommendation TEXT NOT NULL DEFAULT '',
	reproduction_steps TEXT NOT NULL DEFAULT '',
	references_json TEXT NOT NULL DEFAULT '[]',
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

var canonicalV4FindingAndReportStatements = []string{
	`CREATE INDEX project_findings_project_status ON project_findings(project_id,status,severity,title)`,
	`CREATE UNIQUE INDEX project_findings_source_key ON project_findings(project_id,source_key) WHERE source_key != ''`,
	`CREATE TABLE project_report_documents (
	project_id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	sections_json TEXT NOT NULL,
	updated_by_kind TEXT NOT NULL,
	updated_by_actor_id TEXT NOT NULL DEFAULT '',
	updated_task_id TEXT NOT NULL DEFAULT '',
	updated_continuation_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
)`,
	`CREATE TABLE project_report_snapshots (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	revision INTEGER NOT NULL,
	document_sha256 TEXT NOT NULL,
	status TEXT NOT NULL CHECK(status IN ('html_rendered','pdf_rendered','pdf_unavailable','pdf_failed')),
	renderer TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	artifact_dir TEXT NOT NULL,
	created_by_kind TEXT NOT NULL,
	created_by_actor_id TEXT NOT NULL DEFAULT '',
	created_task_id TEXT NOT NULL DEFAULT '',
	created_continuation_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	UNIQUE(project_id,revision)
)`,
	`CREATE INDEX project_report_snapshots_project ON project_report_snapshots(project_id,revision DESC)`,
}

type schemaIdentity struct {
	version  int
	name     string
	checksum string
}

type schemaMigration struct {
	name         string
	from         schemaIdentity
	to           schemaIdentity
	backup       bool
	tableRebuild bool
	apply        func(*sql.Tx) error
}

func currentSchemaIdentity() schemaIdentity {
	return schemaIdentity{version: baselineSchemaVersion, name: baselineSchemaName, checksum: baselineSchemaChecksum()}
}

func knownSchemaMigrations() []schemaMigration {
	canonicalV4 := schemaIdentity{version: 4, name: legacyBaselineSchemaName, checksum: canonicalV4Checksum}
	canonicalV5 := schemaIdentity{version: 5, name: legacyBaselineSchemaName, checksum: canonicalV5Checksum}
	return []schemaMigration{
		{
			name:         "canonical-v3-report-schema",
			from:         schemaIdentity{version: 3, name: legacyBaselineSchemaName, checksum: preReportCanonicalV3Checksum},
			to:           currentSchemaIdentity(),
			backup:       true,
			tableRebuild: true,
			apply: func(tx *sql.Tx) error {
				if err := migratePreReportCanonicalSchema(tx); err != nil {
					return err
				}
				return migrateCanonicalV5ToV6(tx)
			},
		},
		{
			name: "canonical-v3-schema-marker",
			from: schemaIdentity{version: 3, name: legacyBaselineSchemaName, checksum: canonicalV4Checksum},
			to:   canonicalV4,
		},
		{
			name:         "canonical-v4-finding-proof-basis",
			from:         canonicalV4,
			to:           currentSchemaIdentity(),
			backup:       true,
			tableRebuild: true,
			apply: func(tx *sql.Tx) error {
				if err := migrateCanonicalV4ToV5(tx); err != nil {
					return err
				}
				return migrateCanonicalV5ToV6(tx)
			},
		},
		{
			name:         "canonical-v5-drop-blackboard-v2",
			from:         canonicalV5,
			to:           currentSchemaIdentity(),
			backup:       true,
			tableRebuild: true,
			apply:        migrateCanonicalV5ToV6,
		},
	}
}

func migrateSchema(db *sql.DB, path string) error {
	current := currentSchemaIdentity()
	migrations := knownSchemaMigrations()
	for applied := 0; ; {
		identity, err := readSchemaIdentity(db)
		if err != nil {
			return err
		}
		if identity == current {
			return validateBaselineSchema(db)
		}
		if applied >= len(migrations) {
			return fmt.Errorf("%w: schema migration chain does not converge", ErrUnsupportedStoreSchema)
		}
		migration, ok := findSchemaMigration(migrations, identity)
		if !ok {
			return unsupportedCurrentSchemaError()
		}
		if err := applySchemaMigration(db, path, migration); err != nil {
			if errors.Is(err, errSchemaMigrationSourceChanged) {
				continue
			}
			return err
		}
		applied++
	}
}

func findSchemaMigration(migrations []schemaMigration, identity schemaIdentity) (schemaMigration, bool) {
	for _, migration := range migrations {
		if migration.from == identity {
			return migration, true
		}
	}
	return schemaMigration{}, false
}

func unsupportedCurrentSchemaError() error {
	return fmt.Errorf("%w: expected schema %q version %d", ErrUnsupportedStoreSchema, baselineSchemaName, baselineSchemaVersion)
}

func readSchemaIdentity(db schemaQueryer) (schemaIdentity, error) {
	rows, err := db.Query(`SELECT version, name, checksum FROM store_schema_state`)
	if err != nil {
		return schemaIdentity{}, fmt.Errorf("%w: no readable baseline marker", ErrUnsupportedStoreSchema)
	}
	defer rows.Close()
	var count int
	identity := schemaIdentity{}
	for rows.Next() {
		count++
		if err := rows.Scan(&identity.version, &identity.name, &identity.checksum); err != nil {
			return schemaIdentity{}, fmt.Errorf("read Store baseline marker: %w", err)
		}
	}
	if err := rows.Err(); err != nil {
		return schemaIdentity{}, fmt.Errorf("read Store baseline marker: %w", err)
	}
	if count != 1 {
		return schemaIdentity{}, unsupportedCurrentSchemaError()
	}
	return identity, nil
}

func applySchemaMigration(db *sql.DB, path string, migration schemaMigration) error {
	conn, err := db.Conn(context.Background())
	if err != nil {
		return fmt.Errorf("acquire Store schema migration connection: %w", err)
	}
	defer conn.Close()
	defer func() {
		_, _ = conn.ExecContext(context.Background(), `PRAGMA foreign_keys=ON`)
		_, _ = conn.ExecContext(context.Background(), `PRAGMA legacy_alter_table=OFF`)
	}()

	backupPath := ""
	if migration.backup && path != "" && path != ":memory:" {
		backupPath, err = prepareSchemaMigrationBackup(conn, path, migration.name)
		if err != nil {
			return err
		}
	}
	if migration.tableRebuild {
		if _, err := conn.ExecContext(context.Background(), `PRAGMA legacy_alter_table=ON`); err != nil {
			return fmt.Errorf("prepare Store schema migration %s: %w", migration.name, err)
		}
		if _, err := conn.ExecContext(context.Background(), `PRAGMA foreign_keys=OFF`); err != nil {
			return fmt.Errorf("prepare Store schema migration %s: %w", migration.name, err)
		}
	}

	tx, err := conn.BeginTx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("begin Store schema migration %s: %w", migration.name, err)
	}
	defer func() { _ = tx.Rollback() }()
	txIdentity, err := readSchemaIdentity(tx)
	if err != nil {
		return fmt.Errorf("read Store schema migration %s source: %w", migration.name, err)
	}
	if txIdentity != migration.from {
		return errSchemaMigrationSourceChanged
	}
	if migration.apply != nil {
		if err := migration.apply(tx); err != nil {
			if backupPath != "" {
				return fmt.Errorf("apply Store schema migration %s (backup at %s): %w", migration.name, backupPath, err)
			}
			return fmt.Errorf("apply Store schema migration %s: %w", migration.name, err)
		}
	}
	markerResult, err := tx.Exec(
		`UPDATE store_schema_state SET version=?, name=?, checksum=?, applied_at=? WHERE id=1`,
		migration.to.version, migration.to.name, migration.to.checksum, time.Now().UTC().Format(time.RFC3339Nano),
	)
	if err != nil {
		return fmt.Errorf("record Store schema migration %s: %w", migration.name, err)
	}
	markerRows, err := markerResult.RowsAffected()
	if err != nil {
		return fmt.Errorf("inspect Store schema migration %s marker: %w", migration.name, err)
	}
	if markerRows != 1 {
		return fmt.Errorf("record Store schema migration %s affected %d marker rows, want 1", migration.name, markerRows)
	}
	if migration.to == currentSchemaIdentity() {
		if err := validateBaselineSchema(tx); err != nil {
			return fmt.Errorf("validate Store schema migration %s: %w", migration.name, err)
		}
	}
	if migration.tableRebuild {
		var violations int
		if err := tx.QueryRow(`SELECT COUNT(*) FROM pragma_foreign_key_check`).Scan(&violations); err != nil {
			return fmt.Errorf("check Store schema migration %s foreign keys: %w", migration.name, err)
		}
		if violations != 0 {
			return fmt.Errorf("check Store schema migration %s foreign keys: %d violations", migration.name, violations)
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit Store schema migration %s: %w", migration.name, err)
	}
	return nil
}

func prepareSchemaMigrationBackup(conn *sql.Conn, path, migrationName string) (string, error) {
	backupBase, err := filepath.Abs(fmt.Sprintf("%s.pre-%s", path, migrationName))
	if err != nil {
		return "", fmt.Errorf("resolve Store migration backup path: %w", err)
	}
	backupTemp, err := os.CreateTemp(filepath.Dir(backupBase), filepath.Base(backupBase)+".tmp-*")
	if err != nil {
		return "", fmt.Errorf("create Store migration backup: %w", err)
	}
	backupTempPath := backupTemp.Name()
	if err := backupTemp.Close(); err != nil {
		_ = os.Remove(backupTempPath)
		return "", fmt.Errorf("create Store migration backup: %w", err)
	}
	defer func() { _ = os.Remove(backupTempPath) }()
	if _, err := conn.ExecContext(context.Background(), `VACUUM INTO ?`, backupTempPath); err != nil {
		return "", fmt.Errorf("back up Store before schema migration %s: %w", migrationName, err)
	}
	if err := os.Chmod(backupTempPath, 0o600); err != nil {
		return "", fmt.Errorf("restrict Store migration backup permissions: %w", err)
	}
	backupHash, err := schemaMigrationFileHash(backupTempPath)
	if err != nil {
		return "", fmt.Errorf("hash Store migration backup: %w", err)
	}
	if backupEntries, err := os.ReadDir(filepath.Dir(backupBase)); err == nil {
		backupPrefix := filepath.Base(backupBase) + "-"
		for _, backupEntry := range backupEntries {
			if !strings.HasPrefix(backupEntry.Name(), backupPrefix) {
				continue
			}
			existingBackup := filepath.Join(filepath.Dir(backupBase), backupEntry.Name())
			info, err := os.Stat(existingBackup)
			if err != nil || !info.Mode().IsRegular() {
				continue
			}
			existingHash, err := schemaMigrationFileHash(existingBackup)
			if err == nil && existingHash == backupHash {
				return existingBackup, nil
			}
		}
	}
	backupPath := fmt.Sprintf("%s-%s", backupBase, time.Now().UTC().Format("20060102T150405.000000000Z"))
	if err := os.Rename(backupTempPath, backupPath); err != nil {
		return "", fmt.Errorf("commit Store migration backup: %w", err)
	}
	return backupPath, nil
}

func schemaMigrationFileHash(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	digest := sha256.New()
	if _, err := io.Copy(digest, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func migratePreReportCanonicalSchema(tx *sql.Tx) error {
	var objects int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE lower(name) NOT GLOB 'sqlite_*'`).Scan(&objects); err != nil {
		return fmt.Errorf("inspect pre-report schema objects: %w", err)
	}
	if objects != 120 {
		return fmt.Errorf("pre-report schema object count %d, want 120", objects)
	}
	if err := validatePreReportFindingShape(tx); err != nil {
		return err
	}
	var residue int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE lower(name) NOT GLOB 'sqlite_*' AND name='project_findings_migration_old'`).Scan(&residue); err != nil {
		return fmt.Errorf("inspect project_findings migration residue: %w", err)
	}
	if residue != 0 {
		return fmt.Errorf("project_findings migration residue already exists")
	}
	if _, err := tx.Exec(`ALTER TABLE project_findings RENAME TO project_findings_migration_old`); err != nil {
		return fmt.Errorf("rename pre-report project_findings: %w", err)
	}
	if _, err := tx.Exec(baselineFindingStatements[0]); err != nil {
		return fmt.Errorf("create canonical project_findings: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO project_findings (
	id, project_id, title, source_key, source_snapshot_json, status, severity, category, summary, description, proof, impact, recommendation,
	reproduction_steps, references_json, cvss_version, cvss_vector, created_by_kind, created_by_actor_id, created_task_id, created_continuation_id,
	updated_by_kind, updated_by_actor_id, updated_task_id, updated_continuation_id, created_at, updated_at
)
SELECT
	id, project_id, title, '', '{}', status, severity, category, summary, description, proof, impact, recommendation,
	'', '[]', cvss_version, cvss_vector, created_by_kind, created_by_actor_id, created_task_id, created_continuation_id,
	updated_by_kind, updated_by_actor_id, updated_task_id, updated_continuation_id, created_at, updated_at
FROM project_findings_migration_old`); err != nil {
		return fmt.Errorf("copy pre-report project_findings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE project_findings_migration_old`); err != nil {
		return fmt.Errorf("drop pre-report project_findings: %w", err)
	}
	for index, statement := range canonicalV4FindingAndReportStatements {
		if _, err := tx.Exec(statement); err != nil {
			return fmt.Errorf("apply canonical v4 finding/report statement %d: %w", index+1, err)
		}
	}
	return nil
}

func validatePreReportFindingShape(tx *sql.Tx) error {
	objects := []struct {
		kind string
		name string
		sql  string
	}{
		{kind: "table", name: "project_findings", sql: preReportCanonicalFindingsTable},
		{kind: "index", name: "project_findings_project_status", sql: preReportCanonicalFindingsIndex},
	}
	for _, object := range objects {
		var actual string
		if err := tx.QueryRow(`SELECT sql FROM sqlite_master WHERE type=? AND name=?`, object.kind, object.name).Scan(&actual); err != nil {
			return fmt.Errorf("inspect pre-report %s %s: %w", object.kind, object.name, err)
		}
		if actual != object.sql {
			return fmt.Errorf("pre-report %s %s does not match schema %q version 3", object.kind, object.name, legacyBaselineSchemaName)
		}
	}
	return nil
}
