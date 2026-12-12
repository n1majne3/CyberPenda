package task_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"pentest/internal/project"
	"pentest/internal/store"
	"pentest/internal/task"
)

type recordingTerminalMarker struct {
	continuationIDs []string
}

func (m *recordingTerminalMarker) MarkContinuationTerminal(_ context.Context, continuationID string) error {
	m.continuationIDs = append(m.continuationIDs, continuationID)
	return nil
}

type restartOrderingTerminalMarker struct {
	tasks        *task.Service
	reason       string
	eventVisible bool
}

func (r *restartOrderingTerminalMarker) MarkContinuationTerminal(_ context.Context, continuationID string) error {
	continuation, err := r.tasks.Continuation(continuationID)
	if err != nil {
		return err
	}
	events, err := r.tasks.Events(continuation.TaskID)
	if err != nil {
		return err
	}
	for _, event := range events {
		if event.ContinuationID == continuationID && event.Kind == task.EventKindLifecycle &&
			event.Payload["phase"] == "interrupted" && event.Payload["reason"] == "daemon_restart" {
			r.eventVisible = true
		}
	}
	return nil
}

func newStore(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Fatalf("close store: %v", err)
		}
	})
	return db
}
func TestGetReturnsPersistedTask(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})

	created, err := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "enumerate", RuntimeProfileID: "prof", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatalf("create: %v", err)
	}

	fetched, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if fetched.Goal != "enumerate" {
		t.Fatalf("expected goal, got %q", fetched.Goal)
	}
	if got := fetched.ScopeSnapshot.Domains; len(got) != 1 || got[0] != "example.com" {
		t.Fatalf("expected scope snapshot persisted, got %#v", got)
	}
}

func TestGetMissingReturnsNotFound(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	_, err := svc.Get("missing")
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

func TestListForProjectReturnsTasksInCreationOrder(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})

	if _, err := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "first", Runner: task.RunnerSandbox}); err != nil {
		t.Fatalf("create first: %v", err)
	}
	if _, err := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "second", Runner: task.RunnerSandbox}); err != nil {
		t.Fatalf("create second: %v", err)
	}

	tasks, err := svc.ListForProject(proj.ID)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(tasks) != 2 {
		t.Fatalf("expected 2 tasks, got %d", len(tasks))
	}
	if tasks[0].Goal != "first" || tasks[1].Goal != "second" {
		t.Fatalf("expected creation order, got %q then %q", tasks[0].Goal, tasks[1].Goal)
	}
}

// TestAppendEventStoresEventsInOrder proves task events are appended with a
// monotonically increasing sequence and read back in order.
func TestAppendEventStoresEventsInOrder(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})
	created, _ := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "g", Runner: task.RunnerSandbox})

	if _, err := svc.AppendEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{"text": "started"}); err != nil {
		t.Fatalf("append first: %v", err)
	}
	if _, err := svc.AppendEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{"text": "working"}); err != nil {
		t.Fatalf("append second: %v", err)
	}

	events, err := svc.Events(created.ID)
	if err != nil {
		t.Fatalf("events: %v", err)
	}
	if len(events) != 2 {
		t.Fatalf("expected 2 events, got %d", len(events))
	}
	if events[0].Seq != 1 || events[1].Seq != 2 {
		t.Fatalf("expected seq 1 then 2, got %d then %d", events[0].Seq, events[1].Seq)
	}
	if events[0].Payload["text"] != "started" || events[1].Payload["text"] != "working" {
		t.Fatalf("expected payload preserved in order, got %#v", events)
	}
}

// TestHistoryEventWindowReadsOnlyTheRequestedProjectionWindow proves History
// reads use a keyset-bounded database query. Unrelated conversation Events do
// not consume the Timeline limit or move its projection cursor.
func TestHistoryEventWindowReadsOnlyTheRequestedProjectionWindow(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})
	created, _ := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "g", Runner: task.RunnerSandbox})

	for index := 1; index <= 5; index++ {
		if _, err := svc.AppendEvent(created.ID, task.EventKindLifecycle, task.EventPayload{"phase": index}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := svc.AppendEvent(created.ID, task.EventKindConversation, task.EventPayload{"role": "assistant", "text": "irrelevant"}); err != nil {
		t.Fatal(err)
	}

	window, err := svc.HistoryEventWindow(created.ID, task.EventWindowQuery{
		Projection: task.EventProjectionTimeline,
		Limit:      3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(window.Events) != 3 || window.Events[0].Seq != 3 || window.Events[2].Seq != 5 {
		t.Fatalf("initial Timeline Event window = %#v, want seqs 3..5", window.Events)
	}
	if window.Cursor != 5 || !window.HasOlder {
		t.Fatalf("initial Timeline Event window cursor=%d has_older=%t, want 5/true", window.Cursor, window.HasOlder)
	}

	delta, err := svc.HistoryEventWindow(created.ID, task.EventWindowQuery{
		Projection: task.EventProjectionTimeline,
		AfterSet:   true,
		After:      3,
		Limit:      1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(delta.Events) != 1 || delta.Events[0].Seq != 4 || !delta.HasNewer || delta.ScanCursor != 4 {
		t.Fatalf("Timeline Event delta = %#v, want seq 4 with more new Events", delta)
	}
}

// TestAppendEventOnUnknownTaskFails proves events cannot be added to a phantom
// task.
func TestAppendEventOnUnknownTaskFails(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)

	_, err := svc.AppendEvent("missing", task.EventKindRuntimeOutput, task.EventPayload{})
	if !errors.Is(err, task.ErrNotFound) {
		t.Fatalf("expected ErrNotFound, got %v", err)
	}
}

// TestRuntimeConfigVersionsIncrementOnProfileSwitch proves a profile switch
// inside a task creates a new runtime config version rather than a new task.
func TestRuntimeConfigVersionsIncrementOnProfileSwitch(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	proj, _ := projects.Create("P", "", project.Scope{}, project.Defaults{})
	created, _ := svc.Create(task.CreateRequest{ProjectID: proj.ID, Type: task.TypePentest, Goal: "g", RuntimeProfileID: "prof-a", Runner: task.RunnerSandbox})

	first, err := svc.RecordRuntimeConfig(created.ID, "prof-a", map[string]any{"model": "a"})
	if err != nil {
		t.Fatalf("record first config: %v", err)
	}
	if first.Version != 1 {
		t.Fatalf("expected first version 1, got %d", first.Version)
	}

	second, err := svc.RecordRuntimeConfig(created.ID, "prof-b", map[string]any{"model": "b"})
	if err != nil {
		t.Fatalf("record second config: %v", err)
	}
	if second.Version != 2 {
		t.Fatalf("expected second version 2, got %d", second.Version)
	}
	if second.RuntimeProfileID != "prof-b" {
		t.Fatalf("expected new profile, got %q", second.RuntimeProfileID)
	}

	versions, err := svc.RuntimeConfigVersions(created.ID)
	if err != nil {
		t.Fatalf("versions: %v", err)
	}
	if len(versions) != 2 {
		t.Fatalf("expected 2 config versions, got %d", len(versions))
	}
	fetched, _ := svc.Get(created.ID)
	if fetched.RuntimeProfileID != "prof-a" {
		t.Fatalf("task original profile must be unchanged; profile switch affects next continuation, got %q", fetched.RuntimeProfileID)
	}
}
