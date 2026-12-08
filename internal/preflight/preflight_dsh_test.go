package preflight_test

import (
	"context"
	goruntime "runtime"
	"strings"
	"testing"

	"pentest/internal/preflight"
	"pentest/internal/runtimeprofile"
)

func dshPreflightTestCommand() string {
	if goruntime.GOOS == "windows" {
		return `C:\dsh-test-tools\tool-server.exe`
	}
	return "/usr/local/bin/tool-server"
}

func TestDSHPreflightValidatesProjectedConfiguration(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "dsh", runtimeprofile.ProviderDSH, runtimeprofile.Fields{
		MCPServers: []runtimeprofile.MCPServer{{Name: "tools", Command: "tool-server"}},
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	result := svc.preflight.Run(context.Background(), preflight.Request{RuntimeProfileID: profile.ID, ProjectID: "p1"})
	if result.Pass {
		t.Fatalf("expected relative MCP command to fail preflight: %#v", result.Checks)
	}
	if !checkFailed(result, "dsh_configuration") || !strings.Contains(checkDetail(result, "dsh_configuration"), "absolute command path") {
		t.Fatalf("dsh_configuration = %#v", result.Checks)
	}
}

func TestDSHPreflightRejectsJavaScriptPatchExpressions(t *testing.T) {
	profile := runtimeprofile.Profile{Provider: runtimeprofile.ProviderDSH, Fields: runtimeprofile.Fields{
		CustomConfigFile: "- id: experimental\n  config:\n    value: !!js process.env.X\n",
	}}
	result := preflight.NewService(nil, nil).Run(context.Background(), preflight.Request{Profile: &profile})
	if result.Pass {
		t.Fatalf("expected !!js patch to fail preflight: %#v", result.Checks)
	}
	if !checkFailed(result, "dsh_configuration") || !strings.Contains(checkDetail(result, "dsh_configuration"), "!!js") {
		t.Fatalf("dsh_configuration = %#v", result.Checks)
	}
}

func TestDSHPreflightPassesValidProjectedConfiguration(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "dsh-valid", runtimeprofile.ProviderDSH, runtimeprofile.Fields{
		MCPServers:       []runtimeprofile.MCPServer{{Name: "tools", Command: dshPreflightTestCommand()}},
		CustomConfigFile: "- id: approval\n  config:\n    policy: ask\n",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	result := svc.preflight.Run(context.Background(), preflight.Request{RuntimeProfileID: profile.ID, ProjectID: "p1"})
	if !checkPassed(result, "dsh_configuration") {
		t.Fatalf("dsh_configuration = %#v", result.Checks)
	}
}

func TestPreflightDSHRejectsCustomCLIArguments(t *testing.T) {
	profile := runtimeprofile.Profile{Provider: runtimeprofile.ProviderDSH, Fields: runtimeprofile.Fields{CustomArgs: []string{"--verbose"}}}
	result := preflight.NewService(nil, nil).Run(context.Background(), preflight.Request{Profile: &profile})
	for _, check := range result.Checks {
		if check.Name == "custom_args" {
			if check.Status != preflight.CheckFail || !strings.Contains(check.Detail, "accepts no custom CLI arguments") {
				t.Fatalf("custom args check = %#v", check)
			}
			return
		}
	}
	t.Fatal("missing custom args check")
}
