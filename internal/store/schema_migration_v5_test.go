package store

import (
	"path/filepath"
	"testing"
)

func writeCanonicalV4Store(t *testing.T, path string) {
	t.Helper()
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open v4 fixture baseline: %v", err)
	}
	for _, statement := range []string{
		`DROP TABLE project_findings`,
		canonicalV4FindingsTable,
		`CREATE INDEX project_findings_project_status ON project_findings(project_id,status,severity,title)`,
		`CREATE UNIQUE INDEX project_findings_source_key ON project_findings(project_id,source_key) WHERE source_key != ''`,
	} {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatalf("write v4 fixture schema: %v", err)
		}
	}
	if _, err := db.Exec(`UPDATE store_schema_state SET version=?, checksum=? WHERE id=1`, 4, canonicalV4Checksum); err != nil {
		_ = db.Close()
		t.Fatalf("write v4 fixture marker: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO project_findings (
			id, project_id, title, source_key, source_snapshot_json, status, severity, category, summary, description, proof, impact, recommendation,
			reproduction_steps, references_json, cvss_version, cvss_vector, created_by_kind, created_by_actor_id, created_task_id, created_continuation_id,
			updated_by_kind, updated_by_actor_id, updated_task_id, updated_continuation_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"finding-v4", "project-1", "V4 finding", "src:v4", "{}", "open", "high", "web", "sum", "desc", "proof", "impact", "fix",
		"steps", "[]", "3.1", "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:H/I:H/A:H", "operator", "op-1", "task-1", "cont-1",
		"operator", "op-1", "task-1", "cont-1", "2026-12-12T00:00:00Z", "2026-12-12T00:00:00Z",
	); err != nil {
		_ = db.Close()
		t.Fatalf("write v4 fixture finding: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v4 fixture: %v", err)
	}
}

func TestOpenMigratesCanonicalV4ToV5(t *testing.T) {
	path := filepath.Join(t.TempDir(), "canonical-v4.db")
	writeCanonicalV4Store(t, path)

	migrated, err := Open(path)
	if err != nil {
		t.Fatalf("open v4 store: %v", err)
	}
	defer migrated.Close()

	var version int
	var checksum string
	if err := migrated.QueryRow(`SELECT version, checksum FROM store_schema_state WHERE id=1`).Scan(&version, &checksum); err != nil {
		t.Fatalf("read migrated schema marker: %v", err)
	}
	if version != baselineSchemaVersion || checksum != baselineSchemaChecksum() {
		t.Fatalf("migrated marker = version %d checksum %q, want version %d checksum %q", version, checksum, baselineSchemaVersion, baselineSchemaChecksum())
	}

	var title, proofBasis, counterevidence string
	if err := migrated.QueryRow(`SELECT title, proof_basis, counterevidence FROM project_findings WHERE id='finding-v4'`).Scan(&title, &proofBasis, &counterevidence); err != nil {
		t.Fatalf("read migrated v4 finding: %v", err)
	}
	if title != "V4 finding" || proofBasis != "" || counterevidence != "" {
		t.Fatalf("migrated finding = (%q, %q, %q), want ('V4 finding', '', '')", title, proofBasis, counterevidence)
	}
}
