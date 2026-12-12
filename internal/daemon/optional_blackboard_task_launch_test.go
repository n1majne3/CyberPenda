package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/project"
	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

type optionalBlackboardTaskFixture struct {
	server      *Server
	runtimeRoot string
	profile     runtimeprofile.Profile
	created     task.Task
	policy      task.TaskPolicy
}

func newOptionalBlackboardTaskFixture(t *testing.T) optionalBlackboardTaskFixture {
	t.Helper()
	runtimeRoot := filepath.Join(t.TempDir(), "runs")
	server, err := NewServer(Config{
		Version: "test", DBPath: filepath.Join(t.TempDir(), "pentest.db"), RuntimeRoot: runtimeRoot,
		DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	createdProject, err := server.projects.Create(
		"Optional Blackboard", "", project.Scope{Domains: []string{"example.test"}}, project.Defaults{},
	)
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	if _, err := server.db.Exec(`UPDATE projects SET blackboard_protocol='legacy' WHERE id=?`, createdProject.ID); err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("Claude", runtimeprofile.ProviderClaudeCode, runtimeprofile.Fields{
		BinaryPath: "/bin/sh", Model: "claude-test",
		Env: map[string]string{"PENTEST_INTERFACE_TOKEN": "profile-grant"},
		MCPServers: []runtimeprofile.MCPServer{{
			Name: "project-memory", Mode: runtimeprofile.MCPServerTrusted,
			URL: "http://daemon.test/mcp?token=stale-grant",
		}},
	})
	if err != nil {
		t.Fatalf("create Runtime Profile: %v", err)
	}
	policy := task.TaskPolicy{MaxWallTimeSeconds: 300}
	created, err := server.tasks.Create(task.CreateRequest{
		ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "inspect example.test",
		RuntimeProfileID: profile.ID, Runner: task.RunnerHost,
		RunControls:   task.RunControls{Policy: policy},
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerHost),
	})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	if _, err := server.tasks.AppendEvent(created.ID, task.EventKindConversation, task.EventPayload{"message": "prior Transcript context"}); err != nil {
		t.Fatalf("seed Task Transcript context: %v", err)
	}
	return optionalBlackboardTaskFixture{server: server, runtimeRoot: runtimeRoot, profile: profile, created: created, policy: policy}
}

func (fixture optionalBlackboardTaskFixture) omittedPlan(t *testing.T, goal string) taskLaunchPlan {
	t.Helper()
	plan, err := fixture.server.buildTaskLaunchPlanForBlackboardProjection(
		fixture.created, goal, "", "", "high", runner.BlackboardProjectionOmitted,
	)
	if err != nil {
		t.Fatalf("build Task plan without Blackboard: %v", err)
	}
	return plan
}

func TestTaskLaunchPlanCanOmitBlackboardProjection(t *testing.T) {
	fixture := newOptionalBlackboardTaskFixture(t)
	plan := fixture.omittedPlan(t, fixture.created.Goal)
	if plan.BlackboardProjection != runner.BlackboardProjectionOmitted || plan.BlackboardV2 {
		t.Fatalf("Task plan did not represent omitted Blackboard projection: %#v", plan)
	}
	if !strings.Contains(plan.LaunchGoal, fixture.created.Goal) ||
		!strings.Contains(plan.LaunchGoal, "Task Type: Pentest") ||
		strings.Contains(plan.LaunchGoal, "Task Type: CTF Challenge") ||
		strings.Contains(plan.LaunchGoal, "cyberpenda-blackboard-working-graph") ||
		strings.Contains(plan.LaunchGoal, "REQUIRED SKILL INVOCATION") ||
		plan.Facts.Workdir != filepath.Join(fixture.runtimeRoot, fixture.created.ID, "workdir") {
		t.Fatalf("ordinary Task launch context changed: %#v", plan)
	}
	for _, forbidden := range []string{"PENTEST_PROJECT_ID", "PENTEST_TASK_ID", "PENTEST_MCP_URL", "PENTEST_API_URL", "PENTEST_INTERFACE_TOKEN"} {
		if value := plan.Facts.Env[forbidden]; value != "" {
			t.Fatalf("Task launch environment retained %s=%q", forbidden, value)
		}
	}
	provenance, _ := plan.CapturedRuntimeConfig["runtime_profile"].(map[string]any)
	if provenance["id"] != fixture.profile.ID || plan.CapturedRuntimeConfig["runner"] != string(task.RunnerHost) {
		t.Fatalf("ordinary Runtime configuration is incomplete: %#v", plan.CapturedRuntimeConfig)
	}
	projected := make(map[string]any, len(plan.CapturedRuntimeConfig))
	for key, value := range plan.CapturedRuntimeConfig {
		if key != "settings" {
			projected[key] = value
		}
	}
	captured, err := json.Marshal(projected)
	if err != nil {
		t.Fatalf("encode captured Runtime configuration: %v", err)
	}
	for _, forbidden := range []string{"project-memory", "stale-grant", "PENTEST_INTERFACE_TOKEN"} {
		if strings.Contains(string(captured), forbidden) {
			t.Fatalf("captured Runtime configuration retained Blackboard authority %q: %s", forbidden, captured)
		}
	}
	for _, absent := range []string{
		"AGENTS.md", "CLAUDE.md", filepath.Join(".pentest", "context.json"), filepath.Join(".pentest", "blackboard.json"), ".mcp.json",
	} {
		if _, err := os.Stat(filepath.Join(plan.Facts.Workdir, absent)); !os.IsNotExist(err) {
			t.Fatalf("unexpected Blackboard launch file %s: %v", absent, err)
		}
	}
	scope, err := os.ReadFile(filepath.Join(plan.Facts.Workdir, ".pentest", "scope.json"))
	if err != nil || !strings.Contains(string(scope), "example.test") {
		t.Fatalf("Scope Snapshot = %s, err=%v", scope, err)
	}
}

func TestTaskLaunchWithoutBlackboardKeepsOrdinaryOwnerContext(t *testing.T) {
	fixture := newOptionalBlackboardTaskFixture(t)
	if fixture.created.RunControls.Policy != fixture.policy || fixture.created.ScopeSnapshot.Domains[0] != "example.test" {
		t.Fatalf("Task Policy or Scope Snapshot changed: %#v", fixture.created)
	}
	events, err := fixture.server.tasks.Events(fixture.created.ID)
	if err != nil || len(events) != 1 || events[0].Payload["message"] != "prior Transcript context" {
		t.Fatalf("Task Transcript context changed: %#v, err=%v", events, err)
	}
}

func TestLegacyTaskLaunchProjectsReadOnlyBlackboardCompatibility(t *testing.T) {
	fixture := newOptionalBlackboardTaskFixture(t)
	plan, err := fixture.server.buildTaskLaunchPlanForBlackboardProjection(
		fixture.created, fixture.created.Goal, "", "", "high", runner.BlackboardProjectionRequired,
	)
	if err != nil {
		t.Fatal(err)
	}
	_, bound, err := fixture.server.prepareTaskContinuationLaunch(fixture.created, plan, fixture.created.Goal)
	if err != nil {
		t.Fatal(err)
	}
	blackboard, err := os.ReadFile(filepath.Join(bound.Facts.Workdir, ".pentest", "blackboard.json"))
	if err != nil {
		t.Fatalf("legacy launch did not project read-only Blackboard Snapshot: %v", err)
	}
	if !strings.Contains(string(blackboard), `"schema":"runtime-blackboard/v2"`) {
		t.Fatalf("legacy Blackboard Snapshot = %s", blackboard)
	}
	instructions, err := os.ReadFile(filepath.Join(bound.Facts.Workdir, "CLAUDE.md"))
	if err != nil {
		t.Fatalf("legacy launch did not project instructions: %v", err)
	}
	text := string(instructions)
	if !strings.Contains(text, "historical read-only snapshot") || strings.Contains(text, "blackboard_change") || strings.Contains(text, "semantic milestones") {
		t.Fatalf("legacy Blackboard instructions = %s", text)
	}
}

func TestFGSTaskLaunchProjectsContinuationScopedMailboxEnv(t *testing.T) {
	fixture := newOptionalBlackboardTaskFixture(t)
	if _, err := fixture.server.db.Exec(`UPDATE projects SET blackboard_protocol='fgs' WHERE id=?`, fixture.created.ProjectID); err != nil {
		t.Fatal(err)
	}
	fixture.created.BlackboardProtocol = "fgs"
	plan, err := fixture.server.buildTaskLaunchPlanForBlackboardProjection(
		fixture.created, fixture.created.Goal, "", "", "high", runner.BlackboardProjectionRequired,
	)
	if err != nil {
		t.Fatal(err)
	}
	continuation, bound, err := fixture.server.prepareTaskContinuationLaunch(fixture.created, plan, fixture.created.Goal)
	if err != nil {
		t.Fatal(err)
	}
	if bound.Facts.Env["PENTEST_CONTINUATION_ID"] != continuation.ID ||
		bound.Facts.Env["PENTEST_BLACKBOARD_MODE"] != "working_graph" ||
		bound.Facts.Env["PENTEST_INTERFACE_TOKEN"] == "" || bound.Facts.Env["PENTEST_API_URL"] == "" {
		t.Fatalf("Working Graph launch env = %#v", bound.Facts.Env)
	}
	wantOutbox := filepath.ToSlash(filepath.Join("graph", "outbox", continuation.ID))
	if bound.Facts.Env["PENTEST_WORKING_GRAPH_ROOT"] != "." ||
		bound.Facts.Env["PENTEST_WORKING_GRAPH_OUTBOX"] != wantOutbox ||
		bound.Facts.Env["PENTEST_WORKING_GRAPH_RECEIPTS"] != filepath.ToSlash(filepath.Join("graph", "receipts", continuation.ID)) {
		t.Fatalf("Working Graph mailbox env = %#v", bound.Facts.Env)
	}
}

func TestTaskLaunchWithoutBlackboardCreatesOrdinaryContinuation(t *testing.T) {
	fixture := newOptionalBlackboardTaskFixture(t)
	plan := fixture.omittedPlan(t, fixture.created.Goal)
	continuation, bound, err := fixture.server.prepareTaskContinuationLaunch(fixture.created, plan, fixture.created.Goal)
	if err != nil {
		t.Fatalf("prepare ordinary Task Continuation: %v", err)
	}
	if continuation.TaskID != fixture.created.ID || continuation.RuntimeConfigVersionID == "" {
		t.Fatalf("ordinary Task Continuation is incomplete: %#v", continuation)
	}
	if continuation.Status == "" {
		t.Fatalf("ordinary Task Continuation is incomplete: %#v", continuation)
	}
	if bound.BlackboardProjection != runner.BlackboardProjectionOmitted ||
		!strings.Contains(bound.LaunchGoal, fixture.created.Goal) ||
		strings.Contains(bound.LaunchGoal, "cyberpenda-blackboard-working-graph") ||
		strings.Contains(bound.LaunchGoal, "REQUIRED SKILL INVOCATION") {
		t.Fatalf("bound Task plan changed launch context: %#v", bound)
	}
	if _, err := fixture.server.blackboardV2Continuity.ReadLaunchPin(t.Context(), continuation.ID); err == nil {
		t.Fatal("ordinary Task Continuation unexpectedly has a Launch Blackboard Pin")
	}
}

func TestTaskLaunchWithoutBlackboardCanReplaceOrdinaryContinuation(t *testing.T) {
	fixture := newOptionalBlackboardTaskFixture(t)
	continuation, _, err := fixture.server.prepareTaskContinuationLaunch(
		fixture.created, fixture.omittedPlan(t, fixture.created.Goal), fixture.created.Goal,
	)
	if err != nil {
		t.Fatalf("prepare ordinary Task Continuation: %v", err)
	}
	if _, err := fixture.server.tasks.UpdateContinuationStatus(continuation.ID, task.StatusStopped); err != nil {
		t.Fatalf("stop ordinary Task Continuation: %v", err)
	}
	replacement, replacementPlan, err := fixture.server.prepareTaskContinuationLaunch(
		fixture.created, fixture.omittedPlan(t, "continue ordinary Task"), "continue ordinary Task",
	)
	if err != nil {
		t.Fatalf("prepare replacement ordinary Task Continuation: %v", err)
	}
	if replacement.Number != continuation.Number+1 || replacement.RuntimeConfigVersionID == continuation.RuntimeConfigVersionID {
		t.Fatalf("replacement ordinary Task Continuation = %#v, first=%#v", replacement, continuation)
	}
	if !strings.Contains(replacementPlan.LaunchGoal, "Task Type: Pentest") || strings.Contains(replacementPlan.LaunchGoal, "Task Type: CTF Challenge") {
		t.Fatalf("replacement ordinary Task launch goal lost Task Type semantics: %q", replacementPlan.LaunchGoal)
	}
}
