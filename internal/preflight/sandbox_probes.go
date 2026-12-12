package preflight

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"pentest/internal/runner"
)

func (s *Service) containerCommandRunner() runner.CommandRunner {
	if s.containerRunner != nil {
		return s.containerRunner
	}
	return runner.DefaultCommandRunner
}

func resolvePreflightPath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return path
}

func preflightVolumeSubpath(volumeRoot, candidate string) (string, bool) {
	relative, err := filepath.Rel(volumeRoot, candidate)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false
	}
	return relative, true
}

func preflightVolumeSubpathOption(cli string) string {
	if runner.NormalizeContainerCLI(cli) == "podman" {
		return "subpath"
	}
	return "volume-subpath"
}

func (s *Service) ensureSandboxProbeImage(ctx context.Context, result *Result, selected string, image string) bool {
	run := s.containerCommandRunner()
	inspectCtx, inspectCancel := context.WithTimeout(ctx, 5*time.Second)
	_, inspectErr := run(inspectCtx, selected, "image", "inspect", image)
	inspectCancel()
	if inspectErr == nil {
		return true
	}
	pullCtx, pullCancel := context.WithTimeout(ctx, 15*time.Minute)
	out, err := run(pullCtx, selected, "pull", "--quiet", image)
	pullCancel()
	if err != nil {
		result.add(Check{Name: "sandbox_image", Status: CheckFail, Detail: fmt.Sprintf("sandbox image %q cannot be pulled for probes: %v: %s", image, err, strings.TrimSpace(string(out)))})
		return false
	}
	return true
}

func (s *Service) checkSandboxTaskVolume(ctx context.Context, result *Result, request Request) {
	volume := strings.TrimSpace(request.TaskVolume)
	if volume == "" {
		return
	}
	selected := runner.NormalizeContainerCLI(request.ContainerCLI)
	if strings.ContainsAny(volume, ",\n\r") {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("invalid task volume name %q", volume)})
		return
	}
	root := strings.TrimSpace(request.RuntimeRoot)
	if root == "" {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckPass, Detail: "runtime root is not fixed yet; volume mount probe skipped"})
		return
	}
	volumeRoot := strings.TrimSpace(request.TaskVolumeRoot)
	if volumeRoot == "" {
		volumeRoot = "/data"
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("resolve runtime root %q: %v", root, err)})
		return
	}
	absVolumeRoot, err := filepath.Abs(volumeRoot)
	if err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("resolve task volume root %q: %v", volumeRoot, err)})
		return
	}
	absRoot = resolvePreflightPath(absRoot)
	absVolumeRoot = resolvePreflightPath(absVolumeRoot)
	if _, inside := preflightVolumeSubpath(absVolumeRoot, filepath.Join(absRoot, "probe")); !inside {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("runtime root %q is outside task volume root %q", absRoot, absVolumeRoot)})
		return
	}

	run := s.containerCommandRunner()
	inspectCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	out, inspectErr := run(inspectCtx, selected, "volume", "inspect", volume)
	cancel()
	if inspectErr != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("task volume %q is not available: %v: %s", volume, inspectErr, strings.TrimSpace(string(out)))})
		return
	}
	image := strings.TrimSpace(request.SandboxImage)
	if image == "" {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckPass, Detail: fmt.Sprintf("task volume %q exists; no sandbox image was fixed for the mount probe", volume)})
		return
	}
	if !s.ensureSandboxProbeImage(ctx, result, selected, image) {
		return
	}
	if err := os.MkdirAll(absRoot, 0o700); err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("prepare runtime root for volume probe: %v", err)})
		return
	}
	taskProbeDir, err := os.MkdirTemp(absRoot, ".pentest-preflight-task-")
	if err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("prepare task volume probe directory: %v", err)})
		return
	}
	defer func() { _ = os.RemoveAll(taskProbeDir) }()
	runtimeMarker := filepath.Join(taskProbeDir, "probe-marker")
	if err := os.WriteFile(runtimeMarker, []byte("ok"), 0o600); err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("write runtime-root probe marker: %v", err)})
		return
	}
	controlDir, err := os.MkdirTemp(absVolumeRoot, ".pentest-preflight-controlplane-")
	if err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("prepare control-plane volume probe directory: %v", err)})
		return
	}
	defer func() { _ = os.RemoveAll(controlDir) }()
	controlMarker := filepath.Join(controlDir, "probe-marker")
	if err := os.WriteFile(controlMarker, []byte("ok"), 0o600); err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("write control-plane probe marker: %v", err)})
		return
	}
	taskSubpath, inside := preflightVolumeSubpath(absVolumeRoot, taskProbeDir)
	if !inside {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("task probe directory %q is outside task volume root %q", taskProbeDir, absVolumeRoot)})
		return
	}
	controlSubpath, inside := preflightVolumeSubpath(absVolumeRoot, controlDir)
	if !inside {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("control-plane probe directory %q is outside task volume root %q", controlDir, absVolumeRoot)})
		return
	}
	subpathOption := preflightVolumeSubpathOption(selected)
	probeCtx, probeCancel := context.WithTimeout(ctx, 90*time.Second)
	out, err = run(
		probeCtx,
		selected,
		"run", "--rm", "--network", "none", "--entrypoint", "sh",
		"--mount", "type=volume,src="+volume+",dst=/task,"+subpathOption+"="+filepath.ToSlash(taskSubpath),
		"--mount", "type=volume,src="+volume+",dst=/task/controlplane,"+subpathOption+"="+filepath.ToSlash(controlSubpath)+",readonly",
		image,
		"-c", "test -f /task/probe-marker && test -f /task/controlplane/probe-marker",
	)
	probeCancel()
	if err != nil {
		result.add(Check{Name: "sandbox_task_volume", Status: CheckFail, Detail: fmt.Sprintf("/task or /task/controlplane volume mount probe failed: %v: %s", err, strings.TrimSpace(string(out)))})
		return
	}
	result.add(Check{Name: "sandbox_task_volume", Status: CheckPass, Detail: fmt.Sprintf("task volume %q exists; /task and /task/controlplane mounts verified", volume)})
}

func (s *Service) checkSandboxNetworkProbe(ctx context.Context, result *Result, request Request, selected string, networkMode runner.SandboxNetworkMode, endpoint string) {
	endpoint = strings.TrimSpace(endpoint)
	image := strings.TrimSpace(request.SandboxImage)
	if endpoint == "" || image == "" {
		return
	}
	parsed, err := url.Parse(endpoint)
	if err != nil || parsed.Host == "" || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		result.add(Check{Name: "sandbox_provider_network", Status: CheckFail, Detail: fmt.Sprintf("model provider endpoint %q is not a valid HTTP URL", endpoint)})
		return
	}
	if parsed.User != nil {
		result.add(Check{Name: "sandbox_provider_network", Status: CheckFail, Detail: "model provider endpoint must not embed credentials in the URL"})
		return
	}
	if request.SandboxVPNTun {
		result.add(Check{Name: "sandbox_provider_network", Status: CheckPass, Detail: "endpoint probe skipped because VPN TUN changes sandbox egress at runtime"})
		return
	}
	if !s.ensureSandboxProbeImage(ctx, result, selected, image) {
		return
	}
	kind := runner.EngineDocker
	if selected == "podman" {
		kind = runner.EnginePodman
	}
	run := s.containerCommandRunner()
	if networkMode == runner.SandboxNetworkHostProxyOnly {
		inspectCtx, inspectCancel := context.WithTimeout(ctx, 5*time.Second)
		_, inspectErr := run(inspectCtx, selected, "network", "inspect", runner.HostProxyOnlySandboxNetworkName)
		inspectCancel()
		if inspectErr != nil {
			createCtx, createCancel := context.WithTimeout(ctx, 10*time.Second)
			out, createErr := run(createCtx, selected, "network", "create", "--driver", "bridge", runner.HostProxyOnlySandboxNetworkName)
			createCancel()
			if createErr != nil {
				result.add(Check{Name: "sandbox_network", Status: CheckFail, Detail: fmt.Sprintf("cannot create %s: %v: %s", runner.HostProxyOnlySandboxNetworkName, createErr, strings.TrimSpace(string(out)))})
				return
			}
		}
	}
	probeArgs := []string{}
	for _, host := range runner.HostGatewayAddHosts(kind) {
		probeArgs = append(probeArgs, "--add-host="+host)
	}
	networkDetail := "default sandbox egress"
	if networkMode == runner.SandboxNetworkHostProxyOnly {
		probeArgs = append(probeArgs, "--network", runner.HostProxyOnlySandboxNetworkName)
		networkDetail = runner.HostProxyOnlySandboxNetworkName
	} else if networkMode != runner.SandboxNetworkDefault {
		networkDetail = fmt.Sprintf("default sandbox egress plus custom target network %s", networkMode)
	}
	script := `(getent hosts host.docker.internal >/dev/null 2>&1 || nslookup host.docker.internal >/dev/null 2>&1) && curl -k -sS --connect-timeout 3 --max-time 5 -o /dev/null "$1"`
	if networkMode == runner.SandboxNetworkHostProxyOnly {
		probeArgs = append(probeArgs, "--cap-add", "NET_ADMIN", "--entrypoint", "/usr/local/bin/pentest-host-proxy-only")
		probeArgs = append(probeArgs, image, "sh", "-c", script, "sh", endpoint)
	} else {
		probeArgs = append(probeArgs, "--entrypoint", "sh", image, "-c", script, "sh", endpoint)
	}

	var out []byte
	if networkMode != runner.SandboxNetworkDefault && networkMode != runner.SandboxNetworkHostProxyOnly {
		probeName := fmt.Sprintf("pentest-preflight-net-%d-%d", os.Getpid(), time.Now().UnixNano())
		createArgs := append([]string{"create", "--name", probeName}, probeArgs...)
		createCtx, createCancel := context.WithTimeout(ctx, 15*time.Second)
		out, err = run(createCtx, selected, createArgs...)
		createCancel()
		if err == nil {
			connectCtx, connectCancel := context.WithTimeout(ctx, 10*time.Second)
			out, err = run(connectCtx, selected, "network", "connect", string(networkMode), probeName)
			connectCancel()
			if err == nil {
				startCtx, startCancel := context.WithTimeout(ctx, 15*time.Second)
				out, err = run(startCtx, selected, "start", "-a", probeName)
				startCancel()
			}
			rmCtx, rmCancel := context.WithTimeout(context.Background(), 5*time.Second)
			_, _ = run(rmCtx, selected, "rm", "-f", probeName)
			rmCancel()
		}
	} else {
		runArgs := append([]string{"run", "--rm"}, probeArgs...)
		probeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
		out, err = run(probeCtx, selected, runArgs...)
		cancel()
	}
	if err != nil {
		result.add(Check{Name: "sandbox_provider_network", Status: CheckFail, Detail: fmt.Sprintf("host.docker.internal or provider endpoint %s is unreachable through %s: %v: %s", parsed.Host, networkDetail, err, strings.TrimSpace(string(out)))})
		return
	}
	result.add(Check{Name: "sandbox_provider_network", Status: CheckPass, Detail: fmt.Sprintf("host.docker.internal resolves and provider endpoint %s is reachable through %s", parsed.Host, networkDetail)})
}
