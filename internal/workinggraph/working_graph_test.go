package workinggraph_test

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"pentest/internal/owner"
	"pentest/internal/workinggraph"
)

func TestPrepareCreatesOwnerAndContinuationScopedLayout(t *testing.T) {
	workdir := t.TempDir()
	service := workinggraph.NewService()
	projection, err := service.Prepare(context.Background(), workinggraph.OwnerContext{
		Owner: owner.NewTaskContract("task-1", "project-1", workdir), ContinuationID: "continuation-2", Workdir: workdir,
	})
	if err != nil {
		t.Fatal(err)
	}
	if projection.Root != workdir || projection.Outbox != filepath.Join(workdir, "graph", "outbox", "continuation-2") ||
		projection.Receipts != filepath.Join(workdir, "graph", "receipts", "continuation-2") {
		t.Fatalf("projection = %#v", projection)
	}
	for _, path := range []string{
		filepath.Join(workdir, "state.md"), filepath.Join(workdir, "graph", "steps.yaml"), filepath.Join(workdir, "graph", "goals.yaml"),
		filepath.Join(workdir, "graph", "facts"), filepath.Join(workdir, "graph", "data"), projection.Outbox, projection.Receipts,
	} {
		if _, err := os.Stat(path); err != nil {
			t.Fatalf("missing Working Graph path %s: %v", path, err)
		}
	}
}

func TestPrepareRepairsExistingDaemonUnreadableMailboxPermissions(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs do not expose Unix permission bits")
	}
	workdir := t.TempDir()
	request := workinggraph.OwnerContext{
		Owner: owner.NewTaskContract("task-1", "project-1", workdir), ContinuationID: "continuation-2", Workdir: workdir,
	}
	projection, err := workinggraph.NewService().Prepare(context.Background(), request)
	if err != nil {
		t.Fatalf("first prepare: %v", err)
	}
	for _, directory := range []string{filepath.Join(workdir, "graph"), filepath.Dir(projection.Outbox), projection.Outbox, projection.Receipts} {
		if err := os.Chmod(directory, 0o700); err != nil {
			t.Fatalf("downgrade directory %s: %v", directory, err)
		}
	}
	for _, file := range []string{projection.State, projection.Steps, projection.Goals} {
		if err := os.Chmod(file, 0o600); err != nil {
			t.Fatalf("downgrade file %s: %v", file, err)
		}
	}
	if _, err := workinggraph.NewService().Prepare(context.Background(), request); err != nil {
		t.Fatalf("second prepare: %v", err)
	}
	for _, directory := range []string{filepath.Join(workdir, "graph"), filepath.Dir(projection.Outbox), projection.Outbox, projection.Receipts} {
		info, err := os.Stat(directory)
		if err != nil || info.Mode().Perm() != 0o755 {
			t.Fatalf("directory %s mode after repair = %v, %o", directory, err, info.Mode().Perm())
		}
	}
	for _, file := range []string{projection.State, projection.Steps, projection.Goals} {
		info, err := os.Stat(file)
		if err != nil || info.Mode().Perm() != 0o644 {
			t.Fatalf("file %s mode after repair = %v, %o", file, err, info.Mode().Perm())
		}
	}
}

func TestPrepareCreatesDaemonReadableMailboxFiles(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows ACLs do not expose Unix permission bits")
	}
	workdir := t.TempDir()
	projection, err := workinggraph.NewService().Prepare(context.Background(), workinggraph.OwnerContext{
		Owner: owner.NewTaskContract("task-1", "project-1", workdir), ContinuationID: "continuation-2", Workdir: workdir,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{filepath.Join(workdir, "graph"), projection.Outbox, projection.Receipts} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if info.Mode().Perm() != 0o755 {
			t.Fatalf("directory %s mode = %o, want 755 so the daemon can read sandbox output", path, info.Mode().Perm())
		}
	}
	for _, path := range []string{projection.State, projection.Steps, projection.Goals} {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("stat %s: %v", path, err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("file %s mode = %o, want 644 so the daemon can read sandbox output", path, info.Mode().Perm())
		}
	}
}
