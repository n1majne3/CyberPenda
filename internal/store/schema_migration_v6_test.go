package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var canonicalV5LegacyBlackboardStatements = []string{
	`CREATE TABLE blackboard_v2_project_state (
	project_id TEXT PRIMARY KEY REFERENCES projects(id) ON DELETE CASCADE,
	revision INTEGER NOT NULL CHECK (revision >= 0)
)`,
	`CREATE TABLE blackboard_v2_records (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	type TEXT NOT NULL CHECK (type IN ('entity','objective','attempt','fact','finding','solution','evidence')),
	version INTEGER NOT NULL CHECK (version >= 1),
	record_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (project_id, key)
)`,
	`CREATE TABLE blackboard_v2_record_history (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	version INTEGER NOT NULL CHECK (version >= 1),
	type TEXT NOT NULL CHECK (type IN ('entity','objective','attempt','fact','finding','solution','evidence')),
	record_json TEXT NOT NULL,
	recorded_at TEXT NOT NULL,
	PRIMARY KEY (project_id, key, version)
)`,
	`CREATE TABLE blackboard_v2_idempotency_receipts (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	idempotency_key TEXT NOT NULL,
	request_hash TEXT NOT NULL,
	result_json TEXT NOT NULL,
	created_at TEXT NOT NULL, continuation_id TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (project_id, idempotency_key)
)`,
	`CREATE TABLE blackboard_v2_relationships (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	from_key TEXT NOT NULL,
	relation TEXT NOT NULL CHECK (relation IN ('about','part_of','tests','produced','evidences','supports','contradicts','derived_from','depends_on','satisfies','invalidates','supersedes')),
	to_key TEXT NOT NULL,
	version INTEGER NOT NULL CHECK (version >= 1),
	reason TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (project_id, from_key, relation, to_key)
)`,
	`CREATE TABLE blackboard_v2_relationship_history (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	from_key TEXT NOT NULL,
	relation TEXT NOT NULL CHECK (relation IN ('about','part_of','tests','produced','evidences','supports','contradicts','derived_from','depends_on','satisfies','invalidates','supersedes')),
	to_key TEXT NOT NULL,
	version INTEGER NOT NULL CHECK (version >= 1),
	reason TEXT NOT NULL DEFAULT '',
	recorded_at TEXT NOT NULL,
	PRIMARY KEY (project_id, from_key, relation, to_key, version)
)`,
	`CREATE TABLE blackboard_v2_evidence_requests (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	continuation_id TEXT NOT NULL REFERENCES task_continuations(id) ON DELETE RESTRICT,
	idempotency_key TEXT NOT NULL,
	request_hash TEXT NOT NULL,
	source_identity TEXT NOT NULL,
	source_sha256 TEXT NOT NULL,
	source_size_bytes INTEGER NOT NULL CHECK (source_size_bytes >= 0),
	managed_internal_path TEXT NOT NULL,
	payload_owned INTEGER NOT NULL DEFAULT 0 CHECK (payload_owned IN (0,1)),
	status TEXT NOT NULL CHECK (status IN ('reserved','published','completed')),
	result_json TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL, temp_internal_path TEXT NOT NULL DEFAULT '', publisher_token TEXT NOT NULL DEFAULT '', publisher_temp_identity TEXT NOT NULL DEFAULT '', previous_temp_internal_path TEXT NOT NULL DEFAULT '',
	PRIMARY KEY (project_id, continuation_id, idempotency_key)
)`,
	`CREATE TABLE blackboard_v2_evidence_payloads (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	managed_internal_path TEXT NOT NULL,
	sha256 TEXT NOT NULL,
	size_bytes INTEGER NOT NULL CHECK (size_bytes >= 0),
	state TEXT NOT NULL CHECK (state IN ('active','gc')),
	gc_continuation_id TEXT NOT NULL DEFAULT '',
	gc_idempotency_key TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (project_id, managed_internal_path),
	CHECK (state = 'active' OR (gc_continuation_id <> '' AND gc_idempotency_key <> ''))
)`,
	`CREATE TABLE blackboard_v2_key_redirects (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	source_key TEXT NOT NULL,
	canonical_key TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (project_id, source_key),
	CHECK (source_key <> canonical_key)
)`,
	`CREATE TABLE blackboard_v2_continuation_pins (
	continuation_id TEXT PRIMARY KEY REFERENCES task_continuations(id) ON DELETE RESTRICT,
	snapshot_schema TEXT NOT NULL CHECK (snapshot_schema = 'runtime-blackboard/v2'),
	snapshot_revision INTEGER NOT NULL CHECK (snapshot_revision >= 0),
	snapshot_bytes BLOB NOT NULL CHECK (length(snapshot_bytes) > 0),
	integrity_sha256 TEXT NOT NULL CHECK (length(integrity_sha256) = 64),
	created_at TEXT NOT NULL
)`,
	`CREATE TABLE blackboard_v2_continuation_state (
	continuation_id TEXT PRIMARY KEY REFERENCES blackboard_v2_continuation_pins(continuation_id) ON DELETE RESTRICT,
	last_acknowledged_revision INTEGER NOT NULL CHECK (last_acknowledged_revision >= 0),
	working_snapshot_bytes BLOB NOT NULL CHECK (length(working_snapshot_bytes) > 0),
	updated_at TEXT NOT NULL
)`,
	`CREATE TABLE blackboard_v2_session_state (
	session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	revision INTEGER NOT NULL CHECK (revision >= 0)
)`,
	`CREATE TABLE blackboard_v2_session_records (
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	type TEXT NOT NULL CHECK (type IN ('entity', 'objective', 'attempt', 'fact')),
	version INTEGER NOT NULL CHECK (version >= 1),
	record_json TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (session_id, key)
)`,
	`CREATE TABLE blackboard_v2_session_record_history (
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	version INTEGER NOT NULL CHECK (version >= 1),
	type TEXT NOT NULL CHECK (type IN ('entity', 'objective', 'attempt', 'fact')),
	record_json TEXT NOT NULL,
	recorded_at TEXT NOT NULL,
	PRIMARY KEY (session_id, key, version)
)`,
	`CREATE TABLE blackboard_v2_session_snapshots (
	session_id TEXT PRIMARY KEY REFERENCES sessions(id) ON DELETE CASCADE,
	revision INTEGER NOT NULL CHECK (revision >= 0),
	snapshot_json TEXT NOT NULL,
	updated_at TEXT NOT NULL
)`,
	`CREATE TABLE blackboard_v2_session_continuation_pins (
	continuation_id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	launch_revision INTEGER NOT NULL CHECK (launch_revision >= 0),
	launch_snapshot_json TEXT NOT NULL,
	launch_snapshot_sha256 TEXT NOT NULL,
	working_revision INTEGER NOT NULL CHECK (working_revision >= 0),
	working_snapshot_json TEXT NOT NULL,
	working_snapshot_sha256 TEXT NOT NULL,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	UNIQUE (session_id, continuation_id)
)`,
	`CREATE TABLE blackboard_v2_session_relationships (
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	from_key TEXT NOT NULL,
	relation TEXT NOT NULL CHECK (relation IN ('about', 'part_of', 'tests', 'produced', 'evidences', 'supports', 'contradicts', 'derived_from', 'depends_on', 'satisfies', 'invalidates', 'supersedes')),
	to_key TEXT NOT NULL,
	version INTEGER NOT NULL CHECK (version >= 1),
	reason TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	PRIMARY KEY (session_id, from_key, relation, to_key)
)`,
	`CREATE TABLE blackboard_v2_session_relationship_history (
	session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
	from_key TEXT NOT NULL,
	relation TEXT NOT NULL,
	to_key TEXT NOT NULL,
	version INTEGER NOT NULL CHECK (version >= 1),
	reason TEXT NOT NULL DEFAULT '',
	recorded_at TEXT NOT NULL,
	PRIMARY KEY (session_id, from_key, relation, to_key, version)
)`,
	`CREATE TABLE blackboard_v2_operator_evidence_origins (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	key TEXT NOT NULL,
	version INTEGER NOT NULL CHECK (version >= 1),
	actor_id TEXT NOT NULL,
	source_task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
	source_continuation_id TEXT NOT NULL REFERENCES task_continuations(id) ON DELETE RESTRICT,
	source_path TEXT NOT NULL,
	created_at TEXT NOT NULL,
	PRIMARY KEY (project_id, key, version),
	CHECK (actor_id <> ''),
	CHECK (source_path <> '')
)`,
	`CREATE TABLE blackboard_v2_operator_evidence_requests (
	project_id TEXT NOT NULL REFERENCES projects(id) ON DELETE CASCADE,
	source_task_id TEXT NOT NULL REFERENCES tasks(id) ON DELETE RESTRICT,
	idempotency_key TEXT NOT NULL,
	request_hash TEXT NOT NULL,
	actor_id TEXT NOT NULL,
	source_continuation_id TEXT NOT NULL REFERENCES task_continuations(id) ON DELETE RESTRICT,
	created_at TEXT NOT NULL,
	PRIMARY KEY (project_id, source_task_id, idempotency_key),
	CHECK (idempotency_key <> ''),
	CHECK (request_hash <> ''),
	CHECK (actor_id <> '')
)`,
	`CREATE INDEX idx_blackboard_v2_evidence_requests_managed_path
	ON blackboard_v2_evidence_requests (project_id, managed_internal_path)`,
	`CREATE INDEX idx_blackboard_v2_key_redirects_canonical
	ON blackboard_v2_key_redirects (project_id, canonical_key)`,
	`CREATE TRIGGER blackboard_v2_continuation_pins_no_update BEFORE UPDATE ON blackboard_v2_continuation_pins BEGIN SELECT RAISE(ABORT, 'Blackboard v2 Launch Pin is immutable'); END`,
	`CREATE TRIGGER blackboard_v2_continuation_pins_no_delete BEFORE DELETE ON blackboard_v2_continuation_pins BEGIN SELECT RAISE(ABORT, 'Blackboard v2 Launch Pin is immutable'); END`,
	`CREATE TRIGGER blackboard_v2_continuation_state_monotonic BEFORE UPDATE ON blackboard_v2_continuation_state WHEN NEW.continuation_id <> OLD.continuation_id OR NEW.last_acknowledged_revision < OLD.last_acknowledged_revision BEGIN SELECT RAISE(ABORT, 'Blackboard v2 acknowledged revision cannot move backwards'); END`,
	`CREATE INDEX idx_blackboard_v2_session_history_key
	ON blackboard_v2_session_record_history(session_id, key, version ASC)`,
	`CREATE INDEX idx_blackboard_v2_session_relationship_history_key
	ON blackboard_v2_session_relationship_history(session_id, from_key, relation, to_key, version ASC)`,
	`DROP TRIGGER trg_session_delete_continuations`,
	`CREATE TRIGGER trg_blackboard_v2_session_delete_continuations
		 AFTER DELETE ON sessions
		 BEGIN
		  DELETE FROM session_continuations WHERE session_id=OLD.id;
		 END`,
	`CREATE TRIGGER trg_blackboard_v2_session_continuation_pin_launch_immutable
		 BEFORE UPDATE OF launch_revision, launch_snapshot_json, launch_snapshot_sha256
		 ON blackboard_v2_session_continuation_pins
		 BEGIN
		  SELECT RAISE(ABORT, 'Session launch pin is immutable');
		 END`,
	`CREATE INDEX idx_blackboard_v2_operator_evidence_source_task
	ON blackboard_v2_operator_evidence_origins (source_task_id)`,
	`CREATE INDEX idx_blackboard_v2_operator_evidence_request_continuation
	ON blackboard_v2_operator_evidence_requests (source_continuation_id)`,
}

func openCanonicalV5StoreFixture(t *testing.T, path string) *DB {
	t.Helper()
	db, err := Open(path)
	if err != nil {
		t.Fatalf("open v5 fixture baseline: %v", err)
	}
	for index, statement := range canonicalV5LegacyBlackboardStatements {
		if _, err := db.Exec(statement); err != nil {
			_ = db.Close()
			t.Fatalf("apply v5 legacy statement %d: %v", index+1, err)
		}
	}
	if _, err := db.Exec(
		`UPDATE store_schema_state SET version=?, name=?, checksum=? WHERE id=1`,
		5, legacyBaselineSchemaName, canonicalV5Checksum,
	); err != nil {
		_ = db.Close()
		t.Fatalf("write v5 fixture marker: %v", err)
	}
	return db
}

func TestOpenMigratesCanonicalV5ToV6(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "canonical-v5.db")
	db := openCanonicalV5StoreFixture(t, path)

	if _, err := db.Exec(
		`INSERT INTO projects (id, name, description, kind, blackboard_protocol, scope_json, defaults_json, created_at, updated_at)
		 VALUES ('proj-1', 'Project 1', '', 'pentest', 'fgs', '{}', '{}', '2026-12-15T00:00:00Z', '2026-12-15T00:00:00Z')`,
	); err != nil {
		_ = db.Close()
		t.Fatalf("seed project: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO blackboard_v2_project_state (project_id, revision) VALUES ('proj-1', 7)`); err != nil {
		_ = db.Close()
		t.Fatalf("seed legacy project state: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO sessions (id, title, lifecycle, workdir, blackboard_mode, blackboard_protocol, created_at, updated_at, last_activity_at)
		 VALUES ('sess-1', 'Session 1', 'open', '/tmp/sess-1', 'working_graph', 'fgs', '2026-12-15T00:00:00Z', '2026-12-15T00:00:00Z', '2026-12-15T00:00:00Z')`,
	); err != nil {
		_ = db.Close()
		t.Fatalf("seed session: %v", err)
	}
	if _, err := db.Exec(
		`INSERT INTO session_continuations (id, session_id, number, runtime_profile_id, runtime_provider, runner, status, runtime_config_version_id, started_at, updated_at)
		 VALUES ('sc-1', 'sess-1', 1, 'prof-1', 'pi', 'sandbox', 'running', 'rc-1', '2026-12-15T00:00:00Z', '2026-12-15T00:00:00Z')`,
	); err != nil {
		_ = db.Close()
		t.Fatalf("seed session continuation: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v5 fixture: %v", err)
	}

	migrated, err := Open(path)
	if err != nil {
		t.Fatalf("open v5 store for migration: %v", err)
	}
	defer migrated.Close()

	var version int
	var name, checksum string
	if err := migrated.QueryRow(`SELECT version, name, checksum FROM store_schema_state WHERE id=1`).Scan(&version, &name, &checksum); err != nil {
		t.Fatalf("read migrated schema marker: %v", err)
	}
	if version != baselineSchemaVersion || name != baselineSchemaName || checksum != baselineSchemaChecksum() {
		t.Fatalf("migrated marker = (%d, %q, %q), want (%d, %q, %q)", version, name, checksum, baselineSchemaVersion, baselineSchemaName, baselineSchemaChecksum())
	}

	var legacyObjects int
	if err := migrated.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE lower(name) LIKE '%blackboard_v2%'`).Scan(&legacyObjects); err != nil {
		t.Fatalf("inspect sqlite_master for blackboard_v2: %v", err)
	}
	if legacyObjects != 0 {
		t.Fatalf("expected 0 blackboard_v2 schema objects after v5->v6 migration, got %d", legacyObjects)
	}

	var projName string
	if err := migrated.QueryRow(`SELECT name FROM projects WHERE id='proj-1'`).Scan(&projName); err != nil || projName != "Project 1" {
		t.Fatalf("project not preserved: name=%q err=%v", projName, err)
	}

	if _, err := migrated.Exec(`DELETE FROM sessions WHERE id='sess-1'`); err != nil {
		t.Fatalf("delete session: %v", err)
	}
	var remainingContinuations int
	if err := migrated.QueryRow(`SELECT COUNT(*) FROM session_continuations WHERE session_id='sess-1'`).Scan(&remainingContinuations); err != nil {
		t.Fatalf("count session continuations after delete: %v", err)
	}
	if remainingContinuations != 0 {
		t.Fatalf("trg_session_delete_continuations did not clean up session_continuations: got %d", remainingContinuations)
	}

	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	foundBackup := false
	for _, entry := range entries {
		if strings.Contains(entry.Name(), ".pre-canonical-v5-drop-blackboard-v2-") {
			foundBackup = true
			break
		}
	}
	if !foundBackup {
		t.Fatalf("expected pre-migration backup file in %s", dir)
	}
}
