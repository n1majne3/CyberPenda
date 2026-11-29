// Package finishreadiness projects every durable condition that can block
// operator-controlled Task Finish.
package finishreadiness

import (
	"context"
	"fmt"

	"pentest/internal/store"
	"pentest/internal/task"
)

const (
	BlockerPendingConclusions       = "pending_blackboard_conclusions"
	BlockerConclusionActionRequired = "blackboard_conclusion_action_required"
	BlockerOpenAttempts             = "open_attempts"
	BlockerReconciliation           = "continuation_reconciliation"
	BlockerUnfinishedExecutions     = "unfinished_executions"
)

type Blocker struct {
	Code    string   `json:"code"`
	Count   int      `json:"count"`
	Message string   `json:"message"`
	Links   []string `json:"links,omitempty"`
}

type Readiness struct {
	ReadyToFinish bool      `json:"ready_to_finish"`
	Blockers      []Blocker `json:"blockers"`
}

type NotReadyError struct{ Readiness Readiness }

func (err *NotReadyError) Error() string { return "Task is not ready to finish" }

type ExecutionCounter interface {
	CountUnfinishedForTask(ctx context.Context, taskID string) (int, error)
}

type Service struct {
	db               *store.DB
	tasks            *task.Service
	executionCounter ExecutionCounter
}

func NewService(db *store.DB, tasks *task.Service) *Service { return &Service{db: db, tasks: tasks} }

func (service *Service) SetExecutionCounter(counter ExecutionCounter) {
	service.executionCounter = counter
}

func (service *Service) Evaluate(ctx context.Context, projectID, taskID string) (Readiness, error) {
	found, err := service.tasks.Get(taskID)
	if err != nil {
		return Readiness{}, err
	}
	if found.ProjectID != projectID {
		return Readiness{}, task.ErrNotFound
	}
	blackboardDisabled := found.RunControls.BlackboardMode == task.BlackboardModeDisabled
	readiness := Readiness{Blockers: []Blocker{}}
	queries := []struct {
		code, message, link, query string
		args                       []any
		blackboardOnly             bool
	}{
		{"fgs_action_required", "FGS updates need repair or withdrawal.", "blackboard", `SELECT COUNT(*) FROM fgs_receipts WHERE owner_kind='task' AND owner_id=? AND json_extract(receipt_json,'$.state')='action_required' AND json_extract(payload_json,'$.resolves') IS NULL`, []any{taskID}, true},
		{BlockerPendingConclusions, "Blackboard conclusions are not settled.", "blackboard", `SELECT COUNT(*) FROM pending_blackboard_conclusions WHERE task_id=? AND state NOT IN ('clean','applied','action_required')`, []any{taskID}, true},
		{BlockerConclusionActionRequired, "A Blackboard conclusion needs operator action.", "blackboard", `SELECT COUNT(*) FROM pending_blackboard_conclusions WHERE task_id=? AND state='action_required'`, []any{taskID}, true},
		{BlockerOpenAttempts, "Task-owned Blackboard Attempts are still open.", "blackboard", `SELECT COUNT(*) FROM blackboard_v2_attempt_origins origins JOIN task_continuations continuations ON continuations.id=origins.continuation_id JOIN blackboard_v2_records records ON records.project_id=origins.project_id AND records.key=origins.key WHERE continuations.task_id=? AND records.type='attempt' AND json_extract(records.record_json,'$.status')='open' AND NOT EXISTS (SELECT 1 FROM challenge_attempts history WHERE history.project_id=records.project_id AND history.attempt_key=records.key)`, []any{taskID}, true},
	}
	for _, item := range queries {
		if blackboardDisabled && item.blackboardOnly {
			continue
		}
		var count int
		if err := service.db.QueryRowContext(ctx, item.query, item.args...).Scan(&count); err != nil {
			return Readiness{}, fmt.Errorf("evaluate Finish Readiness %s: %w", item.code, err)
		}
		if count > 0 {
			readiness.Blockers = append(readiness.Blockers, Blocker{Code: item.code, Count: count, Message: item.message, Links: []string{readinessLink(item.link, projectID, taskID)}})
		}
	}
	if service.executionCounter != nil {
		count, err := service.executionCounter.CountUnfinishedForTask(ctx, taskID)
		if err != nil {
			return Readiness{}, fmt.Errorf("evaluate Finish Readiness %s: %w", BlockerUnfinishedExecutions, err)
		}
		if count > 0 {
			readiness.Blockers = append(readiness.Blockers, Blocker{Code: BlockerUnfinishedExecutions, Count: count, Message: "Task-owned execution handles are unfinished.", Links: []string{readinessLink("continuation", projectID, taskID)}})
		}
	}
	continuation, err := service.tasks.LatestContinuation(taskID)
	if err != nil {
		return Readiness{}, err
	}
	if !blackboardDisabled && continuation != nil && continuation.EndedAt != nil && continuation.BlackboardReconciliationStatus != task.ReconciliationCompleted {
		readiness.Blockers = append(readiness.Blockers, Blocker{Code: BlockerReconciliation, Count: 1, Message: "The latest terminal Continuation is not reconciled.", Links: []string{readinessLink("continuation", projectID, taskID)}})
	}
	readiness.ReadyToFinish = len(readiness.Blockers) == 0
	return readiness, nil
}

func readinessLink(surface, projectID, taskID string) string {
	switch surface {
	case "continuation":
		return "/projects/" + projectID + "/tasks/" + taskID
	default:
		return "/projects/" + projectID + "/blackboard"
	}
}

func (service *Service) Require(ctx context.Context, projectID, taskID string) (Readiness, error) {
	readiness, err := service.Evaluate(ctx, projectID, taskID)
	if err != nil {
		return readiness, err
	}
	if !readiness.ReadyToFinish {
		return readiness, &NotReadyError{Readiness: readiness}
	}
	return readiness, nil
}
