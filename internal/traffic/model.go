// Package traffic owns durable HTTP exchange evidence, its local masking
// boundary, hard recording exclusions, and Project or Session recording policy.
package traffic

import (
	"errors"
	"time"
)

const (
	OwnerOperator = "operator"
	OwnerTask     = "task"
	OwnerSession  = "session"

	PolicyProject = "project"
	PolicySession = "session"

	DispositionRecorded = "recorded"
	DispositionExcluded = "excluded"
	DispositionDisabled = "disabled"

	ExclusionModelProvider = "model_provider"
	ExclusionWebSearch     = "web_search"
	ReasonPolicyDisabled   = "recording_disabled"

	DefaultMasker          = "default-local-redaction/v1"
	EvidenceArtifactType   = "http_traffic_exchange"
	EvidenceSnapshotSchema = "project-http-traffic-exchange/v1"
)

var (
	ErrInvalidInput    = errors.New("invalid HTTP traffic input")
	ErrNotFound        = errors.New("HTTP traffic exchange not found")
	ErrSessionNotFound = errors.New("session not found")
	ErrTrustedOrigin   = errors.New("HTTP traffic Trusted Origin is not proven")
	ErrAssetNotFound   = errors.New("Project Asset not found")
)

type Headers map[string][]string

type ExchangeInput struct {
	Method          string  `json:"method"`
	URL             string  `json:"url"`
	RequestHeaders  Headers `json:"request_headers,omitempty"`
	RequestBody     string  `json:"request_body,omitempty"`
	ResponseStatus  int     `json:"response_status,omitempty"`
	ResponseHeaders Headers `json:"response_headers,omitempty"`
	ResponseBody    string  `json:"response_body,omitempty"`
	StartedAt       string  `json:"started_at,omitempty"`
	DurationMS      int64   `json:"duration_ms,omitempty"`
	AssetID         string  `json:"asset_id,omitempty"`
	Error           string  `json:"error,omitempty"`
}

type Exchange struct {
	ID                    string    `json:"id"`
	ProjectID             string    `json:"project_id,omitempty"`
	OwnerKind             string    `json:"owner_kind"`
	TaskID                string    `json:"task_id,omitempty"`
	SessionID             string    `json:"session_id,omitempty"`
	ContinuationID        string    `json:"continuation_id,omitempty"`
	ActorID               string    `json:"actor_id,omitempty"`
	Method                string    `json:"method"`
	URL                   string    `json:"url"`
	Scheme                string    `json:"scheme"`
	Host                  string    `json:"host"`
	Port                  int       `json:"port,omitempty"`
	Path                  string    `json:"path"`
	Query                 string    `json:"query,omitempty"`
	RequestHeaders        Headers   `json:"request_headers"`
	RequestBody           string    `json:"request_body,omitempty"`
	RequestBodyTruncated  bool      `json:"request_body_truncated"`
	RequestBodyBytes      int64     `json:"request_body_bytes"`
	ResponseStatus        int       `json:"response_status,omitempty"`
	ResponseHeaders       Headers   `json:"response_headers"`
	ResponseBody          string    `json:"response_body,omitempty"`
	ResponseBodyTruncated bool      `json:"response_body_truncated"`
	ResponseBodyBytes     int64     `json:"response_body_bytes"`
	StartedAt             time.Time `json:"started_at"`
	DurationMS            int64     `json:"duration_ms"`
	AssetID               string    `json:"asset_id,omitempty"`
	Error                 string    `json:"error,omitempty"`
	MaskedFields          []string  `json:"masked_fields"`
	Masker                string    `json:"masker"`
	CreatedAt             time.Time `json:"created_at"`
}

type OriginKind string

const (
	OriginOperator OriginKind = "operator"
	OriginRuntime  OriginKind = "runtime"
)

type Origin struct {
	Kind           OriginKind
	ActorID        string
	TaskID         string
	SessionID      string
	ContinuationID string
}

type RecordResult struct {
	Disposition string    `json:"disposition"`
	Reason      string    `json:"reason,omitempty"`
	Exchange    *Exchange `json:"exchange,omitempty"`
}

type Policy struct {
	OwnerKind      string     `json:"owner_kind"`
	OwnerID        string     `json:"owner_id"`
	Enabled        bool       `json:"enabled"`
	Defaulted      bool       `json:"defaulted"`
	UpdatedByKind  string     `json:"updated_by_kind,omitempty"`
	UpdatedByActor string     `json:"updated_by_actor_id,omitempty"`
	UpdatedAt      *time.Time `json:"updated_at,omitempty"`
}

type ListFilter struct {
	Query           string
	Method          string
	OwnerKind       string
	AssetID         string
	Status          int
	StatusClass     int
	Limit           int
	BeforeCreatedAt string
	BeforeID        string
}

type EvidenceSnapshot struct {
	Schema                string   `json:"schema"`
	ExchangeID            string   `json:"exchange_id"`
	ProjectID             string   `json:"project_id,omitempty"`
	OwnerKind             string   `json:"owner_kind"`
	TaskID                string   `json:"task_id,omitempty"`
	SessionID             string   `json:"session_id,omitempty"`
	ContinuationID        string   `json:"continuation_id,omitempty"`
	ActorID               string   `json:"actor_id,omitempty"`
	Method                string   `json:"method"`
	URL                   string   `json:"url"`
	RequestHeaders        Headers  `json:"request_headers"`
	RequestBody           string   `json:"request_body,omitempty"`
	RequestBodyTruncated  bool     `json:"request_body_truncated"`
	ResponseStatus        int      `json:"response_status,omitempty"`
	ResponseHeaders       Headers  `json:"response_headers"`
	ResponseBody          string   `json:"response_body,omitempty"`
	ResponseBodyTruncated bool     `json:"response_body_truncated"`
	StartedAt             string   `json:"started_at"`
	DurationMS            int64    `json:"duration_ms"`
	AssetID               string   `json:"asset_id,omitempty"`
	Error                 string   `json:"error,omitempty"`
	MaskedFields          []string `json:"masked_fields"`
	Masker                string   `json:"masker"`
	RecordedAt            string   `json:"recorded_at"`
}
