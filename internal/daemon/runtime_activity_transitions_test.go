package daemon

import (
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

func TestRuntimeActivityLiveIdleAndBusyForSandboxProviders(t *testing.T) {
	for _, provider := range []runtimeprofile.Provider{
		runtimeprofile.ProviderCodex,
		runtimeprofile.ProviderClaudeCode,
		runtimeprofile.ProviderPi,
	} {
		provider := provider
		t.Run(string(provider), func(t *testing.T) {
			session := fakeprovider.New(fakeprovider.Config{
				SessionID:         "session-" + string(provider),
				ManualAcknowledge: true,
				Capabilities: runtimeplugin.Capabilities{
					PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
					InTurnSteer: provider == runtimeprofile.ProviderPi,
				},
			})
			closed := make(chan struct{})
			adapter := runtime.NewProviderSessionRunAdapter(session, closed)
			factory := &activitySessionFactory{session: session, adapter: adapter, provider: provider, runner: task.RunnerSandbox}
			server, created, mp := newRuntimeActivityFixture(t, provider, task.RunnerSandbox, factory)
			launchActivityTask(t, server, created)

			ticker := time.NewTicker(10 * time.Millisecond)
			defer ticker.Stop()
			deadline := time.Now().Add(5 * time.Second)
			var body runtimeActivityBody
			for time.Now().Before(deadline) {
				body = getTaskActivity(t, server, created.ProjectID, created.ID)
				if body.Status == "running" &&
					body.RuntimeActivity.Liveness == "live" &&
					body.RuntimeActivity.TurnActivity == "busy" {
					break
				}
				<-ticker.C
			}
			if body.Status != "running" {
				t.Fatalf("status = %q, want running (independent of activity)", body.Status)
			}
			if body.RuntimeActivity.Liveness != "live" || body.RuntimeActivity.TurnActivity != "busy" {
				t.Fatalf("activity after launch = %#v", body.RuntimeActivity)
			}
			if err := session.EmitObservation(runtime.ProviderSessionObservation{
				Kind:   runtime.ProviderSessionObservationTurnCompleted,
				Status: "completed",
			}); err != nil {
				t.Fatalf("complete launch Runtime Turn: %v", err)
			}
			deadline = time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				body = getTaskActivity(t, server, created.ProjectID, created.ID)
				if body.RuntimeActivity.TurnActivity == "idle" {
					break
				}
				<-ticker.C
			}
			if body.RuntimeActivity.Liveness != "live" || body.RuntimeActivity.TurnActivity != "idle" {
				t.Fatalf("activity after launch terminal = %#v", body.RuntimeActivity)
			}

			model := "gpt-test"
			if provider == runtimeprofile.ProviderClaudeCode {
				model = "claude-test"
			}
			bodyJSON := `{"request_id":"act-steer-1","message":"continue","model_provider_id":` + quoteJSON(mp.ID) + `,"model":` + quoteJSON(model) + `,"reasoning_effort":"high"}`
			req := httptest.NewRequest(http.MethodPost, "/api/projects/"+created.ProjectID+"/tasks/"+created.ID+"/steer", strings.NewReader(bodyJSON))
			req.Header.Set("Content-Type", "application/json")
			resp := httptest.NewRecorder()
			server.ServeHTTP(resp, req)
			if resp.Code != http.StatusAccepted {
				t.Fatalf("steer status = %d body %s", resp.Code, resp.Body.String())
			}

			deadline = time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				body = getTaskActivity(t, server, created.ProjectID, created.ID)
				if body.RuntimeActivity.Liveness == "live" && body.RuntimeActivity.TurnActivity == "busy" && !session.ControlBusy() {
					break
				}
				<-ticker.C
			}
			if body.RuntimeActivity.Liveness != "live" || body.RuntimeActivity.TurnActivity != "busy" || session.ControlBusy() {
				t.Fatalf("activity after send_turn settle = %#v control_busy=%v", body.RuntimeActivity, session.ControlBusy())
			}
			if err := session.EmitObservation(runtime.ProviderSessionObservation{
				Kind:   runtime.ProviderSessionObservationTurnCompleted,
				Status: "completed",
			}); err != nil {
				t.Fatalf("complete replacement Runtime Turn: %v", err)
			}
			deadline = time.Now().Add(2 * time.Second)
			for time.Now().Before(deadline) {
				body = getTaskActivity(t, server, created.ProjectID, created.ID)
				if body.RuntimeActivity.TurnActivity == "idle" {
					break
				}
				<-ticker.C
			}
			if body.RuntimeActivity.Liveness != "live" || body.RuntimeActivity.TurnActivity != "idle" {
				t.Fatalf("activity after replacement terminal = %#v", body.RuntimeActivity)
			}

			close(closed)
		})
	}
}

func TestRuntimeActivityHostCodexHealthTransitions(t *testing.T) {
	testRuntimeActivityHostHealthTransitions(t, runtimeprofile.ProviderCodex)
}

func TestRuntimeActivityHostClaudeHealthTransitions(t *testing.T) {
	testRuntimeActivityHostHealthTransitions(t, runtimeprofile.ProviderClaudeCode)
}

func TestRuntimeActivityHostPiHealthTransitions(t *testing.T) {
	testRuntimeActivityHostHealthTransitions(t, runtimeprofile.ProviderPi)
}

func testRuntimeActivityHostHealthTransitions(t *testing.T, provider runtimeprofile.Provider) {
	t.Helper()
	session := fakeprovider.New(fakeprovider.Config{
		SessionID: "host-activity-" + string(provider),
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
			InTurnSteer: provider == runtimeprofile.ProviderPi,
		},
	})
	closed := make(chan struct{})
	adapter := runtime.NewProviderSessionRunAdapter(session, closed)
	factory := &activitySessionFactory{
		session: session, adapter: adapter,
		provider: provider, runner: task.RunnerHost,
	}
	server, created, _ := newRuntimeActivityFixture(t, provider, task.RunnerHost, factory)
	launchActivityTask(t, server, created)

	var body runtimeActivityBody
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		body = getTaskActivity(t, server, created.ProjectID, created.ID)
		if body.Status == "running" && body.RuntimeActivity.Liveness == "live" {
			break
		}
		<-ticker.C
	}
	if body.Status != "running" || body.RuntimeActivity.Liveness != "live" {
		t.Fatalf("host live activity = status %q activity %#v", body.Status, body.RuntimeActivity)
	}
	if body.RuntimeActivity.TurnActivity != "idle" && body.RuntimeActivity.TurnActivity != "busy" {
		t.Fatalf("host turn activity = %q", body.RuntimeActivity.TurnActivity)
	}

	session.MarkOffline()
	close(closed)

	deadline = time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		body = getTaskActivity(t, server, created.ProjectID, created.ID)
		if body.Status == "failed" && body.RuntimeActivity.Liveness == "offline" {
			break
		}
		<-ticker.C
	}
	if body.Status != "failed" {
		t.Fatalf("status after unexpected exit = %q, want failed", body.Status)
	}
	if body.RuntimeActivity.Liveness != "offline" {
		t.Fatalf("activity after unexpected exit = %#v", body.RuntimeActivity)
	}
	if _, ok := server.providerSessions.get(created.ID); ok {
		t.Fatal("stale ownership retained after unexpected exit")
	}
	if server.harness.IsActive(created.ID) {
		t.Fatal("harness still active after unexpected exit")
	}
}
