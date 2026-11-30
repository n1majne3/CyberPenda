package orchestration

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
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

type scanner interface{ Scan(...any) error }

func scanMessage(row scanner) (Message, error) {
	var x Message
	err := row.Scan(&x.ID, &x.ProjectID, &x.TaskID, &x.SessionID, &x.Type, &x.Subject, &x.Body, &x.SenderKind, &x.SenderActorID, &x.SenderTaskID, &x.SenderSessionID, &x.SenderContinuationID, &x.RecipientKind, &x.RecipientTaskID, &x.RecipientSessionID, &x.Status, &x.InReplyTo, &x.CreatedAt, &x.ReadAt, &x.AnsweredAt)
	return x, err
}
func scanGate(row scanner) (Gate, error) {
	var x Gate
	err := row.Scan(&x.ID, &x.ProjectID, &x.TaskID, &x.SessionID, &x.AssetID, &x.Action, &x.Reason, &x.Status, &x.RequestedByKind, &x.RequestedByActorID, &x.RequestedTaskID, &x.RequestedContinuationID, &x.DecisionByActorID, &x.DecisionNote, &x.CreatedAt, &x.UpdatedAt, &x.DecidedAt)
	return x, err
}
func scanAttention(row scanner) (AttentionItem, error) {
	var x AttentionItem
	err := row.Scan(&x.ID, &x.ProjectID, &x.Kind, &x.SourceID, &x.Title, &x.Summary, &x.Status, &x.CreatedAt, &x.UpdatedAt, &x.ResolvedAt, &x.Resolution)
	return x, err
}

const messageCols = `id,project_id,task_id,session_id,type,subject,body,sender_kind,sender_actor_id,sender_task_id,sender_session_id,sender_continuation_id,recipient_kind,recipient_task_id,recipient_session_id,status,in_reply_to,created_at,read_at,answered_at`
const gateCols = `id,project_id,task_id,session_id,asset_id,action,reason,status,requested_by_kind,requested_by_actor_id,requested_task_id,requested_continuation_id,decision_by_actor_id,decision_note,created_at,updated_at,decided_at`
const attentionCols = `id,project_id,kind,source_id,title,summary,status,created_at,updated_at,resolved_at,resolution`

type querier interface {
	QueryContext(context.Context, string, ...any) (*sql.Rows, error)
	QueryRowContext(context.Context, string, ...any) *sql.Row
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
