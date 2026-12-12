package task_test

import (
	"math/rand"
	"testing"
	"testing/quick"

	"pentest/internal/project"
	"pentest/internal/task"
)

func TestProviderEventBindsHighestActiveContinuationOrFailsClosedProperty(t *testing.T) {
	property := func(seed int64, countInput uint, text string) bool {
		random := rand.New(rand.NewSource(seed))
		db := newStore(t)
		projects := project.NewService(db)
		service := task.NewService(db, projects)
		ownerProject, err := projects.Create("Provider events", "", project.Scope{}, project.Defaults{})
		if err != nil {
			t.Fatal(err)
		}
		owner, err := service.Create(task.CreateRequest{ProjectID: ownerProject.ID, Type: task.TypePentest, Goal: "g", Runner: task.RunnerSandbox})
		if err != nil {
			t.Fatal(err)
		}
		count := 1 + int(countInput%4)
		statuses := []task.Status{
			task.StatusPending, task.StatusRunning, task.StatusPaused,
			task.StatusCompleted, task.StatusFailed, task.StatusStopped, task.StatusInterrupted,
		}
		continuations := make([]task.TaskContinuation, count)
		assigned := make([]task.Status, count)
		for index := range continuations {
			continuations[index], err = service.CreateContinuation(owner.ID, "", "fake", task.RunnerSandbox)
			if err != nil {
				t.Fatal(err)
			}
			assigned[index] = statuses[random.Intn(len(statuses))]
			if assigned[index] != task.StatusPending {
				if _, err := service.UpdateContinuationStatus(continuations[index].ID, assigned[index]); err != nil {
					t.Fatal(err)
				}
			}
		}
		want := ""
		for index, continuation := range continuations {
			if assigned[index] == task.StatusPending || assigned[index] == task.StatusRunning || assigned[index] == task.StatusPaused {
				want = continuation.ID
			}
		}
		before, err := service.Events(owner.ID)
		if err != nil {
			t.Fatal(err)
		}
		event, err := service.AppendProviderEvent(owner.ID, task.EventKindRuntimeOutput, task.EventPayload{"text": text})
		after, readErr := service.Events(owner.ID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		if want == "" {
			return err != nil && len(after) == len(before)
		}
		return err == nil && event.ContinuationID == want && len(after) == len(before)+1 && after[len(after)-1].ContinuationID == want
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 30, Rand: rand.New(rand.NewSource(8))}); err != nil {
		t.Fatal(err)
	}
}
