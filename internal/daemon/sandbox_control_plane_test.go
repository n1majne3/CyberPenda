package daemon

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSandboxControlPlaneServesOnlyBlackboardV2OverUnixSocket(t *testing.T) {
	server, err := NewServer(Config{DBPath: ":memory:", RuntimeRoot: t.TempDir(), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	dir := filepath.Join(os.TempDir(), fmt.Sprintf("cyberpenda-controlplane-test-%d", os.Getpid()))
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	socketPath := filepath.Join(dir, "control-plane.sock")
	if err := server.startSandboxControlPlane("task", "task-test", socketPath); err != nil {
		t.Fatal(err)
	}
	defer server.closeSandboxControlPlane("task", "task-test")

	dialer := &net.Dialer{}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
		return dialer.DialContext(ctx, "unix", socketPath)
	}}, Timeout: 2 * time.Second}
	for path, wantForbidden := range map[string]bool{
		"/api/projects":                       true,
		"/api/v2/projects/project-1/fgs":      false,
		"/api/v2/sessions/session-1/fgs":      false,
		"/api/v2/projects/project-1/assets":   false,
		"/api/v2/projects/project-1/findings": false,
	} {
		response, err := client.Get("http://control-plane" + path)
		if err != nil {
			t.Fatalf("GET %s: %v", path, err)
		}
		response.Body.Close()
		if wantForbidden && response.StatusCode != http.StatusForbidden {
			t.Fatalf("GET %s status = %d, want 403", path, response.StatusCode)
		}
		if !wantForbidden && response.StatusCode == http.StatusForbidden {
			t.Fatalf("GET %s was blocked by the sandbox control-plane filter", path)
		}
	}
}
