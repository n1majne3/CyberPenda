package blackboardv2_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/report"
	"pentest/internal/store"
	"pentest/internal/task"
)

const criticalCVSS40 = "CVSS:4.0/AV:N/AC:L/AT:N/PR:N/UI:N/VC:H/VI:H/VA:H/SC:H/SI:H/SA:H"

func TestFindingConfirmationAndPentestReportEndToEnd(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	alpha, err := projects.Create("Alpha External", "External assessment", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Alpha Project: %v", err)
	}

	service := blackboardv2.NewService(db)

	_, err = service.Apply(ctx, alpha.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "finding-report-seed",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "fact:confirmed-support", Type: "fact", Record: blackboardv2.FactRecord{Category: "authentication", Summary: "Authentication bypass was reproduced", Body: "Independent reproduction confirmed the bypass.", Confidence: "confirmed", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "fact:tentative-context", Type: "fact", Record: blackboardv2.FactRecord{Category: "reconnaissance", Summary: "A second endpoint may share the flaw", Confidence: "tentative", ScopeStatus: "unknown"}},
			{Op: "create", Key: "finding:login-sqli", Type: "finding", Record: blackboardv2.FindingRecord{Status: "unconfirmed", Title: "SQL injection in login", Target: "https://alpha.example/login", Description: "The login query accepts attacker-controlled SQL.", Proof: "A boolean payload bypassed authentication.", Impact: "An attacker can access arbitrary accounts.", Recommendation: "Use parameterized queries.", CVSSVersion: "4.0", CVSSVector: criticalCVSS40}},
			{Op: "create", Key: "finding:verbose-errors", Type: "finding", Record: blackboardv2.FindingRecord{Status: "unconfirmed", Title: "Verbose error disclosure", Target: "https://alpha.example/api", Description: "The API may disclose stack details."}},
			{Op: "transition", Key: "finding:login-sqli", Version: 1, Status: "confirmed"},
			{Op: "relate", From: "fact:confirmed-support", Relation: "supports", To: "finding:login-sqli", Reason: "Independent reproduction supports the Finding"},
			{Op: "relate", From: "fact:tentative-context", Relation: "contradicts", To: "finding:login-sqli", Reason: "The second endpoint did not reproduce"},
		},
	})
	if err != nil {
		t.Fatalf("create and confirm Finding with final-batch support: %v", err)
	}

	detail, err := service.ReadCurrent(ctx, alpha.ID, "finding:login-sqli")
	if err != nil {
		t.Fatalf("read confirmed Finding: %v", err)
	}
	if detail.Record.Status != "confirmed" || detail.Record.Severity != "critical" || detail.Record.CVSSPending {
		t.Fatalf("derived Finding state = %#v", detail.Record)
	}
	assertContractJSON(t, mustHarness(t), "currentDetail", detail)

	snapshot, err := service.RuntimeSnapshot(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("read Finding snapshot: %v", err)
	}
	assertContractJSON(t, mustHarness(t), "runtimeSnapshot", snapshot)
	if got := snapshot.Knowledge.Findings["finding:login-sqli"]; got.Status != "confirmed" || got.Severity != "critical" || got.CVSSPending {
		t.Fatalf("snapshot Finding = %#v", got)
	}

	projection, err := service.PentestReport(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("project Pentest report: %v", err)
	}
	if len(projection.ConfirmedFindings) != 1 || len(projection.UnconfirmedFindings) != 1 || len(projection.ConfirmedFacts) != 1 || len(projection.TentativeFacts) != 1 {
		t.Fatalf("report sections = %#v", projection)
	}
	if projection.ConfirmedFindings[0].Key != "finding:login-sqli" || projection.UnconfirmedFindings[0].Key != "finding:verbose-errors" {
		t.Fatalf("report Finding keys = %#v", projection)
	}
	if len(projection.ConfirmedFindings[0].SupportingFacts) != 1 || len(projection.ConfirmedFindings[0].Contradictions) != 1 {
		t.Fatalf("report Finding support = %#v", projection.ConfirmedFindings[0])
	}
	if projection.ConfirmedFacts[0].Key != "fact:confirmed-support" || projection.TentativeFacts[0].Key != "fact:tentative-context" {
		t.Fatalf("report Fact keys = %#v", projection)
	}
	if projection.ConfirmedFindings[0].SupportingFacts[0].Key != "fact:confirmed-support" ||
		projection.ConfirmedFindings[0].Contradictions[0].Key != "fact:tentative-context" {
		t.Fatalf("report Finding Fact keys = %#v", projection.ConfirmedFindings[0])
	}
	raw := string(mustJSON(t, projection))
	for _, forbidden := range []string{alpha.ID, "trusted_origin", "origin", "sha256", "source_hash", "managed_path", "task_id", "continuation_id", "history", "created_at", "updated_at", "revision"} {
		if strings.Contains(strings.ToLower(raw), strings.ToLower(forbidden)) {
			t.Fatalf("report leaked forbidden storage/execution content %q: %s", forbidden, raw)
		}
	}
	_, err = service.Apply(ctx, alpha.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "unrelated-report-revision",
		Changes: []blackboardv2.Change{{
			Op: "create", Key: "entity:report-unrelated", Type: "entity",
			Record: blackboardv2.EntityRecord{Status: "active", Kind: "host", Name: "unrelated.example", ScopeStatus: "in_scope"},
		}},
	})
	if err != nil {
		t.Fatalf("advance unrelated graph state: %v", err)
	}
	afterUnrelatedChange, err := service.PentestReport(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("project report after unrelated graph change: %v", err)
	}
	if afterRaw := string(mustJSON(t, afterUnrelatedChange)); afterRaw != raw {
		t.Fatalf("unrelated graph revision changed report content\nbefore=%s\nafter=%s", raw, afterRaw)
	}

	reportProjection, err := service.PentestReport(ctx, alpha.ID)
	if err != nil {
		t.Fatalf("project Pentest report for rendering: %v", err)
	}
	first := report.RenderV2Markdown(reportProjection)
	second := report.RenderV2Markdown(reportProjection)
	if first != second || !strings.Contains(first, "Confirmed Findings") || !strings.Contains(first, "Tentative Facts") || !strings.Contains(first, "Unconfirmed Findings") {
		t.Fatalf("report Markdown is not deterministic or clearly sectioned:\n%s", first)
	}
	if !strings.HasSuffix(first, "\n") || strings.HasSuffix(first, "\n\n") {
		t.Fatalf("report Markdown must end with exactly one LF:\n%q", first)
	}
	if strings.Contains(first, "_Generated:") || strings.Contains(first, alpha.ID) {
		t.Fatalf("report Markdown leaked time or project identity:\n%s", first)
	}
	if !strings.Contains(first, "Key:** finding:login") {
		t.Fatalf("report Markdown omitted Blackboard Key for navigation:\n%s", first)
	}
	if !strings.Contains(first, "fact:confirmed\\-support") || !strings.Contains(first, "fact:tentative\\-context") {
		t.Fatalf("report Markdown omitted Fact Blackboard Keys for navigation:\n%s", first)
	}

}

func TestFindingCanBeConfirmedByCurrentEvidenceAndNotByMissingEvidence(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	createdProject, err := projects.Create("Evidence Finding", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	tasks := task.NewService(db, projects)
	createdTask, err := tasks.Create(task.CreateRequest{ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "Confirm issue", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	continuation, err := tasks.CreateContinuation(createdTask.ID, "profile", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create Continuation: %v", err)
	}
	runtimeRoot := filepath.Join(root, "runtime")
	service := blackboardv2.NewServiceWithEvidence(db, blackboardv2.EvidenceConfig{RuntimeRoot: runtimeRoot, ArtifactRoot: runtimeRoot})
	_, err = service.ApplyForContinuation(ctx, createdProject.ID, continuation.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "evidence-finding-seed",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "objective:confirm", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Confirm the issue"}},
			{Op: "create", Key: "attempt:confirm", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Capture proof"}},
			{Op: "create", Key: "finding:evidence", Type: "finding", Record: blackboardv2.FindingRecord{Status: "unconfirmed", Title: "Evidence-backed issue", Target: "https://example.test", Proof: "Captured exchange", Impact: "Sensitive access", Recommendation: "Restrict access", CVSSVersion: "4.0", CVSSVector: criticalCVSS40}},
			{Op: "relate", From: "attempt:confirm", Relation: "tests", To: "finding:evidence"},
		},
	})
	if err != nil {
		t.Fatalf("seed Evidence Finding: %v", err)
	}
	workdir := filepath.Join(runtimeRoot, createdTask.ID, "workdir")
	if err := os.MkdirAll(workdir, 0o700); err != nil {
		t.Fatalf("create workdir: %v", err)
	}
	if err := os.WriteFile(filepath.Join(workdir, "proof.txt"), []byte("proof\n"), 0o600); err != nil {
		t.Fatalf("write proof: %v", err)
	}
	seedHistoricalEvidence(t, db, createdProject.ID, runtimeRoot, "evidence:finding", "proof.txt", []byte("proof\n"), "http_exchange", "Captured proof", blackboardv2.EvidenceLink{"evidences", "finding:evidence"})
	_, err = service.ApplyForContinuation(ctx, createdProject.ID, continuation.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "confirm-with-evidence",
		Changes: []blackboardv2.Change{{Op: "transition", Key: "finding:evidence", Version: 1, Status: "confirmed"}},
	})
	if err != nil {
		t.Fatalf("confirm Finding with Evidence: %v", err)
	}
	projection, err := service.PentestReport(ctx, createdProject.ID)
	if err != nil {
		t.Fatalf("report Evidence-backed Finding: %v", err)
	}
	if len(projection.ConfirmedFindings) != 1 || len(projection.ConfirmedFindings[0].Evidence) != 1 ||
		projection.ConfirmedFindings[0].Evidence[0].Summary != "Captured proof" ||
		projection.ConfirmedFindings[0].Evidence[0].Key != "evidence:finding" {
		t.Fatalf("report Evidence projection = %#v", projection.ConfirmedFindings)
	}
	reportJSON := string(mustJSON(t, projection))
	for _, forbidden := range []string{"proof.txt", "managed_path", "source_path", "sha256", "size", createdTask.ID, continuation.ID} {
		if strings.Contains(reportJSON, forbidden) {
			t.Fatalf("Evidence report leaked %q: %s", forbidden, reportJSON)
		}
	}
}
