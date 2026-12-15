package store

import (
	"database/sql"
	"fmt"
)

const sessionDeleteContinuationsTriggerSQL = `CREATE TRIGGER trg_session_delete_continuations
		 AFTER DELETE ON sessions
		 BEGIN
		  DELETE FROM session_continuations WHERE session_id=OLD.id;
		 END`

var retiredBlackboardV2Tables = []string{
	"blackboard_v2_continuation_state",
	"blackboard_v2_continuation_pins",
	"blackboard_v2_evidence_requests",
	"blackboard_v2_evidence_payloads",
	"blackboard_v2_operator_evidence_origins",
	"blackboard_v2_operator_evidence_requests",
	"blackboard_v2_key_redirects",
	"blackboard_v2_idempotency_receipts",
	"blackboard_v2_relationship_history",
	"blackboard_v2_relationships",
	"blackboard_v2_record_history",
	"blackboard_v2_records",
	"blackboard_v2_project_state",
	"blackboard_v2_session_continuation_pins",
	"blackboard_v2_session_relationship_history",
	"blackboard_v2_session_relationships",
	"blackboard_v2_session_snapshots",
	"blackboard_v2_session_record_history",
	"blackboard_v2_session_records",
	"blackboard_v2_session_state",
}

func migrateCanonicalV5ToV6(tx *sql.Tx) error {
	for _, table := range retiredBlackboardV2Tables {
		if _, err := tx.Exec(`DROP TABLE IF EXISTS ` + table); err != nil {
			return fmt.Errorf("drop retired table %s: %w", table, err)
		}
	}
	if _, err := tx.Exec(`DROP TRIGGER IF EXISTS trg_blackboard_v2_session_delete_continuations`); err != nil {
		return fmt.Errorf("drop legacy session continuation delete trigger: %w", err)
	}
	if _, err := tx.Exec(sessionDeleteContinuationsTriggerSQL); err != nil {
		return fmt.Errorf("create session continuation delete trigger: %w", err)
	}
	return nil
}
