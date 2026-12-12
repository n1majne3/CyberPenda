package daemon

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/project"
	"pentest/internal/runtimeconfig"
	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
	"pentest/internal/testsupport/fakeprovider"
)

type providerDefaultLaunchFixture struct {
	server     *Server
	factory    *recordingProviderSessionFactory
	projectID  string
	providerID string
}

func newProviderDefaultLaunchFixture(t *testing.T) providerDefaultLaunchFixture {
	t.Helper()
	root := t.TempDir()
	session := fakeprovider.New(fakeprovider.Config{Capabilities: runtimeplugin.Capabilities{PersistentSession: true, SendTurn: true}})
	factory := &recordingProviderSessionFactory{session: session, adapter: &persistentTestAdapter{}}
	server, err := NewServer(Config{
		DBPath: filepath.Join(root, "pentest.db"), RuntimeRoot: filepath.Join(root, "runs"),
		DisableBuiltinSkills: true, ProviderSessionFactory: factory,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = server.Close() })
	createdProject, err := server.projects.Create("Provider default", "", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})
	if err != nil {
		t.Fatal(err)
	}

	providerBody := []byte(`{
		"name":"Ordered Provider","base_url":"https://api.example.test/v1","protocols":["openai_responses"],
		"catalog":{"manual":["catalog-first","profile-model","provider-default","launch-model"],"default_model":"provider-default"}
	}`)
	providerResponse := httptest.NewRecorder()
	providerRequest := httptest.NewRequest(http.MethodPost, "/api/model-providers", bytes.NewReader(providerBody))
	providerRequest.Header.Set("Content-Type", "application/json")
	server.ServeHTTP(providerResponse, providerRequest)
	if providerResponse.Code != http.StatusCreated {
		t.Fatalf("create provider status=%d body=%s", providerResponse.Code, providerResponse.Body.String())
	}
	var provider struct {
		ID        string `json:"id"`
		APIKeyEnv string `json:"api_key_env"`
	}
	if err := json.NewDecoder(providerResponse.Body).Decode(&provider); err != nil {
		t.Fatal(err)
	}
	t.Setenv(provider.APIKeyEnv, "sk-test")
	return providerDefaultLaunchFixture{server: server, factory: factory, projectID: createdProject.ID, providerID: provider.ID}
}

func postProviderDefaultPreflight(t *testing.T, fixture providerDefaultLaunchFixture, payload map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(payload)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+fixture.projectID+"/preflight", bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	fixture.server.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("preflight status=%d body=%s", response.Code, response.Body.String())
	}
	var result struct {
		Pass          bool `json:"pass"`
		ModelProvider *struct {
			Model string `json:"model"`
		} `json:"model_provider"`
	}
	if err := json.NewDecoder(response.Body).Decode(&result); err != nil {
		t.Fatal(err)
	}
	if !result.Pass || result.ModelProvider == nil {
		t.Fatalf("preflight pass=%v modelProvider=%#v", result.Pass, result.ModelProvider)
	}
	return result.ModelProvider.Model
}

type createdProviderDefaultTask struct {
	id       string
	snapshot runtimeconfig.RuntimeConfigurationSnapshot
}

func createProviderDefaultTask(t *testing.T, fixture providerDefaultLaunchFixture, payload map[string]any) createdProviderDefaultTask {
	t.Helper()
	payload["type"] = "pentest"
	payload["goal"] = "inspect example.com"
	raw, _ := json.Marshal(payload)
	response := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+fixture.projectID+"/tasks", bytes.NewReader(raw))
	request.Header.Set("Content-Type", "application/json")
	fixture.server.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("create task status=%d body=%s", response.Code, response.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	versions, err := fixture.server.tasks.RuntimeConfigVersions(created.ID)
	if err != nil || len(versions) == 0 {
		t.Fatalf("RuntimeConfigVersions len=%d err=%v", len(versions), err)
	}
	snapshot, err := decodeRuntimeSnapshot(versions[len(versions)-1].Config)
	if err != nil {
		t.Fatal(err)
	}
	return createdProviderDefaultTask{id: created.ID, snapshot: snapshot}
}

func hostLaunchPayload(fixture providerDefaultLaunchFixture) map[string]any {
	return map[string]any{
		"runtime_plugin_id": "codex", "model_provider_id": fixture.providerID, "reasoning_effort": "high",
		"runner": "host", "host_browser_enabled": false,
		"run_controls": map[string]any{"host_activated": true, "blackboard_mode": "working_graph"},
	}
}

func TestDirectLaunchWithoutModelResolvesProviderDefaultAcrossAuthorityChain(t *testing.T) {
	fixture := newProviderDefaultLaunchFixture(t)
	payload := hostLaunchPayload(fixture)
	if _, present := payload["model"]; present {
		t.Fatal("test payload must omit the explicit Launch Model Override")
	}
	if got := postProviderDefaultPreflight(t, fixture, payload); got != "provider-default" {
		t.Fatalf("preflight model = %q, want provider-default", got)
	}

	created := createProviderDefaultTask(t, fixture, payload)
	snapshot := created.snapshot
	if snapshot.TurnSelection.Model != "provider-default" || snapshot.ModelProvider.Model != "provider-default" {
		t.Fatalf("snapshot turn=%#v provider=%#v", snapshot.TurnSelection, snapshot.ModelProvider)
	}
	requests := fixture.factory.Requests()
	if len(requests) != 1 || requests[0].Facts.Model != "provider-default" {
		t.Fatalf("provider session launch facts = %#v", requests)
	}
	settingsPath := requests[0].Facts.SettingsPath
	if !filepath.IsAbs(settingsPath) {
		settingsPath = filepath.Clean(filepath.Join(requests[0].Facts.HostTaskRoot, "workdir", settingsPath))
	}
	config, err := os.ReadFile(settingsPath)
	if err != nil {
		t.Fatalf("read projected codex config: %v", err)
	}
	if !strings.Contains(string(config), `model = "provider-default"`) {
		t.Fatalf("projected codex config does not pin provider default:\n%s", config)
	}

	patch := httptest.NewRequest(http.MethodPatch, "/api/model-providers/"+fixture.providerID, bytes.NewReader([]byte(`{
		"catalog":{"manual":["catalog-first","profile-model","provider-default","provider-default-new"],"default_model":"provider-default-new"}
	}`)))
	patchResponse := httptest.NewRecorder()
	fixture.server.ServeHTTP(patchResponse, patch)
	if patchResponse.Code != http.StatusOK {
		t.Fatalf("patch provider status=%d body=%s", patchResponse.Code, patchResponse.Body.String())
	}
	versions, err := fixture.server.tasks.RuntimeConfigVersions(created.id)
	if err != nil || len(versions) == 0 {
		t.Fatalf("RuntimeConfigVersions after provider edit len=%d err=%v", len(versions), err)
	}
	persisted, err := decodeRuntimeSnapshot(versions[len(versions)-1].Config)
	if err != nil {
		t.Fatal(err)
	}
	if persisted.TurnSelection.Model != "provider-default" || persisted.ModelProvider.Model != "provider-default" {
		t.Fatalf("provider edit mutated owner-local snapshot: %#v", persisted)
	}
}

func TestDirectLaunchExplicitModelChoiceWinsOverProviderDefault(t *testing.T) {
	fixture := newProviderDefaultLaunchFixture(t)
	payload := hostLaunchPayload(fixture)
	payload["model"] = "catalog-first"
	if got := postProviderDefaultPreflight(t, fixture, payload); got != "catalog-first" {
		t.Fatalf("preflight model = %q, want catalog-first", got)
	}
	snapshot := createProviderDefaultTask(t, fixture, payload).snapshot
	if snapshot.TurnSelection.Model != "catalog-first" || snapshot.ModelProvider.Model != "catalog-first" {
		t.Fatalf("snapshot turn=%#v provider=%#v", snapshot.TurnSelection, snapshot.ModelProvider)
	}
}

func TestPresetLaunchKeepsProfileAndLaunchModelPrecedence(t *testing.T) {
	fixture := newProviderDefaultLaunchFixture(t)
	withoutOverride, err := fixture.server.profiles.Create("No model override", runtimeprofile.ProviderCodex, runtimeprofile.Fields{ModelProviderID: fixture.providerID})
	if err != nil {
		t.Fatal(err)
	}
	withOverride, err := fixture.server.profiles.Create("Profile model override", runtimeprofile.ProviderCodex, runtimeprofile.Fields{ModelProviderID: fixture.providerID, ModelOverride: "profile-model"})
	if err != nil {
		t.Fatal(err)
	}
	base := func(profileID string) map[string]any {
		return map[string]any{
			"runtime_profile_id": profileID, "reasoning_effort": "high",
			"runner": "host", "host_browser_enabled": false,
			"run_controls": map[string]any{"host_activated": true, "blackboard_mode": "working_graph"},
		}
	}
	tests := []struct {
		name        string
		profileID   string
		launchModel string
		want        string
	}{
		{name: "profile without override uses provider default", profileID: withoutOverride.ID, want: "provider-default"},
		{name: "profile override beats provider default", profileID: withOverride.ID, want: "profile-model"},
		{name: "launch override beats profile override", profileID: withOverride.ID, launchModel: "launch-model", want: "launch-model"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			payload := base(test.profileID)
			if test.launchModel != "" {
				payload["model"] = test.launchModel
			}
			if got := postProviderDefaultPreflight(t, fixture, payload); got != test.want {
				t.Fatalf("preflight model = %q, want %q", got, test.want)
			}
		})
	}

	payload := base(withOverride.ID)
	snapshot := createProviderDefaultTask(t, fixture, payload).snapshot
	if snapshot.TurnSelection.Model != "profile-model" || snapshot.ModelProvider.Model != "profile-model" {
		t.Fatalf("preset snapshot turn=%#v provider=%#v", snapshot.TurnSelection, snapshot.ModelProvider)
	}
}

func TestSessionLaunchSharesAbsentProviderDefaultSemantics(t *testing.T) {
	fixture := newProviderDefaultLaunchFixture(t)
	payload := map[string]any{
		"runtime_plugin_id": "codex", "model_provider_id": fixture.providerID, "reasoning_effort": "high",
		"runner": "host", "host_activated": true, "host_browser_enabled": false,
		"run_controls": map[string]any{"host_activated": true, "blackboard_mode": "disabled"},
	}
	preflightRaw, _ := json.Marshal(payload)
	preflightResponse := httptest.NewRecorder()
	preflightRequest := httptest.NewRequest(http.MethodPost, "/api/sessions/preflight", bytes.NewReader(preflightRaw))
	preflightRequest.Header.Set("Content-Type", "application/json")
	fixture.server.ServeHTTP(preflightResponse, preflightRequest)
	if preflightResponse.Code != http.StatusOK {
		t.Fatalf("session preflight status=%d body=%s", preflightResponse.Code, preflightResponse.Body.String())
	}
	var preflight struct {
		Pass          bool `json:"pass"`
		ModelProvider *struct {
			Model string `json:"model"`
		} `json:"model_provider"`
	}
	if err := json.NewDecoder(preflightResponse.Body).Decode(&preflight); err != nil {
		t.Fatal(err)
	}
	if !preflight.Pass || preflight.ModelProvider == nil || preflight.ModelProvider.Model != "provider-default" {
		t.Fatalf("session preflight model provider = %#v pass=%v", preflight.ModelProvider, preflight.Pass)
	}

	payload["input"] = "inspect the target"
	createRaw, _ := json.Marshal(payload)
	createResponse := httptest.NewRecorder()
	createRequest := httptest.NewRequest(http.MethodPost, "/api/sessions", bytes.NewReader(createRaw))
	createRequest.Header.Set("Content-Type", "application/json")
	fixture.server.ServeHTTP(createResponse, createRequest)
	if createResponse.Code != http.StatusCreated {
		t.Fatalf("create session status=%d body=%s", createResponse.Code, createResponse.Body.String())
	}
	var created struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(createResponse.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	versions, err := fixture.server.sessions.RuntimeConfigVersions(created.ID)
	if err != nil || len(versions) == 0 {
		t.Fatalf("session RuntimeConfigVersions len=%d err=%v", len(versions), err)
	}
	snapshot, err := decodeRuntimeSnapshot(versions[len(versions)-1].Config)
	if err != nil {
		t.Fatal(err)
	}
	if snapshot.TurnSelection.Model != "provider-default" || snapshot.ModelProvider.Model != "provider-default" {
		t.Fatalf("session snapshot turn=%#v provider=%#v", snapshot.TurnSelection, snapshot.ModelProvider)
	}
}
