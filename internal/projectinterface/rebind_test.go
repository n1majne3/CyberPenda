package projectinterface_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"pentest/internal/project"
	"pentest/internal/projectinterface"
	"pentest/internal/session"
	"pentest/internal/store"
	"pentest/internal/task"
)

func TestGrantStoreRebindAndAuthorizeTaskContinuation(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	projects := project.NewService(db)
	createdProject, err := projects.Create("P", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	tasks := task.NewService(db, projects)
	createdTask, err := tasks.Create(task.CreateRequest{
		ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "test", Runner: task.RunnerSandbox, RuntimeProfileID: "profile-1",
	})
	if err != nil {
		t.Fatal(err)
	}
	_, first, err := tasks.CreateContinuationLaunchWithoutBlackboard(context.Background(), task.ContinuationLaunchRequest{
		ProjectID: createdProject.ID, TaskID: createdTask.ID, RuntimeProfileID: "profile-1",
		RuntimeProvider: "codex", Runner: task.RunnerSandbox, RuntimeConfig: map[string]any{},
	})
	if err != nil {
		t.Fatal(err)
	}
	second, err := tasks.CreateReplacementContinuation(first)
	if err != nil {
		t.Fatal(err)
	}

	grants := projectinterface.NewGrantStore(
		db,
		fixedClock{now: time.Date(2026, time.August, 2, 1, 2, 3, 0, time.UTC)},
		fixedIDs{value: "grant-task-1"},
		fixedTokens{value: "task-secret"},
	)
	token, _, err := grants.Issue(context.Background(), projectinterface.IssueGrantRequest{
		ProjectID: createdProject.ID, TaskID: createdTask.ID, ContinuationID: first.ID,
		RuntimeConfigVersionID: first.RuntimeConfigVersionID, RuntimeProfileID: first.RuntimeProfileID,
		RuntimePluginID: "codex", Runner: string(first.Runner), Access: projectinterface.GrantAccessFull,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.MarkContinuationTerminal(context.Background(), first.ID); err != nil {
		t.Fatal(err)
	}
	if err := grants.RebindContinuation(context.Background(), first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	resolved, err := grants.Resolve(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ContinuationID != second.ID || resolved.Status() != projectinterface.GrantStatusOpen {
		t.Fatalf("rebound grant = %#v", resolved)
	}
	if err := grants.AuthorizeContinuationBinding(context.Background(), createdProject.ID, createdTask.ID, second.ID); err != nil {
		t.Fatalf("AuthorizeContinuationBinding failed: %v", err)
	}
	if err := grants.AuthorizeContinuationBinding(context.Background(), createdProject.ID, "wrong-task", second.ID); err == nil {
		t.Fatal("expected wrong task to fail authorization")
	}
}

func TestGrantStoreRebindAndAuthorizeSessionContinuation(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	sessions := session.NewService(db, filepath.Join(t.TempDir(), "sessions"))
	created, err := sessions.Create(session.CreateRequest{Input: "investigate"})
	if err != nil {
		t.Fatal(err)
	}
	first, err := sessions.CreateContinuation(created.ID, "profile-1", "pi", session.RunnerSandbox, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := sessions.CreateReplacementContinuation(first, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}

	grants := projectinterface.NewGrantStore(
		db,
		fixedClock{now: time.Date(2026, time.August, 2, 1, 2, 3, 0, time.UTC)},
		fixedIDs{value: "grant-session-2"},
		fixedTokens{value: "session-secret-2"},
	)
	token, _, err := grants.IssueSession(context.Background(), projectinterface.IssueSessionGrantRequest{
		SessionID: created.ID, ContinuationID: first.ID,
		RuntimeConfigVersionID: first.RuntimeConfigID, RuntimeProfileID: first.RuntimeProfileID,
		RuntimePluginID: "pi", Runner: string(first.Runner), Access: projectinterface.GrantAccessFull,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.MarkContinuationTerminal(context.Background(), first.ID); err != nil {
		t.Fatal(err)
	}
	if err := grants.RebindSessionContinuation(context.Background(), created.ID, first.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	resolved, err := grants.Resolve(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	if resolved.ContinuationID != second.ID || resolved.Status() != projectinterface.GrantStatusOpen {
		t.Fatalf("rebound session grant = %#v", resolved)
	}
	if err := grants.AuthorizeSessionContinuationBinding(context.Background(), created.ID, second.ID); err != nil {
		t.Fatalf("AuthorizeSessionContinuationBinding failed: %v", err)
	}
	if err := grants.AuthorizeSessionContinuationBinding(context.Background(), "other-session", second.ID); err == nil {
		t.Fatal("expected wrong session to fail authorization")
	}
}
