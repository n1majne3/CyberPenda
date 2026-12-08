package orchestration

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"
)

const (
	// DefaultClaimTTL is the lease a worker takes on one Objective.
	DefaultClaimTTL = 15 * time.Minute
	// MaxClaimTTL bounds a single claim so an abandoned worker cannot hold an
	// Objective indefinitely.
	MaxClaimTTL = 24 * time.Hour
)

// ErrClaimed reports that another owner holds an unexpired claim.
var ErrClaimed = errors.New("objective is already claimed")

// Claim is one time-bounded ownership record for an open Objective.
type Claim struct {
	ProjectID    string `json:"project_id"`
	ObjectiveKey string `json:"objective_key"`
	OwnerKind    string `json:"owner_kind"`
	OwnerID      string `json:"owner_id"`
	TaskID       string `json:"task_id,omitempty"`
	SessionID    string `json:"session_id,omitempty"`
	ClaimedAt    string `json:"claimed_at"`
	ExpiresAt    string `json:"expires_at"`
}

// ClaimObjective takes or renews the claim on one Objective. A claim held by
// another owner is refused until it expires; the same owner may renew. The
// primary key on (project, objective) makes the take-over atomic.
func (s *Service) ClaimObjective(ctx context.Context, projectID, objectiveKey string, actor Actor, ttl time.Duration) (Claim, error) {
	objectiveKey = clean(objectiveKey)
	if objectiveKey == "" || clean(actor.ActorID) == "" {
		return Claim{}, ErrInvalidInput
	}
	if actor.TaskID != "" && actor.SessionID != "" {
		return Claim{}, ErrInvalidInput
	}
	if ttl <= 0 {
		ttl = DefaultClaimTTL
	}
	if ttl > MaxClaimTTL {
		return Claim{}, ErrInvalidInput
	}
	if err := s.project(ctx, projectID); err != nil {
		return Claim{}, err
	}
	now := time.Now().UTC()
	claimedAt := now.Format(time.RFC3339Nano)
	expiresAt := now.Add(ttl).Format(time.RFC3339Nano)
	result, err := s.db.ExecContext(ctx, `
		INSERT INTO orchestration_claims (project_id,objective_key,owner_kind,owner_id,task_id,session_id,claimed_at,expires_at)
		VALUES (?,?,?,?,?,?,?,?)
		ON CONFLICT(project_id,objective_key) DO UPDATE SET
			owner_kind=excluded.owner_kind, owner_id=excluded.owner_id, task_id=excluded.task_id,
			session_id=excluded.session_id, claimed_at=excluded.claimed_at, expires_at=excluded.expires_at
		WHERE orchestration_claims.expires_at < ? OR orchestration_claims.owner_id = excluded.owner_id`,
		projectID, objectiveKey, clean(actor.Kind), actor.ActorID, actor.TaskID, actor.SessionID, claimedAt, expiresAt, claimedAt,
	)
	if err != nil {
		return Claim{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Claim{}, err
	}
	claim, err := s.GetClaim(ctx, projectID, objectiveKey)
	if err != nil {
		return Claim{}, err
	}
	if affected == 0 {
		return claim, ErrClaimed
	}
	return claim, nil
}

// RenewClaim extends a claim held by the actor.
func (s *Service) RenewClaim(ctx context.Context, projectID, objectiveKey string, actor Actor, ttl time.Duration) (Claim, error) {
	if ttl <= 0 {
		ttl = DefaultClaimTTL
	}
	if ttl > MaxClaimTTL {
		return Claim{}, ErrInvalidInput
	}
	now := time.Now().UTC()
	result, err := s.db.ExecContext(ctx, `
		UPDATE orchestration_claims SET expires_at=?
		WHERE project_id=? AND objective_key=? AND owner_id=? AND owner_kind=?`,
		now.Add(ttl).Format(time.RFC3339Nano), projectID, clean(objectiveKey), actor.ActorID, clean(actor.Kind),
	)
	if err != nil {
		return Claim{}, err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return Claim{}, err
	}
	if affected == 0 {
		return Claim{}, ErrNotFound
	}
	return s.GetClaim(ctx, projectID, objectiveKey)
}

// ReleaseClaim removes a claim held by the actor. Another owner's claim is not
// removable.
func (s *Service) ReleaseClaim(ctx context.Context, projectID, objectiveKey string, actor Actor) error {
	result, err := s.db.ExecContext(ctx, `
		DELETE FROM orchestration_claims
		WHERE project_id=? AND objective_key=? AND owner_id=? AND owner_kind=?`,
		projectID, clean(objectiveKey), actor.ActorID, clean(actor.Kind),
	)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return ErrNotFound
	}
	return nil
}

// ListClaims returns every claim of one Project, expired claims included, so a
// caller can show staleness.
func (s *Service) ListClaims(ctx context.Context, projectID string) ([]Claim, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT project_id,objective_key,owner_kind,owner_id,task_id,session_id,claimed_at,expires_at
		FROM orchestration_claims WHERE project_id=? ORDER BY objective_key ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	claims := make([]Claim, 0)
	for rows.Next() {
		var claim Claim
		if err := rows.Scan(&claim.ProjectID, &claim.ObjectiveKey, &claim.OwnerKind, &claim.OwnerID, &claim.TaskID, &claim.SessionID, &claim.ClaimedAt, &claim.ExpiresAt); err != nil {
			return nil, err
		}
		claims = append(claims, claim)
	}
	return claims, rows.Err()
}

// GetClaim returns one claim or ErrNotFound.
func (s *Service) GetClaim(ctx context.Context, projectID, objectiveKey string) (Claim, error) {
	var claim Claim
	err := s.db.QueryRowContext(ctx, `
		SELECT project_id,objective_key,owner_kind,owner_id,task_id,session_id,claimed_at,expires_at
		FROM orchestration_claims WHERE project_id=? AND objective_key=?`, projectID, clean(objectiveKey),
	).Scan(&claim.ProjectID, &claim.ObjectiveKey, &claim.OwnerKind, &claim.OwnerID, &claim.TaskID, &claim.SessionID, &claim.ClaimedAt, &claim.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return Claim{}, ErrNotFound
	}
	if err != nil {
		return Claim{}, fmt.Errorf("read Objective claim: %w", err)
	}
	return claim, nil
}
