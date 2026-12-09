package session

import (
	"errors"
	"path/filepath"
	"testing"

	"pentest/internal/store"
)

func newNoProgressSessionService(t *testing.T) *Service {
	t.Helper()
	root := t.TempDir()
	db, err := store.Open(filepath.Join(root, "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return NewService(db, filepath.Join(root, "sessions"))
}

func TestNoProgressRecoveryRunControlRoundTripAndValidation(t *testing.T) {
	service := newNoProgressSessionService(t)
	created, err := service.Create(CreateRequest{Input: "inspect", RunControls: RunControls{NoProgressRecoverySeconds: 180}})
	if err != nil {
		t.Fatalf("create opt-in Session: %v", err)
	}
	reloaded, err := service.Get(created.ID)
	if err != nil {
		t.Fatalf("reload Session: %v", err)
	}
	if reloaded.RunControls.NoProgressRecoverySeconds != 180 {
		t.Fatalf("no-progress seconds = %d, want 180", reloaded.RunControls.NoProgressRecoverySeconds)
	}
	if _, err := service.Create(CreateRequest{Input: "invalid", RunControls: RunControls{NoProgressRecoverySeconds: -1}}); !errors.Is(err, ErrInvalidRunControls) {
		t.Fatalf("negative validation error = %v, want ErrInvalidRunControls", err)
	}
	if _, err := service.Create(CreateRequest{Input: "overflow", RunControls: RunControls{NoProgressRecoverySeconds: int(^uint(0) >> 1)}}); !errors.Is(err, ErrInvalidRunControls) {
		t.Fatalf("overflow validation error = %v, want ErrInvalidRunControls", err)
	}
}

func TestListOpenNoProgressRecoverySessionsFiltersOptInAndLifecycle(t *testing.T) {
	service := newNoProgressSessionService(t)
	opted, err := service.Create(CreateRequest{Input: "opted", RunControls: RunControls{NoProgressRecoverySeconds: 60}})
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := service.Create(CreateRequest{Input: "disabled"})
	if err != nil {
		t.Fatal(err)
	}
	archived, err := service.Create(CreateRequest{Input: "archived", RunControls: RunControls{NoProgressRecoverySeconds: 60}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := service.Archive(archived.ID); err != nil {
		t.Fatalf("archive Session: %v", err)
	}
	found, err := service.ListOpenNoProgressRecoverySessions()
	if err != nil {
		t.Fatalf("list opt-in Sessions: %v", err)
	}
	if len(found) != 1 || found[0].ID != opted.ID {
		t.Fatalf("opt-in Sessions = %#v, want only %s", found, opted.ID)
	}
	for _, item := range found {
		if item.ID == disabled.ID || item.ID == archived.ID {
			t.Fatalf("filter leaked Session %s", item.ID)
		}
	}
}

func TestSandboxRunControlsRoundTrip(t *testing.T) {
	service := newNoProgressSessionService(t)
	created, err := service.Create(CreateRequest{Input: "inspect", RunControls: RunControls{
		ContainerCLI: "podman", SandboxNetwork: "target_net", SandboxVPNTun: true,
	}})
	if err != nil {
		t.Fatalf("create Session: %v", err)
	}
	reloaded, err := service.Get(created.ID)
	if err != nil {
		t.Fatalf("reload Session: %v", err)
	}
	controls := reloaded.RunControls
	if controls.ContainerCLI != "podman" || controls.SandboxNetwork != "target_net" || !controls.SandboxVPNTun {
		t.Fatalf("sandbox Run Controls = %#v", controls)
	}
}
