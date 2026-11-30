package traffic

import (
	"context"
	"strings"
	"testing"
	"time"

	"pentest/internal/project"
	"pentest/internal/store"
)

func newTestService(t *testing.T) (*Service, *project.Service, *store.DB) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	return NewService(db, projects), projects, db
}

func createProject(t *testing.T, projects *project.Service) string {
	t.Helper()
	item, err := projects.Create("Traffic", "", project.Scope{}, project.Defaults{})
	if err != nil {
		t.Fatalf("create project: %v", err)
	}
	return item.ID
}

func validInput() ExchangeInput {
	return ExchangeInput{
		Method: "post", URL: "https://example.com/login?next=%2F",
		RequestHeaders: Headers{"Content-Type": {"application/json"}}, RequestBody: `{"user":"bob"}`,
		ResponseStatus: 200, ResponseHeaders: Headers{"Content-Type": {"application/json"}}, ResponseBody: `{"ok":true}`,
		StartedAt: "2026-01-02T03:04:05Z", DurationMS: 42,
	}
}

func TestInvalidOversizedTrafficIsRejectedBeforeMasking(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.URL = "https://example.com/?" + strings.Repeat("token=a&", 600)
	input.Error = strings.Repeat("x", MaxErrorBytes+1)
	masked, fields := service.maskInput(input)
	if masked.Error != input.Error || len(fields) != 0 {
		t.Fatalf("invalid oversized input was masked first: fields=%v", fields)
	}
	if _, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator}); err == nil {
		t.Fatal("oversized input was accepted")
	}
}

func TestRecordMasksSecretsAndBoundsBodies(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.URL = "https://user:pass@example.com/login?token=secret-value&next=%2F#fragment"
	input.RequestHeaders = Headers{"Authorization": {"Bearer abcdef123456"}, "X-Trace": {"trace"}}
	input.ResponseHeaders = Headers{"Set-Cookie": {"session=secret"}}
	input.RequestBody = `{"password":"secret","note":"hello"}`
	input.ResponseBody = strings.Repeat("abcdef", MaxBodyBytes/3) + "tail"
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if result.Disposition != DispositionRecorded || result.Exchange == nil {
		t.Fatalf("result: %#v", result)
	}
	exchange := *result.Exchange
	if strings.Contains(exchange.URL, "secret-value") || strings.Contains(exchange.URL, "user:pass") || strings.Contains(exchange.URL, "#") {
		t.Fatalf("URL was not redacted: %s", exchange.URL)
	}
	if exchange.RequestHeaders["Authorization"][0] != redactedValue || exchange.ResponseHeaders["Set-Cookie"][0] != redactedValue {
		t.Fatalf("headers were not redacted: %#v %#v", exchange.RequestHeaders, exchange.ResponseHeaders)
	}
	if strings.Contains(exchange.RequestBody, "secret") || !strings.Contains(exchange.RequestBody, redactedValue) {
		t.Fatalf("body was not redacted: %s", exchange.RequestBody)
	}
	if !exchange.ResponseBodyTruncated || int64(len(exchange.ResponseBody)) > MaxBodyBytes || exchange.ResponseBodyBytes <= MaxBodyBytes {
		t.Fatalf("body bound incorrect: truncated=%v bytes=%d len=%d", exchange.ResponseBodyTruncated, exchange.ResponseBodyBytes, len(exchange.ResponseBody))
	}
	for _, field := range []string{"url.query.token", "url.userinfo", "request_headers.authorization", "response_headers.set-cookie", "request_body"} {
		found := false
		for _, masked := range exchange.MaskedFields {
			found = found || masked == field
		}
		if !found {
			t.Fatalf("masked field %s missing in %#v", field, exchange.MaskedFields)
		}
	}
	if exchange.OwnerKind != OwnerOperator || exchange.ProjectID != projectID || exchange.Method != "POST" || exchange.ResponseStatus != 200 {
		t.Fatalf("exchange attribution or method incorrect: %#v", exchange)
	}
}

func TestHardExclusionsNeverStoreProviderOrWebSearch(t *testing.T) {
	service, projects, db := newTestService(t)
	projectID := createProject(t, projects)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO model_providers (id,name,base_url,protocols_json,endpoints_json,catalog_json,created_at,updated_at) VALUES ('provider-1','Local','http://127.0.0.1:11434/v1','[]','[]','{}',?,?)`, now, now); err != nil {
		t.Fatalf("insert provider: %v", err)
	}
	for _, target := range []string{
		"https://api.openai.com/v1/chat/completions",
		"http://127.0.0.1:11434/v1/chat/completions",
		"https://mcp.exa.ai/mcp",
		"https://target.example/pi-web-access/mcp",
	} {
		input := validInput()
		input.URL = target
		if target == "https://target.example/pi-web-access/mcp" {
			input.RequestBody = `{"jsonrpc":"2.0","method":"tools/call","params":{"name":"web_search","arguments":{"query":"secret"}}}`
		}
		result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
		if err != nil {
			t.Fatalf("record %s: %v", target, err)
		}
		if result.Disposition != DispositionExcluded {
			t.Fatalf("%s disposition: %#v", target, result)
		}
	}
	items, err := service.ListProject(context.Background(), projectID, ListFilter{})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(items) != 0 {
		t.Fatalf("excluded traffic was stored: %#v", items)
	}
}

func TestPolicyDefaultsEnabledAndDisablesRecording(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	policy, err := service.Policy(context.Background(), PolicyProject, projectID)
	if err != nil {
		t.Fatalf("policy: %v", err)
	}
	if !policy.Enabled || !policy.Defaulted {
		t.Fatalf("default policy: %#v", policy)
	}
	policy, err = service.SetPolicy(context.Background(), PolicyProject, projectID, false, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("set policy: %v", err)
	}
	if policy.Enabled || policy.Defaulted {
		t.Fatalf("stored policy: %#v", policy)
	}
	result, err := service.RecordProject(context.Background(), projectID, validInput(), Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record disabled: %v", err)
	}
	if result.Disposition != DispositionDisabled || result.Reason != ReasonPolicyDisabled {
		t.Fatalf("disabled result: %#v", result)
	}
}

func TestRuntimeAttributionListFiltersAndManualDelete(t *testing.T) {
	service, projects, db := newTestService(t)
	projectID := createProject(t, projects)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO tasks (id,project_id,goal,status,runner,runtime_profile_id,run_controls_json,scope_snapshot_json,created_at,updated_at) VALUES ('task-1',?,'goal','running','sandbox','','{}','{}',?,?)`, projectID, now, now); err != nil {
		t.Fatalf("insert task: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO task_continuations (id,task_id,number,runtime_profile_id,runtime_provider,runner,status,started_at,updated_at) VALUES ('continuation-1','task-1',1,'','pi','sandbox','running',?,?)`, now, now); err != nil {
		t.Fatalf("insert continuation: %v", err)
	}
	result, err := service.RecordProject(context.Background(), projectID, validInput(), Origin{Kind: OriginRuntime, ActorID: "runtime:pi", TaskID: "task-1", ContinuationID: "continuation-1"})
	if err != nil {
		t.Fatalf("record runtime: %v", err)
	}
	if result.Exchange.OwnerKind != OwnerTask || result.Exchange.TaskID != "task-1" || result.Exchange.ContinuationID != "continuation-1" {
		t.Fatalf("attribution: %#v", result.Exchange)
	}
	items, err := service.ListProject(context.Background(), projectID, ListFilter{Query: "example", Method: "post", OwnerKind: OwnerTask, StatusClass: 2})
	if err != nil || len(items) != 1 {
		t.Fatalf("filtered list len=%d err=%v", len(items), err)
	}
	if err := service.DeleteProject(context.Background(), projectID, result.Exchange.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := service.GetProject(context.Background(), projectID, result.Exchange.ID); err != ErrNotFound {
		t.Fatalf("get deleted err=%v", err)
	}
}

func TestSessionPolicyAndAttribution(t *testing.T) {
	service, _, db := newTestService(t)
	now := time.Now().UTC().Format(time.RFC3339Nano)
	if _, err := db.Exec(`INSERT INTO sessions (id,title,lifecycle,workdir,created_at,updated_at,last_activity_at,blackboard_mode,blackboard_protocol) VALUES ('session-1','S','open','/tmp/session-1',?,?,?, 'disabled','fgs')`, now, now, now); err != nil {
		t.Fatalf("insert session: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO session_continuations (id,session_id,number,runtime_profile_id,runtime_provider,runner,status,runtime_config_version_id,started_at,updated_at) VALUES ('continuation-s1','session-1',1,'','pi','sandbox','running','',?,?)`, now, now); err != nil {
		t.Fatalf("insert session continuation: %v", err)
	}
	result, err := service.RecordSession(context.Background(), "session-1", validInput(), Origin{Kind: OriginRuntime, SessionID: "session-1", ContinuationID: "continuation-s1"})
	if err != nil {
		t.Fatalf("record session: %v", err)
	}
	if result.Exchange.ProjectID != "" || result.Exchange.OwnerKind != OwnerSession || result.Exchange.SessionID != "session-1" {
		t.Fatalf("session attribution: %#v", result.Exchange)
	}
	if _, err := service.SetPolicy(context.Background(), PolicySession, "session-1", false, Origin{Kind: OriginOperator}); err != nil {
		t.Fatalf("set session policy: %v", err)
	}
	disabled, err := service.RecordSession(context.Background(), "session-1", validInput(), Origin{Kind: OriginRuntime, SessionID: "session-1", ContinuationID: "continuation-s1"})
	if err != nil {
		t.Fatalf("record disabled session: %v", err)
	}
	if disabled.Disposition != DispositionDisabled {
		t.Fatalf("disabled session result: %#v", disabled)
	}
}

func TestEvidenceSnapshotIsDeterministicAndMasked(t *testing.T) {
	service, projects, _ := newTestService(t)
	projectID := createProject(t, projects)
	input := validInput()
	input.RequestHeaders = Headers{"Authorization": {"secret-token-value"}}
	result, err := service.RecordProject(context.Background(), projectID, input, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	first, firstDigest, firstSize, err := RenderEvidenceSnapshot(*result.Exchange)
	if err != nil {
		t.Fatalf("render first: %v", err)
	}
	second, secondDigest, secondSize, err := RenderEvidenceSnapshot(*result.Exchange)
	if err != nil {
		t.Fatalf("render second: %v", err)
	}
	if first != second || firstDigest != secondDigest || firstSize != secondSize || len(firstDigest) != 64 {
		t.Fatalf("snapshot is not deterministic")
	}
	if strings.Contains(first, "secret-token-value") || !strings.Contains(first, `"schema":"project-http-traffic-exchange/v1"`) {
		t.Fatalf("snapshot masking/schema incorrect: %s", first)
	}
}

func TestListPaginationNormalizesCursorOffset(t *testing.T) {
	service, projects, db := newTestService(t)
	projectID := createProject(t, projects)
	older := validInput()
	older.URL = "https://example.com/older"
	olderResult, err := service.RecordProject(context.Background(), projectID, older, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record older: %v", err)
	}
	newer := validInput()
	newer.URL = "https://example.com/newer"
	newerResult, err := service.RecordProject(context.Background(), projectID, newer, Origin{Kind: OriginOperator})
	if err != nil {
		t.Fatalf("record newer: %v", err)
	}
	if _, err := db.Exec(`UPDATE traffic_exchanges SET created_at=? WHERE id=?`, "2026-01-02T03:04:04Z", olderResult.Exchange.ID); err != nil {
		t.Fatalf("stamp older: %v", err)
	}
	if _, err := db.Exec(`UPDATE traffic_exchanges SET created_at=? WHERE id=?`, "2026-01-02T03:04:05Z", newerResult.Exchange.ID); err != nil {
		t.Fatalf("stamp newer: %v", err)
	}
	items, err := service.ListProject(context.Background(), projectID, ListFilter{
		BeforeCreatedAt: "2026-01-02T05:04:05+02:00",
		BeforeID:        newerResult.Exchange.ID,
	})
	if err != nil {
		t.Fatalf("list page: %v", err)
	}
	if len(items) != 1 || items[0].ID != olderResult.Exchange.ID {
		t.Fatalf("wrong page: %#v", items)
	}
}
