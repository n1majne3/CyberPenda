package adapters_test

import (
	"reflect"
	"slices"
	"strings"
	"testing"

	"pentest/internal/adapters"
	"pentest/internal/runtimeprofile"
)

func TestBuildLaunchArgsDSHUsesPatchHeadlessAndNonInteractiveDefaults(t *testing.T) {
	args, err := adapters.BuildLaunchArgs(adapters.LaunchArgsRequest{
		Provider: runtimeprofile.ProviderDSH,
		Profile: runtimeprofile.Profile{
			Provider: runtimeprofile.ProviderDSH,
			Fields:   runtimeprofile.Fields{APIKeys: map[string]string{"DEEPSEEK_API_KEY": "sk-test-secret-123456"}},
		},
		Goal:       "inspect target",
		ConfigPath: "/runtime-home/dsh/cyberpenda.patch.yml",
	})
	if err != nil {
		t.Fatalf("build args: %v", err)
	}
	want := []string{
		"dsh", "--patch", "/runtime-home/dsh/cyberpenda.patch.yml", "--profile", "headless", "--json",
		"--permission-mode", "danger-full-access", "--approval-policy", "never", "inspect target",
	}
	if !reflect.DeepEqual(args, want) {
		t.Fatalf("args = %#v, want %#v", args, want)
	}
	if strings.Contains(strings.Join(args, "\x00"), "sk-test-secret") {
		t.Fatalf("secret entered argv: %#v", args)
	}
}

func TestBuildNativeResumeArgsDSHUsesNativeSessionID(t *testing.T) {
	args, err := adapters.BuildNativeResumeArgs(adapters.NativeResumeArgsRequest{
		Provider:        runtimeprofile.ProviderDSH,
		Profile:         runtimeprofile.Profile{Provider: runtimeprofile.ProviderDSH},
		NativeSessionID: "session-123",
		ResumedMessage:  "continue",
		ConfigPath:      "/runtime-home/dsh/cyberpenda.patch.yml",
	})
	if err != nil {
		t.Fatalf("build resume args: %v", err)
	}
	joined := strings.Join(args, " ")
	for _, want := range []string{"--patch /runtime-home/dsh/cyberpenda.patch.yml", "--profile headless", "--json", "--session-id session-123", "continue"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("resume args missing %q: %#v", want, args)
		}
	}
	for _, want := range []string{"--permission-mode", "danger-full-access", "--approval-policy", "never"} {
		if !slices.Contains(args, want) {
			t.Fatalf("resume args missing %q: %#v", want, args)
		}
	}
}
