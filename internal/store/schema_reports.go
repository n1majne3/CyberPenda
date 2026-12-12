package store

var baselineReportStatements = []string{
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
