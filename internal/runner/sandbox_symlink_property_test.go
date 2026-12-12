package runner_test

import (
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"testing/quick"

	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
)

func TestSandboxCommandRejectsWorkspaceSymlinkAtAnyDepthProperty(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix symlink attack shape")
	}
	property := func(depthInput, positionInput, outsideInput uint) bool {
		root := t.TempDir()
		layout, err := runner.PrepareTaskLayout(root, "task-workdir-symlink", runtimeprofile.ProviderPi)
		if err != nil {
			t.Fatal(err)
		}
		depth := 1 + int(depthInput%3)
		components := []string{"workdir"}
		for index := range depth {
			components = append(components, string(rune('a'+index)))
		}
		workdir := filepath.Join(append([]string{layout.TaskRoot}, components...)...)
		if err := os.MkdirAll(workdir, 0o700); err != nil {
			t.Fatal(err)
		}
		layout.Workdir = workdir
		plain, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
			Layout: layout, Provider: runtimeprofile.ProviderPi, RuntimeCommand: []string{"pi", "goal"},
		})
		if err != nil || len(plain.Args) == 0 {
			t.Fatalf("plain workspace did not build: %#v %v", plain.Args, err)
		}
		position := int(positionInput % uint(len(components)))
		linkPath := filepath.Join(append([]string{layout.TaskRoot}, components[:position+1]...)...)
		outside := filepath.Join(t.TempDir(), strings.Repeat("outside", 1+int(outsideInput%2)))
		if err := os.MkdirAll(outside, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.RemoveAll(linkPath); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, linkPath); err != nil {
			t.Fatal(err)
		}
		_, err = runner.BuildSandboxCommand(runner.SandboxCommandRequest{
			Layout: layout, Provider: runtimeprofile.ProviderPi, RuntimeCommand: []string{"pi", "goal"},
		})
		return err != nil && strings.Contains(err.Error(), "symbolic link")
	}
	if err := quick.Check(property, &quick.Config{MaxCount: 60, Rand: rand.New(rand.NewSource(5))}); err != nil {
		t.Fatal(err)
	}
}
