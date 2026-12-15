package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/session"
	"pentest/internal/testsupport/fakeprovider"
)

func newNoProgressSessionFixture(t *testing.T, seconds int) (*Server, *fakeprovider.Session, session.Session) {
	t.Helper()
	return newSessionControlFixture(t, seconds, session.RunnerHost)
}

func newSessionControlFixture(t *testing.T, seconds int, runner session.Runner) (*Server, *fakeprovider.Session, session.Session) {
	t.Helper()
	provider := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-watchdog-provider",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
		},
	})
	closed := make(chan struct{})
	t.Cleanup(func() { close(closed) })
	factory := &recordingProviderSessionFactory{session: provider, adapter: runtime.NewProviderSessionRunAdapter(provider, closed), bindContinuation: true}
	server, created := launchControlSession(t, seconds, runner, Config{ProviderSessionFactory: factory})
	waitForSessionRunning(t, server, created.ID)
	waitForProviderRequests(t, provider, 1)
	found, err := server.sessions.Get(created.ID)
	if err != nil {
		t.Fatalf("reload Session: %v", err)
	}
	return server, provider, found
}

func launchControlSession(t *testing.T, seconds int, runner session.Runner, config Config) (*Server, session.Session) {
	t.Helper()
	config.Version = "test"
	config.DBPath = filepath.Join(t.TempDir(), "pentest.db")
	config.RuntimeRoot = t.TempDir()
	config.DisableBuiltinSkills = true
	server, err := NewServer(config)
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	binary := "/bin/sh"
	if runner == session.RunnerSandbox {
		binary = ""
		SetPreflightContainerRunnerForTest(server, ReadySandboxPreflightProbeForTest)
	}
	profile, err := server.profiles.Create("Session Codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		DefaultRunner: string(runner), BinaryPath: binary,
		ModelProviderID: createSnapshotTestModelProvider(t, server, "gpt-session").ID,
		ModelOverride:   "gpt-session",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	body := `{"input":"inspect","runtime_profile_id":"` + profile.ID + `","runner":"` + string(runner) + `","host_activated":` + strconv.FormatBool(runner == session.RunnerHost) + `,"run_controls":{"no_progress_recovery_seconds":` + jsonNumber(seconds) + `}}`
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader(body)))
	if response.Code != http.StatusCreated {
		t.Fatalf("create Session status = %d, body=%s", response.Code, response.Body.String())
	}
	var created session.Session
	if err := json.Unmarshal(response.Body.Bytes(), &created); err != nil {
		t.Fatalf("decode Session: %v", err)
	}
	if created.RunControls.NoProgressRecoverySeconds != seconds {
		t.Fatalf("API no-progress seconds = %d, want %d", created.RunControls.NoProgressRecoverySeconds, seconds)
	}
	return server, created
}

func jsonNumber(value int) string {
	encoded, _ := json.Marshal(value)
	return string(encoded)
}

func TestSessionNoProgressRecoveryUsesOwnerNeutralAcceptedSteering(t *testing.T) {
	server, provider, created := newNoProgressSessionFixture(t, 3600)
	start := time.Now()
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	waitForNoProgressProviderRequestCount(t, provider, 1)

	deadline := time.Now().Add(2 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	var record *owner.SteeringRecord
	for {
		latest, err := server.steering.Latest(owner.KindSession, created.ID)
		if err != nil {
			t.Fatalf("read Session steering: %v", err)
		}
		if latest != nil && latest.State == owner.SteeringApplied {
			record = latest
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("Session watchdog steering did not apply: %#v", latest)
		}
		<-ticker.C
	}
	if record.OwnerKind != owner.KindSession || record.OwnerID != created.ID || !strings.HasPrefix(record.RequestID, noProgressRecoveryRequestPrefix) {
		t.Fatalf("owner-neutral record identity = %#v", record)
	}
	if record.Mode != owner.SteeringModeInterruptThenReplace {
		t.Fatalf("mode = %q, want interrupt_then_replace", record.Mode)
	}
	if strings.Contains(record.Message, "Task Goal") || strings.Contains(strings.ToLower(record.Message), "tsecbench") || strings.Contains(strings.ToLower(record.Message), "ledger") {
		t.Fatalf("owner-specific or benchmark text leaked into recovery message: %q", record.Message)
	}
	active, err := server.sessions.ActiveContinuation(created.ID)
	if err != nil || active == nil {
		t.Fatalf("active continuation = %#v, err=%v", active, err)
	}
	if active.Number != 2 {
		t.Fatalf("replacement continuation number = %d, want 2", active.Number)
	}
}

func TestSessionNoProgressRecoveryProgressKeepsOwnerIdle(t *testing.T) {
	server, provider, created := newNoProgressSessionFixture(t, 3600)
	start := time.Now()
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	if _, err := server.sessions.AppendEvent(created.ID, session.EventKindRuntimeOutput, session.EventPayload{"phase": "output", "text": "ordinary forward output"}); err != nil {
		t.Fatalf("append Session progress: %v", err)
	}
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	progress, _, err := server.scanTranscriptProgressAfter(owner.KindSession, created.ID, 0, 0)
	if err != nil {
		t.Fatalf("scan Session Transcript progress: %v", err)
	}
	if !progress {
		t.Fatal("ordinary Session Runtime output was not classified as forward progress")
	}
	execution, blocked := server.noProgressRecoveryPrecondition(owner.KindSession, created.ID, "runtime-no-progress-1-2-0")
	if !blocked || execution.reason != owner.SteeringReasonRecoveryPreconditionChanged {
		t.Fatalf("Session recovery precondition blocked=%v reason=%s, want changed precondition", blocked, execution.reason)
	}
	if got := len(noProgressProviderRequests(provider)); got != 0 {
		t.Fatalf("provider recovery requests after progress = %d, want 0", got)
	}
	latest, err := server.steering.Latest(owner.KindSession, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest != nil {
		t.Fatalf("progress created steering record %#v", latest)
	}
}

func TestSessionNoProgressRecoveryUsesAppliedTurnSelection(t *testing.T) {
	server, provider, created := newNoProgressSessionFixture(t, 3600)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/sessions/"+created.ID+"/messages", strings.NewReader(`{"message":"use the active model","model":"gpt-active"}`))
	request.Header.Set("Content-Type", "application/json")
	server.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("Session message status = %d, body=%s", response.Code, response.Body.String())
	}
	waitForProviderRequests(t, provider, 2)

	deadline := time.Now().Add(2 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	var selection runtime.ProviderSessionRequest
	for {
		var err error
		selection, err = server.activeSessionTurnSelectionForRecovery(created)
		if err == nil && selection.Model == "gpt-active" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("applied recovery selection = %#v, err=%v; want gpt-active", selection, err)
		}
		<-ticker.C
	}
	if _, err := server.sessions.AppendEvent(created.ID, session.EventKindConversation, session.EventPayload{
		"role": "user", "text": "pending selection", "outcome": "pending",
		"model_provider_id": selection.ModelProviderID, "model": "gpt-pending",
		"requested_reasoning_effort": selection.RequestedReasoningEffort,
	}); err != nil {
		t.Fatalf("append pending selection projection: %v", err)
	}
	selection, err := server.activeSessionTurnSelectionForRecovery(created)
	if err != nil {
		t.Fatalf("read recovery selection after pending projection: %v", err)
	}
	if selection.Model != "gpt-active" {
		t.Fatalf("pending projection changed recovery selection to %q, want applied gpt-active", selection.Model)
	}
}

func TestSessionNoProgressRecoveryPreconditionFlushesBufferedOutput(t *testing.T) {
	server, _, created := newNoProgressSessionFixture(t, 3600)
	cleanup := server.sessions.RegisterRuntimeOutputFlush(created.ID, func() error {
		_, err := server.sessions.AppendRuntimeOutputs(created.ID, []session.EventPayload{{"phase": "output", "text": "buffered forward output"}})
		return err
	})
	defer cleanup()

	execution, blocked := server.noProgressRecoveryPrecondition(owner.KindSession, created.ID, "runtime-no-progress-1-2-0")
	if !blocked || execution.reason != owner.SteeringReasonRecoveryPreconditionChanged {
		t.Fatalf("buffered progress precondition blocked=%v reason=%s, want changed precondition", blocked, execution.reason)
	}
}

func TestSessionNoProgressRecoveryIsDisabledUnlessSessionOptsIn(t *testing.T) {
	server, provider, created := newNoProgressSessionFixture(t, 0)
	start := time.Now()
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	if got := len(noProgressProviderRequests(provider)); got != 0 {
		t.Fatalf("opt-out provider recovery requests = %d, want 0", got)
	}
	latest, err := server.steering.Latest(owner.KindSession, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if latest != nil {
		t.Fatalf("opt-out created steering record %#v", latest)
	}
}

func TestSessionNoProgressRecoveryKeepsActiveTurnSelection(t *testing.T) {
	server, provider, created := newNoProgressSessionFixture(t, 3600)
	active, err := server.sessions.ActiveContinuation(created.ID)
	if err != nil || active == nil {
		t.Fatalf("active continuation = %#v, err=%v", active, err)
	}
	initialConfigID := active.RuntimeConfigID
	selection, err := server.sessionCurrentSelection(*active)
	if err != nil {
		t.Fatalf("read active selection: %v", err)
	}
	selection.Model = "gpt-queued"
	queuedConfig, err := server.sessionTurnSelectionConfig(created.ID, *active, selection)
	if err != nil {
		t.Fatalf("build queued config: %v", err)
	}
	if _, err := server.sessions.RecordRuntimeConfig(created.ID, active.RuntimeProfileID, queuedConfig); err != nil {
		t.Fatalf("record queued config: %v", err)
	}

	start := time.Now()
	server.scanNoProgressRecoveryOwners(context.Background(), start)
	server.scanNoProgressRecoveryOwners(context.Background(), start.Add(61*time.Minute))
	waitForNoProgressProviderRequestCount(t, provider, 1)
	request := noProgressProviderRequests(provider)[0]
	if request.Model != "gpt-session" {
		t.Fatalf("recovery model = %q, want active continuation model", request.Model)
	}
	deadline := time.Now().Add(2 * time.Second)
	ticker := time.NewTicker(5 * time.Millisecond)
	defer ticker.Stop()
	for {
		active, err = server.sessions.ActiveContinuation(created.ID)
		if err == nil && active != nil && active.Number == 2 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("replacement continuation did not activate: %#v err=%v", active, err)
		}
		<-ticker.C
	}
	if active.RuntimeConfigID != initialConfigID {
		t.Fatalf("replacement config pin = %q, want initial pin %q", active.RuntimeConfigID, initialConfigID)
	}
}

func TestSessionOperatorReplacementPinsRequestedTurnSelection(t *testing.T) {
	server, provider, created := newNoProgressSessionFixture(t, 3600)
	active, err := server.sessions.ActiveContinuation(created.ID)
	if err != nil || active == nil {
		t.Fatalf("active continuation = %#v, err=%v", active, err)
	}
	initialConfigID := active.RuntimeConfigID
	selection, err := server.sessionCurrentSelection(*active)
	if err != nil {
		t.Fatalf("read active selection: %v", err)
	}
	selection.Model = "gpt-queued"
	queuedConfig, err := server.sessionTurnSelectionConfig(created.ID, *active, selection)
	if err != nil {
		t.Fatalf("build queued config: %v", err)
	}
	settings, _ := queuedConfig["settings"].(map[string]any)
	settings["binary_path"] = "/tmp/queued-binary"
	if _, err := server.sessions.RecordRuntimeConfig(created.ID, active.RuntimeProfileID, queuedConfig); err != nil {
		t.Fatalf("record queued config: %v", err)
	}
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/sessions/"+created.ID+"/steer", strings.NewReader(`{"message":"switch model","model":"gpt-operator"}`))
	request.Header.Set("Content-Type", "application/json")
	server.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("operator steering status = %d, body=%s", response.Code, response.Body.String())
	}
	waitForProviderRequests(t, provider, 2)

	deadline := time.Now().Add(2 * time.Second)
	operatorTicker := time.NewTicker(5 * time.Millisecond)
	for {
		active, err = server.sessions.ActiveContinuation(created.ID)
		if err == nil && active != nil && active.Number == 2 {
			break
		}
		if time.Now().After(deadline) {
			operatorTicker.Stop()
			t.Fatalf("operator replacement continuation did not activate: %#v err=%v", active, err)
		}
		<-operatorTicker.C
	}
	operatorTicker.Stop()
	if active.RuntimeConfigID == initialConfigID {
		t.Fatalf("operator replacement kept initial config pin %q", initialConfigID)
	}
	version, err := server.sessions.RuntimeConfigVersion(created.ID, active.RuntimeConfigID)
	if err != nil || version == nil {
		t.Fatalf("replacement config version = %#v, err=%v", version, err)
	}
	replacementSelection, _, err := selectionFromRuntimeConfigSnapshot(version.Config, version.CreatedAt)
	if err != nil {
		t.Fatalf("decode replacement config selection: %v", err)
	}
	if replacementSelection.Model != "gpt-operator" {
		t.Fatalf("replacement config model = %q, want gpt-operator", replacementSelection.Model)
	}
	settings, _ = version.Config["settings"].(map[string]any)
	if settings["binary_path"] != "/bin/sh" {
		t.Fatalf("replacement config applied queued binary_path %q", settings["binary_path"])
	}
	deadline = time.Now().Add(2 * time.Second)
	settlementTicker := time.NewTicker(5 * time.Millisecond)
	defer settlementTicker.Stop()
	for {
		record, recordErr := server.steering.Latest(owner.KindSession, created.ID)
		if recordErr != nil {
			t.Fatalf("read operator steering settlement: %v", recordErr)
		}
		if record != nil && record.State == owner.SteeringApplied {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("operator steering did not settle applied: %#v", record)
		}
		<-settlementTicker.C
	}
}

func TestSessionNoProgressRecoveryRejectsInvalidAPIControlAndReservedPrefix(t *testing.T) {
	server, err := NewServer(Config{Version: "test", DBPath: ":memory:", RuntimeRoot: t.TempDir(), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	modelProvider := createSnapshotTestModelProvider(t, server, "gpt-session")
	profile, err := server.profiles.Create("Session Codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		DefaultRunner: "host", BinaryPath: "/bin/sh", ModelProviderID: modelProvider.ID, ModelOverride: "gpt-session",
	})
	if err != nil {
		t.Fatal(err)
	}
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest(http.MethodPost, "/api/sessions", strings.NewReader(`{"input":"inspect","runtime_profile_id":"`+profile.ID+`","runner":"host","host_activated":true,"run_controls":{"no_progress_recovery_seconds":-1}}`)))
	if response.Code != http.StatusBadRequest || !strings.Contains(response.Body.String(), session.ErrInvalidRunControls.Error()) {
		t.Fatalf("negative control status/body = %d %s", response.Code, response.Body.String())
	}

	created, err := server.sessions.Create(session.CreateRequest{Input: "operator steer"})
	if err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/sessions/"+created.ID+"/steer", strings.NewReader(`{"message":"continue"}`))
	request.Header.Set("Idempotency-Key", noProgressRecoveryRequestPrefix+"operator")
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("reserved prefix status = %d, body=%s", response.Code, response.Body.String())
	}
}
