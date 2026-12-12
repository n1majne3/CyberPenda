//go:build !windows

package fgs_test

import (
	"os"
	"path/filepath"
	"pentest/internal/fgs"
	"syscall"
	"testing"
)

func TestEmitPublishesDaemonReadableIntentUnderRestrictiveUmask(t *testing.T) {
	_, c := fixture(t)
	previous := syscall.Umask(0o077)
	defer syscall.Umask(previous)
	update, err := fgs.Emit(t.Context(), c, "continuation-1", []fgs.Operation{{Op: "goal.create", Key: "goal:access", Title: "Access", SuccessCriteria: "ok"}})
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(c.Workdir, "graph", "outbox", "continuation-1", update.ID+".json"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o644 {
		t.Fatalf("intent mode = %o, want 644", info.Mode().Perm())
	}
}
