package task_test

import (
	"errors"
	"testing"

	"pentest/internal/project"
	"pentest/internal/task"
)

func TestContinuationLifecycleTracksLatestAndActiveRun(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})
	created, _ := svc.Create(task.CreateRequest{
		ProjectID: proj.ID,

		Type: task.TypePentest, Goal: "g",
		RuntimeProfileID: "prof-a",
		Runner:           task.RunnerSandbox,
	})

	first, err := svc.CreateContinuation(created.ID, "prof-a", "fake", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create first continuation: %v", err)
	}
	if first.Number != 1 {
		t.Fatalf("expected first continuation number 1, got %d", first.Number)
	}
	if first.Status != task.StatusPending {
		t.Fatalf("expected first continuation pending, got %q", first.Status)
	}

	active, err := svc.ActiveContinuation(created.ID)
	if err != nil {
		t.Fatalf("active continuation: %v", err)
	}
	if active == nil || active.ID != first.ID {
		t.Fatalf("expected active continuation %q, got %#v", first.ID, active)
	}

	if _, err := svc.UpdateContinuationStatus(first.ID, task.StatusRunning); err != nil {
		t.Fatalf("mark first running: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(first.ID, task.StatusCompleted); err != nil {
		t.Fatalf("mark first completed: %v", err)
	}

	active, err = svc.ActiveContinuation(created.ID)
	if err != nil {
		t.Fatalf("active continuation after completion: %v", err)
	}
	if active != nil {
		t.Fatalf("expected no active continuation after completion, got %#v", active)
	}

	second, err := svc.CreateContinuation(created.ID, "prof-a", "fake", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create second continuation: %v", err)
	}
	if second.Number != 2 {
		t.Fatalf("expected second continuation number 2, got %d", second.Number)
	}

	latest, err := svc.LatestContinuation(created.ID)
	if err != nil {
		t.Fatalf("latest continuation: %v", err)
	}
	if latest == nil || latest.ID != second.ID {
		t.Fatalf("expected latest continuation %q, got %#v", second.ID, latest)
	}
}

func TestTerminalContinuationStatusCannotBeOverwrittenByLateReconciliation(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	createdProject, err := projects.Create("Terminal monotonicity", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	created, err := svc.Create(task.CreateRequest{ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "finish once", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	continuation, err := svc.CreateContinuation(created.ID, "profile", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create Continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatalf("start Continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusCompleted); err != nil {
		t.Fatalf("complete Continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusInterrupted); !errors.Is(err, task.ErrContinuationStatusConflict) {
		t.Fatalf("late reconciliation error = %v, want status conflict", err)
	}
	stored, err := svc.Continuation(continuation.ID)
	if err != nil {
		t.Fatalf("read terminal Continuation: %v", err)
	}
	if stored.Status != task.StatusCompleted {
		t.Fatalf("late reconciliation overwrote terminal status with %q", stored.Status)
	}
}

func TestContinuationRuntimeMetadataIsPersisted(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})
	created, _ := svc.Create(task.CreateRequest{
		ProjectID: proj.ID,

		Type: task.TypePentest, Goal: "g",
		RuntimeProfileID: "prof-a",
		Runner:           task.RunnerSandbox,
	})

	continuation, err := svc.CreateContinuation(created.ID, "prof-a", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create continuation: %v", err)
	}

	updated, err := svc.UpdateContinuationRuntimeMetadata(continuation.ID, "ctr-1", "sess-123", "/tmp/session.jsonl")
	if err != nil {
		t.Fatalf("update continuation metadata: %v", err)
	}
	if updated.ContainerID != "ctr-1" {
		t.Fatalf("expected container id ctr-1, got %q", updated.ContainerID)
	}
	if updated.NativeSessionID != "sess-123" {
		t.Fatalf("expected native session id sess-123, got %q", updated.NativeSessionID)
	}
	if updated.NativeSessionPath != "/tmp/session.jsonl" {
		t.Fatalf("expected native session path /tmp/session.jsonl, got %q", updated.NativeSessionPath)
	}

	latest, err := svc.LatestContinuation(created.ID)
	if err != nil {
		t.Fatalf("latest continuation: %v", err)
	}
	if latest == nil || latest.NativeSessionID != "sess-123" {
		t.Fatalf("expected persisted native session id sess-123, got %#v", latest)
	}
}

// TestReconcileInterruptedStateMarksActiveTasksInterrupted proves the daemon
// startup reconcile: tasks left running/paused/pending by a previous daemon
// instance become interrupted, while already-terminal tasks are untouched.
func TestReconcileInterruptedStateMarksActiveTasksInterrupted(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	marker := &recordingTerminalMarker{}
	svc.SetContinuationTerminalMarker(marker)

	proj, err := projects.Create("Acme", "", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}

	createTaskWithStatus := func(goal string) task.Task {
		created, err := svc.Create(task.CreateRequest{
			ProjectID: proj.ID,

			Type: task.TypePentest, Goal: goal,
			RuntimeProfileID: "profile-1",
			Runner:           task.RunnerSandbox,
		})
		if err != nil {
			t.Fatalf("create task: %v", err)
		}
		return created
	}

	running := createTaskWithStatus("running ghost")
	paused := createTaskWithStatus("paused ghost")
	completed := createTaskWithStatus("done task")
	runningContinuation, err := svc.CreateContinuation(running.ID, "profile-1", "pi", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create running continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(runningContinuation.ID, task.StatusRunning); err != nil {
		t.Fatalf("set running continuation: %v", err)
	}
	if _, err := svc.UpdateStatus(running.ID, task.StatusRunning); err != nil {
		t.Fatalf("set running: %v", err)
	}
	if _, err := svc.UpdateStatus(paused.ID, task.StatusPaused); err != nil {
		t.Fatalf("set paused: %v", err)
	}
	if _, err := svc.UpdateStatus(completed.ID, task.StatusCompleted); err != nil {
		t.Fatalf("set completed: %v", err)
	}

	result, err := svc.ReconcileInterruptedStateExcept(nil)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(result.Tasks) != 2 {
		t.Fatalf("expected 2 interrupted tasks, got %d", len(result.Tasks))
	}

	runningGot, _ := svc.Get(running.ID)
	pausedGot, _ := svc.Get(paused.ID)
	completedGot, _ := svc.Get(completed.ID)
	if runningGot.Status != task.StatusInterrupted {
		t.Fatalf("expected running task -> interrupted, got %q", runningGot.Status)
	}
	runningContinuationGot, err := svc.LatestContinuation(running.ID)
	if err != nil {
		t.Fatalf("latest running continuation: %v", err)
	}
	if runningContinuationGot == nil || runningContinuationGot.Status != task.StatusInterrupted {
		t.Fatalf("expected running continuation -> interrupted, got %#v", runningContinuationGot)
	}
	if len(marker.continuationIDs) != 1 || marker.continuationIDs[0] != runningContinuation.ID {
		t.Fatalf("startup reconciliation terminal marker calls = %v", marker.continuationIDs)
	}
	if pausedGot.Status != task.StatusInterrupted {
		t.Fatalf("expected paused task -> interrupted, got %q", pausedGot.Status)
	}
	if completedGot.Status != task.StatusCompleted {
		t.Fatalf("expected completed task untouched, got %q", completedGot.Status)
	}
}

func TestReconcileInterruptedStateClearsStaleActiveContinuations(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	marker := &recordingTerminalMarker{}
	svc.SetContinuationTerminalMarker(marker)

	proj, err := projects.Create("Acme", "", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	created, err := svc.Create(task.CreateRequest{
		ProjectID: proj.ID,

		Type: task.TypePentest, Goal: "already interrupted task",
		RuntimeProfileID: "profile-1",
		Runner:           task.RunnerSandbox,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	continuation, err := svc.CreateContinuation(created.ID, "profile-1", "pi", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatalf("set continuation running: %v", err)
	}
	if _, err := svc.UpdateStatus(created.ID, task.StatusInterrupted); err != nil {
		t.Fatalf("set task interrupted: %v", err)
	}

	result, err := svc.ReconcileInterruptedStateExcept(nil)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(result.Tasks) != 0 {
		t.Fatalf("expected no task status changes, got %d", len(result.Tasks))
	}
	latest, err := svc.LatestContinuation(created.ID)
	if err != nil {
		t.Fatalf("latest continuation: %v", err)
	}
	if latest == nil || latest.Status != task.StatusInterrupted {
		t.Fatalf("expected stale active continuation -> interrupted, got %#v", latest)
	}
	if len(marker.continuationIDs) != 1 || marker.continuationIDs[0] != continuation.ID {
		t.Fatalf("stale reconciliation terminal marker calls = %v", marker.continuationIDs)
	}
}

func TestRestartInterruptionPersistsTerminalEventBeforeReconciliation(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	proj, err := projects.Create("Acme", "", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	created, err := svc.Create(task.CreateRequest{
		ProjectID: proj.ID, Type: task.TypePentest, Goal: "restart ordering", RuntimeProfileID: "profile-1", Runner: task.RunnerSandbox,
	})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	continuation, err := svc.CreateContinuation(created.ID, "profile-1", "pi", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create Continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatalf("start Continuation: %v", err)
	}
	if _, err := svc.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatalf("start Task: %v", err)
	}

	marker := &restartOrderingTerminalMarker{tasks: svc}
	svc.SetContinuationTerminalMarker(marker)
	if _, err := svc.ReconcileInterruptedStateExcept(nil); err != nil {
		t.Fatalf("reconcile restart state: %v", err)
	}
	if !marker.eventVisible {
		t.Fatal("daemon_restart terminal Event was not visible before reconciliation")
	}
}

func TestReconcileInterruptedStateIgnoresTerminalSandboxContainers(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	proj, err := projects.Create("Acme", "", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	created, err := svc.Create(task.CreateRequest{
		ProjectID: proj.ID,

		Type: task.TypePentest, Goal: "completed sandbox task",
		RuntimeProfileID: "profile-1",
		Runner:           task.RunnerSandbox,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	continuation, err := svc.CreateContinuation(created.ID, "profile-1", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationRuntimeMetadata(continuation.ID, "ctr-completed", "", ""); err != nil {
		t.Fatalf("set continuation container: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusCompleted); err != nil {
		t.Fatalf("set continuation completed: %v", err)
	}
	if _, err := svc.UpdateStatus(created.ID, task.StatusCompleted); err != nil {
		t.Fatalf("set task completed: %v", err)
	}

	reconciled, err := svc.ReconcileInterruptedStateExcept(nil)
	if err != nil {
		t.Fatalf("reconcile: %v", err)
	}
	if len(reconciled.Tasks) != 0 {
		t.Fatalf("expected no task status changes, got %d", len(reconciled.Tasks))
	}
	if len(reconciled.Continuations) != 0 {
		t.Fatalf("expected no terminal continuation cleanup candidates, got %#v", reconciled.Continuations)
	}
}

func TestReconcileInterruptedStateExceptPreservesOwnedTaskAndReturnsHostIdentity(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("Acme", "", project.Scope{}, project.Defaults{})

	owned, _ := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "owned", RuntimeProfileID: "profile", Runner: task.RunnerHost})
	ownedContinuation, _ := svc.CreateContinuation(owned.ID, "profile", "codex", task.RunnerHost)
	_, _ = svc.UpdateContinuationRuntimeMetadata(ownedContinuation.ID, "41001", "native-owned", "")
	_, _ = svc.UpdateContinuationStatus(ownedContinuation.ID, task.StatusRunning)
	_, _ = svc.UpdateStatus(owned.ID, task.StatusRunning)

	stale, _ := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "stale", RuntimeProfileID: "profile", Runner: task.RunnerHost})
	staleContinuation, _ := svc.CreateContinuation(stale.ID, "profile", "codex", task.RunnerHost)
	_, _ = svc.UpdateContinuationRuntimeMetadata(staleContinuation.ID, "41002", "native-stale", "")
	_, _ = svc.UpdateContinuationStatus(staleContinuation.ID, task.StatusRunning)
	_, _ = svc.UpdateStatus(stale.ID, task.StatusRunning)

	result, err := svc.ReconcileInterruptedStateExcept([]string{"", owned.ID, owned.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Tasks) != 1 || result.Tasks[0].ID != stale.ID {
		t.Fatalf("interrupted Tasks = %#v", result.Tasks)
	}
	if len(result.Continuations) != 1 || result.Continuations[0].ID != staleContinuation.ID ||
		result.Continuations[0].Runner != task.RunnerHost || result.Continuations[0].ContainerID != "41002" {
		t.Fatalf("runtime cleanup candidates = %#v", result.Continuations)
	}
	ownedAfter, _ := svc.Get(owned.ID)
	ownedContinuationAfter, _ := svc.LatestContinuation(owned.ID)
	if ownedAfter.Status != task.StatusRunning || ownedContinuationAfter == nil || ownedContinuationAfter.Status != task.StatusRunning {
		t.Fatalf("owned Runtime was interrupted: Task=%#v Continuation=%#v", ownedAfter, ownedContinuationAfter)
	}
}

func TestTerminalContinuationClosesBoundCapabilities(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	marker := &recordingTerminalMarker{}
	svc.SetContinuationTerminalMarker(marker)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})
	created, _ := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "g", Runner: task.RunnerSandbox})
	continuation, err := svc.CreateContinuation(created.ID, "prof-a", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatalf("create continuation: %v", err)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatalf("mark running: %v", err)
	}
	if len(marker.continuationIDs) != 0 {
		t.Fatalf("non-terminal status closed capabilities: %v", marker.continuationIDs)
	}
	if _, err := svc.UpdateContinuationStatus(continuation.ID, task.StatusCompleted); err != nil {
		t.Fatalf("mark completed: %v", err)
	}
	if len(marker.continuationIDs) != 1 || marker.continuationIDs[0] != continuation.ID {
		t.Fatalf("terminal marker calls = %v", marker.continuationIDs)
	}
}
