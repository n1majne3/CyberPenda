package execution

import (
	"context"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pentest/internal/store"
)

type fakeLauncher struct {
	mu        sync.Mutex
	processes map[string]*fakeProcess
}

type fakeProcess struct {
	done chan error
}

func (process *fakeProcess) Wait() error { return <-process.done }

func newFakeLauncher() *fakeLauncher {
	return &fakeLauncher{processes: map[string]*fakeProcess{}}
}

func (launcher *fakeLauncher) Launch(_ context.Context, _, _, executionID string) (SupervisorProcess, error) {
	process := &fakeProcess{done: make(chan error, 1)}
	launcher.mu.Lock()
	launcher.processes[executionID] = process
	launcher.mu.Unlock()
	return process, nil
}

func (launcher *fakeLauncher) process(t *testing.T, executionID string) *fakeProcess {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		launcher.mu.Lock()
		process := launcher.processes[executionID]
		launcher.mu.Unlock()
		if process != nil {
			return process
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("supervisor process was not launched")
	return nil
}

func executionFixture(t *testing.T) (*store.DB, *Service, *fakeLauncher) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.Exec(`INSERT INTO task_continuations (
		id, task_id, number, runtime_profile_id, runtime_provider, runner, status, container_id, started_at, updated_at
	) VALUES ('cont-1','task-1',1,'profile','pi','sandbox','running','container-1','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	launcher := newFakeLauncher()
	service := NewService(db, "docker")
	service.SetLauncherForTest(launcher)
	service.SetCleanupWaitForTest(120 * time.Millisecond)
	return db, service, launcher
}

func TestReconcileInterruptedMarksActiveHandlesOrphaned(t *testing.T) {
	_, service, launcher := executionFixture(t)
	record, err := service.Create(t.Context(), OwnerKindTask, "task-1", "cont-1", CreateInput{Command: "sleep 10", Cwd: "/task/workdir"})
	if err != nil {
		t.Fatal(err)
	}
	count, err := service.ReconcileInterrupted(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("reconciled count = %d, want 1", count)
	}
	after, err := service.Get(t.Context(), record.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != StatusOrphaned || after.CleanupStatus != CleanupUnconfirmed {
		t.Fatalf("reconciled record: %+v", after)
	}
	launcher.process(t, record.ID).done <- nil
}

func TestExecutionLifecycleAndIdempotentCreate(t *testing.T) {
	_, service, launcher := executionFixture(t)
	input := CreateInput{Command: "echo hello", Cwd: "/task/workdir", IdempotencyKey: "same"}
	created, err := service.Create(t.Context(), OwnerKindTask, "task-1", "cont-1", input)
	if err != nil {
		t.Fatal(err)
	}
	if created.Status != StatusQueued || created.ID == "" || created.ArtifactPath == "" {
		t.Fatalf("created record: %+v", created)
	}
	process := launcher.process(t, created.ID)
	replayed, err := service.Create(t.Context(), OwnerKindTask, "task-1", "cont-1", input)
	if err != nil {
		t.Fatal(err)
	}
	if replayed.ID != created.ID {
		t.Fatalf("idempotent replay created %q, want %q", replayed.ID, created.ID)
	}
	started, err := service.ApplyEvent(t.Context(), created.ID, EventInput{Type: "start", SupervisorPID: 10, CommandPID: 11})
	if err != nil {
		t.Fatal(err)
	}
	if started.Status != StatusRunning {
		t.Fatalf("started status %q", started.Status)
	}
	exit := 0
	finished, err := service.ApplyEvent(t.Context(), created.ID, EventInput{
		Type: "finish", Status: StatusCompleted, ExitCode: &exit, ArtifactPath: created.ArtifactPath,
		Preview: "hello\n", OutputBytes: 6, CleanupStatus: CleanupProcessGroupReaped,
	})
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != StatusCompleted || finished.Preview != "hello\n" || finished.ExitCode == nil || *finished.ExitCode != 0 {
		t.Fatalf("finished record: %+v", finished)
	}
	process.done <- nil
}

func TestUnconfirmedCleanupBecomesOrphaned(t *testing.T) {
	_, service, launcher := executionFixture(t)
	created, err := service.Create(t.Context(), OwnerKindTask, "task-1", "cont-1", CreateInput{Command: "sleep 30", Cwd: "/task/workdir"})
	if err != nil {
		t.Fatal(err)
	}
	process := launcher.process(t, created.ID)
	if _, err := service.ApplyEvent(t.Context(), created.ID, EventInput{Type: "start", SupervisorPID: 10, CommandPID: 11}); err != nil {
		t.Fatal(err)
	}
	exit := 143
	finished, err := service.ApplyEvent(t.Context(), created.ID, EventInput{
		Type: "finish", Status: StatusCanceled, ExitCode: &exit, ArtifactPath: created.ArtifactPath,
		CleanupStatus: CleanupUnconfirmed, CleanupDetail: "process group still exists",
	})
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != StatusOrphaned {
		t.Fatalf("unconfirmed cancellation status %q, want orphaned", finished.Status)
	}
	process.done <- nil
}

func TestStopOwnerSealsCancelsAndReportsOrphaned(t *testing.T) {
	_, service, launcher := executionFixture(t)
	created, err := service.Create(t.Context(), OwnerKindTask, "task-1", "cont-1", CreateInput{Command: "sleep 30", Cwd: "/task/workdir"})
	if err != nil {
		t.Fatal(err)
	}
	_ = launcher.process(t, created.ID)
	if _, err := service.ApplyEvent(t.Context(), created.ID, EventInput{Type: "start", SupervisorPID: 10, CommandPID: 11}); err != nil {
		t.Fatal(err)
	}
	reports, err := service.StopOwner(t.Context(), OwnerKindTask, "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if len(reports) != 1 || reports[0].Status != "orphaned" || reports[0].Orphaned != 1 {
		t.Fatalf("cleanup reports: %+v", reports)
	}
	record, err := service.Get(t.Context(), created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if record.Status != StatusOrphaned || record.CancelRequestedAt == "" {
		t.Fatalf("stopped record: %+v", record)
	}
	if _, err := service.Create(t.Context(), OwnerKindTask, "task-1", "cont-1", CreateInput{Command: "echo no", Cwd: "/task/workdir"}); err == nil {
		t.Fatal("sealed continuation accepted a new execution")
	}
}

func TestConfirmedCleanupCanResolveOrphanedHandle(t *testing.T) {
	_, service, launcher := executionFixture(t)
	created, err := service.Create(t.Context(), OwnerKindTask, "task-1", "cont-1", CreateInput{Command: "sleep 30", Cwd: "/task/workdir"})
	if err != nil {
		t.Fatal(err)
	}
	process := launcher.process(t, created.ID)
	if _, err := service.ApplyEvent(t.Context(), created.ID, EventInput{Type: "start", SupervisorPID: 10, CommandPID: 11}); err != nil {
		t.Fatal(err)
	}
	exit := 143
	if _, err := service.ApplyEvent(t.Context(), created.ID, EventInput{
		Type: "finish", Status: StatusCanceled, ExitCode: &exit, ArtifactPath: created.ArtifactPath,
		CleanupStatus: CleanupUnconfirmed, CleanupDetail: "confirmation delayed",
	}); err != nil {
		t.Fatal(err)
	}
	finished, err := service.ApplyEvent(t.Context(), created.ID, EventInput{
		Type: "finish", Status: StatusCanceled, ExitCode: &exit, ArtifactPath: created.ArtifactPath,
		CleanupStatus: CleanupProcessGroupReaped,
	})
	if err != nil {
		t.Fatal(err)
	}
	if finished.Status != StatusCanceled || finished.CleanupStatus != CleanupProcessGroupReaped {
		t.Fatalf("resolved record: %+v", finished)
	}
	count, err := service.CountUnfinishedForTask(t.Context(), "task-1")
	if err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("unfinished count = %d, want 0", count)
	}
	process.done <- nil
}

func TestSelectExecutionContainerCLIUsesEngineThatOwnsContainer(t *testing.T) {
	probed := []string{}
	selected := selectExecutionContainerCLI(t.Context(), "docker", "container-1", func(_ context.Context, cli, containerID string) bool {
		probed = append(probed, cli)
		return cli == "podman" && containerID == "container-1"
	})
	if selected != "podman" {
		t.Fatalf("selected CLI = %q, want podman", selected)
	}
	if len(probed) != 2 || probed[0] != "docker" || probed[1] != "podman" {
		t.Fatalf("probed CLIs = %#v", probed)
	}
}

func TestSelectExecutionContainerCLIKeepsDefaultWhenNoProbeMatches(t *testing.T) {
	selected := selectExecutionContainerCLI(t.Context(), "docker", "missing", func(context.Context, string, string) bool { return false })
	if selected != "docker" {
		t.Fatalf("selected CLI = %q, want docker", selected)
	}
}
