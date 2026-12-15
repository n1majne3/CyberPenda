package runner_test

import (
	"os"
	"path/filepath"
	"pentest/internal/modeskill"
	"pentest/internal/owner"
	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"strings"
	"testing"
)

func TestFGSProjectionReplacesGeneratedLegacyChecklist(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "upgraded", runtimeprofile.ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	skillRoot := filepath.Join(layout.SkillsRoot, "cyberpenda-blackboard-working-graph")
	if err := os.MkdirAll(skillRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	legacySkill, err := os.ReadFile(filepath.Join("..", "modeskill", "testdata", "legacy-working-graph-skill.md"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(skillRoot, "SKILL.md"), legacySkill, 0o600); err != nil {
		t.Fatal(err)
	}
	legacy := "# Blackboard workflow\n\n" + strings.Join([]string{
		"1. Reread Scope and the Blackboard snapshot before planning, after context compaction, and after resume.",
		"2. Write semantic milestones only; commands, logs, and raw output stay outside the Blackboard.",
		"3. Write with Blackboard Keys and current versions, and reuse the same idempotency key for an uncertain retry.",
		"4. Exploration flows through an open Attempt, reusable outcome records, and a terminal Attempt.",
		"5. Blackboard scope labels never grant authorization, and Finish occurs only after every Attempt is terminal.",
	}, "\n") + "\n"
	if err := os.WriteFile(filepath.Join(layout.Workdir, "AGENTS.md"), []byte(legacy+"Operator note: keep this.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	_, err = runner.ProjectRuntimeConfig(layout, runtimeprofile.Profile{Provider: runtimeprofile.ProviderCodex}, runner.ProjectionRequest{
		Owner: owner.NewTaskContract("upgraded", "project", layout.Workdir), BlackboardMode: modeskill.ModeWorkingGraph, BlackboardProtocol: "fgs",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(layout.Workdir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), legacy) || !strings.Contains(string(raw), "Operator note: keep this.") || !strings.Contains(string(raw), "## FGS work protocol") {
		t.Fatalf("upgraded instructions: %s", raw)
	}
	if _, err := os.Stat(filepath.Join(layout.SkillsRoot, "cyberpenda-blackboard-working-graph", "SKILL.md")); !os.IsNotExist(err) {
		t.Fatal("upgraded Runtime can still discover the legacy Mode Skill")
	}
}

func TestFGSProjectionPreservesUserInstructionsAcrossResume(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-fgs", runtimeprofile.ProviderClaudeCode)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		if err = os.WriteFile(filepath.Join(layout.Workdir, name), []byte("User instruction: keep notes.\n"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	req := runner.ProjectionRequest{Owner: owner.NewTaskContract("task-fgs", "project-1", layout.Workdir), BlackboardMode: modeskill.ModeWorkingGraph, BlackboardProtocol: "fgs"}
	for i := 0; i < 2; i++ {
		if _, err = runner.ProjectRuntimeConfig(layout, runtimeprofile.Profile{Provider: runtimeprofile.ProviderClaudeCode}, req); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
		raw, err := os.ReadFile(filepath.Join(layout.Workdir, name))
		if err != nil {
			t.Fatal(err)
		}
		text := string(raw)
		if !strings.HasPrefix(text, "User instruction: keep notes.\n") || strings.Count(text, "<!-- cyberpenda:fgs:start -->") != 1 || !strings.Contains(text, "pentestctl working-graph emit") {
			t.Fatalf("instructions: %s", text)
		}
	}
	if _, err = os.Stat(filepath.Join(layout.SkillsRoot, "cyberpenda-blackboard-working-graph")); !os.IsNotExist(err) {
		t.Fatal("FGS projected legacy Mode Skill")
	}
}

func TestFGSProjectionRendersTaskTypeSemantics(t *testing.T) {
	tests := []struct {
		name         string
		taskType     task.Type
		wantType     string
		wantSemantic string
		wantBoundary string
		forbidden    string
	}{
		{
			name:         "pentest",
			taskType:     task.TypePentest,
			wantType:     "Task Type: Pentest",
			wantSemantic: "Findings, evidence, and report-ready results",
			wantBoundary: "This type never expands the authorized Scope.",
			forbidden:    "CTF Challenge conclusion and reporting semantics",
		},
		{
			name:         "ctf challenge",
			taskType:     task.TypeCTFChallenge,
			wantType:     "Task Type: CTF Challenge",
			wantSemantic: "Solutions represent candidate, verified, rejected, or superseded answers, flags, or procedures",
			wantBoundary: "This type does not enable a Challenge Platform or the ctf-orchestrator Skill.",
			forbidden:    "Pentest conclusion and reporting semantics",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-type", runtimeprofile.ProviderCodex)
			if err != nil {
				t.Fatal(err)
			}
			err = runner.ProjectFGSFiles(layout, runner.RuntimeOwnerContext{
				Owner: owner.NewTaskContract("task-type", "project", layout.Workdir), BlackboardMode: string(modeskill.ModeWorkingGraph), BlackboardProtocol: "fgs", TaskType: test.taskType,
			})
			if err != nil {
				t.Fatal(err)
			}
			for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
				raw, err := os.ReadFile(filepath.Join(layout.Workdir, name))
				if err != nil {
					t.Fatal(err)
				}
				text := string(raw)
				if !strings.Contains(text, test.wantType) || !strings.Contains(text, test.wantSemantic) || !strings.Contains(text, test.wantBoundary) || strings.Contains(text, test.forbidden) {
					t.Fatalf("%s does not render %s semantics:\n%s", name, test.wantType, text)
				}
				hasImageInstruction := strings.Contains(text, "findings attach-image")
				if hasImageInstruction != (test.taskType == task.TypePentest) {
					t.Fatalf("%s image evidence instruction presence=%v for %s", name, hasImageInstruction, test.taskType)
				}
			}
		})
	}
}

func TestFGSProjectionLeavesSessionsWithoutTaskTypeSemantics(t *testing.T) {
	layout := runner.Layout{Workdir: filepath.Join(t.TempDir(), "session")}
	err := runner.ProjectFGSFiles(layout, runner.RuntimeOwnerContext{
		Owner: owner.NewSessionContract("session", layout.Workdir), BlackboardMode: string(modeskill.ModeWorkingGraph), BlackboardProtocol: "fgs",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(layout.Workdir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "Task Type:") || strings.Contains(string(raw), "findings attach-image") {
		t.Fatalf("Session instructions invent a Project Task Type:\n%s", raw)
	}
}

func TestFGSProjectionScopesOrchestrationWaitToProjectTasks(t *testing.T) {
	taskLayout, err := runner.PrepareTaskLayout(t.TempDir(), "task-wait", runtimeprofile.ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	if err = runner.ProjectFGSFiles(taskLayout, runner.RuntimeOwnerContext{Owner: owner.NewTaskContract("task-wait", "project-1", taskLayout.Workdir), BlackboardMode: string(modeskill.ModeWorkingGraph), BlackboardProtocol: "fgs"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(taskLayout.Workdir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), "pentestctl orchestration wait --timeout 25s") {
		t.Fatalf("Task instructions miss orchestration wait: %s", raw)
	}

	sessionLayout := runner.Layout{Workdir: filepath.Join(t.TempDir(), "session-wait")}
	if err = runner.ProjectFGSFiles(sessionLayout, runner.RuntimeOwnerContext{Owner: owner.NewSessionContract("session-wait", sessionLayout.Workdir), BlackboardMode: string(modeskill.ModeWorkingGraph), BlackboardProtocol: "fgs"}); err != nil {
		t.Fatal(err)
	}
	raw, err = os.ReadFile(filepath.Join(sessionLayout.Workdir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "pentestctl orchestration wait") {
		t.Fatalf("Session instructions expose Project orchestration wait: %s", raw)
	}
}

func TestFGSProjectionDocumentsTheOfflineKnowledgeBaseline(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-knowledge", runtimeprofile.ProviderCodex)
	if err != nil {
		t.Fatal(err)
	}
	err = runner.ProjectFGSFiles(layout, runner.RuntimeOwnerContext{
		Owner: owner.NewTaskContract("task-knowledge", "project", layout.Workdir), BlackboardMode: string(modeskill.ModeWorkingGraph), BlackboardProtocol: "fgs",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(layout.Workdir, "AGENTS.md"))
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	// The work instructions must present /opt/knowledge as an on-demand
	// resource, not a required first step, in every Runtime.
	for _, required := range []string{"/opt/knowledge", "pentest-knowledge-lookup", "on-demand", "not a required first step"} {
		if !strings.Contains(text, required) {
			t.Fatalf("FGS instructions miss the offline knowledge baseline note %q: %s", required, text)
		}
	}
}
