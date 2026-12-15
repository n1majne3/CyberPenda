package daemon

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"pentest/internal/project"
	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

func TestFGSTaskContinuationLaunchAvoidsBlackboardV2StateAndFiles(t *testing.T) {
	root := t.TempDir()
	server, err := NewServer(Config{
		Version:              "test",
		DBPath:               filepath.Join(root, "test.db"),
		RuntimeRoot:          filepath.Join(root, "runs"),
		DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatalf("new server: %v", err)
	}
	defer server.Close()

	createdProject, err := server.projects.Create("FGS Decoupled", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	if createdProject.BlackboardProtocol != "fgs" {
		t.Fatalf("expected fgs project, got %q", createdProject.BlackboardProtocol)
	}
	profile, err := server.profiles.Create("Codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "test-model"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	createdTask, err := server.tasks.Create(task.CreateRequest{
		ProjectID:        createdProject.ID,
		Type:             task.TypePentest,
		Goal:             "Verify FGS launch decoupling",
		RuntimeProfileID: profile.ID,
		Runner:           task.RunnerHost,
		RunControls:      task.RunControls{BlackboardMode: task.BlackboardModeWorkingGraph},
		RuntimeConfig:    testTaskRuntimeSnapshot(t, server, profile, task.RunnerHost),
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	plan, err := server.buildTaskLaunchPlan(createdTask, createdTask.Goal, "", "", "")
	if err != nil {
		t.Fatalf("build launch plan: %v", err)
	}
	continuation, boundPlan, err := server.prepareTaskContinuationLaunch(createdTask, plan, createdTask.Goal)
	if err != nil {
		t.Fatalf("prepare FGS continuation launch: %v", err)
	}
	defer boundPlan.ControlPlaneLease.Release()

	var legacyTableCount, grantCount int
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM sqlite_master WHERE lower(name) LIKE '%blackboard_v2%'`).Scan(&legacyTableCount); err != nil {
		t.Fatalf("count legacy schema objects: %v", err)
	}
	if err := server.db.QueryRow(`SELECT COUNT(*) FROM blackboard_continuation_grants WHERE continuation_id=?`, continuation.ID).Scan(&grantCount); err != nil {
		t.Fatalf("count grants: %v", err)
	}
	if legacyTableCount != 0 {
		t.Fatalf("expected zero blackboard_v2 schema objects, got %d", legacyTableCount)
	}
	if grantCount != 1 {
		t.Fatalf("expected 1 Continuation Interface grant, got %d", grantCount)
	}
	workdir := boundPlan.ValidatedLayout.Workdir
	if _, err := os.Stat(filepath.Join(workdir, ".pentest", "blackboard.json")); !os.IsNotExist(err) {
		t.Fatalf("expected no .pentest/blackboard.json for FGS continuation, stat err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(workdir, "AGENTS.md")); err != nil {
		t.Fatalf("expected AGENTS.md for FGS continuation: %v", err)
	}

	if err := os.Remove(filepath.Join(workdir, "AGENTS.md")); err != nil {
		t.Fatalf("remove AGENTS.md: %v", err)
	}
	if err := server.recoverActiveFGSContinuationFiles(context.Background()); err != nil {
		t.Fatalf("recoverActiveFGSContinuationFiles: %v", err)
	}
	if _, err := os.Stat(filepath.Join(workdir, "AGENTS.md")); err != nil {
		t.Fatalf("expected recovered AGENTS.md: %v", err)
	}
	layout, err := runner.PrepareConfinedTaskLayout(server.runtimeRoot, createdTask.ID, runtimeprofile.ProviderCodex)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	if _, err := os.Stat(filepath.Join(layout.Workdir, ".pentest", "blackboard.json")); !os.IsNotExist(err) {
		t.Fatalf("recovery must not create .pentest/blackboard.json, stat err=%v", err)
	}
}
