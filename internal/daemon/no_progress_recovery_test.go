package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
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

func steeringModeCount(events []task.Event, mode string) int {
	count := 0
	for _, event := range events {
		if event.Kind == task.EventKindSteering && event.Payload["phase"] == "steering_applied" && event.Payload["mode"] == mode {
			count++
		}
	}
	return count
}

func countSteeringModes(t *testing.T, server *Server, taskID, mode string) int {
	t.Helper()
	events, err := server.tasks.Events(taskID)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	return steeringModeCount(events, mode)
}

func countNoProgressConversations(t *testing.T, server *Server, taskID string) int {
	t.Helper()
	events, err := server.tasks.Events(taskID)
	if err != nil {
		t.Fatalf("list events: %v", err)
	}
	count := 0
	for _, event := range events {
		if event.Kind == task.EventKindConversation && strings.HasPrefix(stringValue(event.Payload["request_id"]), "runtime-no-progress-") {
			count++
		}
	}
	return count
}

func waitForSteeringModeCount(t *testing.T, server *Server, taskID, mode string, want int) {
	t.Helper()
	waitForTaskEvent(t, server, taskID, func(events []task.Event) bool {
		return steeringModeCount(events, mode) >= want
	})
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

func stringValue(value any) string {
	text, _ := value.(string)
	return text
}

func waitForProviderRequestID(t *testing.T, session *fakeprovider.Session, requestID string) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		for _, request := range session.LastRequests() {
			if request.RequestID == requestID {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("provider request %s never started", requestID)
		}
		<-ticker.C
	}
}

func waitForNoProgressProviderRequestCount(t *testing.T, session *fakeprovider.Session, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		if len(noProgressProviderRequests(session)) >= want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("no-progress provider request count never reached %d", want)
		}
		<-ticker.C
	}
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
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	_, err := server.tasks.AppendEvent(created.ID, task.EventKindConversation, task.EventPayload{"role": "user", "text": "control input"})
	if err != nil {
		t.Fatalf("append control input: %v", err)
	}
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(30*time.Minute))
	if got := countSteeringModes(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace)); got != 0 {
		t.Fatalf("early interrupt count = %d, want 0", got)
	}

	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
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

	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(62*time.Minute))
	if got := countSteeringModes(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace)); got != 1 {
		t.Fatalf("interrupt count before cooldown = %d, want 1", got)
	}
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(121*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 2)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(181*time.Minute))
	if got := countNoProgressConversations(t, server, created.ID); got != 2 {
		t.Fatalf("recovery acceptance count after budget exhaustion = %d, want bounded 2", got)
	}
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
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 1)
	if _, err := server.tasks.AppendEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{"stream": "stdout", "text": "ordinary runtime output"}); err != nil {
		t.Fatalf("append forward progress: %v", err)
	}
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(62*time.Minute))
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(122*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 2)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(182*time.Minute))
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(242*time.Minute))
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
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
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
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	if got := countNoProgressConversations(t, server, created.ID); got != 0 {
		t.Fatalf("opt-out recovery acceptance count = %d, want 0", got)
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
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	waitForNoProgressProviderRequestCount(t, session, 1)
	requests := noProgressProviderRequests(session)
	if len(requests) != 1 {
		t.Fatalf("in-flight recovery request count = %d, want 1", len(requests))
	}
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(121*time.Minute))
	if got := countNoProgressConversations(t, server, created.ID); got != 1 {
		t.Fatalf("duplicate in-flight recovery acceptance count = %d, want 1", got)
	}
	if got := len(noProgressProviderRequests(session)); got != 1 {
		t.Fatalf("duplicate in-flight recovery request count = %d, want 1", got)
	}
	if err := session.Acknowledge(requests[0].RequestID); err != nil {
		t.Fatalf("acknowledge recovery: %v", err)
	}
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 1)
}

func TestNoProgressRecoveryCancelsWhenProgressResumesBeforeDispatch(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-queued-progress-session", ManualAcknowledge: true,
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true, InTurnSteer: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	adapter := runtime.NewProviderSessionRunAdapter(session, closed)
	factory := &activitySessionFactory{session: session, adapter: adapter, provider: runtimeprofile.ProviderCodex, runner: task.RunnerSandbox}
	server, created, mp := newRuntimeActivityFixture(t, runtimeprofile.ProviderCodex, task.RunnerSandbox, factory)
	created = enableNoProgressRecovery(t, server, created, 3600)
	launchActivityTask(t, server, created)

	start := time.Now()
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	operatorBody := `{"request_id":"operator-before-watchdog","message":"continue","model_provider_id":` + quoteJSON(mp.ID) + `,"model":"gpt-test","reasoning_effort":"medium"}`
	operatorReq := httptest.NewRequest(http.MethodPost, "/api/projects/"+created.ProjectID+"/tasks/"+created.ID+"/steer", strings.NewReader(operatorBody))
	operatorReq.Header.Set("Content-Type", "application/json")
	operatorResp := httptest.NewRecorder()
	server.ServeHTTP(operatorResp, operatorReq)
	if operatorResp.Code != http.StatusAccepted {
		t.Fatalf("operator steer status = %d body %s", operatorResp.Code, operatorResp.Body.String())
	}
	waitForProviderRequestID(t, session, "operator-before-watchdog")

	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	waitForTaskEvent(t, server, created.ID, func(events []task.Event) bool {
		for _, event := range events {
			if event.Kind == task.EventKindConversation && strings.HasPrefix(stringValue(event.Payload["request_id"]), "runtime-no-progress-") {
				return true
			}
		}
		return false
	})
	if _, err := server.tasks.AppendEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{"stream": "stdout", "text": "progress resumed"}); err != nil {
		t.Fatalf("append resumed progress: %v", err)
	}
	if err := session.Acknowledge("operator-before-watchdog"); err != nil {
		t.Fatalf("acknowledge operator steer: %v", err)
	}
	waitForTaskEvent(t, server, created.ID, func(events []task.Event) bool {
		for _, event := range events {
			if event.Kind == task.EventKindSteering && strings.HasPrefix(stringValue(event.Payload["request_id"]), "runtime-no-progress-") && event.Payload["phase"] == "steering_failed" && event.Payload["error_code"] == "recovery_precondition_changed" {
				return true
			}
		}
		return false
	})
	if got := len(noProgressProviderRequests(session)); got != 0 {
		t.Fatalf("watchdog provider request count after resumed progress = %d, want 0", got)
	}
}

func TestNoProgressRecoveryKeepsActiveTurnSelectionWhenModelChangeIsQueued(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-selection-session",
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

	queueBody := `{"directive":"use stronger model on resume","model":"gpt-queued"}`
	queueReq := httptest.NewRequest(http.MethodPost, "/api/projects/"+created.ProjectID+"/tasks/"+created.ID+"/steer/queue", strings.NewReader(queueBody))
	queueReq.Header.Set("Content-Type", "application/json")
	queueResp := httptest.NewRecorder()
	server.ServeHTTP(queueResp, queueReq)
	if queueResp.Code != http.StatusOK {
		t.Fatalf("queue model change status = %d body %s", queueResp.Code, queueResp.Body.String())
	}

	start := time.Now()
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	waitForSteeringModeCount(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace), 1)
	requests := noProgressProviderRequests(session)
	if len(requests) != 1 {
		t.Fatalf("recovery provider request count = %d, want 1", len(requests))
	}
	if requests[0].Model != "gpt-test" {
		t.Fatalf("recovery model = %q, want active gpt-test rather than queued gpt-queued", requests[0].Model)
	}
}
