package projectinterface

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"fmt"
	"time"

	"pentest/internal/owner"
	"pentest/internal/store"
)

const RuntimeProtocolVersion = 1

type Clock interface {
	Now() time.Time
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

type IDSource interface {
	NextID() string
}

type RandomIDSource struct{}

func (RandomIDSource) NextID() string { return newID() }

type TokenSource interface {
	NewToken() (plaintext string, err error)
}

type RandomTokenSource struct{}

func (RandomTokenSource) NewToken() (string, error) { return newToken() }

func newID() string {
	var buf [16]byte
	if _, err := rand.Read(buf[:]); err != nil {
		panic("crypto/rand: " + err.Error())
	}
	return hex.EncodeToString(buf[:])
}

func newToken() (string, error) {
	var buf [32]byte
	if _, err := rand.Read(buf[:]); err != nil {
		return "", err
	}
	return tokenEncoding.EncodeToString(buf[:]), nil
}

func hashToken(plaintext string) string {
	sum := sha256.Sum256([]byte(plaintext))
	return hex.EncodeToString(sum[:])
}

type GrantStatus string

const (
	GrantStatusOpen     GrantStatus = "open"
	GrantStatusFinished GrantStatus = "finished"
	GrantStatusRevoked  GrantStatus = "revoked"
	GrantStatusTerminal GrantStatus = "terminal"
)

func (s GrantStatus) IsWriteable() bool { return s == GrantStatusOpen }

func (s GrantStatus) IsReadable() bool { return s != GrantStatusRevoked }

type GrantAccess string

const (
	GrantAccessFull     GrantAccess = "full"
	GrantAccessReadOnly GrantAccess = "read_only"
)

type Grant struct {
	ID                     string         `json:"id"`
	Owner                  owner.Contract `json:"-"`
	ContinuationID         string         `json:"continuation_id"`
	RuntimeConfigVersionID string         `json:"runtime_config_version_id"`
	RuntimeProfileID       string         `json:"runtime_profile_id"`
	RuntimePluginID        string         `json:"runtime_plugin_id"`
	Runner                 string         `json:"runner"`
	Access                 GrantAccess    `json:"access"`
	ActorID                string         `json:"actor_id"`
	TokenHash              string         `json:"-"`
	IssuedAt               string         `json:"issued_at"`
	FinishedAt             string         `json:"finished_at,omitempty"`
	RevokedAt              string         `json:"revoked_at,omitempty"`
	TerminalAt             string         `json:"terminal_at,omitempty"`
}

func (g Grant) IsSession() bool { return g.Owner.IsSession() }

func (g Grant) Status() GrantStatus {
	switch {
	case g.RevokedAt != "":
		return GrantStatusRevoked
	case g.TerminalAt != "":
		return GrantStatusTerminal
	case g.FinishedAt != "":
		return GrantStatusFinished
	default:
		return GrantStatusOpen
	}
}

func (g Grant) AllowsWrite() bool {
	return g.Access == GrantAccessFull && g.Status().IsWriteable()
}

type IssueGrantRequest struct {
	ProjectID              string
	TaskID                 string
	ContinuationID         string
	RuntimeConfigVersionID string
	RuntimeProfileID       string
	RuntimePluginID        string
	Runner                 string
	Access                 GrantAccess
}

type IssueSessionGrantRequest struct {
	SessionID              string
	ContinuationID         string
	RuntimeConfigVersionID string
	RuntimeProfileID       string
	RuntimePluginID        string
	Runner                 string
	Access                 GrantAccess
}

type GrantStore struct {
	db     *store.DB
	clock  Clock
	ids    IDSource
	tokens TokenSource
}

func NewGrantStore(db *store.DB, clock Clock, ids IDSource, tokens TokenSource) *GrantStore {
	if clock == nil {
		clock = SystemClock{}
	}
	if ids == nil {
		ids = RandomIDSource{}
	}
	if tokens == nil {
		tokens = RandomTokenSource{}
	}
	return &GrantStore{db: db, clock: clock, ids: ids, tokens: tokens}
}

func (s *GrantStore) Issue(ctx context.Context, req IssueGrantRequest) (string, Grant, error) {
	if err := validateIssueRequest(req); err != nil {
		return "", Grant{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Grant{}, fmt.Errorf("begin grant issue transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	plaintext, grant, err := s.issueTx(ctx, tx, req)
	if err != nil {
		return "", Grant{}, err
	}
	if err := tx.Commit(); err != nil {
		return "", Grant{}, fmt.Errorf("commit grant issue: %w", err)
	}
	return plaintext, grant, nil
}

func (s *GrantStore) IssueSession(ctx context.Context, req IssueSessionGrantRequest) (string, Grant, error) {
	if err := validateSessionIssueRequest(req); err != nil {
		return "", Grant{}, err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", Grant{}, fmt.Errorf("begin Session grant issue transaction: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := validateSessionBoundRows(tx, req); err != nil {
		return "", Grant{}, err
	}
	plaintext, err := s.tokens.NewToken()
	if err != nil {
		return "", Grant{}, fmt.Errorf("generate Session grant token: %w", err)
	}
	access, err := normalizeGrantAccess(req.Access)
	if err != nil {
		return "", Grant{}, err
	}
	grant := Grant{
		ID: s.ids.NextID(), Owner: owner.NewSessionContract(req.SessionID, ""), ContinuationID: req.ContinuationID,
		RuntimeConfigVersionID: req.RuntimeConfigVersionID, RuntimeProfileID: req.RuntimeProfileID,
		RuntimePluginID: req.RuntimePluginID, Runner: req.Runner, Access: access,
		ActorID:   runtimeActorID(req.RuntimePluginID, req.ContinuationID),
		TokenHash: hashToken(plaintext), IssuedAt: s.clock.Now().UTC().Format(time.RFC3339Nano),
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO session_continuation_interface_grants
		(grant_id, token_hash, session_id, continuation_id, runtime_config_version_id,
		 runtime_profile_id, runtime_plugin_id, runner, actor_id, access_mode, issued_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		grant.ID, grant.TokenHash, grant.Owner.SessionID, grant.ContinuationID, grant.RuntimeConfigVersionID,
		grant.RuntimeProfileID, grant.RuntimePluginID, grant.Runner, grant.ActorID, grant.Access, grant.IssuedAt); err != nil {
		return "", Grant{}, fmt.Errorf("insert Session continuation grant: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return "", Grant{}, fmt.Errorf("commit Session grant issue: %w", err)
	}
	return plaintext, grant, nil
}

func (s *GrantStore) IssueInTx(ctx context.Context, tx *sql.Tx, req IssueGrantRequest) (string, Grant, error) {
	return s.issueTx(ctx, tx, req)
}

func (s *GrantStore) issueTx(ctx context.Context, tx *sql.Tx, req IssueGrantRequest) (string, Grant, error) {
	if err := validateIssueRequest(req); err != nil {
		return "", Grant{}, err
	}
	if err := validateBoundRows(tx, req); err != nil {
		return "", Grant{}, err
	}
	plaintext, err := s.tokens.NewToken()
	if err != nil {
		return "", Grant{}, fmt.Errorf("generate grant token: %w", err)
	}
	access, err := normalizeGrantAccess(req.Access)
	if err != nil {
		return "", Grant{}, err
	}
	grant := Grant{
		ID: s.ids.NextID(), Owner: owner.NewTaskContract(req.TaskID, req.ProjectID, ""),
		ContinuationID: req.ContinuationID, RuntimeConfigVersionID: req.RuntimeConfigVersionID,
		RuntimeProfileID: req.RuntimeProfileID, RuntimePluginID: req.RuntimePluginID,
		Runner: req.Runner, Access: access, ActorID: runtimeActorID(req.RuntimePluginID, req.ContinuationID),
		TokenHash: hashToken(plaintext), IssuedAt: s.clock.Now().UTC().Format(time.RFC3339Nano),
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO blackboard_continuation_grants
		 (grant_id, token_hash, project_id, task_id, continuation_id, runtime_config_version_id,
		  runtime_profile_id, runtime_plugin_id, runner, actor_id, access_mode, issued_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		grant.ID, grant.TokenHash, grant.Owner.ProjectID, grant.Owner.TaskID, grant.ContinuationID,
		grant.RuntimeConfigVersionID, grant.RuntimeProfileID, grant.RuntimePluginID,
		grant.Runner, grant.ActorID, grant.Access, grant.IssuedAt,
	); err != nil {
		return "", Grant{}, fmt.Errorf("insert continuation grant: %w", err)
	}
	return plaintext, grant, nil
}

var (
	ErrGrantNotFound        = ValidationError(ErrCodeGrantNotFound, "continuation grant is missing or invalid", "authorization")
	ErrGrantAlreadyFinished = ValidationError(ErrCodeContinuationClosed, "continuation grant is already finished", "authorization")
	ErrGrantAlreadyRevoked  = ValidationError(ErrCodeContinuationClosed, "continuation grant is already revoked", "authorization")
)
