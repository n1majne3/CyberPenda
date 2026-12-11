package blackboardv2

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
)

// operatorAuthority is server-bound control data for authenticated operator
// Blackboard actions. It never enters a Runtime request or semantic record.
type operatorAuthority struct {
	actorID              string
	sourceTaskID         string
	sourceContinuationID string
}

type operatorAuthorityContextKey struct{}

func withOperatorAuthority(ctx context.Context, authority operatorAuthority) context.Context {
	return context.WithValue(ctx, operatorAuthorityContextKey{}, authority)
}

func operatorAuthorityFromContext(ctx context.Context) (operatorAuthority, bool) {
	authority, ok := ctx.Value(operatorAuthorityContextKey{}).(operatorAuthority)
	if !ok || strings.TrimSpace(authority.actorID) == "" {
		return operatorAuthority{}, false
	}
	return authority, true
}

func recordOperatorEvidenceOrigin(ctx context.Context, tx *sql.Tx, projectID, key string, version int, authority operatorAuthority, sourcePath, now string) error {
	if version < 1 {
		return fmt.Errorf("operator Evidence version is required")
	}
	if _, err := tx.ExecContext(ctx, `
		INSERT INTO blackboard_v2_operator_evidence_origins (
			project_id, key, version, actor_id, source_task_id,
			source_continuation_id, source_path, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		projectID, key, version, authority.actorID, authority.sourceTaskID,
		authority.sourceContinuationID, sourcePath, now,
	); err != nil {
		return fmt.Errorf("record operator Evidence trusted origin: %w", err)
	}
	return nil
}
