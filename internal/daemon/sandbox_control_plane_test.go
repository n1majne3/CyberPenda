package daemon

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"pentest/internal/controlplane"
)

func TestSandboxControlPlaneServesOnlyContinuationInterfaceOverUnixSocket(t *testing.T) {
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
	lease, err := server.startSandboxControlPlane("task", "task-test", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	defer lease.Release()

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

func TestSandboxControlPlaneLeaseKeepsReplacementListenerAlive(t *testing.T) {
	server, err := NewServer(Config{DBPath: ":memory:", RuntimeRoot: t.TempDir(), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	socketPath := filepath.Join(server.sandboxControlPlaneRoot, "task-test", "control-plane.sock")
	first, err := server.startSandboxControlPlane("task", "task-test", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	second, err := server.startSandboxControlPlane("task", "task-test", socketPath)
	if err != nil {
		t.Fatal(err)
	}
	first.Release()
	conn, err := net.DialTimeout("unix", socketPath, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("replacement control-plane socket closed with old Runtime lease: %v", err)
	}
	_ = conn.Close()
	second.Release()
	if _, err := os.Stat(socketPath); !os.IsNotExist(err) {
		t.Fatalf("control-plane socket remains after final release: %v", err)
	}
}

func TestSandboxControlPlaneRootIsPrivateAndRemovedOnClose(t *testing.T) {
	server, err := NewServer(Config{DBPath: ":memory:", RuntimeRoot: t.TempDir(), DisableBuiltinSkills: true})
	if err != nil {
		t.Fatal(err)
	}
	root := server.sandboxControlPlaneRoot
	info, err := os.Stat(root)
	if err != nil {
		t.Fatalf("stat control-plane root: %v", err)
	}
	if info.Mode().Perm() != 0o700 {
		t.Fatalf("control-plane root mode = %o, want 700", info.Mode().Perm())
	}
	if err := server.Close(); err != nil {
		t.Fatalf("close server: %v", err)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("control-plane root remains after server close: %v", err)
	}
}

func TestSandboxControlPlaneSocketStaysShortWithLongTaskVolumeRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix socket path length is Linux-specific")
	}
	volumeRoot := filepath.Join(t.TempDir(), strings.Repeat("long-volume-root-", 8))
	server, err := NewServer(Config{
		DBPath: ":memory:", RuntimeRoot: filepath.Join(volumeRoot, "runs"),
		TaskVolume: "cyberpenda-data", TaskVolumeRoot: volumeRoot,
		DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	socketPath := controlplane.HostSocketPath(server.sandboxControlPlaneRoot, "task", "task-long-volume")
	if len(socketPath) > 100 {
		t.Fatalf("control-plane socket path length = %d, want below Linux limit: %q", len(socketPath), socketPath)
	}
	lease, err := server.startSandboxControlPlane("task", "task-long-volume", socketPath)
	if err != nil {
		t.Fatalf("start control plane with long task volume root: %v", err)
	}
	defer lease.Release()
	conn, err := net.DialTimeout("unix", socketPath, 200*time.Millisecond)
	if err != nil {
		t.Fatalf("dial control plane through short socket path: %v", err)
	}
	_ = conn.Close()
}

func TestSandboxControlPlaneRelaunchesWithSymlinkedTaskVolumeRoot(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinked Unix control-plane paths are Linux-specific")
	}
	realVolumeRoot := filepath.Join(t.TempDir(), "real-volume")
	if err := os.MkdirAll(realVolumeRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	linkedVolumeRoot := filepath.Join(t.TempDir(), "linked-volume")
	if err := os.Symlink(realVolumeRoot, linkedVolumeRoot); err != nil {
		t.Fatal(err)
	}
	server, err := NewServer(Config{
		DBPath: ":memory:", RuntimeRoot: filepath.Join(linkedVolumeRoot, "runs"),
		TaskVolume: "cyberpenda-data", TaskVolumeRoot: linkedVolumeRoot,
		DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	socketPath := controlplane.HostSocketPath(server.sandboxControlPlaneRoot, "task", "task-relaunch")
	first, err := server.startSandboxControlPlane("task", "task-relaunch", socketPath)
	if err != nil {
		t.Fatalf("first control-plane launch: %v", err)
	}
	first.Release()
	second, err := server.startSandboxControlPlane("task", "task-relaunch", socketPath)
	if err != nil {
		t.Fatalf("second control-plane launch with symlinked task volume root: %v", err)
	}
	second.Release()
}
