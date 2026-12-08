package runtime_test

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"pentest/internal/dshsession"
	"pentest/internal/runtime"
)

func TestNativeSessionMetadataFromRuntimeLineReadsDSHCamelCaseSessionID(t *testing.T) {
	line := `{"type":"session","sessionId":"session-123","cwd":"/task/workdir"}`
	metadata := runtime.NativeSessionMetadataFromRuntimeLine(line)
	if metadata.NativeSessionID != "session-123" {
		t.Fatalf("native session id = %q", metadata.NativeSessionID)
	}
}

func TestDiscoverDSHSessionFindsNewestArtifactForWorkdir(t *testing.T) {
	home := t.TempDir()
	workdir := filepath.Join(t.TempDir(), "work dir")
	projectDir := filepath.Join(home, dshsession.ProjectKey(workdir))
	oldDir := filepath.Join(projectDir, "session-old")
	newDir := filepath.Join(projectDir, "session-new")
	for _, dir := range []string{oldDir, newDir} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	oldPath := filepath.Join(oldDir, "session.v4.jsonl.zstd")
	newPath := filepath.Join(newDir, "session.v4.jsonl.zstd")
	if err := os.WriteFile(oldPath, []byte("old"), 0o600); err != nil {
		t.Fatalf("write old: %v", err)
	}
	if err := os.WriteFile(newPath, []byte("new"), 0o600); err != nil {
		t.Fatalf("write new: %v", err)
	}
	oldTime := time.Now().Add(-time.Hour)
	newTime := time.Now()
	if err := os.Chtimes(oldPath, oldTime, oldTime); err != nil {
		t.Fatalf("chtimes old: %v", err)
	}
	if err := os.Chtimes(newPath, newTime, newTime); err != nil {
		t.Fatalf("chtimes new: %v", err)
	}

	metadata, err := runtime.DiscoverDSHSession(home, workdir)
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if metadata.NativeSessionID != "session-new" {
		t.Fatalf("native session id = %q", metadata.NativeSessionID)
	}
	if metadata.NativeSessionPath != newPath {
		t.Fatalf("native session path = %q, want %q", metadata.NativeSessionPath, newPath)
	}
}

func TestDiscoverDSHSessionFindsSandboxWorkdirProjection(t *testing.T) {
	home := t.TempDir()
	projectDir := filepath.Join(home, dshsession.ProjectKey("/task/workdir"))
	sessionDir := filepath.Join(projectDir, "session-sandbox")
	if err := os.MkdirAll(sessionDir, 0o700); err != nil {
		t.Fatal(err)
	}
	artifact := filepath.Join(sessionDir, "session.v4.jsonl.zstd")
	if err := os.WriteFile(artifact, []byte("session"), 0o600); err != nil {
		t.Fatal(err)
	}
	metadata, err := runtime.DiscoverDSHSessionForCWDs(home, filepath.Join(t.TempDir(), "host-workdir"), "/task/workdir")
	if err != nil {
		t.Fatalf("discover: %v", err)
	}
	if metadata.NativeSessionID != "session-sandbox" || metadata.NativeSessionPath != artifact {
		t.Fatalf("metadata = %#v", metadata)
	}
}
