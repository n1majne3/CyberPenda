package daemon

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type sandboxControlPlaneListener struct {
	server *http.Server
	path   string
	done   chan struct{}
}

type blackboardV2OnlyHandler struct {
	next http.Handler
}

func (handler blackboardV2OnlyHandler) ServeHTTP(response http.ResponseWriter, request *http.Request) {
	if !isBlackboardV2HTTPTransport(request) {
		writeError(response, http.StatusForbidden, "sandbox control plane only serves Blackboard v2 API transport")
		return
	}
	handler.next.ServeHTTP(response, request)
}

func sandboxControlPlaneKey(ownerKind, ownerID string) string {
	return strings.TrimSpace(ownerKind) + "\x00" + strings.TrimSpace(ownerID)
}

func (server *Server) startSandboxControlPlane(ownerKind, ownerID, socketPath string) error {
	ownerKind, ownerID, socketPath = strings.TrimSpace(ownerKind), strings.TrimSpace(ownerID), strings.TrimSpace(socketPath)
	if ownerKind == "" || ownerID == "" || socketPath == "" {
		return fmt.Errorf("sandbox control plane owner and socket path are required")
	}
	key := sandboxControlPlaneKey(ownerKind, ownerID)
	server.sandboxControlPlaneMu.Lock()
	if server.sandboxControlPlanes[key] != nil {
		server.sandboxControlPlaneMu.Unlock()
		return nil
	}
	server.sandboxControlPlaneMu.Unlock()

	if err := os.MkdirAll(filepath.Dir(socketPath), 0o700); err != nil {
		return fmt.Errorf("prepare sandbox control plane directory: %w", err)
	}
	if err := os.Remove(socketPath); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("replace stale sandbox control plane socket: %w", err)
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return fmt.Errorf("listen on sandbox control plane socket: %w", err)
	}
	if err := os.Chmod(socketPath, 0o666); err != nil {
		_ = listener.Close()
		_ = os.Remove(socketPath)
		return fmt.Errorf("open sandbox control plane socket to container runtime: %w", err)
	}
	httpServer := &http.Server{Handler: blackboardV2OnlyHandler{next: server}}
	entry := &sandboxControlPlaneListener{server: httpServer, path: socketPath, done: make(chan struct{})}
	go func() {
		defer close(entry.done)
		if err := httpServer.Serve(listener); err != nil && !errors.Is(err, http.ErrServerClosed) {
			server.logger.Printf("sandbox control plane %s failed: %v", socketPath, err)
		}
	}()

	server.sandboxControlPlaneMu.Lock()
	if server.sandboxControlPlanes[key] == nil {
		server.sandboxControlPlanes[key] = entry
	}
	server.sandboxControlPlaneMu.Unlock()
	return nil
}

func (server *Server) closeSandboxControlPlane(ownerKind, ownerID string) {
	key := sandboxControlPlaneKey(ownerKind, ownerID)
	server.sandboxControlPlaneMu.Lock()
	entry := server.sandboxControlPlanes[key]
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
