package daemon

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

type sandboxControlPlaneListener struct {
	server *http.Server
	path   string
	done   chan struct{}
	refs   int
}

type sandboxControlPlaneLease struct {
	server *Server
	key    string
	once   sync.Once
}

func (lease *sandboxControlPlaneLease) Release() {
	if lease == nil {
		return
	}
	lease.once.Do(func() {
		lease.server.releaseSandboxControlPlane(lease.key)
	})
}

type continuationInterfaceOnlyHandler struct {
	next http.Handler
}

func (handler continuationInterfaceOnlyHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if !isContinuationInterfaceHTTPTransport(request) {
		writeError(response, http.StatusForbidden, "sandbox control plane only serves Continuation Interface API transport")
		return
	}
	handler.next.ServeHTTP(response, request)
}

func sandboxControlPlaneKey(ownerKind, ownerID string) string {
	return strings.TrimSpace(ownerKind) + "\x00" + strings.TrimSpace(ownerID)
}

func (server *Server) startSandboxControlPlane(ownerKind, ownerID, socketPath string) (*sandboxControlPlaneLease, error) {
	ownerKind, ownerID, socketPath = strings.TrimSpace(ownerKind), strings.TrimSpace(ownerID), strings.TrimSpace(socketPath)
	if ownerKind == "" || ownerID == "" || socketPath == "" {
		return nil, fmt.Errorf("sandbox control plane owner and socket path are required")
	}
	key := sandboxControlPlaneKey(ownerKind, ownerID)
	server.sandboxControlPlaneMu.Lock()
	defer server.sandboxControlPlaneMu.Unlock()
	if entry := server.sandboxControlPlanes[key]; entry != nil {
		entry.refs++
		return &sandboxControlPlaneLease{server: server, key: key}, nil
	}

	socketDir := filepath.Dir(socketPath)
	if server.taskVolume != "" && server.sandboxControlPlaneVolumeRoot != "" {
		ownerDirName := filepath.Base(socketDir)
		if ownerDirName == "." || ownerDirName == string(filepath.Separator) || ownerDirName == ".." {
			return nil, fmt.Errorf("invalid sandbox control plane directory: %q", socketPath)
		}
		volumeDir := filepath.Join(server.sandboxControlPlaneVolumeRoot, ownerDirName)
		if err := os.MkdirAll(volumeDir, 0o700); err != nil {
			return nil, fmt.Errorf("prepare sandbox control plane volume directory: %w", err)
		}
		if err := os.MkdirAll(filepath.Dir(socketDir), 0o700); err != nil {
			return nil, fmt.Errorf("prepare sandbox control plane directory: %w", err)
		}
		if _, err := os.Lstat(socketDir); os.IsNotExist(err) {
			if err := os.Symlink(volumeDir, socketDir); err != nil {
				return nil, fmt.Errorf("link sandbox control plane directory into task volume: %w", err)
			}
		} else if err != nil {
			return nil, fmt.Errorf("inspect sandbox control plane directory: %w", err)
		} else if resolved, err := filepath.EvalSymlinks(socketDir); err != nil || resolved != volumeDir {
			return nil, fmt.Errorf("sandbox control plane directory does not resolve to its task volume directory: %q", socketDir)
		}
	} else if err := os.MkdirAll(socketDir, 0o700); err != nil {
		return nil, fmt.Errorf("prepare sandbox control plane directory: %w", err)
	}
	if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
		return nil, fmt.Errorf("replace stale sandbox control plane socket: %w", err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, fmt.Errorf("listen on sandbox control plane socket: %w", err)
	}
	if err := os.Chmod(socketPath, 0o666); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		return nil, fmt.Errorf("open sandbox control plane socket to container runtime: %w", err)
	}
	httpServer := &http.Server{Handler: continuationInterfaceOnlyHandler{next: server}}
	entry := &sandboxControlPlaneListener{server: httpServer, path: socketPath, done: make(chan struct{}), refs: 1}
	go func() {
		defer close(entry.done)
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			server.logger.Printf("sandbox control plane %s failed: %v", socketPath, err)
		}
	}()
	server.sandboxControlPlanes[key] = entry
	return &sandboxControlPlaneLease{server: server, key: key}, nil
}

func (server *Server) releaseSandboxControlPlane(key string) {
	server.sandboxControlPlaneMu.Lock()
	entry := server.sandboxControlPlanes[key]
	if entry == nil {
		server.sandboxControlPlaneMu.Unlock()
		return
	}
	entry.refs--
	if entry.refs > 0 {
		server.sandboxControlPlaneMu.Unlock()
		return
	}
	delete(server.sandboxControlPlanes, key)
	server.sandboxControlPlaneMu.Unlock()
	closeSandboxControlPlaneListener(entry)
}

func (server *Server) closeAllSandboxControlPlanes() {
	server.sandboxControlPlaneMu.Lock()
	entries := make([]*sandboxControlPlaneListener, 0, len(server.sandboxControlPlanes))
	for key, entry := range server.sandboxControlPlanes {
		entries = append(entries, entry)
		delete(server.sandboxControlPlanes, key)
	}
	server.sandboxControlPlaneMu.Unlock()
	for _, entry := range entries {
		closeSandboxControlPlaneListener(entry)
	}
}

func closeSandboxControlPlaneListener(entry *sandboxControlPlaneListener) {
	if entry == nil {
		return
	}
	_ = entry.server.Close()
	<-entry.done
	_ = os.Remove(entry.path)
}
