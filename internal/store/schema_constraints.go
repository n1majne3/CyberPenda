package store

var baselineConstraintStatements = []string{
	`CREATE INDEX idx_blackboard_continuation_grants_continuation
	ON blackboard_continuation_grants (continuation_id)`,
	`CREATE INDEX idx_sessions_lifecycle_activity
	ON sessions(lifecycle, last_activity_at DESC, created_at DESC)`,
	`CREATE INDEX idx_session_events_session_seq
	ON session_events(session_id, seq ASC)`,
	`CREATE INDEX idx_session_events_permissions
	ON session_events(session_id, seq ASC)
	WHERE kind IN ('permission','lifecycle')`,
	`CREATE INDEX idx_session_events_session_kind_seq
	ON session_events(session_id, kind, seq ASC)`,
	`CREATE INDEX idx_session_runtime_configs_session_version
	ON session_runtime_config_versions(session_id, version ASC)`,
	`CREATE INDEX idx_session_continuations_session_number
	ON session_continuations(session_id, number DESC)`,
	`CREATE INDEX idx_session_continuations_active
	ON session_continuations(session_id, status)`,
	sessionDeleteContinuationsTriggerSQL,
	`CREATE INDEX idx_session_continuation_interface_grants_continuation
	ON session_continuation_interface_grants (continuation_id)`,
	`CREATE INDEX idx_tasks_project_activity
	ON tasks(project_id, deleted_at, updated_at DESC, created_at DESC)`,
	`CREATE INDEX idx_tasks_updated_at ON tasks(updated_at)`,
	`CREATE INDEX idx_challenge_attempts_task_status
	ON challenge_attempts (task_id, status, created_at)`,
	`CREATE INDEX idx_challenge_operations_recovery ON challenge_operations (state, updated_at)`,
	`CREATE INDEX scope_expansions_project_status_idx ON scope_expansions(project_id,status,created_at)`,
	`CREATE INDEX idx_accepted_steering_owner_queue
	ON accepted_steering(owner_kind, owner_id, queue_order ASC)`,
	`CREATE INDEX idx_accepted_steering_state
	ON accepted_steering(state ASC)`,
	`CREATE INDEX child_history_items_page ON child_history_items(owner_kind,owner_id,child_id,position)`,
	`CREATE INDEX child_history_items_event ON child_history_items(owner_kind,owner_id,child_id,first_seq,position)`,
	`CREATE INDEX child_history_changes_page ON child_history_changes(owner_kind,owner_id,child_id,cursor)`,
	`CREATE INDEX child_history_changes_item ON child_history_changes(owner_kind,owner_id,child_id,item_id,event_seq DESC,cursor DESC)`,
	`CREATE INDEX child_history_changes_detail ON child_history_changes(owner_kind,owner_id,child_id,item_id,cursor)`,
	`CREATE INDEX child_history_changes_owner_event ON child_history_changes(owner_kind,owner_id,event_seq)`,
	`CREATE INDEX child_history_changes_event ON child_history_changes(owner_kind,owner_id,child_id,event_seq,cursor)`,
}
