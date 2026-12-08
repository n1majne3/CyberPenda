package auditor_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"pentest/internal/auditor"
	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/store"
	"pentest/internal/task"
)

type auditFixture struct {
	db           *store.DB
	board        *blackboardv2.Service
	projectID    string
	continuation string
}

func newAuditFixture(t *testing.T, name string) auditFixture {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	created, err := projects.Create(name, "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	tasks := task.NewService(db, projects)
	createdTask, err := tasks.Create(task.CreateRequest{ProjectID: created.ID, Type: task.TypePentest, Goal: name, Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	continuation, err := tasks.CreateContinuation(createdTask.ID, "profile-audit", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create Continuation: %v", err)
	}
	return auditFixture{db: db, board: blackboardv2.NewService(db), projectID: created.ID, continuation: continuation.ID}
}

func (fixture auditFixture) apply(t *testing.T, idempotencyKey string, changes ...blackboardv2.Change) {
	t.Helper()
	_, err := fixture.board.ApplyForContinuation(context.Background(), fixture.projectID, fixture.continuation, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: idempotencyKey, Changes: changes,
	})
	if err != nil {
		t.Fatalf("apply %s: %v", idempotencyKey, err)
	}
}

func (fixture auditFixture) scan(t *testing.T, service *auditor.Service) []auditor.Hint {
	t.Helper()
	hints, err := service.Scan(context.Background(), fixture.projectID)
	if err != nil {
		t.Fatalf("auditor scan: %v", err)
	}
	return hints
}

func createObjective(key, statement string) blackboardv2.Change {
	return blackboardv2.Change{Op: "create", Key: key, Type: "objective", Record: blackboardv2.ObjectiveRecord{Status: "open", Objective: statement}}
}

func createTerminalAttempt(key, objective, status, summary string) []blackboardv2.Change {
	return []blackboardv2.Change{
		{Op: "create", Key: key, Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: summary}},
		{Op: "relate", From: key, Relation: "tests", To: objective},
		{Op: "transition", Key: key, Version: 1, Status: status, Summary: summary},
	}
}

func findHint(hints []auditor.Hint, rule string) (auditor.Hint, bool) {
	for _, hint := range hints {
		if hint.Rule == rule {
			return hint, true
		}
	}
	return auditor.Hint{}, false
}

func TestScanReportsStalledObjectiveAfterThreeUnsuccessfulAttempts(t *testing.T) {
	fixture := newAuditFixture(t, "Stalled objective")
	changes := []blackboardv2.Change{createObjective("objective:stalled", "Get a shell on the target")}
	changes = append(changes, createTerminalAttempt("attempt:a1", "objective:stalled", "failed", "Tried default credentials")...)
	changes = append(changes, createTerminalAttempt("attempt:a2", "objective:stalled", "blocked", "Tried an upload bypass")...)
	changes = append(changes, createTerminalAttempt("attempt:a3", "objective:stalled", "inconclusive", "Timeout on the admin path")...)
	fixture.apply(t, "seed-stalled", changes...)

	hints := fixture.scan(t, auditor.NewService(fixture.db))
	hint, ok := findHint(hints, auditor.RuleObjectiveStalled)
	if !ok {
		t.Fatalf("stalled hint missing: %#v", hints)
	}
	if hint.Objective != "objective:stalled" || hint.SourceID == "" {
		t.Fatalf("stalled hint = %#v", hint)
	}
}

func TestScanSkipsStalledRuleWhileAnAttemptIsOpen(t *testing.T) {
	fixture := newAuditFixture(t, "Open attempt suppresses stall")
	changes := []blackboardv2.Change{createObjective("objective:active", "Enumerate the admin panel")}
	changes = append(changes, createTerminalAttempt("attempt:a1", "objective:active", "failed", "One try")...)
	changes = append(changes, createTerminalAttempt("attempt:a2", "objective:active", "failed", "Two tries")...)
	changes = append(changes, createTerminalAttempt("attempt:a3", "objective:active", "failed", "Three tries")...)
	changes = append(changes, blackboardv2.Change{Op: "create", Key: "attempt:open", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Currently running"}})
	changes = append(changes, blackboardv2.Change{Op: "relate", From: "attempt:open", Relation: "tests", To: "objective:active"})
	fixture.apply(t, "seed-active", changes...)

	hints := fixture.scan(t, auditor.NewService(fixture.db))
	if _, ok := findHint(hints, auditor.RuleObjectiveStalled); ok {
		t.Fatalf("stalled hint must not fire while an attempt is open: %#v", hints)
	}
}

func TestScanReportsUnclaimedObjectiveOnlyAfterIdleThreshold(t *testing.T) {
	fixture := newAuditFixture(t, "Unclaimed objective")
	fixture.apply(t, "seed-unclaimed", createObjective("objective:idle", "Inspect the exposed API"))

	if hints := fixture.scan(t, auditor.NewService(fixture.db)); len(hints) != 0 {
		t.Fatalf("fresh objective produced hints: %#v", hints)
	}
	later := auditor.NewService(fixture.db).WithNow(func() time.Time { return time.Now().Add(time.Hour) })
	hint, ok := findHint(fixture.scan(t, later), auditor.RuleObjectiveUnclaimed)
	if !ok || hint.Objective != "objective:idle" {
		t.Fatalf("unclaimed hint = %#v", hint)
	}
}

func TestScanReportsRepeatedAttemptSummaries(t *testing.T) {
	fixture := newAuditFixture(t, "Repeated attempts")
	changes := []blackboardv2.Change{createObjective("objective:repeat", "Bypass the login form")}
	changes = append(changes, createTerminalAttempt("attempt:r1", "objective:repeat", "failed", "Login form rejects  SQL injection")...)
	changes = append(changes, createTerminalAttempt("attempt:r2", "objective:repeat", "inconclusive", "login form rejects sql   injection")...)
	fixture.apply(t, "seed-repeat", changes...)

	hint, ok := findHint(fixture.scan(t, auditor.NewService(fixture.db)), auditor.RuleAttemptRepetition)
	if !ok || hint.Objective != "objective:repeat" {
		t.Fatalf("repetition hint = %#v", hint)
	}
}

func TestReportMetricsCountAttemptOutcomes(t *testing.T) {
	fixture := newAuditFixture(t, "Audit metrics")
	changes := []blackboardv2.Change{
		createObjective("objective:metrics", "Measure attempt outcomes"),
		createObjective("objective:empty", "No attempts yet"),
	}
	changes = append(changes, createTerminalAttempt("attempt:m1", "objective:metrics", "failed", "One")...)
	changes = append(changes, createTerminalAttempt("attempt:m2", "objective:metrics", "inconclusive", "Two")...)
	changes = append(changes, createTerminalAttempt("attempt:m3", "objective:metrics", "blocked", "Three")...)
	fixture.apply(t, "seed-metrics", changes...)

	report, err := auditor.NewService(fixture.db).Report(context.Background(), fixture.projectID)
	if err != nil {
		t.Fatalf("audit report: %v", err)
	}
	metrics := report.Metrics
	if metrics.ObjectivesOpen != 2 || metrics.ObjectivesWithoutAttempt != 1 {
		t.Fatalf("objective metrics = %#v", metrics)
	}
	if metrics.TerminalAttempts != 3 || metrics.UnsuccessfulTerminal != 3 || metrics.UnsuccessfulShare != 1 {
		t.Fatalf("attempt metrics = %#v", metrics)
	}
	if metrics.StalledObjectives != 1 || metrics.RepeatedAttempts != 0 {
		t.Fatalf("hint metrics = %#v", metrics)
	}
	if len(report.Hints) == 0 {
		t.Fatalf("report hints empty")
	}
}

func TestScanReportsNoStallWhenAnAttemptSucceeded(t *testing.T) {
	fixture := newAuditFixture(t, "Succeeded attempt clears stall")
	changes := []blackboardv2.Change{createObjective("objective:done", "Obtain a session")}
	changes = append(changes,
		blackboardv2.Change{Op: "create", Key: "fact:session", Type: "fact", Record: blackboardv2.FactRecord{Category: "access", Summary: "Session established", Confidence: "tentative", ScopeStatus: "in_scope"}},
		blackboardv2.Change{Op: "create", Key: "attempt:s1", Type: "attempt", Record: blackboardv2.AttemptRecord{Status: "open", Summary: "Session established"}},
		blackboardv2.Change{Op: "relate", From: "attempt:s1", Relation: "tests", To: "objective:done"},
		blackboardv2.Change{Op: "relate", From: "attempt:s1", Relation: "produced", To: "fact:session"},
		blackboardv2.Change{Op: "transition", Key: "attempt:s1", Version: 1, Status: "succeeded", Summary: "Session established"},
	)
	changes = append(changes, createTerminalAttempt("attempt:s2", "objective:done", "failed", "Later retry")...)
	changes = append(changes, createTerminalAttempt("attempt:s3", "objective:done", "failed", "Another retry")...)
	fixture.apply(t, "seed-succeeded", changes...)

	hints := fixture.scan(t, auditor.NewService(fixture.db))
	if _, ok := findHint(hints, auditor.RuleObjectiveStalled); ok {
		t.Fatalf("stalled hint must not fire after a success: %#v", hints)
	}
}

func TestScanReportsFactRevalidationDueForContradictedConfirmedFact(t *testing.T) {
	fixture := newAuditFixture(t, "Fact revalidation due")
	if _, err := fixture.board.Apply(context.Background(), fixture.projectID, blackboardv2.ChangeBatch{
		Schema: "semantic-change-batch/v2", IdempotencyKey: "seed-contested-memory",
		Changes: []blackboardv2.Change{
			{Op: "create", Key: "fact:confirmed", Type: "fact", Record: blackboardv2.FactRecord{Category: "auth", Summary: "The API accepts unauthenticated reads", Confidence: "confirmed", ScopeStatus: "in_scope"}},
			{Op: "create", Key: "fact:counter", Type: "fact", Record: blackboardv2.FactRecord{Category: "auth", Summary: "The API rejects unauthenticated reads", Confidence: "tentative", ScopeStatus: "in_scope"}},
			{Op: "relate", From: "fact:counter", Relation: "contradicts", To: "fact:confirmed", Reason: "The later observation disagrees"},
		},
	}); err != nil {
		t.Fatalf("seed contested memory: %v", err)
	}
	hint, ok := findHint(fixture.scan(t, auditor.NewService(fixture.db)), auditor.RuleFactRevalidationDue)
	if !ok {
		t.Fatalf("contradicted confirmed Fact did not raise %s", auditor.RuleFactRevalidationDue)
	}
	if hint.SourceID != "fact:confirmed" {
		t.Fatalf("revalidation hint source = %q, want fact:confirmed", hint.SourceID)
	}
}

func TestScanSkipsFactRevalidationForContradictedTentativeFact(t *testing.T) {
	fixture := newAuditFixture(t, "Tentative contradiction")
	fixture.apply(t, "seed-tentative-conflict",
		blackboardv2.Change{Op: "create", Key: "fact:one", Type: "fact", Record: blackboardv2.FactRecord{Category: "auth", Summary: "First guess", Confidence: "tentative", ScopeStatus: "in_scope"}},
		blackboardv2.Change{Op: "create", Key: "fact:two", Type: "fact", Record: blackboardv2.FactRecord{Category: "auth", Summary: "Second guess", Confidence: "tentative", ScopeStatus: "in_scope"}},
		blackboardv2.Change{Op: "relate", From: "fact:one", Relation: "contradicts", To: "fact:two", Reason: "Guesses disagree"},
	)
	if hint, ok := findHint(fixture.scan(t, auditor.NewService(fixture.db)), auditor.RuleFactRevalidationDue); ok {
		t.Fatalf("tentative contradiction must not require revalidation: %#v", hint)
	}
}
