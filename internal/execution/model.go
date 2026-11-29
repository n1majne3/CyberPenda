package execution

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"
)

const (
	StatusQueued    = "queued"
	StatusRunning   = "running"
	StatusCompleted = "completed"
	StatusCanceled  = "canceled"
	StatusTimedOut  = "timed_out"
	StatusOrphaned  = "orphaned"
)

const (
	CleanupNone               = ""
	CleanupProcessGroupReaped = "process_group_reaped"
	CleanupStartFailed        = "start_failed"
	CleanupUnconfirmed        = "unconfirmed"
)

const (
	OwnerKindTask    = "task"
	OwnerKindSession = "session"
)

const PreviewLimitBytes = 8 * 1024

type Record struct {
	ID                string `json:"id"`
	OwnerKind         string `json:"owner_kind"`
	OwnerID           string `json:"owner_id"`
	ContinuationID    string `json:"continuation_id"`
	Command           string `json:"command"`
	Cwd               string `json:"cwd"`
	Status            string `json:"status"`
	CreatedAt         string `json:"created_at"`
	StartedAt         string `json:"started_at,omitempty"`
	EndedAt           string `json:"ended_at,omitempty"`
	UpdatedAt         string `json:"updated_at"`
	ExitCode          *int   `json:"exit_code,omitempty"`
	ArtifactPath      string `json:"artifact_path"`
	Preview           string `json:"preview"`
	OutputBytes       int64  `json:"output_bytes"`
	OutputTruncated   bool   `json:"output_truncated"`
	CancelRequestedAt string `json:"cancel_requested_at,omitempty"`
	CancelNote        string `json:"cancel_note,omitempty"`
	CleanupStatus     string `json:"cleanup_status,omitempty"`
	CleanupDetail     string `json:"cleanup_detail,omitempty"`
	SupervisorPID     int    `json:"supervisor_pid,omitempty"`
	CommandPID        int    `json:"command_pid,omitempty"`
	TimeoutSeconds    int    `json:"timeout_seconds,omitempty"`
	IdempotencyKey    string `json:"idempotency_key,omitempty"`
}

type CreateInput struct {
	Command        string `json:"command"`
	Cwd            string `json:"cwd"`
	TimeoutSeconds int    `json:"timeout_seconds,omitempty"`
	IdempotencyKey string `json:"idempotency_key,omitempty"`
}

type EventInput struct {
	Type            string `json:"type"`
	Status          string `json:"status,omitempty"`
	ExitCode        *int   `json:"exit_code,omitempty"`
	ArtifactPath    string `json:"artifact_path,omitempty"`
	Preview         string `json:"preview,omitempty"`
	OutputBytes     int64  `json:"output_bytes,omitempty"`
	OutputTruncated bool   `json:"output_truncated,omitempty"`
	CleanupStatus   string `json:"cleanup_status,omitempty"`
	CleanupDetail   string `json:"cleanup_detail,omitempty"`
	SupervisorPID   int    `json:"supervisor_pid,omitempty"`
	CommandPID      int    `json:"command_pid,omitempty"`
}

type CleanupReport struct {
	OwnerKind      string `json:"owner_kind"`
	OwnerID        string `json:"owner_id"`
	ContinuationID string `json:"continuation_id,omitempty"`
	Sealed         bool   `json:"sealed"`
	Active         int    `json:"active"`
	Reaped         int    `json:"reaped"`
	Orphaned       int    `json:"orphaned"`
	Status         string `json:"status"`
	Detail         string `json:"detail,omitempty"`
}

func Terminal(status string) bool {
	switch status {
	case StatusCompleted, StatusCanceled, StatusTimedOut, StatusOrphaned:
		return true
	default:
		return false
	}
}

func Unfinished(status string) bool {
	return status == StatusQueued || status == StatusRunning || status == StatusOrphaned
}

func validStatus(status string) bool {
	switch status {
	case StatusQueued, StatusRunning, StatusCompleted, StatusCanceled, StatusTimedOut, StatusOrphaned:
		return true
	default:
		return false
	}
}

func validTerminalUpdate(status string) bool {
	switch status {
	case StatusCompleted, StatusCanceled, StatusTimedOut:
		return true
	default:
		return false
	}
}

func nowUTC() string { return time.Now().UTC().Format(time.RFC3339Nano) }

func newID() string {
	var buf [12]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	return "exec_" + hex.EncodeToString(buf[:])
}

func validateCreate(input CreateInput) error {
	if strings.TrimSpace(input.Command) == "" {
		return errInvalid("command is required")
	}
	if len(input.Command) > 128*1024 {
		return errInvalid("command exceeds byte limit")
	}
	if strings.TrimSpace(input.Cwd) == "" || !strings.HasPrefix(strings.TrimSpace(input.Cwd), "/") {
		return errInvalid("cwd must be an absolute sandbox path")
	}
	if input.TimeoutSeconds < 0 || input.TimeoutSeconds > 24*60*60 {
		return errInvalid("timeout_seconds is outside the supported range")
	}
	if len(input.IdempotencyKey) > 200 {
		return errInvalid("idempotency_key exceeds byte limit")
	}
	return nil
}

type validationError string

func (err validationError) Error() string { return string(err) }

func errInvalid(message string) error { return validationError(message) }

func IsValidation(err error) bool {
	_, ok := err.(validationError)
	return ok
}
