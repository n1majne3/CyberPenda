package projectinterface

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

func (s *GrantStore) RebindContinuation(ctx context.Context, oldContinuationID, nextContinuationID string) error {
	oldContinuationID = strings.TrimSpace(oldContinuationID)
	nextContinuationID = strings.TrimSpace(nextContinuationID)
	if oldContinuationID == "" || nextContinuationID == "" {
		return fmt.Errorf("continuation rebind requires both Continuation identities")
	}
	if oldContinuationID == nextContinuationID {
		return fmt.Errorf("continuation rebind requires distinct Continuations")
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE blackboard_continuation_grants
		   SET continuation_id=?, actor_id='runtime:' || runtime_plugin_id || ':' || ?, terminal_at=''
		 WHERE continuation_id=? AND finished_at='' AND revoked_at=''`,
		nextContinuationID, nextContinuationID, oldContinuationID,
	); err != nil {
		return fmt.Errorf("rebind Continuation Interface grant: %w", err)
	}
	return nil
}

func (s *GrantStore) RebindSessionContinuation(ctx context.Context, sessionID, oldContinuationID, nextContinuationID string) error {
	sessionID = strings.TrimSpace(sessionID)
	oldContinuationID = strings.TrimSpace(oldContinuationID)
	nextContinuationID = strings.TrimSpace(nextContinuationID)
	if sessionID == "" || oldContinuationID == "" || nextContinuationID == "" || oldContinuationID == nextContinuationID {
		return fmt.Errorf("session continuation rebind requires Session and distinct Continuation identities")
	}
	if _, err := s.db.ExecContext(ctx, `
		UPDATE session_continuation_interface_grants
		   SET continuation_id=?, actor_id='runtime:' || runtime_plugin_id || ':' || ?, terminal_at=''
		 WHERE session_id=? AND continuation_id=? AND finished_at='' AND revoked_at=''`,
		nextContinuationID, nextContinuationID, sessionID, oldContinuationID,
	); err != nil {
		return fmt.Errorf("rebind Session Continuation Interface grant: %w", err)
	}
	return nil
}

func (s *GrantStore) AuthorizeContinuationBinding(ctx context.Context, projectID, taskID, continuationID string) error {
	projectID = strings.TrimSpace(projectID)
	taskID = strings.TrimSpace(taskID)
	continuationID = strings.TrimSpace(continuationID)
	if projectID == "" || continuationID == "" {
		return ErrGrantNotFound
	}
	var boundTaskID string
	err := s.db.QueryRowContext(ctx, `
		SELECT continuation.task_id
		FROM task_continuations AS continuation
		JOIN tasks AS task ON task.id=continuation.task_id
		WHERE continuation.id=? AND task.project_id=?`, continuationID, projectID,
	).Scan(&boundTaskID)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGrantNotFound
	}
	if err != nil {
		return fmt.Errorf("authorize trusted Continuation binding: %w", err)
	}
	if taskID != "" && taskID != boundTaskID {
		return ErrGrantNotFound
	}
	return nil
}

func (s *GrantStore) AuthorizeSessionContinuationBinding(ctx context.Context, sessionID, continuationID string) error {
	sessionID = strings.TrimSpace(sessionID)
	continuationID = strings.TrimSpace(continuationID)
	if sessionID == "" || continuationID == "" {
		return ErrGrantNotFound
	}
	var exists int
	err := s.db.QueryRowContext(ctx, `
		SELECT 1 FROM session_continuations WHERE id=? AND session_id=?`,
		continuationID, sessionID,
	).Scan(&exists)
	if errors.Is(err, sql.ErrNoRows) {
		return ErrGrantNotFound
	}
	if err != nil {
		return fmt.Errorf("authorize Session Continuation binding: %w", err)
	}
	return nil
}
