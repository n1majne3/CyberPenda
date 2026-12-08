package daemon_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"pentest/internal/daemon"
	"pentest/internal/dshsession"
	"pentest/internal/runtimeprofile"
)

func TestDSHTaskDetailDiscoversPersistedNativeSession(t *testing.T) {
	runtimeRoot := t.TempDir()
	server := newDaemonWithConfig(t, daemon.Config{
		Version:              "test-version",
		DBPath:               filepath.Join(t.TempDir(), "pentest.db"),
		RuntimeRoot:          runtimeRoot,
		DisableBuiltinSkills: true,
	})
	projectID := createProject(t, server, `{"name":"Acme","scope":{"domains":["example.com"]}}`)
	binary := filepath.Join(t.TempDir(), "dsh-test")
	if err := os.WriteFile(binary, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatalf("write provider binary: %v", err)
	}
	profileID := createLocalRuntimeProfile(t, server, "DSH Test", runtimeprofile.ProviderDSH, runtimeprofile.Fields{
		BinaryPath: binary,
		Model:      "DeepSeek-V4-Pro",
	})
	taskID := createTask(t, server, projectID, `{
		"type":"pentest","goal":"enumerate example.com",
		"runtime_profile_id":`+quoteJSON(profileID)+`,
		"runner":"host",
		"run_controls":{"host_activated":true}
	}`)
	waitForTaskStatus(t, server, projectID, taskID, "completed")

	workdirKey := dshsession.ProjectKey(filepath.Join(runtimeRoot, taskID, "workdir"))
	sessionPath := filepath.Join(runtimeRoot, taskID, "runtime-home", "dsh", workdirKey, "session-dsh-file", "session.v4.jsonl.zstd")
	if err := os.MkdirAll(filepath.Dir(sessionPath), 0o700); err != nil {
		t.Fatalf("mkdir session path: %v", err)
	}
	if err := os.WriteFile(sessionPath, []byte("session"), 0o600); err != nil {
		t.Fatalf("write session file: %v", err)
	}

	resp := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/tasks/"+taskID, nil)
	server.ServeHTTP(resp, req)
	if resp.Code != http.StatusOK {
		t.Fatalf("expected get task status 200, got %d with body %s", resp.Code, resp.Body.String())
	}
	var found struct {
		RuntimeControls struct {
			NativeResumeAvailable bool `json:"native_resume_available"`
			NativeSessionCaptured bool `json:"native_session_captured"`
		} `json:"runtime_controls"`
		LatestContinuation *struct {
			NativeSessionID   string `json:"native_session_id"`
			NativeSessionPath string `json:"native_session_path"`
		} `json:"latest_continuation"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&found); err != nil {
		t.Fatalf("decode task detail: %v", err)
	}
	if !found.RuntimeControls.NativeResumeAvailable || !found.RuntimeControls.NativeSessionCaptured {
		t.Fatalf("expected persisted DSH session to enable native resume, got %#v", found.RuntimeControls)
	}
	if found.LatestContinuation == nil || found.LatestContinuation.NativeSessionID != "session-dsh-file" {
		t.Fatalf("expected latest continuation to capture DSH session, got %#v", found.LatestContinuation)
	}
	if found.LatestContinuation.NativeSessionPath != sessionPath {
		t.Fatalf("expected DSH session path %q, got %#v", sessionPath, found.LatestContinuation)
	}
}
