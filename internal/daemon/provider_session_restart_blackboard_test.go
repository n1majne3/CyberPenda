package daemon

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"pentest/internal/owner"
	"pentest/internal/project"
	"pentest/internal/projectinterface"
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

func TestNativeSteerReplacementRebindsOpenBlackboardGrant(t *testing.T) {
	root := t.TempDir()
	server, err := NewServer(Config{
		Version: "test", DBPath: filepath.Join(root, "pentest.db"),
		RuntimeRoot: filepath.Join(root, "runs"), DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	if server.projectInterfaceGrants == nil {
		t.Fatal("continuation interface grant surface is not wired")
	}

	createdProject, err := server.projects.Create("Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	profile := createTestRuntimeProfile(t, server)
	created, err := server.tasks.Create(task.CreateRequest{ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "inspect target", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox, RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox)})
	if err != nil {
		t.Fatal(err)
	}
	cfgVersion, initialContinuation, err := server.tasks.CreateContinuationLaunchWithoutBlackboard(context.Background(), task.ContinuationLaunchRequest{
		ProjectID: createdProject.ID, TaskID: created.ID, RuntimeProfileID: profile.ID,
		RuntimeProvider: string(runtimeprofile.ProviderCodex), Runner: task.RunnerSandbox,
		RuntimeConfig: testTaskRuntimeSnapshot(t, server, profile, task.RunnerSandbox),
	})
	if err != nil {
		t.Fatalf("launch Continuation: %v", err)
	}
	grantToken, _, err := server.projectInterfaceGrants.Issue(context.Background(), projectinterface.IssueGrantRequest{
		ProjectID: createdProject.ID, TaskID: created.ID, ContinuationID: initialContinuation.ID,
		RuntimeConfigVersionID: cfgVersion.ID, RuntimeProfileID: profile.ID,
		RuntimePluginID: string(runtimeprofile.ProviderCodex), Runner: string(task.RunnerSandbox),
		Access: projectinterface.GrantAccessReadOnly,
	})
	if err != nil {
		t.Fatalf("issue grant: %v", err)
	}
	if strings.TrimSpace(grantToken) == "" {
		t.Fatal("Continuation launch omitted opaque capability token")
	}
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.UpdateContinuationStatus(initialContinuation.ID, task.StatusRunning); err != nil {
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
	if replacement.ID == initialContinuation.ID {
		t.Fatalf("expected a fresh replacement Continuation, got the original %q", replacement.ID)
	}

	grant, err := server.projectInterfaceGrants.Resolve(context.Background(), grantToken)
	if err != nil {
		t.Fatalf("resolve original grant after steer: %v", err)
	}
	if grant.ContinuationID != replacement.ID {
		t.Fatalf("original grant Continuation = %q, want replacement %q", grant.ContinuationID, replacement.ID)
	}

	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	base := httpServer.URL + "/api/v2/projects/" + createdProject.ID
	if err := server.projectInterfaceGrants.AuthorizeContinuationBinding(context.Background(), createdProject.ID, created.ID, replacement.ID); err != nil {
		t.Fatalf("authorize rebound Continuation directly: %v", err)
	}
	readReq, err := http.NewRequest(http.MethodGet, base+"/fgs", nil)
	if err != nil {
		t.Fatal(err)
	}
	readReq.Header.Set("Authorization", "Bearer "+grantToken)
	readResp, err := httpServer.Client().Do(readReq)
	if err != nil {
		t.Fatal(err)
	}
	defer readResp.Body.Close()
	if readResp.StatusCode != http.StatusOK {
		t.Fatalf("post-steer FGS read with original token = %d", readResp.StatusCode)
	}

	oldAfter, err := server.tasks.Continuation(initialContinuation.ID)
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

func TestSteeringConflictFailsClosedForLegacySelectionIdentity(t *testing.T) {
	record := &owner.SteeringRecord{
		ID: "steer-legacy", OperatorMessage: "focus", Message: "focus", ModelProviderID: "provider-1",
	}
	identity := steeringReplayIdentity{requestID: "req-1", operatorMessage: "focus"}
	want := "accepted steering steer-legacy has no client selection identity"
	if conflict := steeringConflictMessage(record, identity); conflict != want {
		t.Fatalf("legacy empty identity conflict = %q, want %q", conflict, want)
	}
}

func TestAcceptedSteeringReplayFailsClosedForStoredLegacySelectionIdentity(t *testing.T) {
	server, err := NewServer(Config{DBPath: ":memory:", RuntimeRoot: t.TempDir(), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	now := "2026-01-01T00:00:00Z"
	_, err = server.db.Exec(
		`INSERT INTO accepted_steering (id, owner_kind, owner_id, request_id, message, mode, state, queue_order, created_at, updated_at)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"steer-legacy", "task", "task-1", "req-legacy", "focus", "in_turn_steer", "pending", 1, now, now,
	)
	if err != nil {
		t.Fatalf("seed legacy steering: %v", err)
	}

	identity := steeringReplayIdentity{
		requestID: "req-legacy", operatorMessage: "focus",
		clientSelectionIdentity: canonicalSteeringClientSelectionIdentity("provider-1", "model-1", ""),
	}
	_, replayed, err := server.findAcceptedSteeringReplayByIdentity(&steeringAdapter{kind: owner.KindTask, id: "task-1"}, identity)
	if err == nil || replayed {
		t.Fatalf("legacy replay = replayed %v err %v, want explicit failure", replayed, err)
	}
	if !strings.Contains(err.Error(), "accepted steering steer-legacy has no client selection identity") {
		t.Fatalf("legacy replay error = %v", err)
	}
}
