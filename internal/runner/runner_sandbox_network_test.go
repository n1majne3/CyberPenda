package runner_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
)

func TestBuildSandboxCommandUsesCustomDockerNetwork(t *testing.T) {
	root := t.TempDir()
	layout, err := runner.PrepareTaskLayout(root, "task-custom-net", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderPi, Image: "pentest-kali:local",
		RuntimeCommand: []string{"pi", "goal"}, NetworkMode: "vulncastle_eval_dmz",
	})
	if err != nil {
		t.Fatalf("build command: %v", err)
	}
	for i, arg := range command.Args {
		if arg == "--network" && i+1 < len(command.Args) && command.Args[i+1] == "vulncastle_eval_dmz" {
			t.Fatalf("custom target network must not replace default model egress: %#v", command.Args)
		}
	}
	if len(command.PostCreateNetworks) != 1 || command.PostCreateNetworks[0] != "vulncastle_eval_dmz" {
		t.Fatalf("expected custom target network after create, got %#v", command.PostCreateNetworks)
	}
}

func TestBuildSandboxCommandMountsControlPlaneDirectoryThroughTaskVolume(t *testing.T) {
	root := t.TempDir()
	layout, err := runner.PrepareTaskLayout(root, "task-control-plane", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	controlDir := filepath.Join(root, "cyberpenda-controlplane-test", "task-abc")
	if err := os.MkdirAll(controlDir, 0o700); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(controlDir, "control-plane.sock")
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderPi, Image: "pentest-kali:local",
		RuntimeCommand: []string{"pi", "goal"}, TaskVolume: "cyberpenda-data", TaskVolumeRoot: root,
		ControlPlaneSocketHostPath: socketPath,
	})
	if err != nil {
		t.Fatalf("build command: %v", err)
	}
	want := "type=volume,src=cyberpenda-data,dst=/task/controlplane,volume-subpath=" + filepath.ToSlash(filepath.Join("cyberpenda-controlplane-test", "task-abc")) + ",readonly"
	for i, arg := range command.Args {
		if arg == "--mount" && i+1 < len(command.Args) && command.Args[i+1] == want {
			return
		}
	}
	t.Fatalf("expected control-plane volume mount %q in args: %#v", want, command.Args)
}

func TestBuildSandboxCommandMountsControlPlaneDirectoryReadOnlyOnNativeHost(t *testing.T) {
	root := t.TempDir()
	layout, err := runner.PrepareTaskLayout(root, "task-control-plane", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	controlDir := filepath.Join(t.TempDir(), "task-abc")
	if err := os.MkdirAll(controlDir, 0o700); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(controlDir, "control-plane.sock")
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderPi, Image: "pentest-kali:local",
		RuntimeCommand: []string{"pi", "goal"}, ControlPlaneSocketHostPath: socketPath,
	})
	if err != nil {
		t.Fatalf("build command: %v", err)
	}
	want := "type=bind,src=" + controlDir + ",dst=/task/controlplane,readonly"
	for i, arg := range command.Args {
		if arg == "--mount" && i+1 < len(command.Args) && command.Args[i+1] == want {
			return
		}
	}
	t.Fatalf("expected read-only control-plane bind mount %q in args: %#v", want, command.Args)
}

func TestBuildSandboxCommandMountsResolvedControlPlaneVolumeDirectory(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinked control-plane directories require Unix-style volume paths")
	}
	root := t.TempDir()
	layout, err := runner.PrepareTaskLayout(root, "task-control-plane", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	volumeDir := filepath.Join(root, "cyberpenda-controlplane-test", "task-abc")
	if err := os.MkdirAll(volumeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	shortRoot := t.TempDir()
	linkedDir := filepath.Join(shortRoot, "task-abc")
	if err := os.Symlink(volumeDir, linkedDir); err != nil {
		t.Fatal(err)
	}
	socketPath := filepath.Join(linkedDir, "control-plane.sock")
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderPi, Image: "pentest-kali:local",
		RuntimeCommand: []string{"pi", "goal"}, TaskVolume: "cyberpenda-data", TaskVolumeRoot: root,
		ControlPlaneSocketHostPath: socketPath,
	})
	if err != nil {
		t.Fatalf("build command: %v", err)
	}
	want := "type=volume,src=cyberpenda-data,dst=/task/controlplane,volume-subpath=" + filepath.ToSlash(filepath.Join("cyberpenda-controlplane-test", "task-abc")) + ",readonly"
	for i, arg := range command.Args {
		if arg == "--mount" && i+1 < len(command.Args) && command.Args[i+1] == want {
			return
		}
	}
	t.Fatalf("expected resolved control-plane volume mount %q in args: %#v", want, command.Args)
}

func TestBuildSandboxCommandMountsControlPlaneWhenTaskVolumeRootIsSymlinked(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symlinked control-plane directories require Unix-style volume paths")
	}
	realRoot := filepath.Join(t.TempDir(), "real-volume")
	if err := os.MkdirAll(realRoot, 0o700); err != nil {
		t.Fatal(err)
	}
	linkedRoot := filepath.Join(t.TempDir(), "linked-volume")
	if err := os.Symlink(realRoot, linkedRoot); err != nil {
		t.Fatal(err)
	}
	layout, err := runner.PrepareTaskLayout(filepath.Join(linkedRoot, "runs"), "task-control-plane", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	volumeDir := filepath.Join(realRoot, "cyberpenda-controlplane-test", "task-abc")
	if err := os.MkdirAll(volumeDir, 0o700); err != nil {
		t.Fatal(err)
	}
	linkedDir := filepath.Join(t.TempDir(), "task-abc")
	if err := os.Symlink(volumeDir, linkedDir); err != nil {
		t.Fatal(err)
	}
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderPi, Image: "pentest-kali:local",
		RuntimeCommand: []string{"pi", "goal"}, TaskVolume: "cyberpenda-data", TaskVolumeRoot: linkedRoot,
		ControlPlaneSocketHostPath: filepath.Join(linkedDir, "control-plane.sock"),
	})
	if err != nil {
		t.Fatalf("build command: %v", err)
	}
	want := "type=volume,src=cyberpenda-data,dst=/task/controlplane,volume-subpath=" + filepath.ToSlash(filepath.Join("cyberpenda-controlplane-test", "task-abc")) + ",readonly"
	for i, arg := range command.Args {
		if arg == "--mount" && i+1 < len(command.Args) && command.Args[i+1] == want {
			return
		}
	}
	t.Fatalf("expected symlink-resolved control-plane volume mount %q in args: %#v", want, command.Args)
}

func TestBuildSandboxCommandRejectsWorkspaceSymlinkedOutsideTask(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Unix symlink attack shape")
	}
	root := t.TempDir()
	layout, err := runner.PrepareTaskLayout(root, "task-workdir-symlink", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	outside := t.TempDir()
	if err := os.Remove(layout.Workdir); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, layout.Workdir); err != nil {
		t.Fatal(err)
	}
	_, err = runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderPi, Image: "pentest-kali:local",
		RuntimeCommand: []string{"pi", "goal"},
	})
	if err == nil {
		t.Fatal("expected workspace symlink outside the task to be rejected")
	}
}
