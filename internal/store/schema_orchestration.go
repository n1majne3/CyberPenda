package store

import "database/sql"

func ensureOrchestrationSchema(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS orchestration_runs (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, objective TEXT NOT NULL,
	status TEXT NOT NULL CHECK(status IN ('open','paused','completed','canceled')),
	created_by_kind TEXT NOT NULL, created_by_actor_id TEXT NOT NULL DEFAULT '', created_task_id TEXT NOT NULL DEFAULT '', created_continuation_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT NOT NULL DEFAULT ''
)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_runs_project ON orchestration_runs(project_id,updated_at DESC)`,
		`CREATE TABLE IF NOT EXISTS orchestration_tasks (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, run_id TEXT NOT NULL, title TEXT NOT NULL, spec TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL CHECK(status IN ('ready','in_progress','succeeded','failed','canceled')),
	depends_on_json TEXT NOT NULL DEFAULT '[]', asset_ids_json TEXT NOT NULL DEFAULT '[]', gate_action TEXT NOT NULL DEFAULT 'test',
	result_summary TEXT NOT NULL DEFAULT '', created_by_kind TEXT NOT NULL, created_by_actor_id TEXT NOT NULL DEFAULT '', created_task_id TEXT NOT NULL DEFAULT '', created_continuation_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT NOT NULL DEFAULT ''
)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_tasks_run ON orchestration_tasks(project_id,run_id,created_at)`,
		`CREATE TABLE IF NOT EXISTS orchestration_dispatches (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, run_id TEXT NOT NULL, task_id TEXT NOT NULL, target_task_id TEXT NOT NULL,
	status TEXT NOT NULL CHECK(status IN ('assigned','in_progress','succeeded','failed','canceled')), note TEXT NOT NULL DEFAULT '',
	created_by_kind TEXT NOT NULL, created_by_actor_id TEXT NOT NULL DEFAULT '', created_task_id TEXT NOT NULL DEFAULT '', created_continuation_id TEXT NOT NULL DEFAULT '',
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, started_at TEXT NOT NULL DEFAULT '', settled_at TEXT NOT NULL DEFAULT ''
)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_dispatches_project ON orchestration_dispatches(project_id,updated_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_dispatches_task ON orchestration_dispatches(task_id,created_at)`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_orchestration_dispatches_one_active ON orchestration_dispatches(task_id) WHERE status IN ('assigned','in_progress')`,
		`CREATE TABLE IF NOT EXISTS orchestration_messages (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, run_id TEXT NOT NULL DEFAULT '', task_id TEXT NOT NULL DEFAULT '', dispatch_id TEXT NOT NULL DEFAULT '',
	type TEXT NOT NULL CHECK(type IN ('status','question','handoff','dispatch','merge_ready','escalation','worker_done')),
	subject TEXT NOT NULL, body TEXT NOT NULL DEFAULT '', sender_kind TEXT NOT NULL, sender_actor_id TEXT NOT NULL DEFAULT '', sender_task_id TEXT NOT NULL DEFAULT '', sender_continuation_id TEXT NOT NULL DEFAULT '',
	recipient_kind TEXT NOT NULL CHECK(recipient_kind IN ('operator','task')), recipient_task_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('unread','read','answered','closed')),
	in_reply_to TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, read_at TEXT NOT NULL DEFAULT '', answered_at TEXT NOT NULL DEFAULT ''
)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_messages_project ON orchestration_messages(project_id,created_at DESC)`,
		`CREATE TABLE IF NOT EXISTS orchestration_gates (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, run_id TEXT NOT NULL DEFAULT '', task_id TEXT NOT NULL DEFAULT '', dispatch_id TEXT NOT NULL DEFAULT '', asset_id TEXT NOT NULL,
	action TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('pending','approved','rejected')),
	requested_by_kind TEXT NOT NULL, requested_by_actor_id TEXT NOT NULL DEFAULT '', requested_task_id TEXT NOT NULL DEFAULT '', requested_continuation_id TEXT NOT NULL DEFAULT '',
	decision_by_actor_id TEXT NOT NULL DEFAULT '', decision_note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, decided_at TEXT NOT NULL DEFAULT ''
)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_gates_project ON orchestration_gates(project_id,status,created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_gates_task_asset ON orchestration_gates(task_id,asset_id,action,status)`,
		`CREATE TABLE IF NOT EXISTS orchestration_attention_items (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('gate_decision','message_reply')), source_id TEXT NOT NULL,
	title TEXT NOT NULL, summary TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('open','resolved','dismissed')),
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, resolved_at TEXT NOT NULL DEFAULT '', resolution TEXT NOT NULL DEFAULT '',
	UNIQUE(kind,source_id)
)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_attention_project ON orchestration_attention_items(project_id,status,created_at)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}
