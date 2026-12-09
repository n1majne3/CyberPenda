package runner_test

import (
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

func TestBuildSandboxCommandMountsControlPlaneSocket(t *testing.T) {
	root := t.TempDir()
	layout, err := runner.PrepareTaskLayout(root, "task-control-plane", runtimeprofile.ProviderPi)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderPi, Image: "pentest-kali:local",
		RuntimeCommand: []string{"pi", "goal"}, ControlPlaneSocketHostPath: "/tmp/cyberpenda-controlplane/task-test.sock",
	})
	if err != nil {
		t.Fatalf("build command: %v", err)
	}
	want := "type=bind,src=/tmp/cyberpenda-controlplane/task-test.sock,dst=/task/control-plane.sock"
	for i, arg := range command.Args {
		if arg == "--mount" && i+1 < len(command.Args) && command.Args[i+1] == want {
			return
		}
	}
	t.Fatalf("expected control-plane socket mount %q in args: %#v", want, command.Args)
}
