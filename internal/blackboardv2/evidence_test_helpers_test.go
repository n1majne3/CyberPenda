package blackboardv2_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/store"
	"pentest/internal/task"
)

func retainedEvidenceFiles(t *testing.T, artifactRoot string) []string {
	t.Helper()
	patterns := []string{
		filepath.Join(artifactRoot, "projects", "*", "retained", "*", "*"),
		filepath.Join(artifactRoot, "*", "artifacts", "retained", "*", "*"),
	}
	matches := []string{}
	for _, pattern := range patterns {
		found, err := filepath.Glob(pattern)
		if err != nil {
			t.Fatalf("glob retained Evidence: %v", err)
		}
		matches = append(matches, found...)
	}
	return matches
}

func assertNoRetainedEvidenceFiles(t *testing.T, runtimeRoot string) {
	t.Helper()
	matches := retainedEvidenceFiles(t, runtimeRoot)
	if len(matches) != 0 {
		t.Fatalf("rejected retain published managed files: %v", matches)
	}
}

func globEvidenceTemps(t *testing.T, directory, pattern string) []string {
	t.Helper()
	matches, err := filepath.Glob(filepath.Join(directory, pattern))
	if err != nil {
		t.Fatalf("glob publication temps: %v", err)
	}
	return matches
}

type evidenceMidCopyBarrier struct {
	mu      sync.Mutex
	reached chan struct{}
	release chan struct{}
	blocked bool
}

func (barrier *evidenceMidCopyBarrier) FailAfter(point blackboardv2.EvidenceFailurePoint) error {
	if point != blackboardv2.EvidenceFailureMidTempCopy {
		return nil
	}
	barrier.mu.Lock()
	if barrier.blocked {
		barrier.mu.Unlock()
		return nil
	}
	barrier.blocked = true
	close(barrier.reached)
	barrier.mu.Unlock()
	<-barrier.release
	return nil
}

type failEvidenceV2Once struct {
	point  blackboardv2.EvidenceFailurePoint
	failed bool
}

func (failure *failEvidenceV2Once) FailAfter(point blackboardv2.EvidenceFailurePoint) error {
	if point != failure.point || failure.failed {
		return nil
	}
	failure.failed = true
	return errors.New("injected Evidence retention failure")
}

type replaceEvidenceV2Source struct{ path string }

func (replacement replaceEvidenceV2Source) FailAfter(point blackboardv2.EvidenceFailurePoint) error {
	if point != blackboardv2.EvidenceFailureBeforeFilePublish {
		return nil
	}
	if err := os.Rename(replacement.path, replacement.path+".original"); err != nil {
		return err
	}
	return os.WriteFile(replacement.path, []byte("replacement bytes\n"), 0o600)
}

type evidenceDirectoryDurabilityInjector struct {
	failPoint blackboardv2.EvidenceFailurePoint
	failed    bool
	events    []blackboardv2.EvidenceFailurePoint
}

func (injector *evidenceDirectoryDurabilityInjector) FailAfter(point blackboardv2.EvidenceFailurePoint) error {
	if point != blackboardv2.EvidenceFailureAfterDirectoryCreate && point != blackboardv2.EvidenceFailureAfterDirectorySync && point != blackboardv2.EvidenceFailureAfterGraphCommit {
		return nil
	}
	injector.events = append(injector.events, point)
	if point == injector.failPoint && injector.failPoint != "" && !injector.failed {
		injector.failed = true
		return errors.New("injected Evidence directory durability crash")
	}
	return nil
}

type evidenceV2Fixture struct {
	db             *store.DB
	dbPath         string
	service        *blackboardv2.Service
	projectID      string
	taskID         string
	continuationID string
	workdir        string
	runtimeRoot    string
}

func newEvidenceV2Fixture(t *testing.T, name string) evidenceV2Fixture {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(root, "pentest.db")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	createdProject, err := projects.Create(name, "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	tasks := task.NewService(db, projects)
	runtimeSnapshot := map[string]any{
		"snapshot_version": 1, "runtime_plugin_id": "codex", "runner": "sandbox",
		"model_provider_snapshot": map[string]any{"model_provider_id": "fixture-provider", "model": "fixture-model"},
		"runtime_turn_selection":  map[string]any{"model_provider_id": "fixture-provider", "model": "fixture-model"},
		"settings":                map[string]any{}, "enabled_skill_ids": []string{},
		"config_projection": map[string]any{"primitive": "codex_home"},
	}
	createdTask, err := tasks.Create(task.CreateRequest{
		ProjectID: createdProject.ID, Type: task.TypePentest, Goal: name, Runner: task.RunnerSandbox,
		RuntimeConfig: runtimeSnapshot, RunControls: task.RunControls{BlackboardMode: task.BlackboardModeDisabled},
	})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	_, continuation, err := tasks.CreateContinuationLaunchWithoutBlackboard(context.Background(), task.ContinuationLaunchRequest{
		ProjectID: createdProject.ID, TaskID: createdTask.ID, RuntimeProfileID: "profile-evidence",
		RuntimeProvider: "codex", Runner: task.RunnerSandbox, RuntimeConfig: runtimeSnapshot,
	})
	if err != nil {
		t.Fatalf("create Continuation: %v", err)
	}
	runtimeRoot := filepath.Join(root, "runtime")
	service := blackboardv2.NewServiceWithEvidence(db, blackboardv2.EvidenceConfig{RuntimeRoot: runtimeRoot, ArtifactRoot: runtimeRoot})
	workdir := filepath.Join(runtimeRoot, createdTask.ID, "workdir")
	if err := os.MkdirAll(workdir, 0o700); err != nil {
		t.Fatalf("create Evidence workdir: %v", err)
	}
	return evidenceV2Fixture{db: db, dbPath: dbPath, service: service, projectID: createdProject.ID, taskID: createdTask.ID, continuationID: continuation.ID, workdir: workdir, runtimeRoot: runtimeRoot}
}

func (fixture evidenceV2Fixture) writeSource(t *testing.T, name, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(fixture.workdir, name), []byte(content), 0o600); err != nil {
		t.Fatalf("write Evidence source: %v", err)
	}
}

func (fixture evidenceV2Fixture) retain(ctx context.Context, service *blackboardv2.Service, request blackboardv2.RetainEvidenceRequest) (blackboardv2.EvidenceRetentionResult, error) {
	return service.RetainTaskEvidenceForOperator(ctx, fixture.projectID, fixture.taskID, fixture.continuationID, "operator", request)
}
