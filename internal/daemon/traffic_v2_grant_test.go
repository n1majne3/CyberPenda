package daemon

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"pentest/internal/project"
	"pentest/internal/projectinterface"
)

func issueTrafficTestGrant(t *testing.T, server *Server, projectID string, access projectinterface.GrantAccess) string {
	t.Helper()
	token, _, err := server.projectInterfaceGrants.Issue(context.Background(), projectinterface.IssueGrantRequest{
		ProjectID: projectID, TaskID: "task-traffic", ContinuationID: "cont-traffic",
		RuntimeConfigVersionID: "config-1", RuntimeProfileID: "profile-1",
		RuntimePluginID: "provider", Runner: "pi", Access: access,
	})
	if err != nil {
		t.Fatalf("issue grant: %v", err)
	}
	return token
}

func trafficV2Request(t *testing.T, server *Server, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(method, path, strings.NewReader(body))
	request.Header.Set("Authorization", "Bearer "+token)
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	return response
}

func TestTrafficV2ContinuationAuthorityAndAttribution(t *testing.T) {
	server, err := NewServer(Config{Version: "test", DBPath: ":memory:", ListenAddr: "127.0.0.1:8787"})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	created, err := server.projects.Create("Traffic Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	stamp := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC).Format(time.RFC3339Nano)
	if _, err := server.db.Exec(`INSERT INTO tasks (id,project_id,goal,status,runner,runtime_profile_id,run_controls_json,scope_snapshot_json,created_at,updated_at)
		VALUES('task-traffic',?,?,?,?,?,?,?,?,?)`, created.ID, "goal", "running", "pi", "profile-1", `{}`, `{}`, stamp, stamp); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	if _, err := server.db.Exec(`INSERT INTO task_continuations (id,task_id,number,runtime_profile_id,runtime_provider,runner,status,started_at,updated_at)
		VALUES('cont-traffic','task-traffic',1,'profile-1','provider','pi','running',?,?)`, stamp, stamp); err != nil {
		t.Fatalf("insert continuation: %v", err)
	}
	writeToken := issueTrafficTestGrant(t, server, created.ID, projectinterface.GrantAccessFull)
	readToken := issueTrafficTestGrant(t, server, created.ID, projectinterface.GrantAccessReadOnly)
	body := `{"method":"POST","url":"https://example.com/v1","response_status":201,"started_at":"2026-01-02T03:04:05Z"}`
	response := trafficV2Request(t, server, http.MethodPost, "/api/v2/projects/"+created.ID+"/traffic/exchanges", writeToken, body)
	if response.Code != http.StatusCreated {
		t.Fatalf("write record status = %d body=%s", response.Code, response.Body.String())
	}
	if !strings.Contains(response.Body.String(), `"owner_kind":"task"`) || !strings.Contains(response.Body.String(), `"continuation_id":"cont-traffic"`) {
		t.Fatalf("runtime attribution missing: %s", response.Body.String())
	}
	response = trafficV2Request(t, server, http.MethodGet, "/api/v2/projects/"+created.ID+"/traffic/exchanges", readToken, "")
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "https://example.com/v1") {
		t.Fatalf("read list status = %d body=%s", response.Code, response.Body.String())
	}
	response = trafficV2Request(t, server, http.MethodPost, "/api/v2/projects/"+created.ID+"/traffic/exchanges", readToken, body)
	if response.Code != http.StatusForbidden {
		t.Fatalf("read-only record status = %d body=%s", response.Code, response.Body.String())
	}
	response = trafficV2Request(t, server, http.MethodPut, "/api/v2/projects/"+created.ID+"/traffic/policy", writeToken, `{"enabled":false}`)
	if response.Code != http.StatusForbidden {
		t.Fatalf("runtime policy status = %d body=%s", response.Code, response.Body.String())
	}
}
