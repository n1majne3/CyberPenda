package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/project"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

type v2HTTPFixture struct {
	server       *Server
	httpServer   *httptest.Server
	project      project.Project
	task         task.Task
	continuation blackboardv2.ContinuationLaunch
	operator     string
	base         string
}

type v2HTTPResult struct {
	status int
	body   []byte
	header http.Header
}

type v2HTTPOptions struct{ ifNoneMatch string }

func doV2HTTP(t *testing.T, method, url, token, actor, idempotencyKey, body string, opts ...v2HTTPOptions) v2HTTPResult {
	t.Helper()
	var reader *bytes.Reader
	if body == "" {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader([]byte(body))
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatal(err)
	}
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	if actor != "" {
		request.Header.Set("X-CyberPenda-Actor", actor)
	}
	if idempotencyKey != "" {
		request.Header.Set("Idempotency-Key", idempotencyKey)
	}
	if len(opts) > 0 && opts[0].ifNoneMatch != "" {
		request.Header.Set("If-None-Match", opts[0].ifNoneMatch)
	}
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	var raw bytes.Buffer
	if _, err := raw.ReadFrom(response.Body); err != nil {
		t.Fatal(err)
	}
	return v2HTTPResult{status: response.StatusCode, body: raw.Bytes(), header: response.Header.Clone()}
}

func newV2HTTPFixture(t *testing.T) v2HTTPFixture {
	t.Helper()
	root := t.TempDir()
	const operatorToken = "operator-daemon-secret"
	server, err := NewServer(Config{
		Version: "test", DBPath: filepath.Join(root, "v2-http.db"), RuntimeRoot: filepath.Join(root, "runs"),
		AuthToken: operatorToken, DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatalf("start daemon: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	createdProject, err := server.projects.Create("V2 HTTP reads", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	if _, err := server.db.Exec(`UPDATE projects SET blackboard_protocol='legacy' WHERE id=?`, createdProject.ID); err != nil {
		t.Fatal(err)
	}
	profile, err := server.profiles.Create("Codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-test"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	createdTask, err := server.tasks.Create(task.CreateRequest{
		ProjectID: createdProject.ID, Type: task.TypePentest, Goal: "HTTP reads", RuntimeProfileID: profile.ID, Runner: task.RunnerSandbox,
	})
	if err != nil {
		t.Fatalf("create Task: %v", err)
	}
	launch, err := server.blackboardV2Continuity.CreateContinuation(context.Background(), blackboardv2.ContinuationLaunchRequest{
		ProjectID: createdProject.ID, TaskID: createdTask.ID, RuntimeProfileID: profile.ID,
		RuntimeProvider: string(runtimeprofile.ProviderCodex), Runner: task.RunnerSandbox,
		RuntimeConfig: map[string]any{"provider": "codex", "model": "gpt-test"},
	})
	if err != nil {
		t.Fatalf("launch Continuation: %v", err)
	}
	httpServer := httptest.NewServer(server)
	t.Cleanup(httpServer.Close)
	return v2HTTPFixture{
		server: server, httpServer: httpServer, project: createdProject, task: createdTask,
		continuation: launch, operator: operatorToken, base: httpServer.URL + "/api/v2/projects/" + createdProject.ID,
	}
}

func seedV2HTTPHistoricalEntity(t *testing.T, fixture v2HTTPFixture) {
	t.Helper()
	stamp := "2026-01-01T00:00:00Z"
	if _, err := fixture.server.db.Exec(`INSERT OR IGNORE INTO blackboard_v2_project_state(project_id,revision) VALUES (?,0)`, fixture.project.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.server.db.Exec(`INSERT INTO blackboard_v2_records(project_id,key,type,version,record_json,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?)`, fixture.project.ID, "entity:http", "entity", 1,
		`{"status":"active","kind":"host","name":"HTTP host","scope_status":"in_scope"}`, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.server.db.Exec(`UPDATE blackboard_v2_project_state SET revision=1 WHERE project_id=?`, fixture.project.ID); err != nil {
		t.Fatal(err)
	}
}

func TestBlackboardV2HTTPSnapshotDetailHistoryAndHealthRemainReadOnly(t *testing.T) {
	fixture := newV2HTTPFixture(t)
	seedV2HTTPHistoricalEntity(t, fixture)

	snapshot := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/snapshot", fixture.operator, "operator", "", "")
	if snapshot.status != http.StatusOK {
		t.Fatalf("snapshot status = %d %s", snapshot.status, snapshot.body)
	}
	etag := snapshot.header.Get("ETag")
	if etag != `"1"` {
		t.Fatalf("snapshot ETag = %q, want revision 1", etag)
	}
	notModified := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/snapshot", fixture.operator, "operator", "", "", v2HTTPOptions{ifNoneMatch: etag})
	if notModified.status != http.StatusNotModified || len(bytes.TrimSpace(notModified.body)) != 0 {
		t.Fatalf("snapshot conditional = %d %q", notModified.status, notModified.body)
	}

	detail := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/records/entity:http", fixture.operator, "operator", "", "")
	if detail.status != http.StatusOK || !bytes.Contains(detail.body, []byte(`"key":"entity:http"`)) {
		t.Fatalf("detail = %d %s", detail.status, detail.body)
	}
	history := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/records/entity:http/history", fixture.operator, "operator", "", "")
	if history.status != http.StatusOK || !bytes.Contains(history.body, []byte(`"schema":"semantic-history/v2"`)) {
		t.Fatalf("history = %d %s", history.status, history.body)
	}
	health := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/health", fixture.operator, "operator", "", "")
	if health.status != http.StatusOK || !bytes.Contains(health.body, []byte(`"schema":"blackboard-health/v2"`)) {
		t.Fatalf("health = %d %s", health.status, health.body)
	}
	for _, response := range []v2HTTPResult{detail, history, health} {
		if bytes.Contains(response.body, []byte(`"sync"`)) {
			t.Fatalf("read-only response exposed retired sync attachment: %s", response.body)
		}
	}
}

func TestBlackboardV2HTTPRetiredWriteRoutesAreNotRegistered(t *testing.T) {
	fixture := newV2HTTPFixture(t)
	for _, route := range []string{
		"/blackboard/changes",
		"/blackboard/evidence:retain",
		"/blackboard/attempts/attempt:a:checkpoint",
		"/continuation:finish",
	} {
		response := doV2HTTP(t, http.MethodPost, fixture.base+route, fixture.operator, "operator", "retired-"+strconv.Itoa(len(route)), `{}`)
		if response.status != http.StatusNotFound {
			t.Fatalf("POST %s = %d %s, want 404", route, response.status, response.body)
		}
	}
}

func TestBlackboardV2HTTPReportsRemainReadable(t *testing.T) {
	fixture := newV2HTTPFixture(t)
	seedV2HTTPHistoricalEntity(t, fixture)
	pentest := doV2HTTP(t, http.MethodGet, fixture.base+"/reports/pentest?format=json", fixture.operator, "operator", "", "")
	if pentest.status != http.StatusOK {
		t.Fatalf("GET pentest report = %d %s", pentest.status, pentest.body)
	}
	var pentestReport map[string]any
	if err := json.Unmarshal(pentest.body, &pentestReport); err != nil {
		t.Fatalf("decode pentest report: %v", err)
	}

	ctfFixture := newV2HTTPFixture(t)
	if _, err := ctfFixture.server.db.Exec(`UPDATE projects SET kind='ctf_challenge' WHERE id=?`, ctfFixture.project.ID); err != nil {
		t.Fatal(err)
	}
	seedV2HTTPHistoricalEntity(t, ctfFixture)
	ctf := doV2HTTP(t, http.MethodGet, ctfFixture.base+"/reports/ctf-solution?format=json", ctfFixture.operator, "operator", "", "")
	if ctf.status != http.StatusOK {
		t.Fatalf("GET CTF solution report = %d %s", ctf.status, ctf.body)
	}
	var ctfReport map[string]any
	if err := json.Unmarshal(ctf.body, &ctfReport); err != nil {
		t.Fatalf("decode CTF solution report: %v", err)
	}
}
