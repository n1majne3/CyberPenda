package orchestration

import (
	"context"
	"errors"
	"testing"
	"time"
)

func alice() Actor { return Actor{Kind: "runtime", ActorID: "alice", TaskID: "task-a"} }
func bob() Actor   { return Actor{Kind: "runtime", ActorID: "bob", TaskID: "task-b"} }

func TestClaimObjectiveRefusesAnotherOwnerUntilExpiry(t *testing.T) {
	service, _, project, db := newTestService(t)
	ctx := context.Background()

	claim, err := service.ClaimObjective(ctx, project.ID, "objective:web", alice(), time.Minute)
	if err != nil {
		t.Fatalf("first claim: %v", err)
	}
	if claim.OwnerID != "alice" || claim.ObjectiveKey != "objective:web" {
		t.Fatalf("claim = %#v", claim)
	}

	if _, err := service.ClaimObjective(ctx, project.ID, "objective:web", bob(), time.Minute); !errors.Is(err, ErrClaimed) {
		t.Fatalf("racing claim error = %v, want ErrClaimed", err)
	}
	if _, err := service.RenewClaim(ctx, project.ID, "objective:web", bob(), time.Minute); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign renew error = %v, want ErrNotFound", err)
	}
	if err := service.ReleaseClaim(ctx, project.ID, "objective:web", bob()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("foreign release error = %v, want ErrNotFound", err)
	}

	expired := time.Now().Add(-time.Minute).UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`UPDATE orchestration_claims SET expires_at=? WHERE project_id=? AND objective_key=?`, expired, project.ID, "objective:web"); err != nil {
		t.Fatalf("expire claim: %v", err)
	}
	claim, err = service.ClaimObjective(ctx, project.ID, "objective:web", bob(), time.Minute)
	if err != nil || claim.OwnerID != "bob" {
		t.Fatalf("take over expired claim = %#v, %v", claim, err)
	}
}

func TestClaimObjectiveRenewsAndReleasesForOwner(t *testing.T) {
	service, _, project, _ := newTestService(t)
	ctx := context.Background()
	if _, err := service.ClaimObjective(ctx, project.ID, "objective:api", alice(), time.Minute); err != nil {
		t.Fatalf("claim: %v", err)
	}
	renewed, err := service.RenewClaim(ctx, project.ID, "objective:api", alice(), 10*time.Minute)
	if err != nil {
		t.Fatalf("renew: %v", err)
	}
	if renewed.ExpiresAt == "" {
		t.Fatalf("renewed claim = %#v", renewed)
	}
	claims, err := service.ListClaims(ctx, project.ID)
	if err != nil || len(claims) != 1 || claims[0].OwnerID != "alice" {
		t.Fatalf("claims = %#v, %v", claims, err)
	}
	if err := service.ReleaseClaim(ctx, project.ID, "objective:api", alice()); err != nil {
		t.Fatalf("release: %v", err)
	}
	if claims, err := service.ListClaims(ctx, project.ID); err != nil || len(claims) != 0 {
		t.Fatalf("claims after release = %#v, %v", claims, err)
	}
}

func TestClaimObjectiveRejectsInvalidInput(t *testing.T) {
	service, _, project, _ := newTestService(t)
	ctx := context.Background()
	if _, err := service.ClaimObjective(ctx, project.ID, "", alice(), time.Minute); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty objective error = %v", err)
	}
	if _, err := service.ClaimObjective(ctx, project.ID, "objective:web", Actor{}, time.Minute); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("empty actor error = %v", err)
	}
	if _, err := service.ClaimObjective(ctx, project.ID, "objective:web", alice(), MaxClaimTTL+time.Minute); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("oversized ttl error = %v", err)
	}
}
