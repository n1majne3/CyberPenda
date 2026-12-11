package store

var baselineSessionStatements = []string{
	`CREATE TABLE sessions (
	id TEXT PRIMARY KEY,
	title TEXT NOT NULL,
	lifecycle TEXT NOT NULL CHECK (lifecycle IN ('open', 'archived')),
	workdir TEXT NOT NULL UNIQUE,
	blackboard_mode TEXT NOT NULL DEFAULT 'disabled' CHECK (blackboard_mode IN ('interactive', 'working_graph', 'disabled')),
	blackboard_protocol TEXT NOT NULL DEFAULT 'legacy',
	no_progress_recovery_seconds INTEGER NOT NULL DEFAULT 0 CHECK (no_progress_recovery_seconds >= 0),
	container_cli TEXT NOT NULL DEFAULT '',
	sandbox_network TEXT NOT NULL DEFAULT '',
	sandbox_vpn_tun INTEGER NOT NULL DEFAULT 0 CHECK (sandbox_vpn_tun IN (0,1)),
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	last_activity_at TEXT NOT NULL
)`,
	`CREATE TABLE session_events (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	seq INTEGER NOT NULL,
	kind TEXT NOT NULL,
	payload_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	UNIQUE (session_id, seq)
)`,
	`CREATE TABLE session_runtime_config_versions (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	version INTEGER NOT NULL,
	runtime_profile_id TEXT NOT NULL,
	config_json TEXT NOT NULL DEFAULT '{}',
	created_at TEXT NOT NULL,
	UNIQUE (session_id, version)
)`,
	`CREATE TABLE session_continuations (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	number INTEGER NOT NULL,
	runtime_profile_id TEXT NOT NULL,
	runtime_provider TEXT NOT NULL,
	runner TEXT NOT NULL,
	status TEXT NOT NULL CHECK (status IN ('pending', 'running', 'completed', 'failed', 'stopped', 'interrupted')),
	container_id TEXT NOT NULL DEFAULT '',
	native_session_id TEXT NOT NULL DEFAULT '',
	native_session_path TEXT NOT NULL DEFAULT '',
	runtime_config_version_id TEXT NOT NULL,
	started_at TEXT NOT NULL,
	updated_at TEXT NOT NULL,
	ended_at TEXT NOT NULL DEFAULT '',
	UNIQUE (session_id, number)
)`,
	`CREATE TABLE session_continuation_interface_grants (
 grant_id TEXT PRIMARY KEY,
 token_hash TEXT NOT NULL UNIQUE,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 continuation_id TEXT NOT NULL REFERENCES session_continuations(id) ON DELETE CASCADE,
 runtime_config_version_id TEXT NOT NULL,
 runtime_profile_id TEXT NOT NULL,
 runtime_plugin_id TEXT NOT NULL,
 runner TEXT NOT NULL,
 actor_id TEXT NOT NULL,
 issued_at TEXT NOT NULL,
 finished_at TEXT NOT NULL DEFAULT '',
 revoked_at TEXT NOT NULL DEFAULT '',
 terminal_at TEXT NOT NULL DEFAULT '', access_mode TEXT NOT NULL DEFAULT 'full' CHECK (access_mode IN ('full', 'read_only')),
 CHECK (token_hash <> '')
)`,
}
