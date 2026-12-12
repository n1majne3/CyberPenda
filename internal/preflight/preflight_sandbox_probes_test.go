package preflight_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"pentest/internal/preflight"
	"pentest/internal/runtimeprofile"
)

func TestSandboxPreflightAllowsRuntimeRootAtTaskVolumeRoot(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex-volume-root", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-5"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	root := t.TempDir()
	var sawMountProbe bool
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return []byte("Server:\n Name: Docker\n"), nil
		case "volume", "image":
			return []byte("{}"), nil
		case "run":
			joined := strings.Join(args, "\x00")
			if strings.Contains(joined, "dst=/task/controlplane") {
				sawMountProbe = true
				if !strings.Contains(joined, "volume-subpath=.pentest-preflight-task-") {
					t.Fatalf("mount probe does not use a child task directory: %#v", args)
				}
			}
			return nil, nil
		}
		t.Fatalf("unexpected args %v", args)
		return nil, nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker",
		RuntimeRoot: root, TaskVolume: "cyberpenda-data", TaskVolumeRoot: root, SandboxImage: "sandbox:test",
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	if !sawMountProbe {
		t.Fatal("missing volume mount probe")
	}
}

func TestSandboxPreflightConnectsCustomNetworkBeforeProviderProbe(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex-custom-network", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-5"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	sequence := []string{}
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return []byte("Server:\n Name: Docker\n"), nil
		case "image":
			return []byte("{}"), nil
		case "network":
			if len(args) == 3 && args[1] == "inspect" && args[2] == "target_net" {
				return []byte("[{}]"), nil
			}
			if len(args) == 4 && args[1] == "connect" && args[2] == "target_net" {
				sequence = append(sequence, "connect")
				return nil, nil
			}
		case "create":
			joined := strings.Join(args, "\x00")
			if !strings.Contains(joined, "https://api.example.test/v1") || strings.Contains(joined, "--network\x00") {
				t.Fatalf("create probe does not match runtime network shape: %#v", args)
			}
			sequence = append(sequence, "create")
			return []byte("probe-id"), nil
		case "start":
			sequence = append(sequence, "start")
			return nil, nil
		case "rm":
			sequence = append(sequence, "rm")
			return nil, nil
		}
		t.Fatalf("unexpected args %v", args)
		return nil, nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker",
		SandboxNetwork: "target_net", SandboxImage: "sandbox:test",
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	want := []string{"create", "connect", "start", "rm"}
	if strings.Join(sequence, ",") != strings.Join(want, ",") {
		t.Fatalf("probe sequence = %#v, want %#v", sequence, want)
	}
}

func TestSandboxPreflightPullsMissingProbeImageOutsideProbeTimeout(t *testing.T) {
	svc := newTestServices(t)
	profile, err := svc.createProfile(t, "codex-cold-image", runtimeprofile.ProviderCodex, runtimeprofile.Fields{Model: "gpt-5"})
	if err != nil {
		t.Fatalf("create profile: %v", err)
	}
	var sawPull bool
	run := func(ctx context.Context, name string, args ...string) ([]byte, error) {
		switch args[0] {
		case "info":
			return []byte("Server:\n Name: Docker\n"), nil
		case "image":
			return nil, errors.New("missing image")
		case "pull":
			if len(args) != 3 || args[1] != "--quiet" || args[2] != "sandbox:test" {
				t.Fatalf("unexpected pull args: %#v", args)
			}
			deadline, ok := ctx.Deadline()
			if !ok || time.Until(deadline) < 10*time.Minute {
				t.Fatalf("pull deadline is too short: %v", deadline)
			}
			sawPull = true
			return nil, nil
		case "run":
			return nil, nil
		}
		t.Fatalf("unexpected args %v", args)
		return nil, nil
	}
	svc.preflight = svc.preflight.WithContainerRunner(run)

	result := svc.preflight.Run(context.Background(), preflight.Request{
		RuntimeProfileID: profile.ID, Runner: "sandbox", ContainerCLI: "docker", SandboxImage: "sandbox:test",
	})
	if !result.Pass {
		t.Fatalf("expected pass, got %#v", result.Checks)
	}
	if !sawPull {
		t.Fatal("missing sandbox image pull")
	}
}
