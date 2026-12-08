package store

import "database/sql"

func ensureOrchestrationSchema(db *sql.DB) error {
	statements := []string{
		`CREATE TABLE IF NOT EXISTS orchestration_messages (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, task_id TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL DEFAULT '',
	type TEXT NOT NULL CHECK(type IN ('status','question','handoff','merge_ready','escalation','worker_done')),
	subject TEXT NOT NULL, body TEXT NOT NULL DEFAULT '', sender_kind TEXT NOT NULL, sender_actor_id TEXT NOT NULL DEFAULT '', sender_task_id TEXT NOT NULL DEFAULT '', sender_session_id TEXT NOT NULL DEFAULT '', sender_continuation_id TEXT NOT NULL DEFAULT '',
	recipient_kind TEXT NOT NULL CHECK(recipient_kind IN ('operator','task','session')), recipient_task_id TEXT NOT NULL DEFAULT '', recipient_session_id TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('unread','read','answered','closed')),
	in_reply_to TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, read_at TEXT NOT NULL DEFAULT '', answered_at TEXT NOT NULL DEFAULT ''
)`,
		`CREATE TABLE IF NOT EXISTS orchestration_gates (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, task_id TEXT NOT NULL DEFAULT '', session_id TEXT NOT NULL DEFAULT '', asset_id TEXT NOT NULL,
	action TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('pending','approved','rejected')),
	requested_by_kind TEXT NOT NULL, requested_by_actor_id TEXT NOT NULL DEFAULT '', requested_task_id TEXT NOT NULL DEFAULT '', requested_continuation_id TEXT NOT NULL DEFAULT '',
	decision_by_actor_id TEXT NOT NULL DEFAULT '', decision_note TEXT NOT NULL DEFAULT '', created_at TEXT NOT NULL, updated_at TEXT NOT NULL, decided_at TEXT NOT NULL DEFAULT ''
)`,
		`CREATE TABLE IF NOT EXISTS orchestration_attention_items (
	id TEXT PRIMARY KEY, project_id TEXT NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('gate_decision','message_reply')), source_id TEXT NOT NULL,
	title TEXT NOT NULL, summary TEXT NOT NULL DEFAULT '', status TEXT NOT NULL CHECK(status IN ('open','resolved','dismissed')),
	created_at TEXT NOT NULL, updated_at TEXT NOT NULL, resolved_at TEXT NOT NULL DEFAULT '', resolution TEXT NOT NULL DEFAULT '',
	UNIQUE(kind,source_id)
)`,
		`CREATE TABLE IF NOT EXISTS orchestration_project_revisions (
	project_id TEXT PRIMARY KEY, revision INTEGER NOT NULL CHECK(revision >= 0)
)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}
	for _, item := range []struct{ table, column, definition string }{
		{"orchestration_messages", "session_id", "session_id TEXT NOT NULL DEFAULT ''"},
		{"orchestration_messages", "recipient_session_id", "recipient_session_id TEXT NOT NULL DEFAULT ''"},
		{"orchestration_messages", "sender_session_id", "sender_session_id TEXT NOT NULL DEFAULT ''"},
		{"orchestration_gates", "session_id", "session_id TEXT NOT NULL DEFAULT ''"},
	} {
		if err := ensureTableColumn(db, item.table, item.column, item.definition); err != nil {
			return err
		}
	}
	for _, statement := range []string{
		`CREATE INDEX IF NOT EXISTS idx_orchestration_messages_project ON orchestration_messages(project_id,created_at DESC)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_gates_project ON orchestration_gates(project_id,status,created_at)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_gates_owner_asset ON orchestration_gates(task_id,session_id,asset_id,action,status)`,
		`CREATE INDEX IF NOT EXISTS idx_orchestration_attention_project ON orchestration_attention_items(project_id,status,created_at)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			return err
		}
	}
	return nil
}

func ensureTableColumn(db *sql.DB, table, column, definition string) error {
	rows, err := db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return err
	}
	found := false
	for rows.Next() {
		var cid int
		var name, kind string
		var notNull int
		var defaultValue any
		var pk int
		if err := rows.Scan(&cid, &name, &kind, &notNull, &defaultValue, &pk); err != nil {
			_ = rows.Close()
			return err
		}
		if name == column {
			found = true
		}
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return err
	}
	if err := rows.Close(); err != nil {
		return err
	}
	if found {
		return nil
	}
	_, err = db.Exec(`ALTER TABLE ` + table + ` ADD COLUMN ` + definition)
	return err
}
