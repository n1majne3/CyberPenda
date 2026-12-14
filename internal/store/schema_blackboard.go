package store

var baselineBlackboardStatements = []string{
	`CREATE TABLE blackboard_read_state (
 id INTEGER PRIMARY KEY CHECK(id=1),
 cursor_secret BLOB NOT NULL CHECK(length(cursor_secret)=32)
)`,
	`CREATE TABLE blackboard_continuation_grants (
 grant_id TEXT PRIMARY KEY,
 token_hash TEXT NOT NULL UNIQUE,
 project_id TEXT NOT NULL,
 task_id TEXT NOT NULL,
 continuation_id TEXT NOT NULL,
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
