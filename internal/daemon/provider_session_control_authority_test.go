package daemon

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"pentest/internal/owner"
	"pentest/internal/project"
	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

func TestNativeSteerFailsClosedWithoutContinuation(t *testing.T) {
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
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}

	provider := fakeprovider.New(fakeprovider.Config{
		SessionID: "session-no-continuation",
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true, SendTurn: true, InterruptThenReplace: true,
		},
	})
	if err := server.BindProviderSession(created.ID, provider); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/steer", bytes.NewBufferString(`{"request_id":"req-no-continuation","message":"focus"}`))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusAccepted {
		t.Fatalf("steer status = %d, body=%s", response.Code, response.Body.String())
	}

	waitForTaskEvent(t, server, created.ID, func(events []task.Event) bool {
		for _, event := range events {
			if event.Payload["request_id"] == "req-no-continuation" && event.Payload["outcome"] == "failed" && event.Payload["error_code"] == string(owner.SteeringReasonContinuationUnavailable) {
				return true
			}
		}
		return false
	})
	if requests := provider.LastRequests(); len(requests) != 0 {
		t.Fatalf("provider received %d steering requests without continuation authority: %#v", len(requests), requests)
	}
}

func TestPermissionResponseFailsClosedWithoutContinuation(t *testing.T) {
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
	if _, err := server.tasks.UpdateStatus(created.ID, task.StatusRunning); err != nil {
		t.Fatal(err)
	}
	provider := fakeprovider.New(fakeprovider.Config{
		SessionID:    "permission-no-continuation",
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true, PermissionResponse: true},
	})
	if err := server.BindProviderSession(created.ID, provider); err != nil {
		t.Fatal(err)
	}
	if _, err := server.tasks.AppendEvent(created.ID, task.EventKindLifecycle, task.EventPayload{
		"phase": "provider_permission_requested", "permission_request_id": "perm-no-continuation", "session_id": provider.SessionID(),
	}); err != nil {
		t.Fatal(err)
	}

	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+project.ID+"/tasks/"+created.ID+"/permissions/perm-no-continuation/respond", bytes.NewBufferString(`{"request_id":"permission-no-continuation","decision":"allow"}`))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusConflict {
		t.Fatalf("permission response status = %d, body=%s", response.Code, response.Body.String())
	}
	if requests := provider.LastRequests(); len(requests) != 0 {
		t.Fatalf("provider received %d permission responses without continuation authority: %#v", len(requests), requests)
	}
	events, err := server.tasks.Events(created.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if event.Payload["phase"] == "provider_permission_response_requested" {
			t.Fatalf("permission response wrote owner-level intent without continuation authority: %#v", event)
		}
	}
}
