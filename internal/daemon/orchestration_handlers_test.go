package daemon_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"pentest/internal/daemon"
	"pentest/internal/store"
)

func orchestrationRequest(t *testing.T, server *daemon.Server, method, path string, body any) (*httptest.ResponseRecorder, map[string]any) {
	t.Helper()
	raw := []byte(nil)
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	request := httptest.NewRequest(method, path, bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Authorization", "Bearer test-token")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	decoded := map[string]any{}
	if response.Body.Len() > 0 {
		if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("decode %d %q: %v", response.Code, response.Body.String(), err)
		}
	}
	return response, decoded
}

func TestOrchestrationV2HTTPFlow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "pentest.db")
	server, err := daemon.NewServer(daemon.Config{Version: "test", DBPath: dbPath, AuthToken: "test-token", ListenAddr: "127.0.0.1:8787"})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	projectResponse, projectDecoded := orchestrationRequest(t, server, http.MethodPost, "/api/projects", map[string]any{"name": "Acme", "kind": "pentest", "scope": map[string]any{"domains": []string{"example.com"}}})
	if projectResponse.Code != http.StatusCreated {
		t.Fatalf("create project status %d body %v", projectResponse.Code, projectDecoded)
	}
	projectID, _ := projectDecoded["id"].(string)
	response, decoded := orchestrationRequest(t, server, http.MethodPost, "/api/v2/projects/"+projectID+"/orchestration/runs", map[string]any{"objective": "Coordinate web work"})
	if response.Code != http.StatusCreated {
		t.Fatalf("run status %d body %v", response.Code, decoded)
	}
	runID, _ := decoded["id"].(string)
	response, decoded = orchestrationRequest(t, server, http.MethodPost, "/api/v2/projects/"+projectID+"/orchestration/runs/"+runID+"/tasks", map[string]any{"title": "Test example.com"})
	if response.Code != http.StatusCreated {
		t.Fatalf("task status %d body %v", response.Code, decoded)
	}
	taskID, _ := decoded["id"].(string)
	response, decoded = orchestrationRequest(t, server, http.MethodPost, "/api/v2/projects/"+projectID+"/orchestration/messages", map[string]any{"type": "question", "subject": "May I probe?", "body": "Need a decision", "recipient_kind": "operator"})
	if response.Code != http.StatusCreated {
		t.Fatalf("message status %d body %v", response.Code, decoded)
	}
	messageID, _ := decoded["id"].(string)
	response, decoded = orchestrationRequest(t, server, http.MethodGet, "/api/v2/projects/"+projectID+"/orchestration/attention", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("attention status %d body %v", response.Code, decoded)
	}
	items, _ := decoded["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("attention items: %#v", decoded)
	}
	response, decoded = orchestrationRequest(t, server, http.MethodPost, "/api/v2/projects/"+projectID+"/orchestration/messages/"+messageID+"/reply", map[string]any{"body": "Yes, inside Scope"})
	if response.Code != http.StatusCreated {
		t.Fatalf("reply status %d body %v", response.Code, decoded)
	}
	response, decoded = orchestrationRequest(t, server, http.MethodGet, "/api/v2/projects/"+projectID+"/orchestration/attention", nil)
	if response.Code != http.StatusOK || len(decoded["items"].([]any)) != 0 {
		t.Fatalf("attention after reply status %d body %v", response.Code, decoded)
	}
	response, decoded = orchestrationRequest(t, server, http.MethodPost, "/api/v2/projects/"+projectID+"/orchestration/tasks/"+taskID+"/status", map[string]any{"status": "canceled"})
	if response.Code != http.StatusOK {
		t.Fatalf("status status %d body %v", response.Code, decoded)
	}

	db, err := store.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err = db.Exec(`INSERT INTO tasks (id,project_id,goal,status,runner,runtime_profile_id,run_controls_json,scope_snapshot_json,created_at,updated_at,task_type) VALUES(?,?,?,?,?,?,?,?,?,?,?)`, "runtime-task-1", projectID, "target", "pending", "sandbox", "profile", "{}", "{}", now, now, "pentest"); err != nil {
		t.Fatal(err)
	}
	response, decoded = orchestrationRequest(t, server, http.MethodPost, "/api/v2/projects/"+projectID+"/orchestration/tasks/"+taskID+"/dispatches", map[string]any{"target_task_id": "runtime-task-1"})
	if response.Code != http.StatusConflict {
		t.Fatalf("canceled dispatch status %d body %v", response.Code, decoded)
	}
}
