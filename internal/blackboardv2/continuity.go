package blackboardv2

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"pentest/internal/projectinterface"
	"pentest/internal/store"
	"pentest/internal/task"
)

var ErrLaunchPinIntegrity = errors.New("Launch Blackboard Pin integrity check failed")

type ContinuityFailurePoint string

const (
	ContinuityFailureBeforeCommit                     ContinuityFailurePoint = "before_commit"
	ContinuityFailureBeforeWorkingSnapshotPublication ContinuityFailurePoint = "before_working_snapshot_publication"
	// ContinuityFailureAfterBindGrant runs after BindGrant succeeds and before
	// the launch transaction commits. Injectors use it to prove grant-bearing
	// projection rolls back atomically with durable Continuation state.
	ContinuityFailureAfterBindGrant ContinuityFailurePoint = "after_bind_grant"
)

type ContinuityFailureInjector func(ContinuityFailurePoint) error

type ContinuationLaunchRequest struct {
	ProjectID        string
	TaskID           string
	RuntimeProfileID string
	RuntimeProvider  string
	Runner           task.Runner
	GrantAccess      projectinterface.GrantAccess
	RuntimeConfig    map[string]any
	SteeringEventIDs []string
	// Native session metadata is durable provider identity for Resume. A stale
	// container identity is deliberately not part of an atomic replacement launch.
	NativeSessionID   string
	NativeSessionPath string
	// Precommit runs before the launch transaction with staged Snapshot
	// metadata only (no Continuation grant). Codex uses this for full
	// projection; Claude/Pi use it for grant-less layout projection.
	Precommit func(ContinuationLaunchProjection) error
	// BindGrant runs after the Continuation grant plaintext is available
	// (empty when grants are disabled), after the Working Snapshot is
	// published, and still before the launch transaction commits. Failure
	// aborts the launch: durable rows roll back and the prior Working
	// Snapshot is restored. Callers that write grant-bearing config must
	// scrub it before returning an error from BindGrant, or via UnbindGrant
	// when the service aborts after a successful BindGrant.
	BindGrant func(plaintextGrant string, continuation task.TaskContinuation) error
	// UnbindGrant is invoked when BindGrant returned nil but the launch still
	// aborts before success (failure injection or commit failure). Optional.
	UnbindGrant func()
}

type ContinuationLaunchProjection struct {
	Schema   string
	Revision int
}

type ContinuationLaunch struct {
	RuntimeConfig task.RuntimeConfigVersion
	Continuation  task.TaskContinuation
	// Token is the one-time opaque Continuation Interface capability bound to
	// this Project/Task/Continuation. Callers must treat it as a secret.
	Token    string
	Snapshot []byte
	Schema   string
	Revision int
}

type LaunchPin struct {
	Schema   string
	Revision int
	Bytes    []byte
}

type WorkingSnapshotState struct {
	LastAcknowledgedRevision int
	Bytes                    []byte
}

type ActiveSnapshot struct {
	ContinuationID  string
	TaskID          string
	RuntimeProvider string
	Runner          task.Runner
	Schema          string
	Revision        int
}

type ContinuityService struct {
	db                     *store.DB
	board                  *Service
	tasks                  *task.Service
	grants                 *projectinterface.GrantStore
	runtimeRoot            string
	fail                   ContinuityFailureInjector
	publishWorkingSnapshot func(string, string, []byte) error
}

func NewContinuityService(db *store.DB, board *Service, tasks *task.Service, runtimeRoot string) *ContinuityService {
	board.runtimeRoot = runtimeRoot
	return &ContinuityService{
		db: db, board: board, tasks: tasks, runtimeRoot: runtimeRoot,
		grants:                 projectinterface.NewGrantStore(db, projectinterface.SystemClock{}, projectinterface.RandomIDSource{}, projectinterface.RandomTokenSource{}),
		publishWorkingSnapshot: materializeWorkingSnapshot,
	}
}

func (s *ContinuityService) SetFailureInjector(injector ContinuityFailureInjector) {
	s.fail = injector
}

func (s *Service) AuthorizeContinuationBinding(ctx context.Context, projectID, taskID, continuationID string) error {
	if strings.TrimSpace(projectID) == "" || strings.TrimSpace(continuationID) == "" {
		return semanticError("authority_denied", "trusted Continuation identity is required", "", nil)
	}
	var boundTaskID string
	err := s.db.QueryRowContext(ctx, `
		SELECT continuation.task_id
		FROM task_continuations AS continuation
		JOIN tasks AS task ON task.id=continuation.task_id
		JOIN blackboard_v2_continuation_pins AS pin ON pin.continuation_id=continuation.id
		JOIN blackboard_v2_continuation_state AS state ON state.continuation_id=continuation.id
		WHERE continuation.id=? AND task.project_id=?`, continuationID, projectID,
	).Scan(&boundTaskID)
	if errors.Is(err, sql.ErrNoRows) {
		return semanticError("authority_denied", "trusted Continuation does not own this Project interface", "", nil)
	}
	if err != nil {
		return fmt.Errorf("authorize trusted Continuation binding: %w", err)
	}
	if taskID != "" && taskID != boundTaskID {
		return semanticError("authority_denied", "trusted Continuation does not own this Task interface", "", nil)
	}
	return nil
}
