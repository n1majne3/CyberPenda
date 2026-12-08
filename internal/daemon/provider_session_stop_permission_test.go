package daemon

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"pentest/internal/project"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
	"testing"
	"time"
)

func TestStopClosesBoundProviderSession(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	project, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("Fake", runtimeprofile.ProviderFake, runtimeprofile.Fields{})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: project.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	session := fakeprovider.New(fakeprovider.Config{SessionID: "session-stop", Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InTurnSteer: true}})
	if err := server.BindProviderSession(created.ID, session); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/stop", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("stop status = %d, body=%s", response.Code, response.Body.String())
	}
	if _, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "after-stop", Message: "should fail"}, nil); !errors.Is(err, runtime.ErrProviderSessionClosed) {
		t.Fatalf("session after stop error = %v, want closed", err)
	}
}

func TestStopClosesProviderSessionBeforeWaitingForRuntimeResources(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	// A load-safe budget: CI runners stretched a 50ms deadline past its bound
	// and flaked with "runtime did not stop in time". The assertions here guard
	// the close ordering, not the stop latency bound.
	server.runtimeStopTimeout = 5 * time.Second

	projectRecord, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("Fake", runtimeprofile.ProviderFake, runtimeprofile.Fields{})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: projectRecord.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.tasks.CreateContinuation(created.ID, profile.ID, "claude_code", task.RunnerSandbox)
	if err != nil {
		t.Fatal(err)
	}
	session := &stopRaceProviderSession{
		ProviderSession: fakeprovider.New(fakeprovider.Config{
			SessionID:    "session-stop-race",
			Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true},
		}),
		closed: make(chan struct{}),
	}
	if err := server.BindProviderSession(created.ID, session); err != nil {
		t.Fatal(err)
	}
	adapter := runtime.NewProviderSessionRunAdapter(session, session.closed)
	adapter.BindContinuation(continuation.ID)
	launchDone := make(chan error, 1)
	go func() {
		launchDone <- server.harness.Launch(context.Background(), runtime.LaunchRequest{
			TaskID: created.ID, Goal: created.Goal, ContinuationID: continuation.ID, Adapter: adapter,
			StopConfirmation: func(timeout time.Duration) error {
				select {
				case <-session.closed:
					return nil
				case <-time.After(timeout):
					return errors.New("provider bridge still running")
				}
			},
		})
	}()
	waitForTaskRunning(t, server, created.ID)

	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+projectRecord.ID+"/tasks/"+created.ID+"/stop", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("stop status = %d, body=%s", response.Code, response.Body.String())
	}
	if _, ok := server.providerSessions.get(created.ID); ok {
		t.Fatal("stop retained provider session binding")
	}
	if _, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "after-race-stop", Message: "must fail"}, nil); !errors.Is(err, runtime.ErrProviderSessionClosed) {
		t.Fatalf("session after stop error = %v, want closed", err)
	}
	select {
	case <-launchDone:
	case <-time.After(time.Second):
		t.Fatal("runtime launch did not exit after provider session close")
	}
}

func TestStopWaitsForActiveProviderControlBeforeClosingSession(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	// Load-safe stop budget: the delayed provider close (cancel wake-up plus the
	// fake's 20ms settle) must finish inside the stop deadline; 100ms flaked on
	// loaded CI runners. The test asserts the wait-for-control ORDER, not a
	// latency bound.
	server.runtimeStopTimeout = 5 * time.Second

	projectRecord, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("Fake", runtimeprofile.ProviderFake, runtimeprofile.Fields{})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: projectRecord.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.tasks.CreateContinuation(created.ID, profile.ID, "claude_code", task.RunnerSandbox)
	if err != nil {
		t.Fatal(err)
	}
	session := &delayedStopProviderSession{
		ProviderSession: fakeprovider.New(fakeprovider.Config{
			SessionID:    "session-active-stop",
			Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true},
		}),
		started: make(chan struct{}),
		closed:  make(chan struct{}),
	}
	if err := server.BindProviderSession(created.ID, session); err != nil {
		t.Fatal(err)
	}
	adapter := runtime.NewProviderSessionRunAdapter(session, session.closed)
	adapter.BindContinuation(continuation.ID)
	go func() {
		_ = server.harness.Launch(context.Background(), runtime.LaunchRequest{
			TaskID: created.ID, Goal: created.Goal, ContinuationID: continuation.ID, Adapter: adapter,
		})
	}()
	waitForTaskRunning(t, server, created.ID)
	select {
	case <-session.started:
	case <-time.After(time.Second):
		t.Fatal("provider control did not start")
	}

	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+projectRecord.ID+"/tasks/"+created.ID+"/stop", nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("stop status = %d, body=%s", response.Code, response.Body.String())
	}
	if _, ok := server.providerSessions.get(created.ID); ok {
		t.Fatal("stop retained provider session after active control settled")
	}
}

func TestProviderPermissionRequestIsPersistedAndCanBeAnsweredThroughTaskRoute(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	project, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: project.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: "profile", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.tasks.CreateContinuation(created.ID, "profile", "claude_code", task.RunnerSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	transport := &permissionProviderTransport{responses: map[string]runtime.SandboxBridgeResponse{
		"claude/permission/respond": {Result: []byte(`{"session_id":"session-perm","permission_request_id":"perm-1","decision":"allow"}`)},
	}}
	session := runtime.NewClaudeCodeProviderSession(runtime.ClaudeCodeProviderSessionConfig{Transport: transport, SessionID: "session-perm", ActiveTurnID: "turn-1"})
	if err := server.BindProviderSession(created.ID, session); err != nil {
		t.Fatal(err)
	}
	session.HandleEvent(runtime.SandboxBridgeEvent{Method: "claude/permission/requested", Params: []byte(`{"session_id":"session-perm","turn_id":"turn-1","permission_request_id":"perm-1","tool_input":{"token":"secret"}}`)}, nil)
	waitForTaskEvent(t, server, created.ID, func(events []task.Event) bool {
		for _, event := range events {
			if event.Payload["phase"] == "provider_permission_requested" && event.Payload["permission_request_id"] == "perm-1" {
				return true
			}
		}
		return false
	})
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/permissions/perm-1/respond", bytes.NewBufferString(`{"request_id":"permission-1","decision":"allow"}`))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("permission response status = %d, body=%s", response.Code, response.Body.String())
	}
	waitForTaskEvent(t, server, created.ID, func(events []task.Event) bool {
		for _, event := range events {
			if event.Payload["phase"] == "provider_permission_response_applied" && event.Payload["permission_request_id"] == "perm-1" {
				return true
			}
		}
		return false
	})
	if len(transport.snapshot()) != 1 || transport.snapshot()[0].Method != "claude/permission/respond" {
		t.Fatalf("permission frames = %#v", transport.snapshot())
	}
	events, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Payload["permission_request_id"] == "perm-1" && event.Payload["tool_input"] != nil {
			t.Fatalf("permission event persisted raw tool payload: %#v", event.Payload)
		}
	}
	retry := httptest.NewRecorder()
	server.ServeHTTP(retry, httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/permissions/perm-1/respond", bytes.NewBufferString(`{"request_id":"permission-1","decision":"allow"}`)))
	if retry.Code != http.StatusAccepted {
		t.Fatalf("idempotent permission response status = %d, body=%s", retry.Code, retry.Body.String())
	}
	if len(transport.snapshot()) != 1 {
		t.Fatalf("idempotent permission response sent %d frames, want 1", len(transport.snapshot()))
	}
}
