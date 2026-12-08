package daemon

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"pentest/internal/blackboardv2"
	"pentest/internal/owner"
	"pentest/internal/project"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
	"strings"
	"testing"
	"time"
)

func TestRestartMarksProviderSessionRecoveryExplicitlyAndPreservesMetadata(t *testing.T) {
	root := t.TempDir()
	server, err := NewServer(Config{DBPath: filepath.Join(root, "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	project, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: project.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: "profile", Runner: task.RunnerSandbox})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.tasks.CreateContinuation(created.ID, "profile", "codex", task.RunnerSandbox)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationRuntimeMetadata(continuation.ID, "container-1", "thread-1", "/sessions/thread-1.jsonl"); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationStatus(continuation.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if err := server.Close(); err != nil {
		t.Fatal(err)
	}
	restarted, err := NewServer(Config{DBPath: filepath.Join(root, "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer restarted.Close()
	found, err := restarted.tasks.Get(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if found.Status != task.StatusInterrupted {
		t.Fatalf("restarted task status = %q, want interrupted", found.Status)
	}
	latest, err := restarted.tasks.LatestContinuation(created.ID)
	if err != nil || latest == nil {
		t.Fatalf("latest continuation = %#v, err=%v", latest, err)
	}
	if latest.NativeSessionID != "thread-1" || latest.NativeSessionPath != "/sessions/thread-1.jsonl" {
		t.Fatalf("restart lost durable provider metadata: %#v", latest)
	}
	events, err := restarted.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	var recovery bool
	for _, event := range events {
		if event.Payload["phase"] == "provider_session_recovery_required" && event.Payload["recovery_state"] == "failed_closed" {
			recovery = true
		}
	}
	if !recovery {
		t.Fatalf("restart did not record explicit fail-closed recovery event: %#v", events)
	}
}

func TestServerCloseDrainsInFlightProviderSteerBeforeClosingDatabase(t *testing.T) {
	server, err := NewServer(Config{DBPath: filepath.Join(t.TempDir(), "pentest.db"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	project, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		_ = server.Close()
		t.Fatal(err)
	}
	profile := createTestRuntimeProfile(t, server)
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: project.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
	if err != nil {
		_ = server.Close()
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		_ = server.Close()
		t.Fatal(err)
	}
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-close", ManualAcknowledge: true,
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InTurnSteer: true},
	})
	if err := server.BindProviderSession(created.ID, session); err != nil {
		_ = server.Close()
		t.Fatal(err)
	}
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/steer", bytes.NewBufferString(`{"request_id":"close-1","message":"stop"}`))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		_ = server.Close()
		t.Fatalf("steer status = %d, body=%s", response.Code, response.Body.String())
	}

	closed := make(chan error, 1)
	go func() { closed <- server.Close() }()
	select {
	case err := <-closed:
		if err != nil {
			t.Fatalf("close: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("server close did not drain provider control")
	}
	if _, err := session.SendTurn(context.Background(), runtime.ProviderSessionRequest{RequestID: "after-close", Message: "must fail"}, nil); !errors.Is(err, runtime.ErrProviderSessionClosed) {
		t.Fatalf("session after close error = %v, want closed", err)
	}
}

// TestNativeSteerReplacementCarriesBlackboardGrant proves an
// interrupt_then_replace native steer keeps the in-container MCP capability
// token writable: the still-open grant is rebound from the completed old
// Continuation to the running replacement, so a Blackboard change sent with the
// ORIGINAL token lands on the replacement instead of failing closed_continuation.
func TestNativeSteerReplacementCarriesBlackboardGrant(t *testing.T) {
	root := t.TempDir()
	server, err := NewServer(Config{
		Version: "test", DBPath: filepath.Join(root, "pentest.db"),
		RuntimeRoot: filepath.Join(root, "runs"), DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if server.blackboardV2Continuity == nil || server.projectInterfaceGrants == nil {
		t.Fatal("blackboard v2 grant surface is not wired")
	}

	createdProject, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`UPDATE projects SET blackboard_protocol='legacy' WHERE id=?`, createdProject.ID); err != nil {
		t.Fatal(err)
	}
	profile := createTestRuntimeProfile(t, server)
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
	if err != nil {
		t.Fatal(err)
	}
	launch, err := server.blackboardV2Continuity.CreateContinuation(context.Background(), blackboardv2.ContinuationLaunchRequest{
		ProjectID: createdProject.ID, TaskID: created.ID, RuntimeProfileID: profile.ID,
		RuntimeProvider: string(runtimeprofile.ProviderCodex), Runner: task.RunnerSandbox,
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox),
	})
	if err != nil {
		t.Fatalf("launch Continuation: %v", err)
	}
	if strings.TrimSpace(launch.Token) == "" {
		t.Fatal("Continuation launch omitted opaque capability token")
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationStatus(launch.Continuation.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}

	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-1", ActiveTurnID: "turn-1",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true, InterruptThenReplace: true},
	})
	if err := server.BindProviderSession(created.ID, session); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+createdProject.ID+"/tasks/"+created.ID+"/steer", bytes.NewBufferString(`{"request_id":"req-1","message":"focus on admin"}`))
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

	replacement, err := server.tasks.ActiveContinuation(created.ID)
	if err != nil || replacement == nil {
		t.Fatalf("replacement Continuation = %#v, err=%v", replacement, err)
	}
	if replacement.ID == launch.Continuation.ID {
		t.Fatalf("expected a fresh replacement Continuation, got the original %q", replacement.ID)
	}

	grant, err := server.projectInterfaceGrants.Resolve(context.Background(), launch.Token)
	if err != nil {
		t.Fatalf("resolve original grant after steer: %v", err)
	}
	if grant.ContinuationID != replacement.ID {
		t.Fatalf("original grant Continuation = %q, want replacement %q", grant.ContinuationID, replacement.ID)
	}

	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	base := httpServer.URL + "/api/v2/projects/" + createdProject.ID
	workBody := `{"schema":"semantic-change-batch/v2","changes":[{"op":"create","key":"objective:steer","type":"objective","record":{"status":"open","objective":"post-steer proof"}}]}`
	writeResult := doV2HTTP(t, http.MethodPost, base+"/blackboard/changes", launch.Token, "", "post-steer-write", workBody)
	if writeResult.status < 200 || writeResult.status >= 300 {
		t.Fatalf("post-steer Blackboard write with original token = %d %s", writeResult.status, writeResult.body)
	}
	if bytes.Contains(writeResult.body, []byte(`"closed_continuation"`)) {
		t.Fatalf("post-steer write returned closed_continuation: %s", writeResult.body)
	}
	if !bytes.Contains(writeResult.body, []byte(`"schema":"semantic-change-result/v2"`)) {
		t.Fatalf("post-steer write result = %s", writeResult.body)
	}

	readResult := doV2HTTP(t, http.MethodGet, base+"/blackboard/records/objective:steer", launch.Token, "", "", "")
	if readResult.status != http.StatusOK || !bytes.Contains(readResult.body, []byte(`"key":"objective:steer"`)) {
		t.Fatalf("post-steer read = %d %s", readResult.status, readResult.body)
	}
	historyResult := doV2HTTP(t, http.MethodGet, base+"/blackboard/records/objective:steer/history?limit=1", launch.Token, "", "", "")
	if historyResult.status != http.StatusOK || !bytes.Contains(historyResult.body, []byte(`"schema":"semantic-history/v2"`)) {
		t.Fatalf("post-steer history = %d %s", historyResult.status, historyResult.body)
	}

	oldAfter, err := server.tasks.Continuation(launch.Continuation.ID)
	if err != nil {
		t.Fatal(err)
	}
	if oldAfter.Status != task.StatusCompleted {
		t.Fatalf("old Continuation status = %q, want completed", oldAfter.Status)
	}
}

type countingTurnStateSession struct {
	runtime.ProviderSession
	calls int
	state runtime.ProviderSessionTurnState
}

func (session *countingTurnStateSession) TurnState() runtime.ProviderSessionTurnState {
	session.calls++
	return session.state
}

func TestPrepareNativeSteerUsesOneTurnSnapshotForModeAndFence(t *testing.T) {
	base := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-atomic",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InTurnSteer: true, InterruptThenReplace: true,
		},
	})
	session := &countingTurnStateSession{
		ProviderSession: base,
		state: runtime.ProviderSessionTurnState{
			SessionID: "session-atomic", ActiveTurnID: "turn-atomic", ActiveTurnKind: runtime.RuntimeTurnKindWork,
		},
	}

	prepared, err := prepareNativeSteer(session, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if session.calls != 1 {
		t.Fatalf("TurnState calls = %d, want 1", session.calls)
	}
	if prepared.Mode != runtime.ProviderSessionModeInTurnSteer || prepared.ExpectedProviderTurnID != "turn-atomic" {
		t.Fatalf("prepared steer = %#v", prepared)
	}
}

func TestPrepareNativeSteerReplacesNonWorkActiveTurn(t *testing.T) {
	base := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-control",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InTurnSteer: true, InterruptThenReplace: true,
		},
	})
	session := &countingTurnStateSession{
		ProviderSession: base,
		state: runtime.ProviderSessionTurnState{
			SessionID: "session-control", ActiveTurnID: "turn-control", ActiveTurnKind: runtime.RuntimeTurnKindControl,
		},
	}
	prepared, err := prepareNativeSteer(session, false, false)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Mode != runtime.ProviderSessionModeInterruptThenReplace || prepared.ExpectedProviderTurnID != "turn-control" {
		t.Fatalf("prepared control-Turn steer = %#v", prepared)
	}
}

func TestPrepareAcceptedNativeSteerStartsAfterPendingOwnerSettlement(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-concluding", ActiveTurnID: "turn-conclusion", ActiveTurnKind: runtime.RuntimeTurnKindControl,
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InTurnSteer: true,
		},
	})
	settlement := func(context.Context, bool) (bool, error) { return false, nil }

	prepared, err := prepareAcceptedNativeSteer(context.Background(), session, false, false, settlement)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Mode != runtime.ProviderSessionModeSendTurn || prepared.ExpectedProviderTurnID != "" {
		t.Fatalf("prepared deferred steer = %#v", prepared)
	}
}

func TestPrepareNativeSteerCanExplicitlyReplaceActiveTurn(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-replace", ActiveTurnID: "turn-old",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InTurnSteer: true, InterruptThenReplace: true,
		},
	})
	prepared, err := prepareNativeSteer(session, false, true)
	if err != nil {
		t.Fatal(err)
	}
	if prepared.Mode != runtime.ProviderSessionModeInterruptThenReplace || prepared.ExpectedProviderTurnID != "turn-old" {
		t.Fatalf("prepared steer = %#v", prepared)
	}
}

func TestClassifyNativeSteerFailureDistinguishesCompletedTarget(t *testing.T) {
	completed := classifyNativeSteerFailure(runtime.ErrProviderTurnUnavailable)
	if completed.state != owner.SteeringActionRequired || completed.reason != owner.SteeringReasonTargetTurnCompleted || completed.code != "target_turn_completed" {
		t.Fatalf("completed classification = %#v", completed)
	}
	changed := classifyNativeSteerFailure(runtime.ErrProviderTurnChanged)
	if changed.state != owner.SteeringActionRequired || changed.reason != owner.SteeringReasonTargetTurnChanged || changed.code != "target_turn_changed" {
		t.Fatalf("changed classification = %#v", changed)
	}
}

func TestSteeringConflictUsesExactClientControlledSelectionIdentity(t *testing.T) {
	recordedSelection := canonicalSteeringClientSelectionIdentity("provider-1", "model-1", "high")
	record := &owner.SteeringRecord{
		OperatorMessage: "focus", Message: "focus", Mode: owner.SteeringModeInTurnSteer, State: owner.SteeringPending,
		ExpectedProviderTurnID: "turn-1", ModelProviderID: "provider-1", Model: "model-1",
		RequestedReasoningEffort: "high", ClientSelectionIdentity: recordedSelection,
	}
	identity := steeringReplayIdentity{
		requestID: "req-1", operatorMessage: "focus", clientSelectionIdentity: recordedSelection,
	}
	if conflict := steeringConflictMessage(record, identity); conflict != "" {
		t.Fatalf("server-selected delivery fields caused conflict = %q", conflict)
	}

	identity.clientSelectionIdentity = canonicalSteeringClientSelectionIdentity("", "", "")
	if conflict := steeringConflictMessage(record, identity); conflict != "steer request id already belongs to a different turn selection" {
		t.Fatalf("omitted retry selection conflict = %q", conflict)
	}

	identity.clientSelectionIdentity = canonicalSteeringClientSelectionIdentity("provider-2", "model-1", "high")
	if conflict := steeringConflictMessage(record, identity); conflict != "steer request id already belongs to a different turn selection" {
		t.Fatalf("changed client selection conflict = %q", conflict)
	}
}

func TestSteeringConflictKeepsLegacySelectionFallback(t *testing.T) {
	record := &owner.SteeringRecord{
		OperatorMessage: "focus", Message: "focus", ModelProviderID: "provider-1",
	}
	identity := steeringReplayIdentity{requestID: "req-1", operatorMessage: "focus"}
	if conflict := steeringConflictMessage(record, identity); conflict != "" {
		t.Fatalf("legacy omitted selection conflict = %q", conflict)
	}
	identity.modelProviderID = "provider-2"
	if conflict := steeringConflictMessage(record, identity); conflict != "steer request id already belongs to a different turn selection" {
		t.Fatalf("legacy changed selection conflict = %q", conflict)
	}
}
