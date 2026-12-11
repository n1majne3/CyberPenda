package daemon

import (
	"net/http"
	"path/filepath"
	"testing"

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
