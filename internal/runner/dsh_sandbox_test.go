package runner_test

import (
	"strings"
	"testing"

	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
)

func TestBuildSandboxCommandKeepsDSHHomeAndHomeTaskLocal(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatal(err)
	}
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderDSH, Image: "sandbox:test", RuntimeCommand: []string{"dsh", "--profile", "acp"},
	})
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(command.Args, " ")
	for _, required := range []string{"-e DSH_HOME=/task/runtime-home/dsh", "-e HOME=/task/runtime-home/dsh"} {
		if !strings.Contains(argv, required) {
			t.Fatalf("sandbox argv missing %q: %v", required, command.Args)
		}
	}
}

func TestBuildSandboxCommandProjectsNonSecretCredentialNameMetadata(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh-metadata", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatal(err)
	}
	command, err := runner.BuildSandboxCommand(runner.SandboxCommandRequest{
		Layout: layout, Provider: runtimeprofile.ProviderDSH, Image: "sandbox:test", RuntimeCommand: []string{"dsh", "--profile", "acp"},
		NonSecretEnv: map[string]string{"CYBERPENDA_CREDENTIAL_ENV_NAMES": "MIMO,OPENAI_API_KEY"},
	})
	if err != nil {
		t.Fatal(err)
	}
	argv := strings.Join(command.Args, " ")
	if !strings.Contains(argv, "-e CYBERPENDA_CREDENTIAL_ENV_NAMES=MIMO,OPENAI_API_KEY") {
		t.Fatalf("sandbox argv missing credential metadata: %v", command.Args)
	}
	if _, ok := command.Env["CYBERPENDA_CREDENTIAL_ENV_NAMES"]; ok {
		t.Fatal("non-secret metadata must be inline argv, not docker client env")
	}
}
