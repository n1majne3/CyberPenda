package daemon_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pentest/internal/daemon"
	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
	"pentest/internal/task"
	"pentest/internal/testsupport/fakeprovider"
)

func getWorkspaceNavigation(t *testing.T, server *daemon.Server) []map[string]any {
	t.Helper()
	_, _, projects, _ := getWorkspaceNavigationResponse(t, server, "")
	return projects
}

func getWorkspaceNavigationResponse(t *testing.T, server *daemon.Server, query string) (revision string, changed bool, projects []map[string]any, rawBody string) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/api/workspace/navigation"+query, nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("GET /api/workspace/navigation status=%d body=%s", response.Code, response.Body.String())
	}
	rawBody = response.Body.String()
	var body struct {
		Revision string           `json:"revision"`
		Changed  bool             `json:"changed"`
		Projects []map[string]any `json:"projects"`
	}
	if err := json.NewDecoder(strings.NewReader(rawBody)).Decode(&body); err != nil {
		t.Fatalf("decode workspace navigation: %v", err)
	}
	return body.Revision, body.Changed, body.Projects, rawBody
}

func navigationTaskIDs(summary map[string]any) []string {
	tasks, _ := summary["tasks"].([]any)
	ids := make([]string, 0, len(tasks))
	for _, entry := range tasks {
		if taskMap, ok := entry.(map[string]any); ok {
			if id, ok := taskMap["id"].(string); ok {
				ids = append(ids, id)
			}
		}
	}
	return ids
}

func bindLiveIdleRuntime(t *testing.T, server *daemon.Server, taskID string) {
	t.Helper()
	provider := fakeprovider.New(fakeprovider.Config{
		SessionID:    "idle-runtime-" + taskID,
		ActiveTurnID: "idle-turn-" + taskID,
		Capabilities: runtimeplugin.Capabilities{PersistentSession: true},
	})
	if err := server.BindProviderSession(taskID, provider); err != nil {
		t.Fatalf("bind idle runtime to Task %s: %v", taskID, err)
	}
}

func bindBusyRuntime(t *testing.T, server *daemon.Server, taskID string) {
	t.Helper()
	provider := fakeprovider.New(fakeprovider.Config{
		SessionID:    "busy-runtime-" + taskID,
		ActiveTurnID: "busy-turn-" + taskID,
		Capabilities: runtimeplugin.Capabilities{
			PersistentSession: true,
			InterruptTurn:     true,
		},
		ManualAcknowledge: true,
	})
	if err := server.BindProviderSession(taskID, provider); err != nil {
		t.Fatalf("bind busy runtime to Task %s: %v", taskID, err)
	}
	turnDone := make(chan error, 1)
	go func() {
		_, sendErr := provider.InterruptTurn(context.Background(), runtime.ProviderSessionRequest{
			RequestID: "busy-turn-" + taskID,
			Message:   "keep working",
		}, func(task.EventKind, task.EventPayload) {})
		turnDone <- sendErr
	}()
	deadline := time.Now().Add(time.Second)
	for !provider.ControlBusy() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if !provider.ControlBusy() {
		t.Fatal("provider Session did not become busy")
	}
	t.Cleanup(func() {
		_ = provider.Acknowledge("busy-turn-" + taskID)
		<-turnDone
	})
}

func navigationProjectWithTasks(t *testing.T, server *daemon.Server, profileID, name string, count int) (string, []string) {
	t.Helper()
	projectID := createProject(t, server, `{"name":"`+name+`","scope":{"domains":["example.com"]}}`)
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		created := launchTaskForProject(t, server, profileID, projectID, "task")
		ids = append(ids, created["id"].(string))
	}
	return projectID, ids
}

func navigationFixture(t *testing.T) (*daemon.Server, string) {
	t.Helper()
	server := newDaemon(t)
	daemon.SetPreflightContainerRunnerForTest(server, readyContainerEngineProbe)
	profileID := createRuntimeProfile(t, server, `{"name":"Fake","provider":"fake"}`)
	return server, profileID
}

func readyContainerEngineProbe(_ context.Context, name string, args ...string) ([]byte, error) {
	if len(args) == 1 && args[0] == "info" {
		return []byte("Server:\n Name: Docker\n Operating System: Docker Engine (" + name + " test probe)\n"), nil
	}
	return nil, fmt.Errorf("unexpected container command in navigation test: %s %v", name, args)
}

func launchTaskForProject(t *testing.T, server *daemon.Server, profileID, projectID, goal string) map[string]any {
	return launchTaskForProjectWithRunner(t, server, profileID, projectID, goal, "sandbox")
}

func waitForTaskTerminal(t *testing.T, server *daemon.Server, projectID, taskID string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		req := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/tasks/"+taskID, nil)
		resp := httptest.NewRecorder()
		server.ServeHTTP(resp, req)
		if resp.Code != http.StatusOK {
			t.Fatalf("get task status=%d body=%s", resp.Code, resp.Body.String())
		}
		var current struct {
			Status string `json:"status"`
		}
		if err := json.NewDecoder(resp.Body).Decode(&current); err != nil {
			t.Fatalf("decode task: %v", err)
		}
		switch current.Status {
		case "pending", "running", "paused":
			time.Sleep(20 * time.Millisecond)
			continue
		default:
			return
		}
	}
	t.Fatalf("task %s did not reach a terminal status", taskID)
}

func navigationProjectWithHostTasks(t *testing.T, server *daemon.Server, profileID, name string, count int) (string, []string) {
	t.Helper()
	projectID := createProject(t, server, `{"name":"`+name+`","scope":{"domains":["example.com"]}}`)
	ids := make([]string, 0, count)
	for i := 0; i < count; i++ {
		created := launchTaskForProjectWithRunner(t, server, profileID, projectID, "task", "host")
		ids = append(ids, created["id"].(string))
	}
	return projectID, ids
}

func launchTaskForProjectWithRunner(t *testing.T, server *daemon.Server, profileID, projectID, goal, runner string) map[string]any {
	t.Helper()
	resp := httptest.NewRecorder()
	runControls := `{}`
	if runner == "host" {
		runControls = `{"host_activated":true}`
	}
	body := `{"type":"pentest","goal":"` + goal + `","runtime_profile_id":` + quoteJSON(profileID) + `,"runner":` + quoteJSON(runner) + `,"run_controls":` + runControls + `}`
	req := httptest.NewRequest(http.MethodPost, "/api/projects/"+projectID+"/tasks", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	server.ServeHTTP(resp, req)
	if resp.Code != http.StatusCreated {
		t.Fatalf("create task status=%d body=%s", resp.Code, resp.Body.String())
	}
	var created map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&created); err != nil {
		t.Fatalf("decode task: %v", err)
	}
	return created
}
