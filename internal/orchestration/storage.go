package orchestration

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"time"
)

func newID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	return hex.EncodeToString(b[:])
}
func now() string { return time.Now().UTC().Format(time.RFC3339Nano) }
func stringsJSON(values []string) string {
	if values == nil {
		values = []string{}
	}
	raw, _ := json.Marshal(values)
	return string(raw)
}
func parseStrings(raw string) []string {
	out := []string{}
	_ = json.Unmarshal([]byte(raw), &out)
	return out
}

type scanner interface{ Scan(...any) error }

func scanRun(row scanner) (Run, error) {
	var x Run
	err := row.Scan(&x.ID, &x.ProjectID, &x.Objective, &x.Status, &x.CreatedByKind, &x.CreatedByActorID, &x.CreatedTaskID, &x.CreatedContinuationID, &x.CreatedAt, &x.UpdatedAt, &x.CompletedAt)
	return x, err
}
func scanTask(row scanner) (Task, error) {
	var x Task
	var deps, assets string
	err := row.Scan(&x.ID, &x.ProjectID, &x.RunID, &x.Title, &x.Spec, &x.Status, &deps, &assets, &x.GateAction, &x.ResultSummary, &x.CreatedByKind, &x.CreatedByActorID, &x.CreatedTaskID, &x.CreatedContinuationID, &x.CreatedAt, &x.UpdatedAt, &x.CompletedAt)
	x.DependsOn = parseStrings(deps)
	x.AssetIDs = parseStrings(assets)
	return x, err
}
func scanDispatch(row scanner) (Dispatch, error) {
	var x Dispatch
	err := row.Scan(&x.ID, &x.ProjectID, &x.RunID, &x.TaskID, &x.TargetTaskID, &x.Status, &x.Note, &x.CreatedByKind, &x.CreatedByActorID, &x.CreatedTaskID, &x.CreatedContinuationID, &x.CreatedAt, &x.UpdatedAt, &x.StartedAt, &x.SettledAt)
	return x, err
}
func scanMessage(row scanner) (Message, error) {
	var x Message
	err := row.Scan(&x.ID, &x.ProjectID, &x.RunID, &x.TaskID, &x.DispatchID, &x.Type, &x.Subject, &x.Body, &x.SenderKind, &x.SenderActorID, &x.SenderTaskID, &x.SenderContinuationID, &x.RecipientKind, &x.RecipientTaskID, &x.Status, &x.InReplyTo, &x.CreatedAt, &x.ReadAt, &x.AnsweredAt)
	return x, err
}
func scanGate(row scanner) (Gate, error) {
	var x Gate
	err := row.Scan(&x.ID, &x.ProjectID, &x.RunID, &x.TaskID, &x.DispatchID, &x.AssetID, &x.Action, &x.Reason, &x.Status, &x.RequestedByKind, &x.RequestedByActorID, &x.RequestedTaskID, &x.RequestedContinuationID, &x.DecisionByActorID, &x.DecisionNote, &x.CreatedAt, &x.UpdatedAt, &x.DecidedAt)
	return x, err
}
func scanAttention(row scanner) (AttentionItem, error) {
	var x AttentionItem
	err := row.Scan(&x.ID, &x.ProjectID, &x.Kind, &x.SourceID, &x.Title, &x.Summary, &x.Status, &x.CreatedAt, &x.UpdatedAt, &x.ResolvedAt, &x.Resolution)
	return x, err
}

const runCols = `id,project_id,objective,status,created_by_kind,created_by_actor_id,created_task_id,created_continuation_id,created_at,updated_at,completed_at`
const taskCols = `id,project_id,run_id,title,spec,status,depends_on_json,asset_ids_json,gate_action,result_summary,created_by_kind,created_by_actor_id,created_task_id,created_continuation_id,created_at,updated_at,completed_at`
const dispatchCols = `id,project_id,run_id,task_id,target_task_id,status,note,created_by_kind,created_by_actor_id,created_task_id,created_continuation_id,created_at,updated_at,started_at,settled_at`
const messageCols = `id,project_id,run_id,task_id,dispatch_id,type,subject,body,sender_kind,sender_actor_id,sender_task_id,sender_continuation_id,recipient_kind,recipient_task_id,status,in_reply_to,created_at,read_at,answered_at`
const gateCols = `id,project_id,run_id,task_id,dispatch_id,asset_id,action,reason,status,requested_by_kind,requested_by_actor_id,requested_task_id,requested_continuation_id,decision_by_actor_id,decision_note,created_at,updated_at,decided_at`
const attentionCols = `id,project_id,kind,source_id,title,summary,status,created_at,updated_at,resolved_at,resolution`

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
}

func oneRun(ctx context.Context, q querier, id string) (Run, error) {
	x, err := scanRun(q.QueryRowContext(ctx, `SELECT `+runCols+` FROM orchestration_runs WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}
func oneTask(ctx context.Context, q querier, id string) (Task, error) {
	x, err := scanTask(q.QueryRowContext(ctx, `SELECT `+taskCols+` FROM orchestration_tasks WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}
func oneDispatch(ctx context.Context, q querier, id string) (Dispatch, error) {
	x, err := scanDispatch(q.QueryRowContext(ctx, `SELECT `+dispatchCols+` FROM orchestration_dispatches WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}
func oneMessage(ctx context.Context, q querier, id string) (Message, error) {
	x, err := scanMessage(q.QueryRowContext(ctx, `SELECT `+messageCols+` FROM orchestration_messages WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}
func oneGate(ctx context.Context, q querier, id string) (Gate, error) {
	x, err := scanGate(q.QueryRowContext(ctx, `SELECT `+gateCols+` FROM orchestration_gates WHERE id=?`, id))
	if errors.Is(err, sql.ErrNoRows) {
		err = ErrNotFound
	}
	return x, err
}

func queryRows[T any](rows *sql.Rows, scan func(scanner) (T, error)) ([]T, error) {
	defer rows.Close()
	out := []T{}
	for rows.Next() {
		x, err := scan(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
