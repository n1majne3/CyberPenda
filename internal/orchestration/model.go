package orchestration

import "errors"

type Actor struct {
	Kind           string `json:"kind"`
	ActorID        string `json:"actor_id"`
	TaskID         string `json:"task_id,omitempty"`
	SessionID      string `json:"session_id,omitempty"`
	ContinuationID string `json:"continuation_id,omitempty"`
}

type Message struct {
	ID                   string `json:"id"`
	ProjectID            string `json:"project_id"`
	TaskID               string `json:"task_id,omitempty"`
	SessionID            string `json:"session_id,omitempty"`
	Type                 string `json:"type"`
	Subject              string `json:"subject"`
	Body                 string `json:"body"`
	SenderKind           string `json:"sender_kind"`
	SenderActorID        string `json:"sender_actor_id"`
	SenderTaskID         string `json:"sender_task_id,omitempty"`
	SenderSessionID      string `json:"sender_session_id,omitempty"`
	SenderContinuationID string `json:"sender_continuation_id,omitempty"`
	RecipientKind        string `json:"recipient_kind"`
	RecipientTaskID      string `json:"recipient_task_id,omitempty"`
	RecipientSessionID   string `json:"recipient_session_id,omitempty"`
	Status               string `json:"status"`
	InReplyTo            string `json:"in_reply_to,omitempty"`
	CreatedAt            string `json:"created_at"`
	ReadAt               string `json:"read_at,omitempty"`
	AnsweredAt           string `json:"answered_at,omitempty"`
}

type Gate struct {
	ID                      string `json:"id"`
	ProjectID               string `json:"project_id"`
	TaskID                  string `json:"task_id,omitempty"`
	SessionID               string `json:"session_id,omitempty"`
	AssetID                 string `json:"asset_id"`
	Action                  string `json:"action"`
	Reason                  string `json:"reason"`
	Status                  string `json:"status"`
	RequestedByKind         string `json:"requested_by_kind"`
	RequestedByActorID      string `json:"requested_by_actor_id"`
	RequestedTaskID         string `json:"requested_task_id,omitempty"`
	RequestedContinuationID string `json:"requested_continuation_id,omitempty"`
	DecisionByActorID       string `json:"decision_by_actor_id,omitempty"`
	DecisionNote            string `json:"decision_note,omitempty"`
	CreatedAt               string `json:"created_at"`
	UpdatedAt               string `json:"updated_at"`
	DecidedAt               string `json:"decided_at,omitempty"`
	AssetValue              string `json:"asset_value,omitempty"`
	AssetType               string `json:"asset_type,omitempty"`
	ScopeStatus             string `json:"scope_status,omitempty"`
}

type AttentionItem struct {
	ID         string   `json:"id"`
	ProjectID  string   `json:"project_id"`
	Kind       string   `json:"kind"`
	SourceID   string   `json:"source_id"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Status     string   `json:"status"`
	CreatedAt  string   `json:"created_at"`
	UpdatedAt  string   `json:"updated_at"`
	ResolvedAt string   `json:"resolved_at,omitempty"`
	Resolution string   `json:"resolution,omitempty"`
	Gate       *Gate    `json:"gate,omitempty"`
	Message    *Message `json:"message,omitempty"`
}

var (
	ErrInvalidInput = errors.New("invalid orchestration input")
	ErrNotFound     = errors.New("orchestration record not found")
	ErrConflict     = errors.New("orchestration state conflict")
	ErrOutOfScope   = errors.New("asset gate cannot authorize an out-of-scope asset")
)
