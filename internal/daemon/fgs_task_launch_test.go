package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/project"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

func TestFGSTaskBoundLaunchKeepsInstructionsAndSchema(t *testing.T) {
	tests := []struct {
		provider    runtimeprofile.Provider
		projectKind string
		taskType    task.Type
		wantType    string
	}{
		{provider: runtimeprofile.ProviderPi, projectKind: project.KindPentest, taskType: task.TypePentest, wantType: "Task Type: Pentest"},
		{provider: runtimeprofile.ProviderPi, projectKind: project.KindCTFChallenge, taskType: task.TypeCTFChallenge, wantType: "Task Type: CTF Challenge"},
		{provider: runtimeprofile.ProviderCodex, projectKind: project.KindPentest, taskType: task.TypePentest, wantType: "Task Type: Pentest"},
		{provider: runtimeprofile.ProviderCodex, projectKind: project.KindCTFChallenge, taskType: task.TypeCTFChallenge, wantType: "Task Type: CTF Challenge"},
		{provider: runtimeprofile.ProviderClaudeCode, projectKind: project.KindPentest, taskType: task.TypePentest, wantType: "Task Type: Pentest"},
		{provider: runtimeprofile.ProviderClaudeCode, projectKind: project.KindCTFChallenge, taskType: task.TypeCTFChallenge, wantType: "Task Type: CTF Challenge"},
	}
	for _, test := range tests {
		t.Run(string(test.provider)+"/"+string(test.taskType), func(t *testing.T) {
			root := t.TempDir()
			server, err := NewServer(Config{Version: "test", DBPath: filepath.Join(root, "test.db"), RuntimeRoot: filepath.Join(root, "runs"), SandboxImage: "sandbox:test", DisableBuiltinSkills: true})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = server.Close() })
			p, err := server.projects.CreateWithKind("FGS launch", "", test.projectKind, project.Scope{Domains: []string{"example.test"}}, project.Defaults{})
			if err != nil {
				t.Fatal(err)
			}
			profile, err := server.profiles.Create("Runtime", test.provider, runtimeprofile.Fields{Model: "test-model"})
			if err != nil {
				t.Fatal(err)
			}
			found, err := server.tasks.Create(task.CreateRequest{ProjectID: p.ID, Type: test.taskType, Goal: "Check access", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RunControls: task.RunControls{BlackboardMode: task.BlackboardModeWorkingGraph}, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
			if err != nil {
				t.Fatal(err)
			}
			plan, err := server.buildTaskLaunchPlan(found, found.Goal, "", "", "high")
			if err != nil {
				t.Fatal(err)
			}
			_, bound, err := server.prepareBlackboardV2ContinuationLaunch(found, plan, found.Goal)
			if err != nil {
				t.Fatal(err)
			}
			typeIndex := strings.Index(bound.LaunchGoal, test.wantType)
			goalIndex := strings.Index(bound.LaunchGoal, "Task Goal:")
			if typeIndex < 0 || goalIndex < 0 || typeIndex > goalIndex {
				t.Fatalf("bound launch goal lost or misordered %s: %q", test.wantType, bound.LaunchGoal)
			}
			if err := server.recoverBlackboardV2ContinuationFiles(t.Context()); err != nil {
				t.Fatalf("recover bound FGS files: %v", err)
			}
			workdir := filepath.Join(root, "runs", found.ID, "workdir")
			for _, name := range []string{"AGENTS.md", "CLAUDE.md"} {
				raw, err := os.ReadFile(filepath.Join(workdir, name))
				if err != nil {
					t.Errorf("final %s: %v", name, err)
					continue
				}
				if !strings.Contains(string(raw), "## FGS work protocol") || !strings.Contains(string(raw), test.wantType) || strings.Contains(string(raw), "Exploration flows through an open Attempt") {
					t.Errorf("final %s lost FGS or Task Type instructions: %s", name, raw)
				}
			}
			if _, err := os.Stat(filepath.Join(workdir, ".pentest", "fgs-input.schema.json")); err != nil {
				t.Errorf("final schema: %v", err)
			}
			rawScope, err := os.ReadFile(filepath.Join(workdir, ".pentest", "scope.json"))
			var scope project.Scope
			if err != nil || json.Unmarshal(rawScope, &scope) != nil || len(scope.Domains) != 1 || scope.Domains[0] != "example.test" {
				t.Fatalf("final Scope Snapshot was lost: %s (%v)", rawScope, err)
			}
			args := bound.Facts.SandboxCreateArgs
			if len(args) == 0 {
				t.Fatal("missing sandbox create args")
			}
			createEnv := bound.Facts.SandboxCreateEnv
			if len(createEnv) == 0 {
				t.Fatal("missing sandbox create env")
			}
			if !strings.Contains(strings.Join(args, "\n"), "PENTEST_BLACKBOARD_PROTOCOL") || createEnv["PENTEST_BLACKBOARD_PROTOCOL"] != "fgs" {
				t.Fatalf("missing FGS process protocol: env=%q", createEnv["PENTEST_BLACKBOARD_PROTOCOL"])
			}
			if _, err := server.buildTaskLaunchPlan(found, "Continue", "", "", "high"); err != nil {
				t.Fatalf("repeated projection: %v", err)
			}
		})
	}
}
