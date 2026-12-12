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

func TestCTFSolutionProjectionDerivesSolvedStateAndOmitsAuditSurfaces(t *testing.T) {
	ctx := context.Background()
	db, err := store.Open(filepath.Join(t.TempDir(), "ctf-report.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	createdProject, err := project.NewService(db).CreateWithKind("Flag CTF", "Recover the flag", project.KindCTFChallenge, project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create CTF Project: %v", err)
	}
	service := blackboardv2.NewService(db)

	_, err = service.Apply(ctx, createdProject.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "ctf-report-seed",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "fact:confirmed-clue", Type: "fact", Record: blackboardv2.FactRecord{Category: "challenge", Summary: "Parser accepts reversed hex", Body: "Confirmed behavior", Confidence: "confirmed", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "fact:tentative-clue", Type: "fact", Record: blackboardv2.FactRecord{Category: "challenge", Summary: "Maybe another token exists", Confidence: "tentative", ScopeStatus: "unknown"}},
			{Op: "create", Key: "solution:flag", Type: "solution", Record: blackboardv2.SolutionRecord{Status: "candidate", Kind: "flag", Summary: "Recovered flag", Value: "FLAG{accepted}"}},
			{Op: "create", Key: "solution:answer", Type: "solution", Record: blackboardv2.SolutionRecord{Status: "verified", Kind: "answer", Summary: "Challenge answer", Value: "42", VerificationSummary: "Accepted answer"}},
			{Op: "create", Key: "solution:procedure", Type: "solution", Record: blackboardv2.SolutionRecord{Status: "verified", Kind: "procedure", Summary: "Decode then reverse", VerificationSummary: "Worked"}},
			{Op: "transition", Key: "solution:flag", Version: 1, Status: "verified", VerificationSummary: "Accepted by the challenge"},
		},
	})
	if err != nil {
		t.Fatalf("seed CTF solution: %v", err)
	}

	projection, revision, err := service.ProjectCTFSolution(ctx, createdProject.ID)
	if err != nil {
		t.Fatalf("project CTF solution: %v", err)
	}
	if revision < 1 {
		t.Fatalf("CTF solution revision = %d, want >= 1", revision)
	}
	if !projection.Solved || len(projection.VerifiedFlags) != 1 || projection.VerifiedFlags[0].Value != "FLAG{accepted}" {
		t.Fatalf("verified flag projection = %#v", projection)
	}
	if projection.VerifiedFlags[0].Key != "solution:flag" || projection.Answers[0].Key != "solution:answer" || projection.Procedures[0].Key != "solution:procedure" {
		t.Fatalf("CTF solution keys = %#v", projection)
	}
	if len(projection.Answers) != 1 || len(projection.Procedures) != 1 || len(projection.ConfirmedFacts) != 1 || len(projection.TentativeFacts) != 1 {
		t.Fatalf("CTF sections = %#v", projection)
	}
	if projection.ConfirmedFacts[0].Key != "fact:confirmed-clue" || projection.TentativeFacts[0].Key != "fact:tentative-clue" {
		t.Fatalf("CTF Fact keys = %#v", projection)
	}
	raw := string(mustJSON(t, projection))
	for _, forbidden := range []string{
		createdProject.ID, "trusted_origin", "origin",
		"sha256", "source_hash", "state_hash", "projection_hash", "task_id", "continuation_id",
		"provenance", "history", "created_at", "updated_at", "revision", "goal",
	} {
		if strings.Contains(strings.ToLower(raw), strings.ToLower(forbidden)) {
			t.Fatalf("CTF solution leaked forbidden content %q: %s", forbidden, raw)
		}
	}

	reportProjection, err := service.CTFSolution(ctx, createdProject.ID)
	if err != nil {
		t.Fatalf("project CTF solution for rendering: %v", err)
	}
	first := report.RenderCTFV2Markdown(reportProjection)
	second := report.RenderCTFV2Markdown(reportProjection)
	if first != second || !strings.Contains(first, "Solved: yes") || !strings.Contains(first, "Verified Flags") {
		t.Fatalf("CTF markdown not deterministic or clearly sectioned:\n%s", first)
	}
	if strings.Contains(first, createdProject.ID) || strings.Contains(first, "state_hash") {
		t.Fatalf("CTF markdown leaked project identity/hashes:\n%s", first)
	}
	if !strings.Contains(first, "Key:** solution:flag") {
		t.Fatalf("CTF markdown omitted Blackboard Key for navigation:\n%s", first)
	}
	if !strings.Contains(first, "fact:confirmed\\-clue") || !strings.Contains(first, "fact:tentative\\-clue") {
		t.Fatalf("CTF markdown omitted Fact Blackboard Keys for navigation:\n%s", first)
	}

	_, err = service.Apply(ctx, createdProject.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "ctf-unsolve",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "solution:flag-next", Type: "solution", Record: blackboardv2.SolutionRecord{Status: "candidate", Kind: "flag", Summary: "Replacement", Value: "FLAG{next}"}},
			{Op: "supersede", Replacement: "solution:flag-next", ReplacementVersion: 1, Replaced: "solution:flag", ReplacedVersion: 2},
		},
	})
	if err != nil {
		t.Fatalf("supersede verified flag: %v", err)
	}
	unsolved, err := service.CTFSolution(ctx, createdProject.ID)
	if err != nil {
		t.Fatalf("project unsolved CTF: %v", err)
	}
	if unsolved.Solved || len(unsolved.VerifiedFlags) != 0 {
		t.Fatalf("solved state did not reverse: %#v", unsolved)
	}
	md := report.RenderCTFV2Markdown(unsolved)
	if !strings.Contains(md, "Solved: no") {
		t.Fatalf("unsolved markdown:\n%s", md)
	}
}

func TestReportAndCTFEvidenceIsRelationshipDerived(t *testing.T) {
	ctx := context.Background()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "evidence-selection.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	pentestProject, err := projects.Create("Evidence selection", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create pentest Project: %v", err)
	}
	ctfProject, err := projects.CreateWithKind("CTF evidence selection", "", project.KindCTFChallenge, project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create CTF Project: %v", err)
	}
	tasks := task.NewService(db, projects)
	runtimeRoot := filepath.Join(root, "runtime")
	service := blackboardv2.NewServiceWithEvidence(db, blackboardv2.EvidenceConfig{RuntimeRoot: runtimeRoot, ArtifactRoot: runtimeRoot})

	seedPentest := func() {
		t.Helper()
		_, err = service.Apply(ctx, pentestProject.ID, blackboardv2.ChangeBatch{
			Schema: "semantic-change-batch/v2", IdempotencyKey: "evidence-selection-seed",
			Changes: []blackboardv2.Change{
				{Op: "create", Key: "fact:support", Type: "fact", Record: blackboardv2.FactRecord{Category: "auth", Summary: "Bypass confirmed", Confidence: "confirmed", ScopeStatus: "in_scope"}},
				{Op: "create", Key: "fact:unrelated", Type: "fact", Record: blackboardv2.FactRecord{Category: "recon", Summary: "Unrelated host", Confidence: "confirmed", ScopeStatus: "in_scope"}},
				{Op: "create", Key: "finding:target", Type: "finding", Record: blackboardv2.FindingRecord{Status: "unconfirmed", Title: "Auth bypass", Target: "https://example.test", Proof: "Worked", Impact: "Access", Recommendation: "Fix", CVSSVersion: "4.0", CVSSVector: criticalCVSS40}},
				{Op: "transition", Key: "finding:target", Version: 1, Status: "confirmed"},
				{Op: "relate", From: "fact:support", Relation: "supports", To: "finding:target", Reason: "Independent reproduction"},
			},
		})
		if err != nil {
			t.Fatalf("seed pentest graph: %v", err)
		}
		createdTask, err := tasks.Create(task.CreateRequest{ProjectID: pentestProject.ID, Type: task.TypePentest, Goal: "Capture proof", Runner: task.RunnerSandbox})
		if err != nil {
			t.Fatalf("create pentest Task: %v", err)
		}
		continuation, err := tasks.CreateContinuation(createdTask.ID, "profile", "codex", task.RunnerSandbox)
		if err != nil {
			t.Fatalf("create pentest Continuation: %v", err)
		}
		_, err = service.ApplyForContinuation(ctx, pentestProject.ID, continuation.ID, blackboardv2.ChangeBatch{
			Schema: "semantic-change-batch/v2", IdempotencyKey: "evidence-selection-attempt",
			Changes: []blackboardv2.Change{
				{Op: "create", Key: "objective:capture", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Capture evidence"}},
				{Op: "create", Key: "attempt:capture", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Retain proofs"}},
				{Op: "relate", From: "attempt:capture", Relation: "tests", To: "finding:target"},
			},
		})
		if err != nil {
			t.Fatalf("seed pentest Attempt: %v", err)
		}
		workdir := filepath.Join(runtimeRoot, createdTask.ID, "workdir")
		if err := os.MkdirAll(workdir, 0o700); err != nil {
			t.Fatalf("create workdir: %v", err)
		}
		for name, body := range map[string]string{
			"direct.txt":    "direct\n",
			"indirect.txt":  "indirect\n",
			"unrelated.txt": "unrelated\n",
		} {
			if err := os.WriteFile(filepath.Join(workdir, name), []byte(body), 0o600); err != nil {
				t.Fatalf("write %s: %v", name, err)
			}
		}
		retain := func(key, path, summary, target string) {
			t.Helper()
			payload := []byte(strings.TrimSuffix(path, filepath.Ext(path)) + "\n")
			seedHistoricalEvidence(t, db, pentestProject.ID, runtimeRoot, key, path, payload, "http_exchange", summary, blackboardv2.EvidenceLink{"evidences", target})
		}
		retain("evidence:direct", "direct.txt", "Direct finding proof", "finding:target")
		retain("evidence:indirect", "indirect.txt", "Supporting fact proof", "fact:support")
		retain("evidence:unrelated", "unrelated.txt", "Unrelated host capture", "fact:unrelated")
	}
	seedPentest()

	reportProjection, err := service.PentestReport(ctx, pentestProject.ID)
	if err != nil {
		t.Fatalf("project pentest report: %v", err)
	}
	if len(reportProjection.ConfirmedFindings) != 1 {
		t.Fatalf("confirmed findings = %#v", reportProjection.ConfirmedFindings)
	}
	keys := make([]string, 0, len(reportProjection.ConfirmedFindings[0].Evidence))
	for _, item := range reportProjection.ConfirmedFindings[0].Evidence {
		keys = append(keys, item.Key)
	}
	if strings.Join(keys, ",") != "evidence:direct,evidence:indirect" {
		t.Fatalf("report Evidence keys = %v, want direct+indirect only", keys)
	}

	// CTF: only Evidence reachable via relevant Solutions/confirmed Facts.
	_, err = service.Apply(ctx, ctfProject.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "ctf-evidence-seed",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "fact:clue", Type: "fact", Record: blackboardv2.FactRecord{Category: "challenge", Summary: "Parser clue", Confidence: "confirmed", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "fact:noise", Type: "fact", Record: blackboardv2.FactRecord{Category: "challenge", Summary: "Noise", Confidence: "tentative", ScopeStatus: "unknown"}},
			{Op: "create", Key: "solution:flag", Type: "solution", Record: blackboardv2.SolutionRecord{Status: "candidate", Kind: "flag", Summary: "Flag", Value: "FLAG{ok}"}},
			{Op: "transition", Key: "solution:flag", Version: 1, Status: "verified", VerificationSummary: "Accepted"},
		},
	})
	if err != nil {
		t.Fatalf("seed CTF graph: %v", err)
	}
	createdCTFTask, err := tasks.Create(task.CreateRequest{ProjectID: ctfProject.ID, Type: task.TypeCTFChallenge, Goal: "Solve", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatalf("create CTF Task: %v", err)
	}
	ctfContinuation, err := tasks.CreateContinuation(createdCTFTask.ID, "profile", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create CTF Continuation: %v", err)
	}
	_, err = service.ApplyForContinuation(ctx, ctfProject.ID, ctfContinuation.ID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "ctf-evidence-attempt",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "objective:solve", Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: "Recover flag"}},
			{Op: "create", Key: "attempt:solve", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Solve challenge"}},
			{Op: "relate", From: "attempt:solve", Relation: "tests", To: "objective:solve"},
		},
	})
	if err != nil {
		t.Fatalf("seed CTF Attempt: %v", err)
	}
	ctfWorkdir := filepath.Join(runtimeRoot, createdCTFTask.ID, "workdir")
	if err := os.MkdirAll(ctfWorkdir, 0o700); err != nil {
		t.Fatalf("create CTF workdir: %v", err)
	}
	for name, body := range map[string]string{
		"flag.txt":  "flag\n",
		"clue.txt":  "clue\n",
		"noise.txt": "noise\n",
	} {
		if err := os.WriteFile(filepath.Join(ctfWorkdir, name), []byte(body), 0o600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	retainCTF := func(key, path, summary, target string) {
		t.Helper()
		payload := []byte(strings.TrimSuffix(path, filepath.Ext(path)) + "\n")
		seedHistoricalEvidence(t, db, ctfProject.ID, runtimeRoot, key, path, payload, "file", summary, blackboardv2.EvidenceLink{"evidences", target})
	}
	retainCTF("evidence:flag", "flag.txt", "Flag capture", "solution:flag")
	retainCTF("evidence:clue", "clue.txt", "Clue capture", "fact:clue")
	retainCTF("evidence:noise", "noise.txt", "Noise capture", "fact:noise")

	ctfProjection, err := service.CTFSolution(ctx, ctfProject.ID)
	if err != nil {
		t.Fatalf("project CTF solution: %v", err)
	}
	ctfKeys := make([]string, 0, len(ctfProjection.Evidence))
	for _, item := range ctfProjection.Evidence {
		ctfKeys = append(ctfKeys, item.Key)
	}
	if strings.Join(ctfKeys, ",") != "evidence:clue,evidence:flag" {
		t.Fatalf("CTF Evidence keys = %v, want clue+flag only (not noise)", ctfKeys)
	}
}
