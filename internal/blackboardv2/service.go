// Package blackboardv2 owns the read-only Blackboard v2 compatibility service
// and operator-owned Evidence retention.
package blackboardv2

import (
	"encoding/json"
	"sync"

	"pentest/internal/store"
)

const (
	recordSchema      = "blackboard-record/v2"
	historySchema     = "semantic-history/v2"
	snapshotSchema    = "runtime-blackboard/v2"
	snapshotSemantics = "work is active; knowledge is current; history and details are available by key"
	workingPath       = ".pentest/blackboard.json"
)

type Service struct {
	db             *store.DB
	evidenceConfig EvidenceConfig
	runtimeRoot    string
	writeMu        sync.Mutex
	snapshotMu     sync.Mutex
}

func NewService(db *store.DB) *Service {
	return &Service{db: db}
}

func NewServiceWithEvidence(db *store.DB, config EvidenceConfig) *Service {
	return &Service{db: db, evidenceConfig: config, runtimeRoot: config.RuntimeRoot}
}

type Error struct {
	Code      string         `json:"code"`
	Message   string         `json:"message"`
	Path      string         `json:"path"`
	Retryable bool           `json:"retryable"`
	Details   map[string]any `json:"details"`
}

// MarshalJSON keeps every semantic error inside the closed v2 Error Envelope.
// Empty details remain an object rather than null so adapters expose one stable
// shape for actionable and non-actionable failures.
func (e Error) MarshalJSON() ([]byte, error) {
	type errorBody struct {
		Code      string         `json:"code"`
		Message   string         `json:"message"`
		Path      string         `json:"path"`
		Retryable bool           `json:"retryable"`
		Details   map[string]any `json:"details"`
	}
	details := e.Details
	if details == nil {
		details = map[string]any{}
	}
	return json.Marshal(errorBody{
		Code: e.Code, Message: e.Message, Path: e.Path, Retryable: e.Retryable, Details: details,
	})
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func semanticError(code, message, path string, details map[string]any) *Error {
	return &Error{Code: code, Message: message, Path: path, Details: details}
}
