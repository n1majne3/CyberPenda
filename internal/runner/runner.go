// Package runner owns execution-boundary preparation for task runtimes. It
// prepares task-local directories, projects generated runtime config, and
// builds launch commands; it does not run pentest tools itself.
package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"pentest/internal/controlplane"
	"pentest/internal/modelprovider"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

// Runner aliases the task runner vocabulary so runner-boundary code and task
// launch records cannot drift.
type Runner = task.Runner

const (
	RunnerSandbox = task.RunnerSandbox
	RunnerHost    = task.RunnerHost
)

var (
	ErrHostRunnerRequiresActivation = errors.New("host runner requires explicit activation")
	ErrSandboxDoesNotFallbackToHost = errors.New("sandbox runner failure must not fallback to host runner")
)

// Layout is the task-local filesystem boundary prepared before a runtime
// continuation starts.
type Layout struct {
	TaskRoot     string `json:"task_root"`
	Workdir      string `json:"workdir"`
	RuntimeHome  string `json:"runtime_home"`
	ProviderHome string `json:"provider_home"`
	SkillsRoot   string `json:"skills_root"`
	Artifacts    string `json:"artifacts"`
	Logs         string `json:"logs"`
}

// ConfigProjection describes generated runtime config written into a
// task-local provider home.
type ConfigProjection struct {
	ConfigPath      string                  `json:"config_path"`
	Config          map[string]any          `json:"config"`
	ResolvedProfile runtimeprofile.Profile  `json:"-"`
	ModelSnapshot   *modelprovider.Snapshot `json:"-"`
}

// Command is a launch command that can be executed later by the harness or an
// external worker. Building it is intentionally side-effect free.
type Command struct {
	Program            string            `json:"program"`
	Args               []string          `json:"args"`
	Env                map[string]string `json:"-"`
	PostCreateNetworks []string          `json:"-"`
}

// SandboxNetworkMode controls the Docker network boundary used by sandbox
// launches.
type SandboxNetworkMode string

const (
	// SandboxNetworkDefault leaves Docker networking at its default bridge
	// behavior.
	SandboxNetworkDefault SandboxNetworkMode = ""
	// SandboxNetworkHostProxyOnly selects a daemon-managed, egress-filtered
	// Docker bridge that only exposes host-provided targets and proxies.
	SandboxNetworkHostProxyOnly SandboxNetworkMode = "host_proxy_only"
)

var ErrInvalidSandboxNetwork = errors.New("sandbox network must be host_proxy_only or a valid Docker network name")

func ParseSandboxNetworkMode(raw string) (SandboxNetworkMode, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return SandboxNetworkDefault, nil
	}
	if value == string(SandboxNetworkHostProxyOnly) {
		return SandboxNetworkHostProxyOnly, nil
	}
	if !validSandboxNetworkName(value) {
		return SandboxNetworkDefault, ErrInvalidSandboxNetwork
	}
	return SandboxNetworkMode(value), nil
}

func validSandboxNetworkName(value string) bool {
	if len(value) > 128 || strings.EqualFold(value, "bridge") || strings.EqualFold(value, "host") || strings.EqualFold(value, "none") {
		return false
	}
	for i, r := range value {
		switch {
		case r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9':
		case (r == '_' || r == '.' || r == '-') && i > 0:
		default:
			return false
		}
	}
	return value != ""
}

const HostProxyOnlySandboxNetworkName = "pentest-host-proxy-only"

const hostProxyOnlyEntrypoint = "/usr/local/bin/pentest-host-proxy-only"

// SandboxCommandRequest contains the data needed to construct a Kali sandbox
// container create command without starting the container.
type SandboxCommandRequest struct {
	Layout          Layout
	Provider        runtimeprofile.Provider
	Image           string
	ContainerCLI    string
	ContainerIDFile string
	RuntimeCommand  []string
	ProcessEnv      map[string]string
	NonSecretEnv    map[string]string
	NetworkMode     SandboxNetworkMode
	// VPNTun mounts /dev/net/tun and grants CAP_NET_ADMIN so an in-sandbox
	// OpenVPN client can create a TUN interface. It is incompatible with
	// SandboxNetworkHostProxyOnly, which drops NET_ADMIN after firewall setup.
	VPNTun                     bool
	TaskVolume                 string
	TaskVolumeRoot             string
	ControlPlaneSocketHostPath string
	// ReadOnlyTaskFiles are task-root-relative mandatory inputs remounted over
	// the writable task volume with Docker's read-only bind option.
	ReadOnlyTaskFiles []string
	// ReadOnlyTaskDirs keep pathname-based atomic replacements visible inside
	// the sandbox while preventing the Runtime from changing the directory.
	ReadOnlyTaskDirs []string
}

type ActivationRequest struct {
	Runner        Runner
	HostActivated bool
}

type FallbackRequest struct {
	Requested     Runner
	HostAvailable bool
}

// PrepareTaskLayout creates the task-local directory layout:
// task_root/workdir, task_root/runtime-home/<provider>, task_root/skills,
// task_root/artifacts, and task_root/logs.
func PrepareTaskLayout(rootDir, taskID string, provider runtimeprofile.Provider) (Layout, error) {
	if strings.TrimSpace(rootDir) == "" {
		return Layout{}, fmt.Errorf("runner root is required")
	}
	if strings.TrimSpace(taskID) == "" {
		return Layout{}, fmt.Errorf("task id is required")
	}
	providerDir := providerHomeDir(provider)
	if providerDir == "" {
		return Layout{}, fmt.Errorf("runtime provider is required")
	}

	taskRoot := filepath.Join(rootDir, taskID)
	layout := Layout{
		TaskRoot:     taskRoot,
		Workdir:      filepath.Join(taskRoot, "workdir"),
		RuntimeHome:  filepath.Join(taskRoot, "runtime-home"),
		ProviderHome: filepath.Join(taskRoot, "runtime-home", providerDir),
		SkillsRoot:   filepath.Join(taskRoot, "skills"),
		Artifacts:    filepath.Join(taskRoot, "artifacts"),
		Logs:         filepath.Join(taskRoot, "logs"),
	}
	for _, dir := range []string{layout.Workdir, layout.ProviderHome, layout.SkillsRoot, layout.Artifacts, layout.Logs} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return Layout{}, fmt.Errorf("prepare %s: %w", dir, err)
		}
	}
	return layout, nil
}

// BuildSandboxCommand constructs a container create command for a task-local
// runtime. It does not execute the command; the runtime harness owns start,
// stop/kill, logs, wait, and rm for the created container.
func BuildSandboxCommand(request SandboxCommandRequest) (Command, error) {
	if strings.TrimSpace(request.Layout.TaskRoot) == "" {
		return Command{}, fmt.Errorf("task root is required")
	}
	if len(request.RuntimeCommand) == 0 {
		return Command{}, fmt.Errorf("runtime command is required")
	}
	providerDir := providerHomeDir(request.Provider)
	if providerDir == "" {
		return Command{}, fmt.Errorf("runtime provider is required")
	}

	program := request.ContainerCLI
	if program == "" {
		program = "docker"
	}
	image := request.Image
	if image == "" {
		image = "kalilinux/kali-rolling"
	}
	taskRoot, err := filepath.Abs(request.Layout.TaskRoot)
	if err != nil {
		return Command{}, fmt.Errorf("resolve task root: %w", err)
	}
	taskRoot = resolveExistingPathSymlinks(taskRoot)
	workdir := strings.TrimSpace(request.Layout.Workdir)
	if workdir == "" {
		workdir = filepath.Join(taskRoot, "workdir")
	}
	workdir, err = filepath.Abs(workdir)
	if err != nil {
		return Command{}, fmt.Errorf("resolve runtime workdir: %w", err)
	}
	workdir = resolveExistingPathSymlinks(workdir)
	separateWorkdir := filepath.Clean(workdir) != filepath.Join(taskRoot, "workdir")
	args := []string{"create"}
	if strings.TrimSpace(request.ContainerIDFile) != "" {
		args = append(args, "--cidfile", request.ContainerIDFile)
	}
	// Host gateway aliases let the sandbox reach a daemon on the host. Docker
	// and OrbStack use host.docker.internal; Podman also gets
	// host.containers.internal. Detection is basename-based at create time so
	// offline create still emits compatible flags without probing the engine.
	for _, host := range HostGatewayAddHosts(kindFromCLIName(program)) {
		args = append(args, "--add-host="+host)
	}
	taskVolume := strings.TrimSpace(request.TaskVolume)
	taskVolumeSubpath := ""
	volumeRoot := ""
	volumeSubpathOption := namedVolumeSubpathOption(program)
	if taskVolume != "" {
		if strings.ContainsAny(taskVolume, ",\n\r") {
			return Command{}, fmt.Errorf("invalid task volume name: %q", taskVolume)
		}
		volumeRoot = strings.TrimSpace(request.TaskVolumeRoot)
		if volumeRoot == "" {
			volumeRoot = "/data"
		}
		volumeRoot, err = filepath.Abs(volumeRoot)
		if err != nil {
			return Command{}, fmt.Errorf("resolve task volume root: %w", err)
		}
		volumeRoot = resolveExistingPathSymlinks(volumeRoot)
		var withinVolume bool
		taskVolumeSubpath, withinVolume = namedVolumeSubpath(volumeRoot, taskRoot)
		if !withinVolume {
			taskVolume = ""
		}
	}
	if taskVolume == "" {
		// Use --mount (not -v) so Windows drive letters never collide with the
		// host:container separator when the native Windows daemon bind-mounts
		// into a Desktop WSL Linux container (ADR 0025).
		args = append(args, bindMountArgs(taskRoot, "/task", false)...)
		if separateWorkdir {
			args = append(args, bindMountArgs(workdir, "/task/workdir", false)...)
		}
	} else {
		args = append(args, "--mount", "type=volume,src="+taskVolume+",dst=/task,"+volumeSubpathOption+"="+filepath.ToSlash(taskVolumeSubpath))
		if separateWorkdir {
			if workdirSubpath, insideVolume := namedVolumeSubpath(volumeRoot, workdir); insideVolume {
				args = append(args, "--mount", "type=volume,src="+taskVolume+",dst=/task/workdir,"+volumeSubpathOption+"="+filepath.ToSlash(workdirSubpath))
			} else {
				args = append(args, bindMountArgs(workdir, "/task/workdir", false)...)
			}
		}
	}
	if socketPath := strings.TrimSpace(request.ControlPlaneSocketHostPath); socketPath != "" {
		if strings.ContainsAny(socketPath, ",\n\r") {
			return Command{}, fmt.Errorf("invalid control-plane socket path: %q", socketPath)
		}
		controlDir := filepath.Dir(socketPath)
		if filepath.Base(socketPath) != controlplane.SocketFileName {
			return Command{}, fmt.Errorf("invalid control-plane socket path: %q", socketPath)
		}
		resolvedControlDir, err := filepath.EvalSymlinks(controlDir)
		if err != nil {
			return Command{}, fmt.Errorf("resolve control-plane socket directory: %w", err)
		}
		controlDir = resolvedControlDir
		if strings.ContainsAny(controlDir, ",\n\r") {
			return Command{}, fmt.Errorf("invalid control-plane socket directory: %q", controlDir)
		}
		targetDir := filepath.ToSlash(filepath.Dir(controlplane.ContainerSocketPath))
		if taskVolume == "" {
			args = append(args, bindMountArgs(controlDir, targetDir, true)...)
		} else if controlDirSubpath, insideVolume := namedVolumeSubpath(volumeRoot, controlDir); insideVolume {
			source := filepath.ToSlash(controlDirSubpath)
			args = append(args, "--mount", "type=volume,src="+taskVolume+",dst="+targetDir+","+volumeSubpathOption+"="+source+",readonly")
		} else {
			args = append(args, bindMountArgs(controlDir, targetDir, true)...)
		}
	}
	args = append(args,
		"-w",
		"/task/workdir",
		"-e",
		"PENTEST_TASK_ROOT=/task",
	)
	if taskVolume == "" {
		for _, relativePath := range request.ReadOnlyTaskFiles {
			clean, err := confinedReadOnlyTaskFile(taskRoot, relativePath)
			if err != nil {
				return Command{}, err
			}
			source := filepath.Join(taskRoot, clean)
			target := "/task/" + filepath.ToSlash(clean)
			args = append(args, bindMountArgs(source, target, true)...)
		}
		for _, relativePath := range request.ReadOnlyTaskDirs {
			clean, source, err := confinedReadOnlyTaskDir(taskRoot, relativePath)
			if err != nil {
				return Command{}, err
			}
			target := "/task/" + filepath.ToSlash(clean)
			args = append(args, bindMountArgs(source, target, true)...)
		}
	} else {
		readonlyDirs := make([]string, 0, len(request.ReadOnlyTaskDirs)+len(request.ReadOnlyTaskFiles))
		for _, relativePath := range request.ReadOnlyTaskFiles {
			clean, err := confinedReadOnlyTaskFile(taskRoot, relativePath)
			if err != nil {
				return Command{}, err
			}
			parent := filepath.Dir(clean)
			if parent == "." {
				return Command{}, fmt.Errorf("read-only task file must be inside a task directory: %q", relativePath)
			}
			readonlyDirs = appendUniquePath(readonlyDirs, parent)
		}
		for _, relativePath := range request.ReadOnlyTaskDirs {
			readonlyDirs = appendUniquePath(readonlyDirs, relativePath)
		}
		for _, relativePath := range readonlyDirs {
			clean, _, err := confinedReadOnlyTaskDir(taskRoot, relativePath)
			if err != nil {
				return Command{}, err
			}
			target := "/task/" + filepath.ToSlash(clean)
			source := filepath.ToSlash(filepath.Join(taskVolumeSubpath, clean))
			args = append(args, "--mount", "type=volume,src="+taskVolume+",dst="+target+","+volumeSubpathOption+"="+source+",readonly")
		}
	}
	if request.VPNTun && request.NetworkMode == SandboxNetworkHostProxyOnly {
		return Command{}, fmt.Errorf("sandbox VPN TUN cannot combine with host_proxy_only network")
	}
	networkMode, err := ParseSandboxNetworkMode(string(request.NetworkMode))
	if err != nil {
		return Command{}, err
	}
	postCreateNetworks := []string{}
	switch networkMode {
	case SandboxNetworkHostProxyOnly:
		args = append(args,
			"--network", HostProxyOnlySandboxNetworkName,
			"--cap-add", "NET_ADMIN",
		)
	case SandboxNetworkDefault:
	default:
		postCreateNetworks = append(postCreateNetworks, string(networkMode))
	}
	if request.VPNTun {
		// Device + NET_ADMIN stay for the whole Runtime so OpenVPN can create
		// and configure tun0. Default sandbox launch does not grant either.
		args = append(args,
			"--device", "/dev/net/tun",
			"--cap-add", "NET_ADMIN",
		)
	}
	var commandEnv map[string]string
	if len(request.ProcessEnv) > 0 {
		keys := make([]string, 0, len(request.ProcessEnv))
		for key := range request.ProcessEnv {
			if strings.TrimSpace(key) != "" {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		if len(keys) > 0 {
			commandEnv = make(map[string]string, len(keys))
			for _, key := range keys {
				args = append(args, "-e", key)
				commandEnv[key] = request.ProcessEnv[key]
			}
		}
	}
	if len(request.NonSecretEnv) > 0 {
		keys := make([]string, 0, len(request.NonSecretEnv))
		for key := range request.NonSecretEnv {
			if strings.TrimSpace(key) != "" {
				keys = append(keys, key)
			}
		}
		sort.Strings(keys)
		for _, key := range keys {
			args = append(args, "-e", key+"="+request.NonSecretEnv[key])
		}
	}
	for _, env := range sandboxProviderEnv(request.Provider, providerDir) {
		args = append(args, "-e", env.Name+"="+env.Value)
	}
	args = append(args, image)
	if networkMode == SandboxNetworkHostProxyOnly {
		args = append(args, hostProxyOnlyEntrypoint)
	}
	args = append(args, request.RuntimeCommand...)
	return Command{Program: program, Args: args, Env: commandEnv, PostCreateNetworks: postCreateNetworks}, nil
}

func resolveExistingPathSymlinks(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return path
	}
	return resolved
}

func namedVolumeSubpath(volumeRoot, candidate string) (string, bool) {
	relative, err := filepath.Rel(volumeRoot, candidate)
	if err != nil || relative == "." || relative == ".." || strings.HasPrefix(relative, ".."+string(filepath.Separator)) {
		return "", false
	}
	return relative, true
}

func namedVolumeSubpathOption(program string) string {
	if kindFromCLIName(program) == EnginePodman {
		return "subpath"
	}
	return "volume-subpath"
}

func confinedReadOnlyTaskFile(taskRoot, relativePath string) (string, error) {
	clean := filepath.Clean(relativePath)
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.Contains(relativePath, `\`) {
		return "", fmt.Errorf("read-only task file must stay under task root: %q", relativePath)
	}
	current := taskRoot
	for _, component := range strings.Split(clean, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return "", fmt.Errorf("inspect read-only task file %q: %w", relativePath, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", fmt.Errorf("read-only task file contains a symbolic link: %q", relativePath)
		}
	}
	info, err := os.Stat(current)
	if err != nil {
		return "", fmt.Errorf("inspect read-only task file %q: %w", relativePath, err)
	}
	if info.IsDir() {
		return "", fmt.Errorf("read-only task file is a directory: %q", relativePath)
	}
	return clean, nil
}

func confinedReadOnlyTaskDir(taskRoot, relativePath string) (string, string, error) {
	clean := filepath.Clean(relativePath)
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) || strings.Contains(relativePath, `\`) {
		return "", "", fmt.Errorf("read-only task directory must stay under task root: %q", relativePath)
	}
	current := taskRoot
	for _, component := range strings.Split(clean, string(filepath.Separator)) {
		current = filepath.Join(current, component)
		info, err := os.Lstat(current)
		if err != nil {
			return "", "", fmt.Errorf("inspect read-only task directory %q: %w", relativePath, err)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return "", "", fmt.Errorf("read-only task directory contains a symbolic link: %q", relativePath)
		}
	}
	info, err := os.Stat(current)
	if err != nil {
		return "", "", err
	}
	if !info.IsDir() {
		return "", "", fmt.Errorf("read-only task directory is not a directory: %q", relativePath)
	}
	return clean, current, nil
}

func appendUniquePath(paths []string, candidate string) []string {
	clean := filepath.Clean(candidate)
	for _, existing := range paths {
		if filepath.Clean(existing) == clean {
			return paths
		}
	}
	return append(paths, clean)
}

type sandboxEnvVar struct {
	Name  string
	Value string
}

func sandboxProviderEnv(provider runtimeprofile.Provider, providerDir string) []sandboxEnvVar {
	if provider == runtimeprofile.ProviderPi {
		providerHome := "/task/runtime-home/" + providerDir
		return []sandboxEnvVar{
			{Name: "PI_CODING_AGENT_DIR", Value: providerHome + "/agent"},
			{Name: "PI_CODING_AGENT_SESSION_DIR", Value: providerHome + "/agent/sessions"},
			{Name: "HOME", Value: providerHome},
		}
	}
	providerHome := "/task/runtime-home/" + providerDir
	if provider == runtimeprofile.ProviderDSH {
		return []sandboxEnvVar{
			{Name: providerHomeEnv(provider), Value: providerHome},
			{Name: "HOME", Value: providerHome},
		}
	}
	if provider == runtimeprofile.ProviderClaudeCode {
		// Claude Code stores resumable conversations under HOME; keep it inside
		// the task mount so sandbox container rebuilds can find native sessions.
		return []sandboxEnvVar{
			{Name: providerHomeEnv(provider), Value: providerHome},
			{Name: "HOME", Value: providerHome},
		}
	}
	return []sandboxEnvVar{{Name: providerHomeEnv(provider), Value: providerHome}}
}

func ValidateActivation(request ActivationRequest) error {
	if request.Runner == RunnerHost && !request.HostActivated {
		return ErrHostRunnerRequiresActivation
	}
	return nil
}

func SelectAfterSandboxFailure(request FallbackRequest) (Runner, error) {
	if request.Requested == RunnerSandbox && request.HostAvailable {
		return RunnerSandbox, ErrSandboxDoesNotFallbackToHost
	}
	return request.Requested, nil
}

func providerHomeDir(provider runtimeprofile.Provider) string {
	switch provider {
	case runtimeprofile.ProviderClaudeCode:
		return "claude"
	default:
		return string(provider)
	}
}

func providerHomeEnv(provider runtimeprofile.Provider) string {
	switch provider {
	case runtimeprofile.ProviderCodex:
		return "CODEX_HOME"
	case runtimeprofile.ProviderClaudeCode:
		return "CLAUDE_HOME"
	case runtimeprofile.ProviderPi:
		return "PI_CODING_AGENT_DIR"
	case runtimeprofile.ProviderDSH:
		return "DSH_HOME"
	default:
		return "RUNTIME_HOME"
	}
}
