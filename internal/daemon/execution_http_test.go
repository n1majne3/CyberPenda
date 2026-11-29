package daemon

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"pentest/internal/execution"
)

type executionHTTPFakeLauncher struct {
	mu        sync.Mutex
	processes map[string]*executionHTTPFakeProcess
}

type executionHTTPFakeProcess struct{ done chan error }

func (process *executionHTTPFakeProcess) Wait() error { return <-process.done }

func (launcher *executionHTTPFakeLauncher) Launch(_ context.Context, _, _, executionID string) (execution.SupervisorProcess, error) {
	process := &executionHTTPFakeProcess{done: make(chan error, 1)}
	launcher.mu.Lock()
	launcher.processes[executionID] = process
	launcher.mu.Unlock()
	return process, nil
}

func TestExecutionHTTPUsesContinuationAuthority(t *testing.T) {
	server, err := NewServer(Config{Version: "test", DBPath: filepath.Join(t.TempDir(), "test.db"), RuntimeRoot: t.TempDir(), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	launcher := &executionHTTPFakeLauncher{processes: map[string]*executionHTTPFakeProcess{}}
	server.executions.SetLauncherForTest(launcher)
	server.executions.SetCleanupWaitForTest(100 * time.Millisecond)
	if _, err := server.db.Exec(`INSERT INTO task_continuations (
		id, task_id, number, runtime_profile_id, runtime_provider, runner, status, container_id, started_at, updated_at
	) VALUES ('cont-http','task-http',1,'profile','pi','sandbox','running','container-http','2026-01-01T00:00:00Z','2026-01-01T00:00:00Z')`); err != nil {
		t.Fatal(err)
	}
	token := "runtime-token"
	sum := sha256.Sum256([]byte(token))
	if _, err := server.db.Exec(`INSERT INTO blackboard_continuation_grants (
		grant_id, token_hash, project_id, task_id, continuation_id, runtime_config_version_id,
		runtime_profile_id, runtime_plugin_id, runner, actor_id, access_mode, issued_at
	) VALUES ('grant-http',?,?,?,?,?,?,?,?,?,?,?)`,
		hex.EncodeToString(sum[:]), "project-http", "task-http", "cont-http", "config", "profile", "pi", "sandbox", "actor", "read_only", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	api := httptest.NewServer(server)
	defer api.Close()
	request := func(method, path string, body []byte) *http.Response {
		t.Helper()
		req, err := http.NewRequest(method, api.URL+path, bytes.NewReader(body))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		response, err := api.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return response
	}
	path := "/api/v2/projects/project-http/tasks/task-http/executions"
	createdResponse := request(http.MethodPost, path, []byte(`{"command":"echo ok","cwd":"/task/workdir"}`))
	if createdResponse.StatusCode != http.StatusCreated {
		t.Fatalf("create status %d", createdResponse.StatusCode)
	}
	var created execution.Record
	if err := json.NewDecoder(createdResponse.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	createdResponse.Body.Close()
	if created.Status != execution.StatusQueued {
		t.Fatalf("created record: %+v", created)
	}
	wrongPath := "/api/v2/projects/other/tasks/task-http/executions/" + created.ID
	wrongResponse := request(http.MethodGet, wrongPath, nil)
	if wrongResponse.StatusCode != http.StatusForbidden {
		t.Fatalf("cross-owner status %d", wrongResponse.StatusCode)
	}
	wrongResponse.Body.Close()
	cancelResponse := request(http.MethodPost, path+"/"+created.ID+"/cancel", []byte(`{}`))
	if cancelResponse.StatusCode != http.StatusOK {
		t.Fatalf("cancel status %d", cancelResponse.StatusCode)
	}
	var canceled execution.Record
	if err := json.NewDecoder(cancelResponse.Body).Decode(&canceled); err != nil {
		t.Fatal(err)
	}
	cancelResponse.Body.Close()
	if canceled.CancelRequestedAt == "" {
		t.Fatalf("cancel was not requested: %+v", canceled)
	}
}
