package orchestration

import (
	"context"
	"strings"
	"time"

	"pentest/internal/asset"
)

type GateInput struct {
	TaskID    string `json:"task_id"`
	SessionID string `json:"session_id"`
	AssetID   string `json:"asset_id"`
	Action    string `json:"action"`
	Reason    string `json:"reason"`
}
type MessageInput struct {
	TaskID             string `json:"task_id"`
	SessionID          string `json:"session_id"`
	Type               string `json:"type"`
	Subject            string `json:"subject"`
	Body               string `json:"body"`
	RecipientKind      string `json:"recipient_kind"`
	RecipientTaskID    string `json:"recipient_task_id"`
	RecipientSessionID string `json:"recipient_session_id"`
	InReplyTo          string `json:"in_reply_to"`
}

func (s *Service) assetScope(ctx context.Context, projectID, assetID string) (asset.Asset, string, error) {
	views, err := s.assets.List(ctx, projectID)
	if err != nil {
		return asset.Asset{}, "", err
	}
	for _, view := range views {
		if view.ID == assetID {
			return view.Asset, view.ScopeStatus, nil
		}
	}
	return asset.Asset{}, "", ErrNotFound
}

func runtimeOwnerConflict(actor Actor, taskID, sessionID string) bool {
	if actor.Kind != "runtime" {
		return false
	}
	if actor.TaskID != "" {
		return sessionID != "" || (taskID != "" && taskID != actor.TaskID)
	}
	if actor.SessionID != "" {
		return taskID != "" || (sessionID != "" && sessionID != actor.SessionID)
	}
	return true
}

func (s *Service) sessionProjectLinked(ctx context.Context, projectID, sessionID string) error {
	var count int
	if err := s.db.QueryRowContext(ctx, `SELECT (SELECT COUNT(*) FROM orchestration_messages WHERE project_id=? AND sender_kind='operator' AND (session_id=? OR recipient_session_id=? OR sender_session_id=?))+(SELECT COUNT(*) FROM orchestration_gates WHERE project_id=? AND session_id=? AND requested_by_kind='operator')`, projectID, sessionID, sessionID, sessionID, projectID, sessionID).Scan(&count); err != nil {
		return err
	}
	if count == 0 {
		return ErrConflict
	}
	return nil
}
func (s *Service) CreateGate(ctx context.Context, projectID string, input GateInput, actor Actor) (Gate, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	input.TaskID = clean(input.TaskID)
	input.SessionID = clean(input.SessionID)
	input.AssetID = clean(input.AssetID)
	input.Action = clean(input.Action)
	input.Reason = clean(input.Reason)
	if input.Action == "" {
		input.Action = "test"
	}
	if actor.Kind == "runtime" && input.TaskID == "" && input.SessionID == "" {
		input.TaskID = actor.TaskID
		input.SessionID = actor.SessionID
	}
	if input.AssetID == "" || (input.TaskID == "") == (input.SessionID == "") || runtimeOwnerConflict(actor, input.TaskID, input.SessionID) {
		return Gate{}, ErrInvalidInput
	}
	if err := s.project(ctx, projectID); err != nil {
		return Gate{}, err
	}
	if err := s.validateOwner(ctx, projectID, input.TaskID, input.SessionID); err != nil {
		return Gate{}, err
	}
	if actor.Kind == "runtime" && actor.SessionID != "" {
		if err := s.sessionProjectLinked(ctx, projectID, actor.SessionID); err != nil {
			return Gate{}, err
		}
	}
	_, scope, err := s.assetScope(ctx, projectID, input.AssetID)
	if err != nil {
		return Gate{}, err
	}
	if scope != asset.ScopeStatusInScope {
		return Gate{}, ErrOutOfScope
	}
	rows, err := s.db.QueryContext(ctx, `SELECT `+gateCols+` FROM orchestration_gates WHERE project_id=? AND task_id=? AND session_id=? AND asset_id=? AND action=? AND status IN ('pending','approved') ORDER BY created_at DESC LIMIT 1`, projectID, input.TaskID, input.SessionID, input.AssetID, input.Action)
	if err != nil {
		return Gate{}, err
	}
	existing, err := queryRows(rows, scanGate)
	if err != nil {
		return Gate{}, err
	}
	if len(existing) > 0 {
		return s.decorateGate(ctx, existing[0]), nil
	}
	if actor.Kind == "runtime" {
		if err := s.checkRuntimeAttentionCapacity(ctx, projectID, actor); err != nil {
			return Gate{}, err
		}
	}
	t := now()
	x := Gate{ID: newID(), ProjectID: projectID, TaskID: input.TaskID, SessionID: input.SessionID, AssetID: input.AssetID, Action: input.Action, Reason: input.Reason, Status: "pending", RequestedByKind: actor.Kind, RequestedByActorID: actor.ActorID, RequestedTaskID: actor.TaskID, RequestedContinuationID: actor.ContinuationID, CreatedAt: t, UpdatedAt: t}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO orchestration_gates (`+gateCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, x.ID, x.ProjectID, x.TaskID, x.SessionID, x.AssetID, x.Action, x.Reason, x.Status, x.RequestedByKind, x.RequestedByActorID, x.RequestedTaskID, x.RequestedContinuationID, x.DecisionByActorID, x.DecisionNote, x.CreatedAt, x.UpdatedAt, x.DecidedAt); err != nil {
		return x, err
	}
	if err = addAttentionTx(ctx, tx, projectID, "gate_decision", x.ID, "Asset gate: "+x.Action, x.Reason); err != nil {
		return x, err
	}
	if err = bumpRevisionTx(ctx, tx, projectID); err != nil {
		return x, err
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return s.decorateGate(ctx, x), nil
}
func (s *Service) decorateGate(ctx context.Context, x Gate) Gate {
	if a, scope, err := s.assetScope(ctx, x.ProjectID, x.AssetID); err == nil {
		x.AssetValue = a.Value
		x.AssetType = string(a.Type)
		x.ScopeStatus = scope
	}
	return x
}
func (s *Service) GetGate(ctx context.Context, projectID, id string) (Gate, error) {
	x, err := oneGate(ctx, s.db, id)
	if err != nil {
		return x, err
	}
	if x.ProjectID != projectID {
		return Gate{}, ErrNotFound
	}
	return s.decorateGate(ctx, x), nil
}
func (s *Service) ListGates(ctx context.Context, projectID string) ([]Gate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+gateCols+` FROM orchestration_gates WHERE project_id=? ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	gates, err := queryRows(rows, scanGate)
	for i := range gates {
		gates[i] = s.decorateGate(ctx, gates[i])
	}
	return gates, err
}

func (s *Service) DecideGate(ctx context.Context, projectID, id, decision, note string, actor Actor) (Gate, error) {
	if decision != "approved" && decision != "rejected" {
		return Gate{}, ErrInvalidInput
	}
	x, err := s.GetGate(ctx, projectID, id)
	if err != nil {
		return x, err
	}
	if x.Status != "pending" {
		return x, ErrConflict
	}
	if decision == "approved" && x.ScopeStatus != asset.ScopeStatusInScope {
		return x, ErrOutOfScope
	}
	t := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE orchestration_gates SET status=?,decision_by_actor_id=?,decision_note=?,decided_at=?,updated_at=? WHERE id=? AND status='pending'`, decision, actor.ActorID, clean(note), t, t, id)
	if err != nil {
		return x, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return x, err
	}
	if changed == 0 {
		return x, ErrConflict
	}
	if err = resolveAttentionTx(ctx, tx, "gate_decision", id, decision); err != nil {
		return x, err
	}
	if err = bumpRevisionTx(ctx, tx, projectID); err != nil {
		return x, err
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return s.GetGate(ctx, projectID, id)
}

func validMessageType(kind string) bool {
	switch kind {
	case "status", "question", "handoff", "merge_ready", "escalation", "worker_done":
		return true
	}
	return false
}
func attentionMessageType(kind string) bool {
	switch kind {
	case "question", "handoff", "merge_ready", "escalation":
		return true
	}
	return false
}
func validRecipientKind(kind string) bool {
	return kind == "operator" || kind == "task" || kind == "session"
}
func (s *Service) checkRuntimeMessageQuota(ctx context.Context, projectID string, actor Actor) error {
	ownerColumn := "sender_task_id"
	ownerID := actor.TaskID
	if ownerID == "" {
		ownerColumn = "sender_session_id"
		ownerID = actor.SessionID
	}
	var recent int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM orchestration_messages WHERE project_id=? AND sender_kind='runtime' AND created_at>=? AND `+ownerColumn+`=?`, projectID, time.Now().UTC().Add(-time.Hour).Format(time.RFC3339Nano), ownerID).Scan(&recent); err != nil {
		return err
	}
	if recent >= 20 {
		return ErrConflict
	}
	return nil
}
func (s *Service) checkRuntimeAttentionCapacity(ctx context.Context, projectID string, actor Actor) error {
	ownerID := actor.TaskID
	ownerColumn := "task_id"
	senderColumn := "sender_task_id"
	if ownerID == "" {
		ownerID = actor.SessionID
		ownerColumn = "session_id"
		senderColumn = "sender_session_id"
	}
	if ownerID == "" {
		return ErrInvalidInput
	}
	var open int
	query := `SELECT COUNT(*) FROM orchestration_attention_items a LEFT JOIN orchestration_gates g ON a.kind='gate_decision' AND a.source_id=g.id LEFT JOIN orchestration_messages m ON a.kind='message_reply' AND a.source_id=m.id WHERE a.project_id=? AND a.status='open' AND (g.` + ownerColumn + `=? OR m.` + ownerColumn + `=? OR m.` + senderColumn + `=?)`
	if err := s.db.QueryRowContext(ctx, query, projectID, ownerID, ownerID, ownerID).Scan(&open); err != nil {
		return err
	}
	if open >= 10 {
		return ErrConflict
	}
	return nil
}
func (s *Service) CreateMessage(ctx context.Context, projectID string, input MessageInput, actor Actor) (Message, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	input.TaskID = clean(input.TaskID)
	input.SessionID = clean(input.SessionID)
	input.Type = clean(input.Type)
	input.Subject = clean(input.Subject)
	input.Body = clean(input.Body)
	input.RecipientKind = clean(input.RecipientKind)
	input.RecipientTaskID = clean(input.RecipientTaskID)
	input.RecipientSessionID = clean(input.RecipientSessionID)
	if input.RecipientKind == "" {
		input.RecipientKind = "operator"
	}
	if !validMessageType(input.Type) || input.Subject == "" || !validRecipientKind(input.RecipientKind) || (input.TaskID != "" && input.SessionID != "") {
		return Message{}, ErrInvalidInput
	}
	if input.RecipientKind == "task" && input.RecipientTaskID == "" {
		return Message{}, ErrInvalidInput
	}
	if input.RecipientKind == "session" && input.RecipientSessionID == "" {
		return Message{}, ErrInvalidInput
	}
	if input.RecipientKind == "operator" {
		input.RecipientTaskID = ""
		input.RecipientSessionID = ""
	}
	if actor.Kind == "runtime" && input.TaskID == "" && input.SessionID == "" {
		input.TaskID = actor.TaskID
		input.SessionID = actor.SessionID
	}
	if input.TaskID != "" && input.SessionID != "" {
		return Message{}, ErrInvalidInput
	}
	if runtimeOwnerConflict(actor, input.TaskID, input.SessionID) {
		return Message{}, ErrConflict
	}
	if actor.Kind == "runtime" && input.RecipientKind != "operator" {
		return Message{}, ErrConflict
	}
	if err := s.project(ctx, projectID); err != nil {
		return Message{}, err
	}
	if err := s.validateOwner(ctx, projectID, input.TaskID, input.SessionID); err != nil {
		return Message{}, err
	}
	if actor.Kind == "runtime" && actor.SessionID != "" {
		if err := s.sessionProjectLinked(ctx, projectID, actor.SessionID); err != nil {
			return Message{}, err
		}
	}
	if input.RecipientKind != "operator" {
		taskID, sessionID := "", ""
		if input.RecipientKind == "task" {
			taskID = input.RecipientTaskID
		} else {
			sessionID = input.RecipientSessionID
		}
		if err := s.validateOwner(ctx, projectID, taskID, sessionID); err != nil {
			return Message{}, err
		}
	}
	if actor.Kind == "runtime" {
		if err := s.checkRuntimeMessageQuota(ctx, projectID, actor); err != nil {
			return Message{}, err
		}
	}
	if actor.Kind == "runtime" && input.RecipientKind == "operator" && attentionMessageType(input.Type) {
		if err := s.checkRuntimeAttentionCapacity(ctx, projectID, actor); err != nil {
			return Message{}, err
		}
	}
	t := now()
	x := Message{ID: newID(), ProjectID: projectID, TaskID: input.TaskID, SessionID: input.SessionID, Type: input.Type, Subject: input.Subject, Body: input.Body, SenderKind: actor.Kind, SenderActorID: actor.ActorID, SenderTaskID: actor.TaskID, SenderSessionID: actor.SessionID, SenderContinuationID: actor.ContinuationID, RecipientKind: input.RecipientKind, RecipientTaskID: input.RecipientTaskID, RecipientSessionID: input.RecipientSessionID, Status: "unread", InReplyTo: clean(input.InReplyTo), CreatedAt: t}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO orchestration_messages (`+messageCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, x.ID, x.ProjectID, x.TaskID, x.SessionID, x.Type, x.Subject, x.Body, x.SenderKind, x.SenderActorID, x.SenderTaskID, x.SenderSessionID, x.SenderContinuationID, x.RecipientKind, x.RecipientTaskID, x.RecipientSessionID, x.Status, x.InReplyTo, x.CreatedAt, x.ReadAt, x.AnsweredAt); err != nil {
		return x, err
	}
	if x.RecipientKind == "operator" && (x.InReplyTo == "" || x.SenderKind == "runtime") && attentionMessageType(x.Type) {
		if err = addAttentionTx(ctx, tx, projectID, "message_reply", x.ID, x.Subject, x.Body); err != nil {
			return x, err
		}
	}
	if err = bumpRevisionTx(ctx, tx, projectID); err != nil {
		return x, err
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return x, nil
}
func (s *Service) GetMessage(ctx context.Context, projectID, id string) (Message, error) {
	x, err := oneMessage(ctx, s.db, id)
	if err != nil {
		return x, err
	}
	if x.ProjectID != projectID {
		return Message{}, ErrNotFound
	}
	return x, nil
}
func (s *Service) ListMessages(ctx context.Context, projectID string) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+messageCols+` FROM orchestration_messages WHERE project_id=? ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	return queryRows(rows, scanMessage)
}
func (s *Service) ListMessagesForSession(ctx context.Context, projectID, sessionID string) ([]Message, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+messageCols+` FROM orchestration_messages WHERE project_id=? AND (session_id=? OR recipient_session_id=? OR sender_session_id=?) ORDER BY created_at DESC`, projectID, sessionID, sessionID, sessionID)
	if err != nil {
		return nil, err
	}
	return queryRows(rows, scanMessage)
}
func (s *Service) ListGatesForSession(ctx context.Context, projectID, sessionID string) ([]Gate, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+gateCols+` FROM orchestration_gates WHERE project_id=? AND session_id=? ORDER BY created_at DESC`, projectID, sessionID)
	if err != nil {
		return nil, err
	}
	gates, err := queryRows(rows, scanGate)
	for i := range gates {
		gates[i] = s.decorateGate(ctx, gates[i])
	}
	return gates, err
}
func (s *Service) ReadMessage(ctx context.Context, projectID, id string) (Message, error) {
	x, err := s.GetMessage(ctx, projectID, id)
	if err != nil {
		return x, err
	}
	if x.Status != "unread" {
		return x, nil
	}
	t := now()
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return x, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE orchestration_messages SET status='read',read_at=? WHERE id=? AND status='unread'`, t, id)
	if err != nil {
		return x, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return x, err
	}
	if changed != 0 {
		if err = bumpRevisionTx(ctx, tx, projectID); err != nil {
			return x, err
		}
	}
	if err = tx.Commit(); err != nil {
		return x, err
	}
	return s.GetMessage(ctx, projectID, id)
}
func (s *Service) ReplyMessage(ctx context.Context, projectID, id, body string, actor Actor) (Message, error) {
	s.writeMu.Lock()
	defer s.writeMu.Unlock()
	orig, err := s.GetMessage(ctx, projectID, id)
	if err != nil {
		return Message{}, err
	}
	if orig.Status == "answered" || orig.Status == "closed" {
		return Message{}, ErrConflict
	}
	if orig.RecipientKind == "operator" && attentionMessageType(orig.Type) && actor.Kind != "operator" {
		return Message{}, ErrConflict
	}
	if orig.RecipientKind == "task" && actor.Kind == "runtime" && orig.RecipientTaskID != actor.TaskID {
		return Message{}, ErrConflict
	}
	if orig.RecipientKind == "session" && actor.Kind == "runtime" && orig.RecipientSessionID != actor.SessionID {
		return Message{}, ErrConflict
	}
	if actor.Kind == "runtime" && orig.SenderKind == "runtime" {
		return Message{}, ErrConflict
	}
	if actor.Kind == "runtime" {
		if err := s.checkRuntimeMessageQuota(ctx, projectID, actor); err != nil {
			return Message{}, err
		}
	}
	if actor.Kind == "runtime" && attentionMessageType(orig.Type) {
		if err := s.checkRuntimeAttentionCapacity(ctx, projectID, actor); err != nil {
			return Message{}, err
		}
	}
	body = clean(body)
	if body == "" {
		return Message{}, ErrInvalidInput
	}
	recipientKind := "operator"
	recipientTask := ""
	recipientSession := ""
	if orig.SenderKind == "runtime" {
		if orig.SenderSessionID != "" {
			recipientKind = "session"
			recipientSession = orig.SenderSessionID
		} else {
			recipientKind = "task"
			recipientTask = orig.SenderTaskID
			if recipientTask == "" {
				return Message{}, ErrConflict
			}
		}
	}
	t := now()
	reply := Message{ID: newID(), ProjectID: projectID, TaskID: orig.TaskID, SessionID: orig.SessionID, Type: orig.Type, Subject: "Re: " + strings.TrimPrefix(orig.Subject, "Re: "), Body: body, SenderKind: actor.Kind, SenderActorID: actor.ActorID, SenderTaskID: actor.TaskID, SenderSessionID: actor.SessionID, SenderContinuationID: actor.ContinuationID, RecipientKind: recipientKind, RecipientTaskID: recipientTask, RecipientSessionID: recipientSession, Status: "unread", InReplyTo: orig.ID, CreatedAt: t}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return reply, err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, `INSERT INTO orchestration_messages (`+messageCols+`) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`, reply.ID, reply.ProjectID, reply.TaskID, reply.SessionID, reply.Type, reply.Subject, reply.Body, reply.SenderKind, reply.SenderActorID, reply.SenderTaskID, reply.SenderSessionID, reply.SenderContinuationID, reply.RecipientKind, reply.RecipientTaskID, reply.RecipientSessionID, reply.Status, reply.InReplyTo, reply.CreatedAt, reply.ReadAt, reply.AnsweredAt); err != nil {
		return reply, err
	}
	result, err := tx.ExecContext(ctx, `UPDATE orchestration_messages SET status='answered',answered_at=? WHERE id=? AND status<>'answered' AND status<>'closed'`, t, orig.ID)
	if err != nil {
		return reply, err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return reply, err
	}
	if changed == 0 {
		return reply, ErrConflict
	}
	if err = resolveAttentionTx(ctx, tx, "message_reply", orig.ID, "answered"); err != nil {
		return reply, err
	}
	if reply.RecipientKind == "operator" && actor.Kind == "runtime" && attentionMessageType(reply.Type) {
		if err = addAttentionTx(ctx, tx, projectID, "message_reply", reply.ID, reply.Subject, reply.Body); err != nil {
			return reply, err
		}
	}
	if err = bumpRevisionTx(ctx, tx, projectID); err != nil {
		return reply, err
	}
	if err = tx.Commit(); err != nil {
		return reply, err
	}
	return s.GetMessage(ctx, projectID, reply.ID)
}
