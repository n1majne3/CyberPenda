package daemon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"pentest/internal/fgs"
	"pentest/internal/owner"
	"pentest/internal/project"
)

type orchestrationWaitResponse struct {
	Changed  bool `json:"changed"`
	WaitedMS int  `json:"waited_ms"`
	FGS      struct {
		Enabled  bool `json:"enabled"`
		Revision int  `json:"revision"`
		Changed  bool `json:"changed"`
	} `json:"fgs"`
	Orchestration struct {
		Revision int  `json:"revision"`
		Changed  bool `json:"changed"`
	} `json:"orchestration"`
}

func readOrchestrationWait(t *testing.T, server *Server, path string) (int, orchestrationWaitResponse) {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.Header.Set("Authorization", "Bearer operator-secret")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	var decoded orchestrationWaitResponse
	if response.Body.Len() > 0 {
		if err := json.Unmarshal(response.Body.Bytes(), &decoded); err != nil {
			t.Fatalf("decode wait response %q: %v", response.Body.String(), err)
		}
	}
	return response.Code, decoded
}

func newOrchestrationWaitServer(t *testing.T) (*Server, project.Project) {
	t.Helper()
	root := t.TempDir()
	server, err := NewServer(Config{Version: "test", DBPath: filepath.Join(root, "test.db"), RuntimeRoot: filepath.Join(root, "runs"), AuthToken: "operator-secret", DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	created, err := server.projects.Create("Wait Project", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}
	return server, created
}

func TestOrchestrationWaitReportsFGSandOrchestrationChanges(t *testing.T) {
	server, created := newOrchestrationWaitServer(t)
	base := "/api/v2/projects/" + created.ID + "/orchestration/wait"

	status, initial := readOrchestrationWait(t, server, base+"?timeout_ms=0&fgs_revision=0&orchestration_revision=0")
	if status != http.StatusOK || initial.Changed || initial.FGS.Revision != 0 || initial.Orchestration.Revision != 0 || !initial.FGS.Enabled {
		t.Fatalf("initial status=%d response=%+v", status, initial)
	}

	contract := owner.NewTaskContract("task-1", created.ID, "")
	_, err := server.fgs.Apply(t.Context(), contract, "continuation-1", fgs.Update{
		Schema: fgs.Schema, ID: "intent_00000001", Sequence: 1,
		Operations: []fgs.Operation{{Op: "goal.create", Key: "goal:check", Title: "Check", SuccessCriteria: "Checked"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	status, afterFGS := readOrchestrationWait(t, server, base+"?timeout_ms=0&fgs_revision=0&orchestration_revision=0")
	if status != http.StatusOK || !afterFGS.Changed || !afterFGS.FGS.Changed || afterFGS.FGS.Revision != 1 || afterFGS.Orchestration.Changed {
		t.Fatalf("after FGS status=%d response=%+v", status, afterFGS)
	}

	body := bytes.NewBufferString(`{"type":"status","subject":"Progress","body":"Step finished","recipient_kind":"operator"}`)
	request := httptest.NewRequest(http.MethodPost, "/api/v2/projects/"+created.ID+"/orchestration/messages", body)
	request.Header.Set("Authorization", "Bearer operator-secret")
	request.Header.Set("Content-Type", "application/json")
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create message status=%d body=%s", response.Code, response.Body.String())
	}

	status, afterMessage := readOrchestrationWait(t, server, base+"?timeout_ms=0&fgs_revision=1&orchestration_revision=0")
	if status != http.StatusOK || !afterMessage.Changed || afterMessage.FGS.Changed || !afterMessage.Orchestration.Changed || afterMessage.Orchestration.Revision != 1 {
		t.Fatalf("after message status=%d response=%+v", status, afterMessage)
	}
}

func TestOrchestrationWaitBlocksUntilRevisionAdvances(t *testing.T) {
	server, created := newOrchestrationWaitServer(t)
	httpServer := httptest.NewServer(server)
	defer httpServer.Close()

	type result struct {
		status  int
		waited  time.Duration
		payload orchestrationWaitResponse
		err     error
	}
	done := make(chan result, 1)
	started := time.Now()
	go func() {
		request, err := http.NewRequest(http.MethodGet, httpServer.URL+"/api/v2/projects/"+created.ID+"/orchestration/wait?timeout_ms=1000&orchestration_revision=0", nil)
		if err == nil {
			request.Header.Set("Authorization", "Bearer operator-secret")
		}
		var response *http.Response
		if err == nil {
			response, err = http.DefaultClient.Do(request)
		}
		out := result{err: err, waited: time.Since(started)}
		if err == nil {
			defer response.Body.Close()
			out.status = response.StatusCode
			err = json.NewDecoder(response.Body).Decode(&out.payload)
		}
		done <- out
	}()

	time.Sleep(50 * time.Millisecond)
	body := bytes.NewBufferString(`{"type":"status","subject":"Progress","body":"Step finished","recipient_kind":"operator"}`)
	request, err := http.NewRequest(http.MethodPost, httpServer.URL+"/api/v2/projects/"+created.ID+"/orchestration/messages", body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Authorization", "Bearer operator-secret")
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create message status=%d", response.StatusCode)
	}

	select {
	case got := <-done:
		if got.err != nil {
			t.Fatal(got.err)
		}
		if got.status != http.StatusOK || !got.payload.Changed || !got.payload.Orchestration.Changed || got.payload.Orchestration.Revision != 1 {
			t.Fatalf("wait status=%d response=%+v", got.status, got.payload)
		}
		if got.waited > 800*time.Millisecond {
			t.Fatalf("wait did not wake before timeout: %s", got.waited)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("wait request did not return")
	}
}

func TestOrchestrationWaitTimesOutWithoutChanges(t *testing.T) {
	server, created := newOrchestrationWaitServer(t)
	started := time.Now()
	status, payload := readOrchestrationWait(t, server, "/api/v2/projects/"+created.ID+"/orchestration/wait?timeout_ms=120")
	elapsed := time.Since(started)
	if status != http.StatusOK || payload.Changed || payload.FGS.Changed || payload.Orchestration.Changed {
		t.Fatalf("timeout status=%d response=%+v", status, payload)
	}
	if elapsed < 100*time.Millisecond || elapsed > time.Second || payload.WaitedMS < 100 {
		t.Fatalf("timeout elapsed=%s response=%+v", elapsed, payload)
	}
}

func TestOrchestrationWaitHonorsShortTimeout(t *testing.T) {
	server, created := newOrchestrationWaitServer(t)
	started := time.Now()
	status, payload := readOrchestrationWait(t, server, "/api/v2/projects/"+created.ID+"/orchestration/wait?timeout_ms=1")
	elapsed := time.Since(started)
	if status != http.StatusOK || payload.Changed {
		t.Fatalf("short timeout status=%d response=%+v", status, payload)
	}
	if elapsed >= 50*time.Millisecond || payload.WaitedMS >= 50 {
		t.Fatalf("short timeout elapsed=%s response=%+v", elapsed, payload)
	}
}

func TestOrchestrationWaitRejectsInvalidQuery(t *testing.T) {
	server, created := newOrchestrationWaitServer(t)
	for _, query := range []string{
		"fgs_revision=-1",
		"orchestration_revision=bad",
		"timeout_ms=30001",
	} {
		status, _ := readOrchestrationWait(t, server, "/api/v2/projects/"+created.ID+"/orchestration/wait?"+query)
		if status != http.StatusBadRequest {
			t.Fatalf("%s status=%d", query, status)
		}
	}
}
