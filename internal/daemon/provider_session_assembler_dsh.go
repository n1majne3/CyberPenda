package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"pentest/internal/runtime"
	"pentest/internal/runtimeplugin"
)

type dshAssembler struct {
	plugins           *runtimeplugin.Registry
	sandboxBridge     string
	resolveHostBridge func() (string, error)
}

func (a dshAssembler) HostCommand(assembly providerSessionAssembly) (string, []string, error) {
	if strings.TrimSpace(assembly.env["DSH_HOME"]) == "" {
		return "", nil, fmt.Errorf("host dsh requires projected DSH_HOME")
	}
	providerBinary, err := assembly.providerBinary(a.plugins, assembly.request.Provider)
	if err != nil {
		return "", nil, err
	}
	program, err := a.resolveHostBridge()
	if err != nil {
		return "", nil, err
	}
	settingsPath := strings.TrimSpace(assembly.facts().SettingsPath)
	if settingsPath == "" {
		return "", nil, fmt.Errorf("dsh projected patch path is required")
	}
	if len(assembly.facts().CustomArgs) != 0 {
		return "", nil, fmt.Errorf("dsh acp accepts no custom CLI arguments; use custom configuration instead")
	}
	args := []string{
		"--provider", "dsh", "--mcp-config", dshMCPConfigPath(settingsPath), "--",
		providerBinary, "--patch", settingsPath, "--profile", "acp",
	}
	return program, args, nil
}

func (a dshAssembler) SandboxCommand(assembly providerSessionAssembly) ([]string, error) {
	providerBinary, err := assembly.providerBinary(a.plugins, assembly.request.Provider)
	if err != nil {
		return nil, err
	}
	settingsPath := strings.TrimSpace(assembly.facts().SettingsPath)
	if settingsPath == "" {
		return nil, fmt.Errorf("dsh projected patch path is required")
	}
	if len(assembly.facts().CustomArgs) != 0 {
		return nil, fmt.Errorf("dsh acp accepts no custom CLI arguments; use custom configuration instead")
	}
	args := []string{
		a.sandboxBridge, "--provider", "dsh", "--mcp-config", dshMCPConfigPath(settingsPath), "--",
		providerBinary, "--patch", settingsPath, "--profile", "acp",
	}
	return args, nil
}

func (a dshAssembler) Setup(ctx context.Context, bridge productionBridgeTransport, assembly providerSessionAssembly) (providerSessionSetup, error) {
	params := map[string]any{
		"cwd":               strings.TrimSpace(assembly.facts().Workdir),
		"native_session_id": strings.TrimSpace(assembly.request.Continuation.NativeSessionID),
	}
	raw, err := json.Marshal(params)
	if err != nil {
		return providerSessionSetup{}, err
	}
	setupResponse, err := sendProviderSetupRPC(ctx, bridge, runtime.SandboxBridgeRequest{ID: "setup:session", Method: "dsh/session_start", Params: raw})
	if err != nil {
		return providerSessionSetup{}, err
	}
	var state struct {
		SessionID   string `json:"session_id"`
		SessionPath string `json:"session_path"`
	}
	if err := json.Unmarshal(setupResponse.Result, &state); err != nil {
		return providerSessionSetup{}, fmt.Errorf("parse dsh setup response: %w", err)
	}
	sessionID, sessionPath := strings.TrimSpace(state.SessionID), strings.TrimSpace(state.SessionPath)
	if durable := strings.TrimSpace(assembly.request.Continuation.NativeSessionID); durable != "" && sessionID != "" && durable != sessionID {
		return providerSessionSetup{}, fmt.Errorf("provider session resume identity changed")
	}
	if sessionID == "" {
		return providerSessionSetup{}, fmt.Errorf("provider session identity unavailable")
	}
	if assembly.request.Runner == "sandbox" {
		sessionPath = hostPathFromSandboxTaskPath(sessionPath, assembly.facts().HostTaskRoot)
	}
	capabilities, err := manifestSessionCapabilities(a.plugins, assembly.request.Provider)
	if err != nil {
		return providerSessionSetup{}, err
	}
	mcpPath := dshMCPConfigPath(strings.TrimSpace(assembly.facts().SettingsPath))
	if assembly.request.Runner == "sandbox" {
		mcpPath = hostPathFromSandboxTaskPath(mcpPath, assembly.facts().HostTaskRoot)
	}
	secretValues := runtime.SecretValuesFromEnv(assembly.facts().Env, providerCredentialEnvValues(assembly.facts()))
	secretValues = append(secretValues, runtime.DSHMCPSecretValues(mcpPath)...)
	return providerSessionSetup{
		Session: runtime.NewDSHProviderSession(runtime.DSHProviderSessionConfig{
			Transport: bridge, SessionID: sessionID, Capabilities: capabilities,
			SecretValues: secretValues,
		}),
		NativePath: sessionPath,
	}, nil
}

func (dshAssembler) HostStartError(_ string, err error) error { return err }

func (a dshAssembler) HostTeardown(assembly providerSessionAssembly) func(context.Context) {
	providerHome := strings.TrimSpace(assembly.env["DSH_HOME"])
	if providerHome == "" {
		return nil
	}
	return func(context.Context) {
		_ = os.Remove(filepath.Join(providerHome, "mcp.json"))
	}
}

func dshMCPConfigPath(settingsPath string) string {
	if strings.TrimSpace(settingsPath) == "" {
		return ""
	}
	return path.Join(path.Dir(filepath.ToSlash(settingsPath)), "mcp.json")
}

func hostPathFromSandboxTaskPath(value, hostTaskRoot string) string {
	value = strings.TrimSpace(value)
	hostTaskRoot = strings.TrimSpace(hostTaskRoot)
	if value == "" || hostTaskRoot == "" || !strings.HasPrefix(value, "/task/") {
		return value
	}
	return filepath.Join(hostTaskRoot, filepath.FromSlash(strings.TrimPrefix(value, "/task/")))
}

var _ providerSessionAssembler = dshAssembler{}

func providerCredentialEnvValues(facts ProviderSessionLaunchFacts) map[string]string {
	if len(facts.CredentialEnvNames) == 0 || len(facts.Env) == 0 {
		return nil
	}
	values := make(map[string]string, len(facts.CredentialEnvNames))
	for _, name := range facts.CredentialEnvNames {
		name = strings.TrimSpace(name)
		if name == "" {
			continue
		}
		if value := facts.Env[name]; strings.TrimSpace(value) != "" {
			values[name] = value
		}
	}
	return values
}
