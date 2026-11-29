package daemon

import (
	"context"
	"fmt"

	"pentest/internal/execution"
	"pentest/internal/session"
	"pentest/internal/task"
)

func (server *Server) stopRuntimeExecutions(ctx context.Context, ownerKind, ownerID string) ([]execution.CleanupReport, error) {
	if server.executions == nil {
		return nil, nil
	}
	reports, err := server.executions.StopOwner(ctx, ownerKind, ownerID)
	if err != nil {
		return nil, err
	}
	for _, report := range reports {
		payload := map[string]any{
			"phase":           "execution_cleanup",
			"continuation_id": report.ContinuationID,
			"cleanup_status":  report.Status,
			"cleanup_detail":  report.Detail,
			"active":          report.Active,
			"reaped":          report.Reaped,
			"orphaned":        report.Orphaned,
		}
		if ownerKind == execution.OwnerKindTask {
			_, _ = server.tasks.AppendEvent(ownerID, task.EventKindLifecycle, payload)
		} else {
			_, _ = server.sessions.AppendEvent(ownerID, session.EventKindLifecycle, payload)
		}
	}
	return reports, nil
}

func executionCleanupError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("execution cleanup failed: %w", err)
}
