package daemon

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"pentest/internal/modelprovider"
	"pentest/internal/project"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

type failingContinuationBindSession struct {
	runtime.ProviderSession
}

func (s failingContinuationBindSession) TurnState() runtime.ProviderSessionTurnState {
	if reporter, ok := s.ProviderSession.(runtime.ProviderSessionTurnStateReporter); ok {
		return reporter.TurnState()
	}
	return runtime.ProviderSessionTurnState{SessionID: s.SessionID()}
}

type stopRaceProviderSession struct {
	runtime.ProviderSession
	closed chan struct{}
	once   sync.Once
}

func (s *stopRaceProviderSession) Close(ctx context.Context) error {
	err := s.ProviderSession.Close(ctx)
	if err == nil || errors.Is(err, runtime.ErrProviderSessionClosed) {
		s.once.Do(func() { close(s.closed) })
	}
	return err
}

type delayedStopProviderSession struct {
	runtime.ProviderSession
	mu      sync.Mutex
	active  bool
	started chan struct{}
	closed  chan struct{}
	once    sync.Once
}

func (s *delayedStopProviderSession) SendTurn(ctx context.Context, _ runtime.ProviderSessionRequest, _ runtime.ProviderSessionEmit) (runtime.ProviderSessionResult, error) {
	s.mu.Lock()
	s.active = true
	s.once.Do(func() { close(s.started) })
	s.mu.Unlock()
	<-ctx.Done()
	time.Sleep(20 * time.Millisecond)
	s.mu.Lock()
	s.active = false
	s.mu.Unlock()
	return runtime.ProviderSessionResult{}, ctx.Err()
}

func (s *delayedStopProviderSession) Close(ctx context.Context) error {
	s.mu.Lock()
	active := s.active
	s.mu.Unlock()
	if active {
		return runtime.ErrProviderSessionControlConflict
	}
	err := s.ProviderSession.Close(ctx)
	if err == nil || errors.Is(err, runtime.ErrProviderSessionClosed) {
		select {
		case <-s.closed:
		default:
			close(s.closed)
		}
	}
	return err
}

type permissionProviderTransport struct {
	mu        sync.Mutex
	responses map[string]runtime.SandboxBridgeResponse
	requests  []runtime.SandboxBridgeRequest
}

func (t *permissionProviderTransport) Send(_ context.Context, request runtime.SandboxBridgeRequest) (runtime.SandboxBridgeResponse, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.requests = append(t.requests, request)
	if response, ok := t.responses[request.Method]; ok {
		response.ID = request.ID
		return response, nil
	}
	return runtime.SandboxBridgeResponse{ID: request.ID, Result: []byte(`{"status":"completed"}`)}, nil
}

func (*permissionProviderTransport) Close(context.Context) error { return nil }

func (t *permissionProviderTransport) snapshot() []runtime.SandboxBridgeRequest {
	t.mu.Lock()
	defer t.mu.Unlock()
	return append([]runtime.SandboxBridgeRequest(nil), t.requests...)
}

func (failingContinuationBindSession) BindContinuation(string) error {
	return errors.New("continuation bind rejected")
}

func TestProviderRuntimeOutputPersistsOnlyTranscriptFields(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	projectRecord, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: projectRecord.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: "profile", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.tasks.CreateContinuation(created.ID, "profile", "claude_code", task.RunnerSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}

	server.persistProviderSessionEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{
		"provider": "claude_code", "provider_event": "claude/runtime_output",
		"session_id": "claude-1", "provider_turn_id": "turn-1", "provider_item_id": "turn-1-thinking-0",
		"phase":  "streaming",
		"stream": "assistant", "text": `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"use bearer secret-provider-token-123456 next"}]}}`,
		"raw": "must not persist",
	})

	events, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 1 || events[0].Kind != task.EventKindRuntimeOutput {
		t.Fatalf("events = %#v", events)
	}
	if events[0].Payload["stream"] != "assistant" || events[0].Payload["text"] == "" {
		t.Fatalf("runtime output payload = %#v", events[0].Payload)
	}
	if events[0].Payload["provider_item_id"] != "turn-1-thinking-0" || events[0].Payload["phase"] != "streaming" {
		t.Fatalf("runtime output lost reasoning correlation fields: %#v", events[0].Payload)
	}
	text, _ := events[0].Payload["text"].(string)
	if text != `{"type":"assistant","message":{"content":[{"type":"thinking","thinking":"use bearer secret-provider-token-123456 next"}]}}` {
		t.Fatalf("runtime output reasoning must persist byte-for-byte (issue #288), got: %q", text)
	}
	if _, leaked := events[0].Payload["raw"]; leaked {
		t.Fatalf("runtime output leaked raw provider payload: %#v", events[0].Payload)
	}
}

func TestNativeSteerRecordsCanonicalConversationAndOrderedProviderEvents(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	project, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	profile := createTestRuntimeProfile(t, server)
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: project.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.tasks.CreateContinuation(created.ID, profile.ID, "fake", task.RunnerSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}

	session := fakeprovider.New(fakeprovider.Config{
		SessionID:    "session-1",
		ActiveTurnID: "turn-1",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InterruptThenReplace: true},
	})
	if err := server.BindProviderSession(created.ID, session); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/steer", bytes.NewBufferString(`{"request_id":"req-1","message":"focus on admin"}`))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("steer status = %d, body=%s", response.Code, response.Body.String())
	}

	waitForTaskEvent(t, server, created.ID, func(events []task.Event) bool {
		for _, event := range events {
			if event.Kind == task.EventKindSteering && event.Payload["outcome"] == "started" {
				return true
			}
		}
		return false
	})

	events, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var conversation int
	var providerEvents []task.Event
	for _, event := range events {
		if event.Kind == task.EventKindConversation && event.Payload["request_id"] == "req-1" {
			conversation++
			if event.Payload["role"] != "user" || event.Payload["text"] != "focus on admin" {
				t.Fatalf("unexpected canonical conversation event: %#v", event.Payload)
			}
		}
		if event.Kind == task.EventKindSteering && event.Payload["request_id"] == "req-1" && event.Payload["session_id"] == "session-1" {
			providerEvents = append(providerEvents, event)
		}
	}
	if conversation != 1 {
		t.Fatalf("conversation count = %d, want 1; events=%#v", conversation, events)
	}
	if len(providerEvents) < 4 {
		t.Fatalf("provider events = %#v, want request/ack/settled/replacement", providerEvents)
	}
	if providerEvents[0].Payload["outcome"] != "requested" || providerEvents[1].Payload["outcome"] != "acknowledged" || providerEvents[2].Payload["outcome"] != "settled" || providerEvents[3].Payload["outcome"] != "started" {
		t.Fatalf("provider event order = %#v", providerEvents)
	}
	if providerEvents[0].Payload["mode"] != string(runtime.ProviderSessionModeInterruptThenReplace) {
		t.Fatalf("provider mode = %#v", providerEvents[0].Payload["mode"])
	}
	oldAfter, err := server.tasks.Continuation(continuation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldAfter.Status != task.StatusCompleted {
		t.Fatalf("old Continuation status = %q, want completed", oldAfter.Status)
	}
	activeAfter, err := server.tasks.ActiveContinuation(created.ID)
	if err != nil || activeAfter == nil {
		t.Fatalf("replacement active Continuation = %#v, err=%v", activeAfter, err)
	}
	if activeAfter.ID == continuation.ID || activeAfter.Status != task.StatusRunning {
		t.Fatalf("replacement Continuation = %#v", activeAfter)
	}
	for _, event := range providerEvents {
		switch event.Payload["outcome"] {
		case "settled":
			if event.ContinuationID != continuation.ID {
				t.Fatalf("settled event Continuation = %q, want old %q", event.ContinuationID, continuation.ID)
			}
		case "started":
			if event.ContinuationID != activeAfter.ID {
				t.Fatalf("replacement started event Continuation = %q, want %q", event.ContinuationID, activeAfter.ID)
			}
		}
	}

	retry := httptest.NewRecorder()
	retryRequest := httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/steer", bytes.NewBufferString(`{"request_id":"req-1","message":"focus on admin"}`))
	server.ServeHTTP(retry, retryRequest)
	if retry.Code != http.StatusAccepted {
		t.Fatalf("retry status = %d, body=%s", retry.Code, retry.Body.String())
	}
	latest, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	conversation = 0
	for _, event := range latest {
		if event.Kind == task.EventKindConversation && event.Payload["request_id"] == "req-1" {
			conversation++
		}
	}
	if conversation != 1 {
		t.Fatalf("retry created %d canonical messages, want 1", conversation)
	}
}

func TestNativeSteerRejectsModelProviderSelectionInsteadOfIgnoringIt(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()

	createdProject, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	primary, err := server.modelProviders.Create(modelprovider.CreateRequest{
		Name: "Primary", BaseURL: "https://a.example/v1",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIResponses},
		Catalog:   modelprovider.Catalog{Manual: []string{"m1"}, DefaultModel: "m1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("Claude", runtimeprofile.ProviderClaudeCode, runtimeprofile.Fields{
		ModelProviderID: primary.ID, ModelOverride: "m1",
	})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{
		ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox,
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox),
	})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.tasks.CreateContinuation(created.ID, profile.ID, "claude_code", task.RunnerSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}

	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "claude-session-1",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
		},
	})
	if err := server.BindProviderSession(created.ID, session); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+createdProject.ID+"/tasks/"+created.ID+"/steer", bytes.NewBufferString(`{
		"request_id":"req-provider-switch",
		"message":"continue with the alternate provider",
		"model_provider_id":"alternate"
	}`))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)

	if response.Code != http.StatusConflict {
		t.Fatalf("steer status = %d, body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), "restart the continuation") {
		t.Fatalf("steer body = %s", response.Body.String())
	}
	events, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Kind == task.EventKindConversation && event.Payload["request_id"] == "req-provider-switch" {
			t.Fatalf("native steer recorded a conversation before rejecting provider selection: %#v", event)
		}
	}
}

func waitForTaskEvent(t *testing.T, server *Server, taskID string, predicate func([]task.Event) bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		events, err := server.tasks.Events(taskID)
		if err == nil && predicate(events) {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	events, _ := server.tasks.Events(taskID)
	t.Fatalf("timed out waiting for task event; events=%#v", events)
}

// createTestRuntimeProfile stores a minimal profile so native steer can resolve
// Runtime Turn Selection without depending on launch projection.
func createTestRuntimeProfile(t *testing.T, server *Server) runtimeprofile.Profile {
	t.Helper()
	profile, err := server.profiles.Create("Test Runtime", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		Model: "gpt-test", ReasoningEffort: "high",
	})
	if err != nil {
		t.Fatalf("create runtime profile: %v", err)
	}
	return profile
}
