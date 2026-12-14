package store

import (
	"database/sql"
	"fmt"
)

func migrateCanonicalV4ToV5(tx *sql.Tx) error {
	var actual string
	if err := tx.QueryRow(`SELECT sql FROM sqlite_master WHERE type='table' AND name='project_findings'`).Scan(&actual); err != nil {
		return fmt.Errorf("inspect v4 project_findings: %w", err)
	}
	if actual != canonicalV4FindingsTable {
		return fmt.Errorf("v4 project_findings does not match schema %q version 4", legacyBaselineSchemaName)
	}
	var residue int
	if err := tx.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE lower(name) NOT GLOB 'sqlite_*' AND name='project_findings_migration_old'`).Scan(&residue); err != nil {
		return fmt.Errorf("inspect project_findings migration residue: %w", err)
	}
	if residue != 0 {
		return fmt.Errorf("project_findings migration residue already exists")
	}
	if _, err := tx.Exec(`ALTER TABLE project_findings RENAME TO project_findings_migration_old`); err != nil {
		return fmt.Errorf("rename v4 project_findings: %w", err)
	}
	if _, err := tx.Exec(baselineFindingStatements[0]); err != nil {
		return fmt.Errorf("create canonical v5 project_findings: %w", err)
	}
	if _, err := tx.Exec(`INSERT INTO project_findings (
	id, project_id, title, source_key, source_snapshot_json, status, severity, category, summary, description, proof, proof_basis, counterevidence, impact, recommendation,
	reproduction_steps, references_json, cvss_version, cvss_vector, created_by_kind, created_by_actor_id, created_task_id, created_continuation_id,
	updated_by_kind, updated_by_actor_id, updated_task_id, updated_continuation_id, created_at, updated_at
)
SELECT
	id, project_id, title, source_key, source_snapshot_json, status, severity, category, summary, description, proof, '', '', impact, recommendation,
	reproduction_steps, references_json, cvss_version, cvss_vector, created_by_kind, created_by_actor_id, created_task_id, created_continuation_id,
	updated_by_kind, updated_by_actor_id, updated_task_id, updated_continuation_id, created_at, updated_at
FROM project_findings_migration_old`); err != nil {
		return fmt.Errorf("copy v4 project_findings: %w", err)
	}
	if _, err := tx.Exec(`DROP TABLE project_findings_migration_old`); err != nil {
		return fmt.Errorf("drop v4 project_findings: %w", err)
	}
	for _, statement := range baselineFindingStatements[1:3] {
		if _, err := tx.Exec(statement); err != nil {
			return fmt.Errorf("recreate v5 project_findings index: %w", err)
		}
	}
	return nil
}
