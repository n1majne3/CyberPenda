package runner

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pentest/internal/modelprovider"
	"pentest/internal/modeskill"
	"pentest/internal/owner"
	"pentest/internal/runtimeprofile"
)

var ErrUnsafeTaskLayout = errors.New("unsafe task layout")

func PrepareConfinedTaskLayout(rootDir, taskID string, provider runtimeprofile.Provider) (Layout, error) {
	if strings.TrimSpace(rootDir) == "" {
		return Layout{}, fmt.Errorf("%w: runner root is required", ErrUnsafeTaskLayout)
	}
	if !safeLayoutPathComponent(taskID) {
		return Layout{}, fmt.Errorf("%w: invalid task path component", ErrUnsafeTaskLayout)
	}
	providerDir := providerHomeDir(provider)
	if providerDir == "" {
		return Layout{}, fmt.Errorf("%w: runtime provider is required", ErrUnsafeTaskLayout)
	}
	rootDir = filepath.Clean(rootDir)
	if info, err := os.Lstat(rootDir); err == nil {
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			return Layout{}, fmt.Errorf("%w: Runtime Root is not a real directory", ErrUnsafeTaskLayout)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return Layout{}, fmt.Errorf("%w: inspect Runtime Root: %v", ErrUnsafeTaskLayout, err)
	} else if err := os.MkdirAll(rootDir, 0o700); err != nil {
		return Layout{}, fmt.Errorf("%w: prepare Runtime Root: %v", ErrUnsafeTaskLayout, err)
	}

	root, err := os.OpenRoot(rootDir)
	if err != nil {
		return Layout{}, fmt.Errorf("%w: open Runtime Root: %v", ErrUnsafeTaskLayout, err)
	}
	defer root.Close()
	layout := confinedTaskLayout(rootDir, taskID, providerDir)
	relatives := []string{
		taskID,
		filepath.Join(taskID, "workdir"),
		filepath.Join(taskID, "runtime-home"),
		filepath.Join(taskID, "runtime-home", providerDir),
		filepath.Join(taskID, "skills"),
		filepath.Join(taskID, "artifacts"),
		filepath.Join(taskID, "logs"),
		filepath.Join(taskID, "workdir", ".pentest"),
	}
	if provider == runtimeprofile.ProviderPi {
		relatives = append(relatives,
			filepath.Join(taskID, "runtime-home", providerDir, "agent"),
			filepath.Join(taskID, "runtime-home", providerDir, "agent", "extensions"),
		)
	}
	for _, relative := range relatives {
		if err := validateExistingConfinedDirectory(root, relative); err != nil {
			return Layout{}, fmt.Errorf("%w: %v", ErrUnsafeTaskLayout, err)
		}
	}
	rejectRelatives := []string{
		filepath.Join(taskID, "workdir", "AGENTS.md"),
		filepath.Join(taskID, "workdir", "CLAUDE.md"),
		filepath.Join(taskID, "workdir", ".pentest", "scope.json"),
		filepath.Join(taskID, "workdir", ".pentest", "fgs-input.schema.json"),
		filepath.Join(taskID, "workdir", ".pentest", "blackboard.json"),
		filepath.Join(taskID, "workdir", ".mcp.json"),
	}
	switch provider {
	case runtimeprofile.ProviderCodex:
		rejectRelatives = append(rejectRelatives,
			filepath.Join(taskID, "runtime-home", providerDir, "config.toml"),
			filepath.Join(taskID, "runtime-home", providerDir, "auth.json"),
		)
	case runtimeprofile.ProviderClaudeCode:
		rejectRelatives = append(rejectRelatives,
			filepath.Join(taskID, "runtime-home", providerDir, "settings.json"),
		)
	case runtimeprofile.ProviderPi:
		rejectRelatives = append(rejectRelatives,
			filepath.Join(taskID, "runtime-home", providerDir, "agent", "mcp.json"),
			filepath.Join(taskID, "runtime-home", providerDir, "agent", "models.json"),
			filepath.Join(taskID, "runtime-home", providerDir, "agent", "auth.json"),
		)
	case runtimeprofile.ProviderDSH:
		rejectRelatives = append(rejectRelatives,
			filepath.Join(taskID, "runtime-home", providerDir, "cyberpenda.patch.yml"),
			filepath.Join(taskID, "runtime-home", providerDir, "mcp.json"),
		)
	}
	for _, relative := range rejectRelatives {
		if err := rejectConfinedSymlink(root, relative); err != nil {
			return Layout{}, fmt.Errorf("%w: %v", ErrUnsafeTaskLayout, err)
		}
	}
	for _, relative := range relatives {
		directory, err := openConfinedDirectory(root, relative)
		if err != nil {
			return Layout{}, fmt.Errorf("%w: %v", ErrUnsafeTaskLayout, err)
		}
		_ = directory.Close()
	}
	return layout, nil
}

func ProjectConfinedRuntimeConfig(layout Layout, profile runtimeprofile.Profile, req ProjectionRequest) (ConfigProjection, error) {
	if err := validateBlackboardMode(req.BlackboardMode); err != nil {
		return ConfigProjection{}, err
	}
	var projection ConfigProjection
	var err error
	switch profile.Provider {
	case runtimeprofile.ProviderCodex:
		projection, err = projectCodexV2RuntimeConfig(layout, profile, req)
	case runtimeprofile.ProviderClaudeCode:
		projection, err = projectClaudeV2RuntimeConfig(layout, profile, req)
	case runtimeprofile.ProviderPi:
		projection, err = projectPiV2RuntimeConfig(layout, profile, req)
	case runtimeprofile.ProviderDSH:
		projection, err = projectDSHV2RuntimeConfig(layout, profile, req)
	default:
		return ConfigProjection{}, fmt.Errorf("Blackboard v2 projection is unsupported for provider %q", profile.Provider)
	}
	if err != nil {
		return ConfigProjection{}, err
	}
	if req.BlackboardProtocol == "fgs" && req.BlackboardMode != modeskill.ModeDisabled {
		// Provider config omits owner identity. Work instructions still need the
		// original owner context after that config has been projected.
		if err := ProjectFGSFiles(layout, taskContextFromProjection(req, profile.Provider, "")); err != nil {
			return ConfigProjection{}, err
		}
	}
	return projection, nil
}

func projectCodexV2RuntimeConfig(layout Layout, profile runtimeprofile.Profile, req ProjectionRequest) (ConfigProjection, error) {
	if profile.Provider != runtimeprofile.ProviderCodex {
		return ConfigProjection{}, fmt.Errorf("Codex v2 projection requires the Codex provider")
	}
	if err := os.MkdirAll(layout.ProviderHome, 0o700); err != nil {
		return ConfigProjection{}, fmt.Errorf("prepare provider home: %w", err)
	}
	if err := projectModeAndUserSkills(layout, req); err != nil {
		return ConfigProjection{}, err
	}
	skillsTarget := layout.SkillsRoot
	if req.Sandbox {
		skillsTarget = sandboxTaskSkillsPath
	}
	if err := PrepareSandboxSkills(layout, profile.Provider, skillsTarget); err != nil {
		return ConfigProjection{}, err
	}

	materialized, err := resolveMaterializedCredentials(profile, req)
	if err != nil {
		return ConfigProjection{}, err
	}
	if req.ModelSnapshot != nil && req.ModelSnapshot.APIKeyEnv != "" {
		value, _ := resolveModelProviderAPIKeyValue(req.ModelSnapshot.APIKeyEnv, req)
		if value != "" {
			materialized = map[string]string{"OPENAI_API_KEY": value}
		}
	}
	projectionProfile := profile
	projectionProfile.Fields.CredentialRefs = nil
	projectionProfile.Fields.APIKeys = materialized
	projectionRequest := req
	projectionRequest.Owner = owner.Contract{}
	projectionRequest.DaemonAddr = ""
	projectionRequest.AuthToken = ""
	projectionRequest.Credentials = nil
	projection, err := projectCodexConfig(layout, projectionProfile, projectionRequest)
	if err != nil {
		return ConfigProjection{}, err
	}
	projection.ResolvedProfile = profile
	projection.ModelSnapshot = req.ModelSnapshot
	if err := projectRuntimeExtensions(layout, profile, req, &projection); err != nil {
		return ConfigProjection{}, err
	}
	if len(req.SkillBundles) > 0 {
		addSkillProjectionPreview(&projection, req.SkillBundles, layout)
	}
	return projection, nil
}

func projectClaudeV2RuntimeConfig(layout Layout, profile runtimeprofile.Profile, req ProjectionRequest) (ConfigProjection, error) {
	if profile.Provider != runtimeprofile.ProviderClaudeCode {
		return ConfigProjection{}, fmt.Errorf("Claude v2 projection requires the Claude Code provider")
	}
	if err := prepareConfinedSkills(layout, profile, req); err != nil {
		return ConfigProjection{}, err
	}
	// Identity stays off model-visible context files. DaemonAddr and grant
	// AuthToken remain so the trusted MCP allowlist/projection can fire.
	projectionRequest := req
	projectionRequest.Owner = owner.Contract{}
	projection, err := projectClaudeSettings(layout, profile, projectionRequest)
	if err != nil {
		return ConfigProjection{}, err
	}
	projection.ResolvedProfile = profile
	projection.ModelSnapshot = req.ModelSnapshot
	if err := projectRuntimeExtensions(layout, profile, req, &projection); err != nil {
		return ConfigProjection{}, err
	}
	if len(req.SkillBundles) > 0 {
		addSkillProjectionPreview(&projection, req.SkillBundles, layout)
	}
	return projection, nil
}

func projectPiV2RuntimeConfig(layout Layout, profile runtimeprofile.Profile, req ProjectionRequest) (ConfigProjection, error) {
	if profile.Provider != runtimeprofile.ProviderPi {
		return ConfigProjection{}, fmt.Errorf("Pi v2 projection requires the Pi provider")
	}
	if err := prepareConfinedSkills(layout, profile, req); err != nil {
		return ConfigProjection{}, err
	}
	projectionRequest := req
	projectionRequest.Owner = owner.Contract{}
	projection, err := projectPiConfig(layout, profile, projectionRequest)
	if err != nil {
		return ConfigProjection{}, err
	}
	projection.ResolvedProfile = profile
	projection.ModelSnapshot = req.ModelSnapshot
	if err := projectRuntimeExtensions(layout, profile, req, &projection); err != nil {
		return ConfigProjection{}, err
	}
	if len(req.SkillBundles) > 0 {
		addSkillProjectionPreview(&projection, req.SkillBundles, layout)
	}
	return projection, nil
}

func projectDSHV2RuntimeConfig(layout Layout, profile runtimeprofile.Profile, req ProjectionRequest) (ConfigProjection, error) {
	if profile.Provider != runtimeprofile.ProviderDSH {
		return ConfigProjection{}, fmt.Errorf("DSH v2 projection requires the DSH provider")
	}
	if err := prepareConfinedSkills(layout, profile, req); err != nil {
		return ConfigProjection{}, err
	}
	projectionRequest := req
	projectionRequest.Owner = owner.Contract{}
	projection, err := projectDSHConfig(layout, profile, projectionRequest)
	if err != nil {
		return ConfigProjection{}, err
	}
	projection.ResolvedProfile = profile
	projection.ModelSnapshot = req.ModelSnapshot
	if err := projectRuntimeExtensions(layout, profile, req, &projection); err != nil {
		return ConfigProjection{}, err
	}
	if len(req.SkillBundles) > 0 {
		addSkillProjectionPreview(&projection, req.SkillBundles, layout)
	}
	return projection, nil
}

func prepareConfinedSkills(layout Layout, profile runtimeprofile.Profile, req ProjectionRequest) error {
	if err := os.MkdirAll(layout.ProviderHome, 0o700); err != nil {
		return fmt.Errorf("prepare provider home: %w", err)
	}
	if err := projectModeAndUserSkills(layout, req); err != nil {
		return err
	}
	skillsTarget := layout.SkillsRoot
	if req.Sandbox {
		skillsTarget = sandboxTaskSkillsPath
	}
	return PrepareSandboxSkills(layout, profile.Provider, skillsTarget)
}

// ProfileWithModelSnapshot is the shared name for model snapshot
// application during v2 launch planning.
func ProfileWithModelSnapshot(profile runtimeprofile.Profile, snapshot modelprovider.Snapshot) runtimeprofile.Profile {
	return profileWithModelSnapshot(profile, snapshot)
}

func confinedTaskLayout(rootDir, taskID, providerDir string) Layout {
	taskRoot := filepath.Join(rootDir, taskID)
	return Layout{
		TaskRoot:     taskRoot,
		Workdir:      filepath.Join(taskRoot, "workdir"),
		RuntimeHome:  filepath.Join(taskRoot, "runtime-home"),
		ProviderHome: filepath.Join(taskRoot, "runtime-home", providerDir),
		SkillsRoot:   filepath.Join(taskRoot, "skills"),
		Artifacts:    filepath.Join(taskRoot, "artifacts"),
		Logs:         filepath.Join(taskRoot, "logs"),
	}
}

func safeLayoutPathComponent(value string) bool {
	return value != "" && value != "." && value != ".." && filepath.Base(value) == value &&
		!filepath.IsAbs(value) && !strings.ContainsAny(value, `/\\`)
}

func validateExistingConfinedDirectory(root *os.Root, relative string) error {
	current, err := root.OpenRoot(".")
	if err != nil {
		return err
	}
	for _, component := range strings.Split(filepath.Clean(relative), string(filepath.Separator)) {
		info, err := current.Lstat(component)
		if errors.Is(err, os.ErrNotExist) {
			_ = current.Close()
			return nil
		}
		if err != nil {
			_ = current.Close()
			return err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			_ = current.Close()
			return fmt.Errorf("task layout contains a non-directory or symbolic link at %q", relative)
		}
		next, err := current.OpenRoot(component)
		if err != nil {
			_ = current.Close()
			return err
		}
		opened, err := next.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			_ = next.Close()
			_ = current.Close()
			return fmt.Errorf("task layout changed while validating %q", relative)
		}
		_ = current.Close()
		current = next
	}
	_ = current.Close()
	return nil
}

func openConfinedDirectory(root *os.Root, relative string) (*os.Root, error) {
	current, err := root.OpenRoot(".")
	if err != nil {
		return nil, err
	}
	for _, component := range strings.Split(filepath.Clean(relative), string(filepath.Separator)) {
		info, err := current.Lstat(component)
		if errors.Is(err, os.ErrNotExist) {
			if err := current.Mkdir(component, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
				_ = current.Close()
				return nil, err
			}
			info, err = current.Lstat(component)
		}
		if err != nil {
			_ = current.Close()
			return nil, err
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
			_ = current.Close()
			return nil, fmt.Errorf("task layout contains a non-directory or symbolic link at %q", relative)
		}
		next, err := current.OpenRoot(component)
		if err != nil {
			_ = current.Close()
			return nil, err
		}
		opened, err := next.Stat(".")
		if err != nil || !os.SameFile(info, opened) {
			_ = next.Close()
			_ = current.Close()
			return nil, fmt.Errorf("task layout changed while opening %q", relative)
		}
		_ = current.Close()
		current = next
	}
	return current, nil
}

func rejectConfinedSymlink(root *os.Root, relative string) error {
	info, err := root.Lstat(relative)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return fmt.Errorf("task launch file is a symbolic link at %q", relative)
	}
	return nil
}
