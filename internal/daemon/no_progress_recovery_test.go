package daemon

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

func enableNoProgressRecovery(t *testing.T, server *Server, created task.Task, seconds int) task.Task {
	t.Helper()
	created.RunControls.NoProgressRecoverySeconds = seconds
	raw, err := json.Marshal(created.RunControls)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`UPDATE tasks SET run_controls_json=? WHERE id=?`, string(raw), created.ID); err != nil {
		t.Fatalf("enable no-progress recovery: %v", err)
	}
	return created
}

func countSteeringModes(t *testing.T, server *Server, taskID, mode string) int {
	t.Helper()
	events, err := server.tasks.Events(taskID)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	count := 0
	for _, event := range events {
		if event.Kind == task.EventKindSteering && event.Payload["phase"] == "steering_applied" && event.Payload["mode"] == mode {
			count++
		}
	}
	return count
}

func waitForSteeringModeCount(t *testing.T, server *Server, taskID, mode string, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if countSteeringModes(t, server, taskID, mode) >= want {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("steering mode %s count never reached %d", mode, want)
}

func noProgressProviderRequests(session *fakeprovider.Session) []runtime.ProviderSessionRequest {
	requests := session.LastRequests()
	filtered := make([]runtime.ProviderSessionRequest, 0, len(requests))
	for _, request := range requests {
		if strings.HasPrefix(request.RequestID, "runtime-no-progress-") {
			filtered = append(filtered, request)
		}
	}
	return filtered
}

func TestNoProgressRecoveryInterruptsLiveBusyRuntimeWithBoundedAttempts(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-session",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	adapter := runtime.NewProviderSessionRunAdapter(session, closed)
	factory := &activitySessionFactory{session: session, adapter: adapter, provider: runtimeprofile.ProviderCodex, runner: task.RunnerSandbox}
	server, created, _ := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, task.RunnerSandbox, factory)
	created = enableNoProgressRecovery(t, server, created, 3600)
	launchActivityTask(t, server, created)

	start := time.Now()
	server.scanNoProgressRecoveryTasks(context.Background(), start)
	_, err := server.tasks.AppendEvent(created.ID, task.EventKindConversation, task.EventPayload{"role": "user", "text": "control input"})
	if err != nil {
		t.Fatalf("append control input: %v", err)
	}
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(30*time.Minute))
	if got := countSteeringModes(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace)); got != 0 {
		t.Fatalf("early interrupt count = %d, want 0", got)
	}

	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(61*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 1)
	active, err := server.tasks.ActiveContinuation(created.ID)
	if err != nil {
		t.Fatalf("read active continuation: %v", err)
	}
	if active == nil || active.Number < 2 {
		t.Fatalf("interrupt replacement did not advance the continuation: %#v", active)
	}
	events, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatalf("list events after first recovery: %v", err)
	}
	requestSeen := false
	appliedSeen := false
	for _, event := range events {
		if event.Kind == task.EventKindConversation && event.Payload["delivery"] == "native_steer" && event.Payload["submitted_by"] == "runtime-no-progress-watchdog" {
			requestSeen = true
		}
		if event.Kind == task.EventKindSteering && event.Payload["phase"] == "steering_applied" {
			appliedSeen = true
			if !requestSeen {
				t.Fatal("steering applied before its durable conversation acceptance")
			}
		}
	}
	if !requestSeen || !appliedSeen {
		t.Fatalf("missing recovery acceptance/application events: request=%v applied=%v", requestSeen, appliedSeen)
	}

	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(62*time.Minute))
	if got := countSteeringModes(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace)); got != 1 {
		t.Fatalf("interrupt count before cooldown = %d, want 1", got)
	}
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(121*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 2)
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(181*time.Minute))
	time.Sleep(50 * time.Millisecond)
	if got := countSteeringModes(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace)); got != 2 {
		t.Fatalf("interrupt count after budget exhaustion = %d, want bounded 2", got)
	}

	combined := ""
	for _, event := range events {
		if text, ok := event.Payload["text"].(string); ok {
			combined += text + "\n"
		}
		if directive, ok := event.Payload["directive"].(string); ok {
			combined += directive + "\n"
		}
	}
	for _, hostedOnly := range []string{"tsecbench", "pentest-tsecbench-client", "score", "ledger.tsv"} {
		if strings.Contains(strings.ToLower(combined), hostedOnly) {
			t.Fatalf("hosted-only recovery text %q leaked into core events:\n%s", hostedOnly, combined)
		}
	}
}

func TestNoProgressRecoveryProgressResetsStallBudget(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-progress-session",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	adapter := runtime.NewProviderSessionRunAdapter(session, closed)
	factory := &activitySessionFactory{session: session, adapter: adapter, provider: runtimeprofile.ProviderCodex, runner: task.RunnerSandbox}
	server, created, _ := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, task.RunnerSandbox, factory)
	created = enableNoProgressRecovery(t, server, created, 3600)
	launchActivityTask(t, server, created)

	start := time.Now()
	server.scanNoProgressRecoveryTasks(context.Background(), start)
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(61*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 1)
	if _, err := server.tasks.AppendEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{"stream": "stdout", "text": "ordinary runtime output"}); err != nil {
		t.Fatalf("append forward progress: %v", err)
	}
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(62*time.Minute))
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(122*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 2)
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(182*time.Minute))
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(242*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 3)
}

func TestNoProgressRecoveryFallsBackToDaemonChosenSteerMode(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-fallback-session",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InTurnSteer: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	adapter := runtime.NewProviderSessionRunAdapter(session, closed)
	factory := &activitySessionFactory{session: session, adapter: adapter, provider: runtimeprofile.ProviderCodex, runner: task.RunnerSandbox}
	server, created, _ := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, task.RunnerSandbox, factory)
	created = enableNoProgressRecovery(t, server, created, 3600)
	launchActivityTask(t, server, created)

	start := time.Now()
	server.scanNoProgressRecoveryTasks(context.Background(), start)
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(61*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInTurnSteer), 1)
}

func TestNoProgressRecoveryIsDisabledUnlessTaskOptsIn(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-opt-out-session",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	adapter := runtime.NewProviderSessionRunAdapter(session, closed)
	factory := &activitySessionFactory{session: session, adapter: adapter, provider: runtimeprofile.ProviderCodex, runner: task.RunnerSandbox}
	server, created, _ := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, task.RunnerSandbox, factory)
	launchActivityTask(t, server, created)

	start := time.Now()
	server.scanNoProgressRecoveryTasks(context.Background(), start)
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(61*time.Minute))
	time.Sleep(50 * time.Millisecond)
	if got := countSteeringModes(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace)); got != 0 {
		t.Fatalf("opt-out interrupt count = %d, want 0", got)
	}
}

func TestNoProgressRecoveryDoesNotQueueDuplicateWhileSteeringIsInFlight(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-inflight-session", ManualAcknowledge: true,
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	adapter := runtime.NewProviderSessionRunAdapter(session, closed)
	factory := &activitySessionFactory{session: session, adapter: adapter, provider: runtimeprofile.ProviderCodex, runner: task.RunnerSandbox}
	server, created, _ := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, task.RunnerSandbox, factory)
	created = enableNoProgressRecovery(t, server, created, 3600)
	launchActivityTask(t, server, created)

	start := time.Now()
	server.scanNoProgressRecoveryTasks(context.Background(), start)
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(61*time.Minute))
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) && len(noProgressProviderRequests(session)) == 0 {
		time.Sleep(10 * time.Millisecond)
	}
	requests := noProgressProviderRequests(session)
	if len(requests) != 1 {
		t.Fatalf("in-flight recovery request count = %d, want 1", len(requests))
	}
	server.scanNoProgressRecoveryTasks(context.Background(), start.Add(121*time.Minute))
	time.Sleep(50 * time.Millisecond)
	if got := len(noProgressProviderRequests(session)); got != 1 {
		t.Fatalf("duplicate in-flight recovery request count = %d, want 1", got)
	}
	if err := session.Acknowledge(requests[0].RequestID); err != nil {
		t.Fatalf("acknowledge recovery: %v", err)
	}
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 1)
}
