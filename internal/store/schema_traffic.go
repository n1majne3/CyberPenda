package store

import "database/sql"

func ensureTrafficSchema(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS traffic_exchanges (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL DEFAULT '',
	owner_kind TEXT NOT NULL CHECK (owner_kind IN ('operator','task','session')),
	task_id TEXT NOT NULL DEFAULT '',
	session_id TEXT NOT NULL DEFAULT '',
	continuation_id TEXT NOT NULL DEFAULT '',
	actor_id TEXT NOT NULL DEFAULT '',
	method TEXT NOT NULL,
	url TEXT NOT NULL,
	scheme TEXT NOT NULL,
	host TEXT NOT NULL,
	port INTEGER NOT NULL DEFAULT 0,
	path TEXT NOT NULL DEFAULT '',
	query TEXT NOT NULL DEFAULT '',
	request_headers_json TEXT NOT NULL DEFAULT '{}',
	request_body TEXT NOT NULL DEFAULT '',
	request_body_truncated INTEGER NOT NULL DEFAULT 0,
	request_body_bytes INTEGER NOT NULL DEFAULT 0,
	response_status INTEGER NOT NULL DEFAULT 0,
	response_headers_json TEXT NOT NULL DEFAULT '{}',
	response_body TEXT NOT NULL DEFAULT '',
	response_body_truncated INTEGER NOT NULL DEFAULT 0,
	response_body_bytes INTEGER NOT NULL DEFAULT 0,
	started_at TEXT NOT NULL,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	asset_id TEXT NOT NULL DEFAULT '',
	error TEXT NOT NULL DEFAULT '',
	masked_fields_json TEXT NOT NULL DEFAULT '[]',
	masker TEXT NOT NULL,
	created_at TEXT NOT NULL
)`,
		`CREATE INDEX IF NOT EXISTS idx_traffic_exchanges_project_created ON traffic_exchanges(project_id,created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_traffic_exchanges_session_created ON traffic_exchanges(session_id,created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_traffic_exchanges_project_host ON traffic_exchanges(project_id,host)`,
		`CREATE INDEX IF NOT EXISTS idx_traffic_exchanges_asset ON traffic_exchanges(project_id,asset_id)`,
		`CREATE TABLE IF NOT EXISTS traffic_excluded_provider_endpoints (
	host TEXT NOT NULL,
	port TEXT NOT NULL,
	path_prefix TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL,
	PRIMARY KEY (host,port,path_prefix)
)`,
		`CREATE TABLE IF NOT EXISTS traffic_recording_policies (
	owner_kind TEXT NOT NULL CHECK (owner_kind IN ('project','session')),
	owner_id TEXT NOT NULL,
	enabled INTEGER NOT NULL CHECK (enabled IN (0,1)),
	updated_by_kind TEXT NOT NULL DEFAULT '',
	updated_by_actor_id TEXT NOT NULL DEFAULT '',
	updated_at TEXT NOT NULL,
	PRIMARY KEY (owner_kind,owner_id)
)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}
