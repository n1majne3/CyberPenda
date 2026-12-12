package daemon

import (
	"encoding/json"
	"net/http"
	"path/filepath"
	"testing"

	"pentest/internal/blackboardv2"
	"pentest/internal/projectinterface"
	"pentest/internal/session"
)

func TestSessionBlackboardV2ReadUsesPinnedContinuationGrant(t *testing.T) {
	root := t.TempDir()
	server, err := NewServer(Config{Version: "test", DBPath: filepath.Join(root, "test.db"), SessionRoot: filepath.Join(root, "sessions"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	found, err := server.sessions.Create(session.CreateRequest{Input: "inspect", BlackboardMode: session.BlackboardModeWorkingGraph})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.sessions.CreateContinuation(found.ID, "profile", "codex", session.RunnerHost, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.blackboardV2.BindSessionContinuation(t.Context(), found.ID, continuation.ID); err != nil {
		t.Fatal(err)
	}
	token, _, err := server.projectInterfaceGrants.IssueSession(t.Context(), projectinterface.IssueSessionGrantRequest{
		SessionID: found.ID, ContinuationID: continuation.ID, RuntimeConfigVersionID: continuation.RuntimeConfigID,
		RuntimeProfileID: continuation.RuntimeProfileID, RuntimePluginID: continuation.RuntimeProvider,
		Runner: string(continuation.Runner), Access: projectinterface.GrantAccessReadOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	result := sessionBlackboardRequest(t, server, http.MethodGet, "/api/v2/sessions/"+found.ID+"/blackboard/snapshot", token, "", "")
	if result.status != http.StatusOK {
		t.Fatalf("pinned live Session snapshot status = %d body %s", result.status, result.body)
	}

	if _, err := server.sessions.UpdateContinuationStatus(continuation.ID, session.RuntimeStatusCompleted); err != nil {
		t.Fatal(err)
	}
	result = sessionBlackboardRequest(t, server, http.MethodGet, "/api/v2/sessions/"+found.ID+"/blackboard/snapshot", token, "", "")
	if result.status != http.StatusOK {
		t.Fatalf("terminal Session snapshot status = %d body %s", result.status, result.body)
	}
	unpinned, err := server.sessions.CreateContinuation(found.ID, "profile", "codex", session.RunnerHost, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	unpinnedToken, _, err := server.projectInterfaceGrants.IssueSession(t.Context(), projectinterface.IssueSessionGrantRequest{
		SessionID: found.ID, ContinuationID: unpinned.ID, RuntimeConfigVersionID: unpinned.RuntimeConfigID,
		RuntimeProfileID: unpinned.RuntimeProfileID, RuntimePluginID: unpinned.RuntimeProvider,
		Runner: string(unpinned.Runner), Access: projectinterface.GrantAccessReadOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	result = sessionBlackboardRequest(t, server, http.MethodGet, "/api/v2/sessions/"+found.ID+"/blackboard/snapshot", unpinnedToken, "", "")
	if result.status != http.StatusForbidden {
		t.Fatalf("unpinned Session snapshot status = %d body %s", result.status, result.body)
	}
}

func TestSessionBlackboardV2HistoryStaysNonConditional(t *testing.T) {
	root := t.TempDir()
	server, err := NewServer(Config{Version: "test", DBPath: filepath.Join(root, "test.db"), SessionRoot: filepath.Join(root, "sessions"), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	found, err := server.sessions.Create(session.CreateRequest{Input: "inspect", BlackboardMode: session.BlackboardModeWorkingGraph})
	if err != nil {
		t.Fatal(err)
	}
	continuation, err := server.sessions.CreateContinuation(found.ID, "profile", "codex", session.RunnerHost, map[string]any{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := server.blackboardV2.BindSessionContinuation(t.Context(), found.ID, continuation.ID); err != nil {
		t.Fatal(err)
	}
	stamp := "2026-01-01T00:00:00Z"
	recordJSON := `{"status":"active","kind":"host","name":"Session host","scope_status":"in_scope"}`
	if _, err := server.db.Exec(`INSERT OR IGNORE INTO blackboard_v2_session_state(session_id,revision) VALUES (?,0)`, found.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`UPDATE blackboard_v2_session_state SET revision=1 WHERE session_id=?`, found.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`INSERT INTO blackboard_v2_session_records(session_id,key,type,version,record_json,created_at,updated_at)
		VALUES (?,?,?,?,?,?,?)`, found.ID, "entity:session", "entity", 1, recordJSON, stamp, stamp); err != nil {
		t.Fatal(err)
	}
	if _, err := server.db.Exec(`INSERT INTO blackboard_v2_session_record_history(session_id,key,version,type,record_json,recorded_at)
		VALUES (?,?,?,?,?,?)`, found.ID, "entity:session", 1, "entity", recordJSON, stamp); err != nil {
		t.Fatal(err)
	}
	token, _, err := server.projectInterfaceGrants.IssueSession(t.Context(), projectinterface.IssueSessionGrantRequest{
		SessionID: found.ID, ContinuationID: continuation.ID, RuntimeConfigVersionID: continuation.RuntimeConfigID,
		RuntimeProfileID: continuation.RuntimeProfileID, RuntimePluginID: continuation.RuntimeProvider,
		Runner: string(continuation.Runner), Access: projectinterface.GrantAccessReadOnly,
	})
	if err != nil {
		t.Fatal(err)
	}
	base := "/api/v2/sessions/" + found.ID + "/blackboard"
	snapshot := sessionBlackboardRequest(t, server, http.MethodGet, base+"/snapshot", token, "", "")
	if snapshot.status != http.StatusOK {
		t.Fatalf("Session snapshot status = %d body %s", snapshot.status, snapshot.body)
	}
	var snapshotBody blackboardv2.RuntimeSnapshot
	if err := json.Unmarshal(snapshot.body, &snapshotBody); err != nil {
		t.Fatalf("decode Session snapshot: %v", err)
	}
	if snapshotBody.Schema != "runtime-blackboard/v2" || snapshotBody.Revision != 1 || snapshotBody.Knowledge.Entities["entity:session"].Name != "Session host" {
		t.Fatalf("Session snapshot = %#v", snapshotBody)
	}
	etag := snapshot.header.Get("ETag")
	if etag != `"1"` || snapshot.header.Get("Cache-Control") != "private, no-cache" {
		t.Fatalf("Session snapshot validators = ETag %q Cache-Control %q", etag, snapshot.header.Get("Cache-Control"))
	}
	snapshotNotModified := sessionBlackboardRequest(t, server, http.MethodGet, base+"/snapshot", token, "", "", map[string]string{"If-None-Match": etag})
	if snapshotNotModified.status != http.StatusNotModified || len(snapshotNotModified.body) != 0 {
		t.Fatalf("Session snapshot conditional = %d %q", snapshotNotModified.status, snapshotNotModified.body)
	}

	detail := sessionBlackboardRequest(t, server, http.MethodGet, base+"/records/entity:session", token, "", "")
	if detail.status != http.StatusOK {
		t.Fatalf("Session detail status = %d body %s", detail.status, detail.body)
	}
	var detailBody blackboardv2.CurrentDetail
	if err := json.Unmarshal(detail.body, &detailBody); err != nil {
		t.Fatalf("decode Session detail: %v", err)
	}
	if detailBody.Schema != "blackboard-record/v2" || detailBody.Revision != 1 || detailBody.Key != "entity:session" || detailBody.Type != "entity" || detailBody.Version != 1 || detailBody.Record.Name != "Session host" {
		t.Fatalf("Session detail = %#v", detailBody)
	}
	health := sessionBlackboardRequest(t, server, http.MethodGet, base+"/health", token, "", "")
	if health.status != http.StatusOK {
		t.Fatalf("Session health status = %d body %s", health.status, health.body)
	}
	var healthBody blackboardv2.SemanticHealth
	if err := json.Unmarshal(health.body, &healthBody); err != nil {
		t.Fatalf("decode Session health: %v", err)
	}
	if healthBody.Schema != "blackboard-health/v2" || healthBody.Revision != 1 || healthBody.Status == "" || !healthBody.Attention.Complete {
		t.Fatalf("Session health = %#v", healthBody)
	}

	path := base + "/records/entity:session/history"
	result := sessionBlackboardRequest(t, server, http.MethodGet, path, token, "", "")
	if result.status != http.StatusOK {
		t.Fatalf("Session history status = %d body %s", result.status, result.body)
	}
	if result.header.Get("ETag") != "" || result.header.Get("Cache-Control") != "no-store" {
		t.Fatalf("Session history must stay non-conditional and uncached, got ETag %q Cache-Control %q", result.header.Get("ETag"), result.header.Get("Cache-Control"))
	}
	var history blackboardv2.SemanticHistory
	if err := json.Unmarshal(result.body, &history); err != nil {
		t.Fatalf("decode Session history: %v", err)
	}
	if history.Schema != "semantic-history/v2" || history.Revision != 1 || history.Key != "entity:session" || len(history.Items) != 1 {
		t.Fatalf("Session history = %#v", history)
	}
	item := history.Items[0]
	if item.Kind != "record" || item.Key != "entity:session" || item.Type != "entity" || item.Version != 1 || item.Record == nil || item.Record.Name != "Session host" {
		t.Fatalf("Session history item = %#v", item)
	}
	conditional := sessionBlackboardRequest(t, server, http.MethodGet, path, token, "", "", map[string]string{"If-None-Match": `"1"`})
	if conditional.status != http.StatusOK {
		t.Fatalf("Session history If-None-Match must not produce 304, got %d %s", conditional.status, conditional.body)
	}
}
