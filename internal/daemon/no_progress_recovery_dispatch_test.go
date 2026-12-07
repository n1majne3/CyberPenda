package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"pentest/internal/owner"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

func TestNoProgressRecoveryPreconditionIgnoresOperatorRequestIDShape(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-operator-shape-session",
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
	active, err := server.tasks.ActiveContinuation(created.ID)
	if err != nil || active == nil {
		t.Fatalf("read active continuation: active=%#v err=%v", active, err)
	}
	for index := 0; index < 6; index++ {
		if _, err := server.tasks.AppendEvent(created.ID, task.EventKindRuntimeOutput, task.EventPayload{"stream": "stdout", "text": "ordinary runtime output"}); err != nil {
			t.Fatalf("append operator progress %d: %v", index, err)
		}
	}
	record := &owner.SteeringRecord{
		RequestID: "operator-shaped-request-id-part-1",
		Message:   "continue", OperatorMessage: "continue",
		Mode: owner.SteeringModeInterruptThenReplace, ModelProviderID: "primary", Model: "gpt-test",
	}
	if execution, blocked := server.noProgressRecoveryPrecondition(owner.KindTask, created.ID, record.RequestID); blocked {
		t.Fatalf("operator-shaped request was blocked as recovery: state=%s reason=%s", execution.state, execution.reason)
	}
	execution := taskSteeringAdapter(server, created.ID, nil).execute(context.Background(), record, active.ID, false)
	if execution.state != owner.SteeringApplied {
		t.Fatalf("operator steering state = %s reason %s message %q, want applied", execution.state, execution.reason, execution.message)
	}
	if got := len(session.LastRequests()); got != 2 {
		t.Fatalf("provider request count = %d, want launch plus operator steer", got)
	}
}

func TestNoProgressRecoveryRequestPrefixIsReservedForOperatorSteer(t *testing.T) {
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "watchdog-reserved-prefix-session",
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

	body := `{"request_id":"runtime-no-progress-1-2-3","message":"continue"}`
	req := httptest.NewRequest(http.MethodPost, "/api/projects/"+created.ProjectID+"/tasks/"+created.ID+"/steer", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	resp := httptest.NewRecorder()
	server.ServeHTTP(resp, req)
	if resp.Code != http.StatusBadRequest {
		t.Fatalf("reserved request prefix status = %d body %s, want 400", resp.Code, resp.Body.String())
	}
	if got := countSteeringModes(t, server, created.ID, string(runtime.ProviderSessionModeInterruptThenReplace)); got != 0 {
		t.Fatalf("reserved prefix steering count = %d, want 0", got)
	}
}
