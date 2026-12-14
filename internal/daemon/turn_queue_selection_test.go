package daemon

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

func (f turnQueueFixture) replaceQueuedModel(t *testing.T, key, model string, want owner.SteeringState) {
	t.Helper()
	turn := f.provider.TurnState().ActiveTurnID
	f.post(t, "/steer/queue?delivery=next_turn", key, `{"message":"replace","model":`+quoteJSON(model)+`}`, http.StatusAccepted)
	f.post(t, "/steer/queue/control", "", `{"request_id":`+quoteJSON(key)+`,"action":"interrupt_then_replace","expected_turn_id":`+quoteJSON(turn)+`}`, http.StatusAccepted)
	f.record(t, key, want)
}

func (f turnQueueFixture) checkSessionModel(t *testing.T, want string) {
	t.Helper()
	active, err := f.server.sessions.ActiveContinuation(f.id)
	if err != nil || active == nil {
		t.Fatalf("active continuation = %#v, err=%v", active, err)
	}
	current, err := f.server.sessionCurrentSelection(*active)
	if err != nil || current.Model != want {
		t.Errorf("default model = %q, err=%v, want %q", current.Model, err, want)
	}
	pin, err := f.server.sessions.RuntimeConfigVersion(f.id, active.RuntimeConfigID)
	if err != nil || pin == nil {
		t.Fatalf("active pin = %#v, err=%v", pin, err)
	}
	selection, _, err := selectionFromRuntimeConfigSnapshot(pin.Config, pin.CreatedAt)
	if err != nil || selection.Model != want {
		t.Errorf("replacement pin = %q, err=%v, want %q", selection.Model, err, want)
	}
}

func TestNextTurnQueueReplacementRestoresSessionModel(t *testing.T) {
	for _, runner := range []task.Runner{task.RunnerHost, task.RunnerSandbox} {
		t.Run(string(runner), func(t *testing.T) {
			f := newTurnQueueFixture(t, owner.KindSession, runner)
			f.post(t, "/steer/queue?delivery=next_turn", "switch", `{"message":"switch","model":"gpt-strong"}`, http.StatusAccepted)
			f.complete(t)
			f.record(t, "switch", owner.SteeringApplied)
			f.replaceQueuedModel(t, "restore", "gpt-session", owner.SteeringApplied)
			f.checkSessionModel(t, "gpt-session")
			f.queue(t, "inherited")
			f.complete(t)
			f.record(t, "inherited", owner.SteeringApplied)
			if got := f.provider.LastRequests()[3].Model; got != "gpt-session" {
				t.Errorf("next turn inherited %q, want gpt-session", got)
			}
			f.replaceQueuedModel(t, "change", "gpt-strong", owner.SteeringApplied)
			f.checkSessionModel(t, "gpt-strong")
		})
	}
}

type rejectedReplacement struct{ *fakeprovider.Session }

func (p rejectedReplacement) InterruptThenReplace(_ context.Context, req runtime.ProviderSessionRequest, emit runtime.ProviderSessionEmit) (runtime.ProviderSessionResult, error) {
	emit(task.EventKindSteering, task.EventPayload{
		"mode": string(runtime.ProviderSessionModeInterruptThenReplace), "outcome": "settled", "request_id": req.RequestID,
	})
	return runtime.ProviderSessionResult{}, errors.New("replacement start rejected")
}

func TestNextTurnQueueFailedReplacementKeepsSessionModel(t *testing.T) {
	f := newTurnQueueFixture(t, owner.KindSession, task.RunnerHost)
	if err := f.server.sessionProviderSessions.bind(f.id, rejectedReplacement{f.provider}); err != nil {
		t.Fatal(err)
	}
	f.replaceQueuedModel(t, "rejected", "gpt-strong", owner.SteeringFailed)
	f.checkSessionModel(t, "gpt-session")
}

func TestNextTurnQueueReplacementRollsBackSelectionOnPinFailure(t *testing.T) {
	f := newTurnQueueFixture(t, owner.KindSession, task.RunnerHost)
	_, err := f.server.db.Exec(`CREATE TRIGGER reject_pin BEFORE UPDATE OF runtime_config_version_id ON session_continuations
		BEGIN SELECT RAISE(ABORT,'injected replacement config failure'); END`)
	if err != nil {
		t.Fatal(err)
	}
	f.replaceQueuedModel(t, "lost-pin", "gpt-strong", owner.SteeringActionRequired)
	f.checkSessionModel(t, "gpt-session")
	if calls := f.provider.LastRequests(); len(calls) != 2 || calls[1].Model != "gpt-strong" {
		t.Fatalf("expected one accepted replacement: %#v", calls)
	}
}

func (f turnQueueFixture) triggerTaskRecovery(t *testing.T) {
	t.Helper()
	found, err := f.server.tasks.Get(f.id)
	if err != nil {
		t.Fatal(err)
	}
	enableNoProgressRecovery(t, f.server, found, 3600)
	now := time.Now()
	f.server.scanNoProgressRecoveryOwners(t.Context(), now)
	f.server.scanNoProgressRecoveryOwners(t.Context(), now.Add(61*time.Minute))
}

func TestNextTurnQueueRecoveryUsesDeliveredTaskSelection(t *testing.T) {
	for _, runner := range []task.Runner{task.RunnerHost, task.RunnerSandbox} {
		t.Run(string(runner), func(t *testing.T) {
			f := newTurnQueueFixture(t, owner.KindTask, runner)
			f.post(t, "/steer/queue?delivery=next_turn", "strong", `{"message":"strong","model":"gpt-strong","reasoning_effort":"xhigh"}`, http.StatusAccepted)
			f.complete(t)
			f.record(t, "strong", owner.SteeringApplied)
			f.post(t, "/steer/queue?delivery=next_turn", "later", `{"message":"later","model":"gpt-test","reasoning_effort":"low"}`, http.StatusAccepted)
			f.record(t, "later", owner.SteeringPending)
			f.triggerTaskRecovery(t)
			waitForNoProgressProviderRequestCount(t, f.provider, 1)
			recovery := noProgressProviderRequests(f.provider)[0]
			if recovery.Model != "gpt-strong" || recovery.RequestedReasoningEffort != "xhigh" {
				t.Fatalf("recovery model/effort = %q/%q, want gpt-strong/xhigh", recovery.Model, recovery.RequestedReasoningEffort)
			}
		})
	}
}
