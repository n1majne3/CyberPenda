package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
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
	recordJSON := `{"status":"active","kind":"host","name":"HTTP host","scope_status":"in_scope"}`
	if _, err := fixture.server.db.Exec(`INSERT INTO blackboard_v2_records(project_id,key,type,version,record_json,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?)`, fixture.project.ID, "entity:http", "entity", 1, recordJSON, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := fixture.server.db.Exec(`INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at)
		VALUES (?,?,?,?,?,?)`, fixture.project.ID, "entity:http", 1, "entity", recordJSON, stamp); err != nil {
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
	var snapshotBody blackboardv2.RuntimeSnapshot
	if err := json.Unmarshal(snapshot.body, &snapshotBody); err != nil {
		t.Fatalf("decode snapshot: %v", err)
	}
	if snapshotBody.Schema != "runtime-blackboard/v2" || snapshotBody.Revision != 1 || snapshotBody.Knowledge.Entities["entity:http"].Name != "HTTP host" {
		t.Fatalf("snapshot body = %#v", snapshotBody)
	}
	etag := snapshot.header.Get("ETag")
	if etag != `"1"` {
		t.Fatalf("snapshot ETag = %q, want revision 1", etag)
	}
	if cache := snapshot.header.Get("Cache-Control"); cache != "private, no-cache" {
		t.Fatalf("snapshot Cache-Control = %q", cache)
	}
	notModified := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/snapshot", fixture.operator, "operator", "", "", v2HTTPOptions{ifNoneMatch: etag})
	if notModified.status != http.StatusNotModified || len(bytes.TrimSpace(notModified.body)) != 0 {
		t.Fatalf("snapshot conditional = %d %q", notModified.status, notModified.body)
	}

	detail := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/records/entity:http", fixture.operator, "operator", "", "")
	if detail.status != http.StatusOK {
		t.Fatalf("detail status = %d %s", detail.status, detail.body)
	}
	var detailBody blackboardv2.CurrentDetail
	if err := json.Unmarshal(detail.body, &detailBody); err != nil {
		t.Fatalf("decode detail: %v", err)
	}
	if detailBody.Schema != "blackboard-record/v2" || detailBody.Revision != 1 || detailBody.Key != "entity:http" || detailBody.Type != "entity" || detailBody.Version != 1 || detailBody.Record.Name != "HTTP host" {
		t.Fatalf("detail body = %#v", detailBody)
	}
	detailETag := detail.header.Get("ETag")
	if detailETag != `"1"` || detail.header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("detail validators = ETag %q Cache-Control %q", detailETag, detail.header.Get("Cache-Control"))
	}
	detailNotModified := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/records/entity:http", fixture.operator, "operator", "", "", v2HTTPOptions{ifNoneMatch: detailETag})
	if detailNotModified.status != http.StatusNotModified || len(bytes.TrimSpace(detailNotModified.body)) != 0 {
		t.Fatalf("detail conditional = %d %q", detailNotModified.status, detailNotModified.body)
	}

	history := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/records/entity:http/history", fixture.operator, "operator", "", "")
	if history.status != http.StatusOK {
		t.Fatalf("history status = %d %s", history.status, history.body)
	}
	if history.header.Get("ETag") != "" || history.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("history must stay non-conditional and uncached, got ETag %q Cache-Control %q", history.header.Get("ETag"), history.header.Get("Cache-Control"))
	}
	var historyBody blackboardv2.SemanticHistory
	if err := json.Unmarshal(history.body, &historyBody); err != nil {
		t.Fatalf("decode history: %v", err)
	}
	if historyBody.Schema != "semantic-history/v2" || historyBody.Revision != 1 || historyBody.Key != "entity:http" || len(historyBody.Items) != 1 {
		t.Fatalf("history body = %#v", historyBody)
	}
	item := historyBody.Items[0]
	if item.Kind != "record" || item.Key != "entity:http" || item.Type != "entity" || item.Version != 1 || item.Record == nil || item.Record.Name != "HTTP host" {
		t.Fatalf("history item = %#v", item)
	}
	conditionalHistory := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/records/entity:http/history", fixture.operator, "operator", "", "", v2HTTPOptions{ifNoneMatch: `"1"`})
	if conditionalHistory.status != http.StatusOK || !bytes.Contains(conditionalHistory.body, []byte(`"schema":"semantic-history/v2"`)) {
		t.Fatalf("history If-None-Match must not produce 304, got %d %s", conditionalHistory.status, conditionalHistory.body)
	}

	health := doV2HTTP(t, http.MethodGet, fixture.base+"/blackboard/health", fixture.operator, "operator", "", "")
	if health.status != http.StatusOK {
		t.Fatalf("health status = %d %s", health.status, health.body)
	}
	var healthBody blackboardv2.SemanticHealth
	if err := json.Unmarshal(health.body, &healthBody); err != nil {
		t.Fatalf("decode health: %v", err)
	}
	if healthBody.Schema != "blackboard-health/v2" || healthBody.Revision != 1 || healthBody.Status == "" || !healthBody.Attention.Complete {
		t.Fatalf("health body = %#v", healthBody)
	}
	if health.header.Get("ETag") != `"1"` || health.header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("health validators = ETag %q Cache-Control %q", health.header.Get("ETag"), health.header.Get("Cache-Control"))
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

	markdown := doV2HTTP(t, http.MethodGet, fixture.base+"/reports/pentest", fixture.operator, "operator", "", "")
	if markdown.status != http.StatusOK {
		t.Fatalf("GET pentest markdown report = %d %s", markdown.status, markdown.body)
	}
	var markdownBody blackboardv2.ReportMarkdown
	if err := json.Unmarshal(markdown.body, &markdownBody); err != nil {
		t.Fatalf("decode pentest markdown report: %v", err)
	}
	if markdownBody.Schema != "report-markdown/v2" || !strings.Contains(markdownBody.Markdown, "# V2 HTTP reads Pentest Report") || !strings.Contains(markdownBody.Markdown, "## Confirmed Findings") {
		t.Fatalf("markdown report = %#v", markdownBody)
	}
	reportETag := markdown.header.Get("ETag")
	if reportETag != `"1"` || markdown.header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("report validators = ETag %q Cache-Control %q", reportETag, markdown.header.Get("Cache-Control"))
	}
	markdownNotModified := doV2HTTP(t, http.MethodGet, fixture.base+"/reports/pentest", fixture.operator, "operator", "", "", v2HTTPOptions{ifNoneMatch: reportETag})
	if markdownNotModified.status != http.StatusNotModified || len(bytes.TrimSpace(markdownNotModified.body)) != 0 {
		t.Fatalf("markdown report conditional = %d %q", markdownNotModified.status, markdownNotModified.body)
	}

	pentest := doV2HTTP(t, http.MethodGet, fixture.base+"/reports/pentest?format=json", fixture.operator, "operator", "", "")
	if pentest.status != http.StatusOK {
		t.Fatalf("GET pentest report = %d %s", pentest.status, pentest.body)
	}
	var pentestReport blackboardv2.PentestReportProjection
	if err := json.Unmarshal(pentest.body, &pentestReport); err != nil {
		t.Fatalf("decode pentest report: %v", err)
	}
	if pentestReport.Schema != "pentest-report/v2" || pentestReport.Project.Name != "V2 HTTP reads" || pentestReport.ConfirmedFindings == nil || pentestReport.UnconfirmedFindings == nil || pentestReport.ConfirmedFacts == nil || pentestReport.TentativeFacts == nil {
		t.Fatalf("pentest report = %#v", pentestReport)
	}
	jsonETag := pentest.header.Get("ETag")
	if jsonETag == "" || pentest.header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("pentest JSON validators = ETag %q Cache-Control %q", jsonETag, pentest.header.Get("Cache-Control"))
	}
	pentestNotModified := doV2HTTP(t, http.MethodGet, fixture.base+"/reports/pentest?format=json", fixture.operator, "operator", "", "", v2HTTPOptions{ifNoneMatch: jsonETag})
	if pentestNotModified.status != http.StatusNotModified || len(bytes.TrimSpace(pentestNotModified.body)) != 0 {
		t.Fatalf("pentest report conditional = %d %q", pentestNotModified.status, pentestNotModified.body)
	}
	wrongCTF := doV2HTTP(t, http.MethodGet, fixture.base+"/reports/ctf-solution?format=json", fixture.operator, "operator", "", "")
	if wrongCTF.status != http.StatusUnprocessableEntity || !bytes.Contains(wrongCTF.body, []byte(`"code":"project_kind_mismatch"`)) {
		t.Fatalf("CTF report on Pentest Project = %d %s", wrongCTF.status, wrongCTF.body)
	}

	ctfFixture := newV2HTTPFixture(t)
	if _, err := ctfFixture.server.db.Exec(`UPDATE projects SET kind='ctf_challenge' WHERE id=?`, ctfFixture.project.ID); err != nil {
		t.Fatal(err)
	}
	seedV2HTTPHistoricalEntity(t, ctfFixture)
	solutionJSON := `{"status":"verified","kind":"flag","summary":"Recovered flag","value":"FLAG{accepted}","verification_summary":"Accepted by the challenge"}`
	if _, err := ctfFixture.server.db.Exec(`INSERT INTO blackboard_v2_records(project_id,key,type,version,record_json,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?)`, ctfFixture.project.ID, "solution:flag", "solution", 1, solutionJSON, "2026-01-01T00:00:00Z", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctfFixture.server.db.Exec(`INSERT INTO blackboard_v2_record_history(project_id,key,version,type,record_json,recorded_at)
		VALUES (?,?,?,?,?,?)`, ctfFixture.project.ID, "solution:flag", 1, "solution", solutionJSON, "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if _, err := ctfFixture.server.db.Exec(`UPDATE blackboard_v2_project_state SET revision=2 WHERE project_id=?`, ctfFixture.project.ID); err != nil {
		t.Fatal(err)
	}

	ctfMarkdown := doV2HTTP(t, http.MethodGet, ctfFixture.base+"/reports/ctf-solution?format=markdown", ctfFixture.operator, "operator", "", "")
	if ctfMarkdown.status != http.StatusOK {
		t.Fatalf("GET CTF markdown report = %d %s", ctfMarkdown.status, ctfMarkdown.body)
	}
	var ctfMarkdownBody blackboardv2.ReportMarkdown
	if err := json.Unmarshal(ctfMarkdown.body, &ctfMarkdownBody); err != nil {
		t.Fatalf("decode CTF markdown report: %v", err)
	}
	if ctfMarkdownBody.Schema != "report-markdown/v2" || !strings.Contains(ctfMarkdownBody.Markdown, "# V2 HTTP reads CTF Solution") || !strings.Contains(ctfMarkdownBody.Markdown, "Solved: yes") || !strings.Contains(ctfMarkdownBody.Markdown, "## Verified Flags") || !strings.Contains(ctfMarkdownBody.Markdown, "solution:flag") || !strings.Contains(ctfMarkdownBody.Markdown, "FLAG{accepted}") {
		t.Fatalf("CTF markdown report = %#v", ctfMarkdownBody)
	}

	ctf := doV2HTTP(t, http.MethodGet, ctfFixture.base+"/reports/ctf-solution?format=json", ctfFixture.operator, "operator", "", "")
	if ctf.status != http.StatusOK {
		t.Fatalf("GET CTF solution report = %d %s", ctf.status, ctf.body)
	}
	var ctfReport blackboardv2.CTFSolutionProjection
	if err := json.Unmarshal(ctf.body, &ctfReport); err != nil {
		t.Fatalf("decode CTF solution report: %v", err)
	}
	if ctfReport.Schema != "ctf-solution/v2" || ctfReport.Project.Name != "V2 HTTP reads" || !ctfReport.Solved || len(ctfReport.VerifiedFlags) != 1 || ctfReport.VerifiedFlags[0].Value != "FLAG{accepted}" || ctfReport.CandidateFlags == nil || ctfReport.Answers == nil || ctfReport.Procedures == nil || ctfReport.ConfirmedFacts == nil || ctfReport.TentativeFacts == nil || ctfReport.Evidence == nil {
		t.Fatalf("CTF report = %#v", ctfReport)
	}
	if ctf.header.Get("ETag") != `"2"` || ctf.header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("CTF validators = ETag %q Cache-Control %q", ctf.header.Get("ETag"), ctf.header.Get("Cache-Control"))
	}
	ctfNotModified := doV2HTTP(t, http.MethodGet, ctfFixture.base+"/reports/ctf-solution?format=json", ctfFixture.operator, "operator", "", "", v2HTTPOptions{ifNoneMatch: `"2"`})
	if ctfNotModified.status != http.StatusNotModified || len(bytes.TrimSpace(ctfNotModified.body)) != 0 {
		t.Fatalf("CTF report conditional = %d %q", ctfNotModified.status, ctfNotModified.body)
	}
	wrongPentest := doV2HTTP(t, http.MethodGet, ctfFixture.base+"/reports/pentest?format=json", ctfFixture.operator, "operator", "", "")
	if wrongPentest.status != http.StatusUnprocessableEntity || !bytes.Contains(wrongPentest.body, []byte(`"code":"project_kind_mismatch"`)) {
		t.Fatalf("Pentest report on CTF Project = %d %s", wrongPentest.status, wrongPentest.body)
	}
}
