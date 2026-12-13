package runner_test

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	goruntime "runtime"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"

	"pentest/internal/modelprovider"
	"pentest/internal/modeskill"
	"pentest/internal/runner"
	"pentest/internal/runtimeprofile"
	"pentest/internal/store"
)

func dshTestCommand(name string) string {
	if goruntime.GOOS == "windows" {
		return `C:\dsh-test-tools\` + name + `.exe`
	}
	return "/usr/local/bin/" + name
}

func TestProjectDSHConfigProjectsProvidersWithoutSecretValues(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	providers := modelprovider.NewService(db)
	provider, err := providers.Create(modelprovider.CreateRequest{
		Name:      "DeepSeek Compatible",
		BaseURL:   "https://api.example.test/v1/",
		Protocols: []modelprovider.Protocol{modelprovider.ProtocolOpenAIChatCompletions},
		Catalog: modelprovider.Catalog{
			Manual:       []string{"deepseek-chat"},
			DefaultModel: "deepseek-chat",
		},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-dsh-projection-secret")

	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	profile := runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields: runtimeprofile.Fields{
			ModelProviderID: provider.ID,
			MCPServers: []runtimeprofile.MCPServer{
				{Name: "local-tools", Mode: runtimeprofile.MCPServerExternal, Command: dshTestCommand("tool-server"), Args: []string{"--safe"}, Env: map[string]string{"Z_ENV": "z", "A_ENV": "a"}},
				{Name: "empty-tools", Mode: runtimeprofile.MCPServerExternal, Command: dshTestCommand("empty-tool-server")},
				{Name: "remote-tools", Mode: runtimeprofile.MCPServerExternal, URL: "https://mcp.example.test/sse"},
			},
			CustomConfigFile: `- id: experimental-example
  config:
    enabled: true
`,
		},
	}
	projection, err := runner.ProjectRuntimeConfig(layout, profile, runner.ProjectionRequest{
		BlackboardMode:              modeskill.ModeDisabled,
		GlobalModelProviderSnapshot: mustSnapshotModelProviders(t, providers),
		ModelProviders:              providers,
	})
	if err != nil {
		t.Fatalf("project DSH config: %v", err)
	}
	raw, err := os.ReadFile(projection.ConfigPath)
	if err != nil {
		t.Fatalf("read patch: %v", err)
	}
	if strings.Contains(string(raw), "sk-dsh-projection-secret") {
		t.Fatalf("patch leaked credential value: %s", raw)
	}
	if strings.Contains(fmt.Sprint(projection.Config), "sk-dsh-projection-secret") {
		t.Fatalf("config preview leaked credential value: %#v", projection.Config)
	}
	var patch []struct {
		ID     string         `yaml:"id"`
		Config map[string]any `yaml:"config"`
	}
	if err := yaml.Unmarshal(raw, &patch); err != nil {
		t.Fatalf("decode patch: %v\n%s", err, raw)
	}
	positions := map[string]int{}
	configs := map[string]map[string]any{}
	for index, entry := range patch {
		positions[entry.ID] = index
		configs[entry.ID] = entry.Config
	}
	for _, id := range []string{"sandbox-policy", "approval", "experimental-example", "llm-pi-ai", "agent-default-model", "acp"} {
		if _, ok := positions[id]; !ok {
			t.Fatalf("patch missing %q: %s", id, raw)
		}
	}
	if !(positions["llm-pi-ai"] < positions["experimental-example"] && positions["sandbox-policy"] < positions["experimental-example"]) {
		t.Fatalf("patch ordering = %#v", positions)
	}
	if configs["sandbox-policy"]["mode"] != "danger-full-access" || configs["approval"]["policy"] != "never" {
		t.Fatalf("noninteractive defaults = %#v %#v", configs["sandbox-policy"], configs["approval"])
	}
	llmProviders, ok := configs["llm-pi-ai"]["providers"].(map[string]any)
	if !ok {
		t.Fatalf("providers shape = %#v", configs["llm-pi-ai"])
	}
	projectedProvider, ok := llmProviders[provider.ID].(map[string]any)
	if !ok {
		t.Fatalf("missing provider %q in %#v", provider.ID, llmProviders)
	}
	if projectedProvider["apiKeyEnv"] != provider.APIKeyEnv {
		t.Fatalf("apiKeyEnv = %#v, want env reference %q", projectedProvider["apiKeyEnv"], provider.APIKeyEnv)
	}
	if projectedProvider["apiKey"] != nil {
		t.Fatalf("inline apiKey projected: %#v", projectedProvider)
	}
	if projectedProvider["baseURL"] != "https://api.example.test/v1" {
		t.Fatalf("baseURL = %#v", projectedProvider["baseURL"])
	}
	models, ok := projectedProvider["models"].([]any)
	if !ok || len(models) != 1 {
		t.Fatalf("models = %#v", projectedProvider["models"])
	}
	modelEntry, ok := models[0].(map[string]any)
	if !ok {
		t.Fatalf("model entry = %#v", models[0])
	}
	if _, present := modelEntry["reasoningEfforts"]; present {
		t.Fatalf("generated model entry invented unsupported reasoning efforts: %#v", modelEntry)
	}
	if configs["agent-default-model"]["provider"] != provider.ID || configs["agent-default-model"]["model"] != "deepseek-chat" {
		t.Fatalf("default model config = %#v", configs["agent-default-model"])
	}
	if configs["acp"]["provider"] != provider.ID || configs["acp"]["model"] != "deepseek-chat" {
		t.Fatalf("acp model config = %#v", configs["acp"])
	}
	if projection.ResolvedProfile.Fields.Env["DSH_PROVIDER_ID"] != provider.ID {
		t.Fatalf("DSH_PROVIDER_ID = %q", projection.ResolvedProfile.Fields.Env["DSH_PROVIDER_ID"])
	}
	projectedIDs, ok := projection.Config["projected_model_provider_ids"].([]string)
	if !ok || len(projectedIDs) != 1 || projectedIDs[0] != provider.ID {
		t.Fatalf("projected_model_provider_ids = %#v", projection.Config["projected_model_provider_ids"])
	}
	mcpRaw, err := os.ReadFile(filepath.Join(layout.ProviderHome, "mcp.json"))
	if err != nil {
		t.Fatalf("read MCP config: %v", err)
	}
	mcpText := string(mcpRaw)
	commandJSON, err := json.Marshal(dshTestCommand("tool-server"))
	if err != nil {
		t.Fatal(err)
	}
	for _, required := range []string{`"name": "local-tools"`, `"command": ` + string(commandJSON), `"name": "A_ENV"`, `"name": "Z_ENV"`, `"type": "http"`, `"url": "https://mcp.example.test/sse"`} {
		if !strings.Contains(mcpText, required) {
			t.Fatalf("MCP config missing %s: %s", required, mcpText)
		}
	}
	if strings.Index(mcpText, `"name": "A_ENV"`) > strings.Index(mcpText, `"name": "Z_ENV"`) {
		t.Fatalf("MCP env entries are not deterministic: %s", mcpText)
	}
	var mcpDoc struct {
		MCPServers []struct {
			Name string   `json:"name"`
			Args []string `json:"args"`
		} `json:"mcpServers"`
	}
	if err := json.Unmarshal(mcpRaw, &mcpDoc); err != nil {
		t.Fatalf("decode MCP config: %v", err)
	}
	for _, server := range mcpDoc.MCPServers {
		if server.Name == "empty-tools" && server.Args == nil {
			t.Fatalf("argument-free MCP server serialized args as null: %s", mcpText)
		}
	}
}

func TestProjectDSHConfigUsesPinnedProtocolForSelectedProvider(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "pentest.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	providers := modelprovider.NewService(db)
	provider, err := providers.Create(modelprovider.CreateRequest{
		Name: "Split Endpoint",
		Endpoints: []modelprovider.Endpoint{
			{Protocol: modelprovider.ProtocolOpenAIResponses, BaseURL: "https://api.example.test/api/v4"},
			{Protocol: modelprovider.ProtocolAnthropicMessages, BaseURL: "https://api.example.test/anthropic"},
		},
		Catalog: modelprovider.Catalog{Manual: []string{"claude-test"}, DefaultModel: "claude-test"},
	})
	if err != nil {
		t.Fatalf("create provider: %v", err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-dsh-pinned-secret")
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh-pinned", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	projection, err := runner.ProjectRuntimeConfig(layout, runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields: runtimeprofile.Fields{
			ModelProviderID:       provider.ID,
			ModelProviderProtocol: string(modelprovider.ProtocolAnthropicMessages),
		},
	}, runner.ProjectionRequest{
		BlackboardMode:              modeskill.ModeDisabled,
		GlobalModelProviderSnapshot: mustSnapshotModelProviders(t, providers),
		ModelProviders:              providers,
	})
	if err != nil {
		t.Fatalf("project DSH config: %v", err)
	}
	var patch []struct {
		ID     string         `yaml:"id"`
		Config map[string]any `yaml:"config"`
	}
	raw, err := os.ReadFile(projection.ConfigPath)
	if err != nil {
		t.Fatalf("read patch: %v", err)
	}
	if err := yaml.Unmarshal(raw, &patch); err != nil {
		t.Fatalf("decode patch: %v", err)
	}
	var providersConfig map[string]any
	for _, entry := range patch {
		if entry.ID == "llm-pi-ai" {
			providersConfig, _ = entry.Config["providers"].(map[string]any)
		}
	}
	projected, _ := providersConfig[provider.ID].(map[string]any)
	if projected["api"] != "anthropic-messages" || projected["baseURL"] != "https://api.example.test/anthropic" {
		t.Fatalf("selected provider projection = %#v", projected)
	}
}

func TestProjectDSHConfigRejectsSecretLikeCustomPatchValue(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh-secret", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	_, err = runner.ProjectRuntimeConfig(layout, runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields: runtimeprofile.Fields{
			Model:    "deepseek-chat",
			Endpoint: "https://api.example.test/v1",
			CustomConfigFile: `- id: llm-pi-ai
  config:
    providers:
      custom:
        apiKey: sk-projection-secret-12345
`,
		},
	}, runner.ProjectionRequest{
		BlackboardMode:              modeskill.ModeDisabled,
		GlobalModelProviderSnapshot: runner.CloneGlobalModelProviderSnapshot(nil),
	})
	if err == nil {
		t.Fatal("expected secret-like custom patch to be rejected")
	}
}

func TestProjectDSHConfigRejectsJavaScriptPatchExpressions(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh-js", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	_, err = runner.ProjectRuntimeConfig(layout, runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields: runtimeprofile.Fields{
			Model:            "deepseek-chat",
			Endpoint:         "https://api.example.test/v1",
			CustomConfigFile: "- id: experimental\n  config:\n    value: !!js process.env.X\n",
		},
	}, runner.ProjectionRequest{
		BlackboardMode:              modeskill.ModeDisabled,
		GlobalModelProviderSnapshot: runner.CloneGlobalModelProviderSnapshot(nil),
	})
	if err == nil || !strings.Contains(err.Error(), "!!js expressions are not supported") {
		t.Fatalf("error = %v", err)
	}
}

func TestProjectDSHConfigRejectsRelativeMCPCommand(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh-mcp", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	_, err = runner.ProjectRuntimeConfig(layout, runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields: runtimeprofile.Fields{
			Model: "deepseek-chat", Endpoint: "https://api.example.test/v1",
			MCPServers: []runtimeprofile.MCPServer{{Name: "tools", Command: "tool-server"}},
		},
	}, runner.ProjectionRequest{
		BlackboardMode:              modeskill.ModeDisabled,
		GlobalModelProviderSnapshot: runner.CloneGlobalModelProviderSnapshot(nil),
	})
	if err == nil || !strings.Contains(err.Error(), "requires an absolute command path") {
		t.Fatalf("error = %v", err)
	}
}

func TestProjectedConfigTextDSHIncludesStructuredPatchAndCustomEntries(t *testing.T) {
	profile := runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields: runtimeprofile.Fields{
			Model: "deepseek-chat", Endpoint: "https://api.example.test/v1",
			CustomConfigFile: "- id: approval\n  config:\n    policy: ask\n",
		},
	}
	text, err := runner.ProjectedConfigTextWith(runtimeprofile.ProviderDSH, profile, runner.ProjectionRequest{
		GlobalModelProviderSnapshot: runner.CloneGlobalModelProviderSnapshot(nil),
	})
	if err != nil {
		t.Fatalf("projected text: %v", err)
	}
	for _, required := range []string{"id: sandbox-policy", "id: llm-pi-ai", "id: approval", "policy: ask"} {
		if !strings.Contains(text, required) {
			t.Fatalf("projected text missing %q:\n%s", required, text)
		}
	}
	if strings.Count(text, "id: approval") != 2 {
		t.Fatalf("custom approval entry did not remain a separate overriding patch entry:\n%s", text)
	}
	if strings.Contains(text, "sk-") {
		t.Fatalf("projected text contains secret-shaped material:\n%s", text)
	}
}

func TestProjectDSHConfigAcceptsInsertPatchEntries(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatalf("prepare layout: %v", err)
	}
	profile := runtimeprofile.Profile{Provider: runtimeprofile.ProviderDSH, Fields: runtimeprofile.Fields{
		Model: "deepseek-chat", Endpoint: "https://api.example.test/v1",
		CustomConfigFile: "- insert:\n    - id: custom-plugin\n      name: example-plugin\n",
	}}
	projection, err := runner.ProjectRuntimeConfig(layout, profile, runner.ProjectionRequest{
		BlackboardMode:              modeskill.ModeDisabled,
		GlobalModelProviderSnapshot: runner.CloneGlobalModelProviderSnapshot(nil),
	})
	if err != nil {
		t.Fatalf("project insert patch: %v", err)
	}
	patch := projection.Config["patch"].([]any)
	last := patch[len(patch)-1].(map[string]any)
	if _, ok := last["insert"].([]any); !ok {
		t.Fatalf("insert entry not preserved: %#v", last)
	}
}

func TestProjectDSHConfigRejectsMaterializedCredentialCopiedIntoCustomPatch(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh-secret", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatal(err)
	}
	profile := runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields: runtimeprofile.Fields{
			Model:    "custom-model",
			Endpoint: "https://api.example.test/v1",
			APIKeys:  map[string]string{"CUSTOM_API_KEY": "opaque-materialized-credential"},
			CustomConfigFile: `- id: llm-pi-ai
  config:
    providers:
      custom:
        example: opaque-materialized-credential
`,
		},
	}
	_, err = runner.ProjectRuntimeConfig(layout, profile, runner.ProjectionRequest{
		BlackboardMode:              modeskill.ModeDisabled,
		GlobalModelProviderSnapshot: runner.CloneGlobalModelProviderSnapshot(nil),
	})
	if err == nil || !strings.Contains(err.Error(), "materialized credential") {
		t.Fatalf("err = %v", err)
	}
}

func TestLaunchProcessEnvDSHProjectsInterfaceAuthAndOmittedStripsIt(t *testing.T) {
	layout, err := runner.PrepareTaskLayout(t.TempDir(), "task-dsh-auth", runtimeprofile.ProviderDSH)
	if err != nil {
		t.Fatal(err)
	}
	dshProfile := runtimeprofile.Profile{Provider: runtimeprofile.ProviderDSH}
	ctx := runner.RuntimeOwnerContext{InterfaceToken: "continuation-cap-secret"}
	dshEnv := runner.LaunchProcessEnv(layout, dshProfile, true, ctx)
	if dshEnv["PENTEST_INTERFACE_TOKEN"] != "continuation-cap-secret" {
		t.Fatalf("PENTEST_INTERFACE_TOKEN = %q", dshEnv["PENTEST_INTERFACE_TOKEN"])
	}
	if dshEnv["PENTEST_INTERFACE_AUTH"] != "continuation-cap-secret" {
		t.Fatalf("PENTEST_INTERFACE_AUTH = %q, want continuation-cap-secret", dshEnv["PENTEST_INTERFACE_AUTH"])
	}

	piEnv := runner.LaunchProcessEnv(layout, runtimeprofile.Profile{Provider: runtimeprofile.ProviderPi}, true, ctx)
	if _, ok := piEnv["PENTEST_INTERFACE_AUTH"]; ok {
		t.Fatalf("non-DSH provider unexpectedly projected PENTEST_INTERFACE_AUTH")
	}

	omittedProfile := runtimeprofile.Profile{
		Provider: runtimeprofile.ProviderDSH,
		Fields:   runtimeprofile.Fields{Env: map[string]string{"PENTEST_INTERFACE_AUTH": "stale-auth"}},
	}
	omittedEnv, err := runner.LaunchProcessEnvWithCredentials(layout, omittedProfile, true, ctx, runner.ProjectionRequest{
		BlackboardProjection:    runner.BlackboardProjectionOmitted,
		MaterializedCredentials: map[string]string{"PENTEST_INTERFACE_AUTH": "stale-cred"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := omittedEnv["PENTEST_INTERFACE_AUTH"]; ok {
		t.Fatalf("Omitted Blackboard projection leaked PENTEST_INTERFACE_AUTH")
	}
}
