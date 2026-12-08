package task_test

import (
	"errors"
	"testing"

	"pentest/internal/project"
	"pentest/internal/task"
)

func TestNoProgressRecoveryRunControlRoundTripAndValidation(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	projectID, err := projects.Create("Recovery", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	created, err := svc.Create(task.CreateRequest{
		ProjectID: projectID.ID, Type: task.TypePentest, Goal: "recover a stalled runtime", Runner: task.RunnerSandbox,
		RunControls: task.RunControls{NoProgressRecoverySeconds: 180},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	fetched, err := svc.Get(created.ID)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if fetched.RunControls.NoProgressRecoverySeconds != 180 {
		t.Fatalf("NoProgressRecoverySeconds = %d, want 180", fetched.RunControls.NoProgressRecoverySeconds)
	}
	for _, seconds := range []int{-1, int(^uint(0) >> 1)} {
		_, err = svc.Create(task.CreateRequest{
			ProjectID: projectID.ID, Type: task.TypePentest, Goal: "invalid recovery control", Runner: task.RunnerSandbox,
			RunControls: task.RunControls{NoProgressRecoverySeconds: seconds},
		})
		if !errors.Is(err, task.ErrInvalidRunControls) {
			t.Fatalf("invalid recovery control %d error = %v", seconds, err)
		}
	}
}

func TestListRunningNoProgressRecoveryTasksFiltersOptInAndLifecycle(t *testing.T) {
	db := newStore(t)
	projects := project.NewService(db)
	svc := task.NewService(db, projects)
	projectID, err := projects.Create("Recovery scan", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	create := func(goal string, seconds int) task.Task {
		created, err := svc.Create(task.CreateRequest{
			ProjectID: projectID.ID, Type: task.TypePentest, Goal: goal, Runner: task.RunnerSandbox,
			RunControls: task.RunControls{NoProgressRecoverySeconds: seconds},
		})
		if err != nil {
			t.Fatalf("create %s: %v", goal, err)
		}
		return created
	}
	running := create("running opted in", 120)
	optedOut := create("running opted out", 0)
	pending := create("pending opted in", 120)
	for _, item := range []task.Task{running, optedOut} {
		if _, err := svc.UpdateStatus(item.ID, task.StatusRunning); err != nil {
			t.Fatalf("mark running: %v", err)
		}
	}
	got, err := svc.ListRunningNoProgressRecoveryTasks()
	if err != nil {
		t.Fatalf("list recovery tasks: %v", err)
	}
	if len(got) != 1 || got[0].ID != running.ID {
		t.Fatalf("recovery tasks = %#v, want only %s", got, running.ID)
	}
	if optedOut.ID == running.ID || pending.ID == running.ID {
		t.Fatal("test fixture collapsed task identity")
	}
}
