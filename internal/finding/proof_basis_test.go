package finding_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"pentest/internal/finding"
	"pentest/internal/store"
)

func seedRuntimeOrigin(t *testing.T, db *store.DB, projectID string) finding.Origin {
	t.Helper()
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO tasks (id,project_id,goal,status,runner,runtime_profile_id,run_controls_json,scope_snapshot_json,created_at,updated_at)
		VALUES('task-1',?,?,?,?,?,?,?,?,?)`, projectID, "goal", "running", "pi", "profile-1", `{}`, `{}`, stamp, stamp); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO task_continuations (id,task_id,number,runtime_profile_id,runtime_provider,runner,status,started_at,updated_at)
		VALUES('cont-1','task-1',1,'profile-1','provider','pi','running',?,?)`, stamp, stamp); err != nil {
		t.Fatalf("insert continuation: %v", err)
	}
	return finding.Origin{Kind: finding.OriginRuntime, TaskID: "task-1", ContinuationID: "cont-1"}
}

func confirmedInput(basis finding.ProofBasis) finding.Input {
	return finding.Input{
		Title: "SQL injection in search", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh,
		Proof: "Boolean payload changed row count 20 to 0 in 3/3 runs", Impact: "Database read", Recommendation: "Use bound parameters",
		ProofBasis: basis,
	}
}

func TestConfirmedFindingRejectsStaticProofBasis(t *testing.T) {
	service, _, _, found, _ := newFindingService(t)
	_, err := service.Create(context.Background(), found.ID, confirmedInput(finding.ProofBasisStaticUnexecuted), finding.Origin{Kind: finding.OriginOperator})
	if !errors.Is(err, finding.ErrInvalidInput) || !strings.Contains(err.Error(), "proof_basis") {
		t.Fatalf("static confirmed Finding error = %v", err)
	}
	draft := confirmedInput(finding.ProofBasisStaticUnexecuted)
	draft.Status = finding.StatusOpen
	created, err := service.Create(context.Background(), found.ID, draft, finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatalf("static open Finding: %v", err)
	}
	status := finding.StatusConfirmed
	if _, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{Status: &status}, finding.Origin{Kind: finding.OriginOperator}); !errors.Is(err, finding.ErrInvalidInput) {
		t.Fatalf("confirming static Finding error = %v", err)
	}
	basis := finding.ProofBasisExecutedLab
	updated, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{Status: &status, ProofBasis: &basis}, finding.Origin{Kind: finding.OriginOperator})
	if err != nil || updated.ProofBasis != finding.ProofBasisExecutedLab {
		t.Fatalf("confirm with lab proof: %#v %v", updated, err)
	}
}

func TestRuntimeConfirmedFindingRequiresExecutedProofBasis(t *testing.T) {
	service, _, _, found, db := newFindingService(t)
	origin := seedRuntimeOrigin(t, db, found.ID)
	_, err := service.Create(context.Background(), found.ID, confirmedInput(""), origin)
	if !errors.Is(err, finding.ErrInvalidInput) || !strings.Contains(err.Error(), "executed_live") {
		t.Fatalf("runtime confirmed Finding without proof_basis error = %v", err)
	}
	input := confirmedInput(finding.ProofBasisExecutedLive)
	input.Counterevidence = "Parameterized endpoint /v2/search is not affected"
	created, err := service.Create(context.Background(), found.ID, input, origin)
	if err != nil {
		t.Fatalf("runtime confirmed Finding: %v", err)
	}
	got, err := service.Get(context.Background(), found.ID, created.ID)
	if err != nil || got.ProofBasis != finding.ProofBasisExecutedLive || got.Counterevidence != input.Counterevidence {
		t.Fatalf("stored proof basis: %#v %v", got, err)
	}
	if _, err := service.Create(context.Background(), found.ID, confirmedInput(""), finding.Origin{Kind: finding.OriginOperator}); err != nil {
		t.Fatalf("operator confirmed Finding without proof_basis: %v", err)
	}
}

func TestFindingRejectsUnknownProofBasis(t *testing.T) {
	service, _, _, found, _ := newFindingService(t)
	input := confirmedInput("observed")
	input.Status = finding.StatusDraft
	if _, err := service.Create(context.Background(), found.ID, input, finding.Origin{Kind: finding.OriginOperator}); !errors.Is(err, finding.ErrInvalidInput) {
		t.Fatalf("unknown proof basis error = %v", err)
	}
}

func TestRuntimeEditsKeepLegacyConfirmedFindingsWithoutProofBasis(t *testing.T) {
	service, _, _, found, db := newFindingService(t)
	origin := seedRuntimeOrigin(t, db, found.ID)
	created, err := service.Create(context.Background(), found.ID, confirmedInput(""), finding.Origin{Kind: finding.OriginOperator})
	if err != nil {
		t.Fatalf("operator confirmed Finding: %v", err)
	}
	summary := "Reimported scanner summary"
	if _, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{Summary: &summary}, origin); err != nil {
		t.Fatalf("runtime edit of unchanged confirmed Finding: %v", err)
	}
	proof := created.Proof
	if _, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{Proof: &proof}, origin); err != nil {
		t.Fatalf("runtime resend of unchanged proof: %v", err)
	}
	replaced := "Version banner matches a vulnerable release"
	if _, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{Proof: &replaced}, origin); !errors.Is(err, finding.ErrInvalidInput) {
		t.Fatalf("runtime proof replacement without proof_basis error = %v", err)
	}
	status := finding.StatusRetested
	if _, err := service.Update(context.Background(), found.ID, created.ID, finding.Patch{Status: &status}, origin); !errors.Is(err, finding.ErrInvalidInput) {
		t.Fatalf("runtime retest without proof_basis error = %v", err)
	}
}
