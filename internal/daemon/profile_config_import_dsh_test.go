package daemon_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDSHProjectedMergedAndImportedConfigJourney(t *testing.T) {
	server := newImportTestServer(t)
	t.Setenv("MIMO_API_KEY", "sk-test-not-a-real-key")

	providerResp := httptest.NewRecorder()
	server.ServeHTTP(providerResp, httptest.NewRequest(http.MethodPost, "/api/model-providers", bytes.NewReader([]byte(`{
		"name":"MiMo",
		"base_url":"https://api.example.test/v1",
		"protocols":["openai_responses"],
		"catalog":{"manual":["mimo-v2-pro"],"default_model":"mimo-v2-pro"}
	}`))))
	if providerResp.Code != http.StatusCreated {
		t.Fatalf("create provider status %d body %s", providerResp.Code, providerResp.Body.String())
	}
	var provider struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(providerResp.Body.Bytes(), &provider); err != nil {
		t.Fatal(err)
	}

	profileResp := httptest.NewRecorder()
	server.ServeHTTP(profileResp, httptest.NewRequest(http.MethodPost, "/api/runtime-profiles", bytes.NewReader([]byte(
		`{"name":"DSH","provider":"dsh","fields":{"model_provider_id":"`+provider.ID+`"}}`,
	))))
	if profileResp.Code != http.StatusCreated {
		t.Fatalf("create profile status %d body %s", profileResp.Code, profileResp.Body.String())
	}
	var profile struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(profileResp.Body.Bytes(), &profile); err != nil {
		t.Fatal(err)
	}

	projectedResp := httptest.NewRecorder()
	server.ServeHTTP(projectedResp, httptest.NewRequest(http.MethodGet, "/api/runtime-profiles/"+profile.ID+"/projected-config", nil))
	if projectedResp.Code != http.StatusOK {
		t.Fatalf("projected-config status %d body %s", projectedResp.Code, projectedResp.Body.String())
	}
	var projected struct {
		Format string `json:"format"`
		Text   string `json:"text"`
	}
	if err := json.Unmarshal(projectedResp.Body.Bytes(), &projected); err != nil {
		t.Fatal(err)
	}
	if projected.Format != "yaml" || !strings.Contains(projected.Text, "llm-pi-ai") || !strings.Contains(projected.Text, "apiKeyEnv: MIMO_API_KEY") {
		t.Fatalf("projected DSH patch format=%q text=%q", projected.Format, projected.Text)
	}
	if strings.Contains(projected.Text, "sk-test-not-a-real-key") {
		t.Fatal("projected patch leaked credential value")
	}

	assertDSHMergedLen := func(want int) {
		t.Helper()
		mergedResp := httptest.NewRecorder()
		server.ServeHTTP(mergedResp, httptest.NewRequest(http.MethodGet, "/api/runtime-profiles/"+profile.ID+"/merged-config-preview", nil))
		if mergedResp.Code != http.StatusOK {
			t.Fatalf("merged-config-preview status %d body %s", mergedResp.Code, mergedResp.Body.String())
		}
		var merged struct {
			Merged []any `json:"merged"`
		}
		if err := json.Unmarshal(mergedResp.Body.Bytes(), &merged); err != nil {
			t.Fatalf("merged preview is not a DSH patch sequence: %v", err)
		}
		if len(merged.Merged) != want {
			t.Fatalf("merged patch entries = %d, want %d: %#v", len(merged.Merged), want, merged.Merged)
		}
	}
	assertDSHMergedLen(5)

	edited := strings.TrimRight(projected.Text, "\n") + "\n- id: approval\n  config:\n    policy: ask\n"
	importBody, err := json.Marshal(map[string]string{"config_text": edited})
	if err != nil {
		t.Fatal(err)
	}
	importResp := httptest.NewRecorder()
	server.ServeHTTP(importResp, httptest.NewRequest(http.MethodPost, "/api/runtime-profiles/"+profile.ID+"/import-config", bytes.NewReader(importBody)))
	if importResp.Code != http.StatusOK {
		t.Fatalf("import-config status %d body %s", importResp.Code, importResp.Body.String())
	}
	var imported struct {
		Profile struct {
			Fields struct {
				CustomConfigFile string `json:"custom_config_file"`
			} `json:"fields"`
		} `json:"profile"`
	}
	if err := json.Unmarshal(importResp.Body.Bytes(), &imported); err != nil {
		t.Fatal(err)
	}
	custom := imported.Profile.Fields.CustomConfigFile
	if !strings.Contains(custom, "policy: ask") || strings.Contains(custom, "sandbox-policy") {
		t.Fatalf("custom patch remainder = %q", custom)
	}
	assertDSHMergedLen(6)
}
