package runner_test

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
)

func TestPrepareConfinedTaskLayoutRejectsExecutionExtensionDirectorySymlink(t *testing.T) {
	root := t.TempDir()
	layout, err := runner.PrepareConfinedTaskLayout(root, "task-layout", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	extensions := filepath.Join(layout.ProviderHome, "agent", "extensions")
	if err := os.RemoveAll(extensions); err != nil {
		t.Fatalf("remove extensions: %v", err)
	}
	target := t.TempDir()
	if err := os.Symlink(target, extensions); err != nil {
		t.Fatalf("create extensions symlink: %v", err)
	}
	_, err = runner.PrepareConfinedTaskLayout(root, "task-layout", runtimeprofile.ProviderPi)
	if !errors.Is(err, runner.ErrUnsafeTaskLayout) {
		t.Fatalf("prepare error = %v, want unsafe layout", err)
	}
}
