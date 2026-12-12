package preflight_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/preflight"
	"pentest/internal/runtimeprofile"
)

func TestRunRejectsConflictingCustomArgs(t *testing.T) {
	svc := newTestServices(t)

	profileID := insertLegacyProfile(t, svc.db, "codex-conflict", "codex", `{"model":"gpt-5","custom_args":["--model","other","--strict"]}`)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profileID,
		ProjectID:        "p1",
	})
	if result.Pass {
		t.Fatal("expected preflight to fail for conflicting custom args")
	}
	if !checkFailed(result, "custom_args") {
		t.Fatalf("expected custom_args check to fail, got %#v", result.Checks)
	}
	detail := checkDetail(result, "custom_args")
	if !strings.Contains(detail, "--model") {
		t.Fatalf("detail must name offending argument --model, got %q", detail)
	}
	if !strings.Contains(detail, "model") {
		t.Fatalf("detail must name structured field model, got %q", detail)
	}
}

func TestRunPassesNonConflictingCustomArgs(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex-ok", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		Model:      "gpt-5",
		CustomArgs: []string{"--strict", "--skip-git-repo-check"},
		APIKeys:    map[string]string{"OPENAI_API_KEY": "sk-test"},
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID,
		ProjectID:        "p1",
	})
	if !result.Pass {
		t.Fatalf("expected preflight to pass, got %#v", result.Checks)
	}
	if !checkPassed(result, "custom_args") {
		t.Fatalf("expected custom_args check to pass, got %#v", result.Checks)
	}
}

func TestSandboxPreflightProbesContainerEngineAndVPNTun(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		Model: "gpt-5",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		if args[0] != "info" {
			t.Fatalf("unexpected args %v", args)
		}
		return []byte("Server:\n Name: OrbStack\n Operating System: OrbStack\n"), nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID,
		Runner:           "sandbox",
		ContainerCLI:     "docker",
		SandboxVPNTun:    true,
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	if !checkPassed(result, "container_engine") {
		t.Fatalf("container_engine check missing: %#v", result.Checks)
	}
	if !checkPassed(result, "container_engines") {
		t.Fatalf("container_engines check missing: %#v", result.Checks)
	}
	if !checkPassed(result, "sandbox_vpn_tun") {
		t.Fatalf("sandbox_vpn_tun check missing: %#v", result.Checks)
	}
	if !strings.Contains(checkDetail(result, "container_engine"), "OrbStack") {
		t.Fatalf("detail = %q", checkDetail(result, "container_engine"))
	}
	if !strings.Contains(checkDetail(result, "container_engines"), "docker:") {
		t.Fatalf("availability = %q", checkDetail(result, "container_engines"))
	}
}

func TestSandboxPreflightRejectsRootlessPodmanVPNTun(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		Model: "gpt-5",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("host:\n  security:\n    rootless: true\npodman version\n"), nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID,
		Runner:           "sandbox",
		ContainerCLI:     "podman",
		SandboxVPNTun:    true,
	})
	if result.Pass {
		t.Fatalf("expected fail for rootless VPN TUN, got %#v", result.Checks)
	}
	if !checkFailed(result, "sandbox_vpn_tun") {
		t.Fatalf("expected sandbox_vpn_tun fail: %#v", result.Checks)
	}
}

func TestSandboxPreflightRuntimeRootMustBeWritable(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		Model: "gpt-5",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	root := t.TempDir()
	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID,
		Runner:           "sandbox",
		ContainerCLI:     "docker",
		RuntimeRoot:      root,
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	if !checkPassed(result, "sandbox_runtime_root") {
		t.Fatalf("sandbox_runtime_root missing: %#v", result.Checks)
	}
	if !strings.Contains(checkDetail(result, "sandbox_runtime_root"), "writable") {
		t.Fatalf("detail = %q", checkDetail(result, "sandbox_runtime_root"))
	}

	// A file path cannot be a runtime root directory.
	fileRoot := filepath.Join(root, "not-a-dir")
	if err := os.WriteFile(fileRoot, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	result = svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID,
		Runner:           "sandbox",
		RuntimeRoot:      fileRoot,
	})
	if result.Pass {
		t.Fatal("expected fail when runtime root is a file")
	}
	if !checkFailed(result, "sandbox_runtime_root") {
		t.Fatalf("expected sandbox_runtime_root fail: %#v", result.Checks)
	}
}

func TestSandboxPreflightRejectsVPNTunWithHostProxyOnly(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{
		Model: "gpt-5",
	})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		return []byte("Server:\n Name: OrbStack\n"), nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID,
		Runner:           "sandbox",
		ContainerCLI:     "docker",
		SandboxVPNTun:    true,
		SandboxNetwork:   "host_proxy_only",
	})
	if result.Pass {
		t.Fatal("expected conflict fail")
	}
	if !checkFailed(result, "sandbox_vpn_tun") {
		t.Fatalf("expected sandbox_vpn_tun fail: %#v", result.Checks)
	}
}

func TestSandboxPreflightProbesTaskVolumeMountsAndProviderNetwork(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex-volume", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-5"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	volumeRoot := t.TempDir()
	runtimeRoot := filepath.Join(volumeRoot, "runs")
	var sawVolumeInspect, sawMountProbe, sawNetworkProbe bool
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return []byte("Server:\n Name: Docker\n"), nil
		case "volume":
			if len(args) == 3 && args[1] == "inspect" && args[2] == "cyberpenda-data" {
				sawVolumeInspect = true
				return []byte("[{}]"), nil
			}
		case "image":
			if len(args) == 3 && args[1] == "inspect" && args[2] == "sandbox:test" {
				return []byte("{}"), nil
			}
		case "run":
			joined := strings.Join(args, "\x00")
			if strings.Contains(joined, "dst=/task/controlplane") {
				sawMountProbe = true
				if !strings.Contains(joined, "volume-subpath=runs/.pentest-preflight-task-") || !strings.Contains(joined, "--network\x00none") {
					t.Fatalf("mount probe does not use the real volume subpaths: %#v", args)
				}
				return nil, nil
			}
			if strings.Contains(joined, "curl") {
				sawNetworkProbe = true
				if !strings.Contains(joined, "--add-host=host.docker.internal:host-gateway") || args[len(args)-1] != "https://api.example.test/v1" {
					t.Fatalf("network probe does not use host gateway and provider endpoint: %#v", args)
				}
				return nil, nil
			}
		}
		t.Fatalf("unexpected args %v", args)
		return nil, nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker",
		RuntimeRoot: runtimeRoot, TaskVolume: "cyberpenda-data", TaskVolumeRoot: volumeRoot, SandboxImage: "sandbox:test",
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	if !sawVolumeInspect || !sawMountProbe || !sawNetworkProbe {
		t.Fatalf("missing probes: volume inspect=%v mount=%v network=%v", sawVolumeInspect, sawMountProbe, sawNetworkProbe)
	}
	if !checkPassed(result, "sandbox_task_volume") || !checkPassed(result, "sandbox_provider_network") {
		t.Fatalf("missing probe checks: %#v", result.Checks)
	}
}

func TestSandboxPreflightRejectsRuntimeRootOutsideTaskVolume(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex-volume-outside", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-5"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	root := t.TempDir()
	outside := filepath.Join(root, "outside")
	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker",
		RuntimeRoot: outside, TaskVolume: "cyberpenda-data", TaskVolumeRoot: filepath.Join(root, "volume"), SandboxImage: "sandbox:test",
	})
	if result.Pass || !checkFailed(result, "sandbox_task_volume") {
		t.Fatalf("expected sandbox_task_volume failure, got %#v", result.Checks)
	}
	if detail := checkDetail(result, "sandbox_task_volume"); !strings.Contains(detail, "outside task volume root") {
		t.Fatalf("detail = %q", detail)
	}
}

func TestSandboxPreflightHostProxyOnlyProbeUsesRuntimeFirewallEntrypoint(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex-host-proxy", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-5"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	var sawCreate, sawProbe bool
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return []byte("Server:\n Name: Docker\n"), nil
		case "image":
			if len(args) == 3 && args[1] == "inspect" && args[2] == "sandbox:test" {
				return []byte("{}"), nil
			}
		case "network":
			if len(args) == 3 && args[1] == "inspect" && args[2] == "pentest-host-proxy-only" {
				return nil, errors.New("missing network")
			}
			if len(args) == 5 && args[1] == "create" && args[4] == "pentest-host-proxy-only" {
				sawCreate = true
				return []byte("network-id"), nil
			}
		case "run":
			joined := strings.Join(args, "\x00")
			if strings.Contains(joined, "curl") {
				sawProbe = true
				for _, want := range []string{"--network\x00pentest-host-proxy-only", "--cap-add\x00NET_ADMIN", "--entrypoint\x00/usr/local/bin/pentest-host-proxy-only"} {
					if !strings.Contains(joined, want) {
						t.Fatalf("host-proxy-only probe missing %s: %#v", want, args)
					}
				}
				return nil, nil
			}
		}
		t.Fatalf("unexpected args %v", args)
		return nil, nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker",
		SandboxNetwork: "host_proxy_only", SandboxImage: "sandbox:test",
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	if !sawCreate || !sawProbe {
		t.Fatalf("missing host-proxy-only setup or probe: create=%v probe=%v", sawCreate, sawProbe)
	}
}

func TestSandboxPreflightValidatesCustomDockerNetwork(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-5"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	var sawInspect bool
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return []byte("Server:\n Name: Docker\n"), nil
		case "network":
			if len(args) == 3 && args[1] == "inspect" && args[2] == "vulncastle_eval_dmz" {
				sawInspect = true
				return []byte("[{}]"), nil
			}
		}
		t.Fatalf("unexpected args %v", args)
		return nil, nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker", SandboxNetwork: "vulncastle_eval_dmz",
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	if !sawInspect {
		t.Fatal("expected custom network inspect")
	}
	if !checkPassed(result, "sandbox_network") {
		t.Fatalf("sandbox_network check missing: %#v", result.Checks)
	}

	result = svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker", SandboxNetwork: "bad/name",
	})
	if result.Pass || !checkFailed(result, "sandbox_network") {
		t.Fatalf("expected invalid sandbox_network to fail, got %#v", result.Checks)
	}
}
