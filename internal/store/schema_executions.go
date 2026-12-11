package store

var baselineExecutionStatements = []string{
	`CREATE TABLE runtime_executions (
	id TEXT PRIMARY KEY,
	owner_kind TEXT NOT NULL CHECK (owner_kind IN ('task','session')),
	owner_id TEXT NOT NULL,
	continuation_id TEXT NOT NULL,
	command TEXT NOT NULL,
	cwd TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('queued','running','completed','canceled','timed_out','orphaned')),
	created_at TEXT NOT NULL,
	started_at TEXT NOT NULL DEFAULT '',
	ended_at TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	exit_code INTEGER,
	artifact_path TEXT NOT NULL,
	preview_text TEXT NOT NULL DEFAULT '',
	output_bytes INTEGER NOT NULL DEFAULT 0,
	output_truncated INTEGER NOT NULL DEFAULT 0,
	cancel_requested_at TEXT NOT NULL DEFAULT '',
	cancel_note TEXT NOT NULL DEFAULT '',
	cleanup_status TEXT NOT NULL DEFAULT '',
	cleanup_detail TEXT NOT NULL DEFAULT '',
	supervisor_pid INTEGER NOT NULL DEFAULT 0,
	command_pid INTEGER NOT NULL DEFAULT 0,
	timeout_seconds INTEGER NOT NULL DEFAULT 0,
	idempotency_key TEXT,
	UNIQUE (owner_kind, owner_id, continuation_id, idempotency_key)
)`,
	`CREATE TABLE runtime_execution_cleanups (
	owner_kind TEXT NOT NULL CHECK (owner_kind IN ('task','session')),
	owner_id TEXT NOT NULL,
	continuation_id TEXT NOT NULL,
	sealed_at TEXT NOT NULL,
	status TEXT NOT NULL,
	detail TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_kind, owner_id, continuation_id)
)`,
	`CREATE INDEX idx_runtime_executions_owner_status ON runtime_executions(owner_kind, owner_id, status)`,
	`CREATE INDEX idx_runtime_executions_continuation ON runtime_executions(continuation_id, status)`,
	`CREATE TABLE runtime_continuation_native_states (
	continuation_id TEXT PRIMARY KEY,
	owner_kind TEXT NOT NULL CHECK (owner_kind IN ('task','session')),
	owner_id TEXT NOT NULL,
	provider TEXT NOT NULL,
	state_json TEXT NOT NULL,
	captured_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
)`,
}
