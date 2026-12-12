package blackboardv2_test

import (
	"bytes"
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/runtimeprofile"
	"pentest/internal/store"
	"pentest/internal/task"
)

type continuityFixture struct {
	db          *store.DB
	dbPath      string
	runtimeRoot string
	board       *blackboardv2.Service
	continuity  *blackboardv2.ContinuityService
	tasks       *task.Service
	project     project.Project
	task        task.Task
	profile     runtimeprofile.Profile
}

func newContinuityFixture(t *testing.T) continuityFixture {
	t.Helper()
	root := t.TempDir()
	dbPath := filepath.Join(root, "continuity.db")
	runtimeRoot := filepath.Join(root, "runs")
	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open Store: %v", err)
	}
	projects := project.NewService(db)
	createdProject, err := projects.Create("Launch continuity", "", project.Scope{Domains: []string{"example.test"}}, project.Defaults{})
	if err != nil {
		_ = db.Close()
		t.Fatalf("create Project: %v", err)
	}
	profiles := runtimeprofile.NewService(db)
	profile, err := profiles.Create("Codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-test"})
	if err != nil {
		_ = db.Close()
		t.Fatalf("create Runtime Profile: %v", err)
	}
	tasks := task.NewService(db, projects)
	createdTask, err := tasks.Create(task.CreateRequest{
		ProjectID: createdProject.ID,
		Type:      task.TypePentest, Goal: "inspect example.test",
		RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox,
	})
	if err != nil {
		_ = db.Close()
		t.Fatalf("create Task: %v", err)
	}
	board := blackboardv2.NewService(db)
	continuity := blackboardv2.NewContinuityService(db, board, tasks, runtimeRoot)
	return continuityFixture{
		db: db, dbPath: dbPath, runtimeRoot: runtimeRoot, board: board,
		continuity: continuity, tasks: tasks, project: createdProject, task: createdTask, profile: profile,
	}
}

func (f continuityFixture) launch(t *testing.T) blackboardv2.ContinuationLaunch {
	t.Helper()
	launch, err := f.continuity.CreateContinuation(context.Background(), blackboardv2.ContinuationLaunchRequest{
		ProjectID: f.project.ID, TaskID: f.task.ID, RuntimeProfileID: f.profile.ID,
		RuntimeProvider: string(runtimeprofile.ProviderCodex), Runner: task.RunnerSandbox,
		RuntimeConfig: map[string]any{"provider": "codex", "model": "gpt-test"},
	})
	if err != nil {
		t.Fatalf("create Continuation: %v", err)
	}
	return launch
}

func TestContinuationCreationAtomicallyBindsExactCanonicalPinAndAcknowledgedWorkingState(t *testing.T) {
	fixture := newContinuityFixture(t)
	t.Cleanup(func() { _ = fixture.db.Close() })
	seedCurrentEntity(t, fixture.board, fixture.project.ID, "entity:launch", "Launch state")
	want, err := fixture.board.ProjectRuntimeSnapshot(context.Background(), fixture.project.ID)
	if err != nil {
		t.Fatalf("project expected Snapshot: %v", err)
	}

	launch := fixture.launch(t)
	if !bytes.Equal(launch.Snapshot, want.Bytes) || launch.Schema != "runtime-blackboard/v2" || launch.Revision != want.Snapshot.Revision {
		t.Fatalf("launch Snapshot drifted from exact canonical bytes\ngot=%s\nwant=%s", launch.Snapshot, want.Bytes)
	}
	pin, err := fixture.continuity.ReadLaunchPin(context.Background(), launch.Continuation.ID)
	if err != nil {
		t.Fatalf("read Launch Pin: %v", err)
	}
	working, err := fixture.continuity.ReadWorkingSnapshot(context.Background(), launch.Continuation.ID)
	if err != nil {
		t.Fatalf("read Working Snapshot: %v", err)
	}
	if !bytes.Equal(pin.Bytes, want.Bytes) || !bytes.Equal(working.Bytes, pin.Bytes) || working.LastAcknowledgedRevision != pin.Revision {
		t.Fatalf("pin/working state mismatch: pin=%#v working=%#v", pin, working)
	}

	for _, table := range []string{"task_runtime_config_versions", "task_continuations", "blackboard_v2_continuation_pins", "blackboard_v2_continuation_state"} {
		var count int
		if err := fixture.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 1 {
			t.Fatalf("%s rows = %d, want one atomic launch row", table, count)
		}
	}
}

func TestContinuationCreationRollsBackEveryBindingOnInjectedPrecommitCrash(t *testing.T) {
	fixture := newContinuityFixture(t)
	t.Cleanup(func() { _ = fixture.db.Close() })
	fixture.continuity.SetFailureInjector(func(point blackboardv2.ContinuityFailurePoint) error {
		if point == blackboardv2.ContinuityFailureBeforeCommit {
			return errors.New("simulated launch crash")
		}
		return nil
	})

	_, err := fixture.continuity.CreateContinuation(context.Background(), blackboardv2.ContinuationLaunchRequest{
		ProjectID: fixture.project.ID, TaskID: fixture.task.ID, RuntimeProfileID: fixture.profile.ID,
		RuntimeProvider: string(runtimeprofile.ProviderCodex), Runner: task.RunnerSandbox,
		RuntimeConfig: map[string]any{"provider": "codex"},
	})
	if err == nil || !strings.Contains(err.Error(), "simulated launch crash") {
		t.Fatalf("launch crash error = %v", err)
	}
	for _, table := range []string{"task_runtime_config_versions", "task_continuations", "blackboard_v2_continuation_pins", "blackboard_v2_continuation_state"} {
		var count int
		if err := fixture.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil {
			t.Fatalf("count %s: %v", table, err)
		}
		if count != 0 {
			t.Fatalf("%s retained %d partial rows after crash", table, count)
		}
	}
}

func TestResumePublicationFailureRollsBackPinAndRetriesWithoutDeletingPriorContinuation(t *testing.T) {
	fixture := newContinuityFixture(t)
	first := fixture.launch(t)
	if _, err := fixture.tasks.UpdateContinuationStatus(first.Continuation.ID, task.StatusInterrupted); err != nil {
		_ = fixture.db.Close()
		t.Fatalf("Finish prior Continuation: %v", err)
	}
	injected := errors.New("injected Working Snapshot publication failure")
	failedOnce := false
	fixture.continuity.SetFailureInjector(func(point blackboardv2.ContinuityFailurePoint) error {
		if point == blackboardv2.ContinuityFailureBeforeWorkingSnapshotPublication && !failedOnce {
			failedOnce = true
			return injected
		}
		return nil
	})
	request := blackboardv2.ContinuationLaunchRequest{
		ProjectID: fixture.project.ID, TaskID: fixture.task.ID, RuntimeProfileID: fixture.profile.ID,
		RuntimeProvider: "codex", Runner: task.RunnerSandbox, RuntimeConfig: map[string]any{"provider": "codex", "resume": true},
	}
	if _, err := fixture.continuity.CreateContinuation(context.Background(), request); !errors.Is(err, injected) {
		_ = fixture.db.Close()
		t.Fatalf("injected resume publication error = %v", err)
	}
	latest, err := fixture.tasks.LatestContinuation(fixture.task.ID)
	if err != nil || latest == nil || latest.ID != first.Continuation.ID {
		_ = fixture.db.Close()
		t.Fatalf("failed publication replaced prior Continuation: %#v, %v", latest, err)
	}
	for _, table := range []string{"task_continuations", "blackboard_v2_continuation_pins", "blackboard_v2_continuation_state"} {
		var count int
		if err := fixture.db.QueryRow(`SELECT COUNT(*) FROM ` + table).Scan(&count); err != nil || count != 1 {
			_ = fixture.db.Close()
			t.Fatalf("%s after failed publication = %d, %v", table, count, err)
		}
	}
	resumed, err := fixture.continuity.CreateContinuation(context.Background(), request)
	if err != nil {
		_ = fixture.db.Close()
		t.Fatalf("retry resume publication: %v", err)
	}
	if resumed.Continuation.Number != first.Continuation.Number+1 {
		_ = fixture.db.Close()
		t.Fatalf("retry Continuation number = %d", resumed.Continuation.Number)
	}
	if err := fixture.db.Close(); err != nil {
		t.Fatalf("close before restart: %v", err)
	}
	reopened, err := store.Open(fixture.dbPath)
	if err != nil {
		t.Fatalf("restart Store: %v", err)
	}
	t.Cleanup(func() { _ = reopened.Close() })
	pin, err := blackboardv2.NewContinuityService(reopened, blackboardv2.NewService(reopened), task.NewService(reopened, project.NewService(reopened)), fixture.runtimeRoot).ReadLaunchPin(context.Background(), resumed.Continuation.ID)
	if err != nil || !bytes.Equal(pin.Bytes, resumed.Snapshot) {
		t.Fatalf("retry pin after restart = %#v, %v", pin, err)
	}
}

func TestLaunchPinIsImmutableAndIntegrityCheckedInternally(t *testing.T) {
	fixture := newContinuityFixture(t)
	t.Cleanup(func() { _ = fixture.db.Close() })
	launch := fixture.launch(t)
	if _, err := fixture.db.Exec(`UPDATE blackboard_v2_continuation_pins SET snapshot_bytes='tampered' WHERE continuation_id=?`, launch.Continuation.ID); err == nil {
		t.Fatal("immutable Launch Pin accepted an UPDATE")
	}
	if _, err := fixture.db.Exec(`DROP TRIGGER blackboard_v2_continuation_pins_no_update`); err != nil {
		t.Fatalf("drop integrity test guard: %v", err)
	}
	if _, err := fixture.db.Exec(`UPDATE blackboard_v2_continuation_pins SET snapshot_bytes='tampered' WHERE continuation_id=?`, launch.Continuation.ID); err != nil {
		t.Fatalf("inject persisted corruption: %v", err)
	}
	if _, err := fixture.continuity.ReadLaunchPin(context.Background(), launch.Continuation.ID); !errors.Is(err, blackboardv2.ErrLaunchPinIntegrity) {
		t.Fatalf("corrupt Launch Pin error = %v, want integrity failure", err)
	}
}
