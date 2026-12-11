package daemon_test

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestModelProviderAPIListModelsUsesDraftWithoutSaving(t *testing.T) {
	var refreshURL string
	var authHeader string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		refreshURL = r.URL.String()
		authHeader = r.Header.Get("Authorization")
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(`{"data":[{"id":"draft-model"}]}`)),
			Header:     http.Header{},
		}, nil
	})
	server := newRefreshServer(t, transport)

	list := httptest.NewRequest(http.MethodPost, "/api/model-providers/list-models", bytes.NewReader([]byte(`{
		"endpoints":[{"protocol":"openai_chat_completions","base_url":"https://chat.example.test/openai/v1"}],
		"api_key":"sk-draft"
	}`)))
	resp := httptest.NewRecorder()
	server.ServeHTTP(resp, list)
	if resp.Code != http.StatusOK {
		t.Fatalf("list models status %d body %s", resp.Code, resp.Body.String())
	}
	if refreshURL != "https://chat.example.test/v1/models" {
		t.Fatalf("refresh URL = %q, want chat-completions origin plus /v1/models", refreshURL)
	}
	if authHeader != "Bearer sk-draft" {
		t.Fatalf("authorization = %q", authHeader)
	}
	var listed struct {
		Models []string `json:"models"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&listed); err != nil {
		t.Fatalf("decode model list: %v", err)
	}
	if len(listed.Models) != 1 || listed.Models[0] != "draft-model" {
		t.Fatalf("models = %#v", listed.Models)
	}

	providers := httptest.NewRequest(http.MethodGet, "/api/model-providers", nil)
	providersResp := httptest.NewRecorder()
	server.ServeHTTP(providersResp, providers)
	if providersResp.Code != http.StatusOK {
		t.Fatalf("list providers status %d body %s", providersResp.Code, providersResp.Body.String())
	}
	if strings.Contains(providersResp.Body.String(), "chat.example.test") {
		t.Fatalf("draft list-models persisted provider state: %s", providersResp.Body.String())
	}
}

func TestModelProviderAPIListModelsUsesProviderCredentialForDraftEndpoint(t *testing.T) {
	var refreshURL string
	var authHeader string
	transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
		refreshURL = r.URL.String()
		authHeader = r.Header.Get("Authorization")
		return &http.Response{
			StatusCode: http.StatusOK,
			Body:       io.NopCloser(bytes.NewBufferString(`{"data":[{"id":"draft-model"}]}`)),
			Header:     http.Header{},
		}, nil
	})
	server := newRefreshServer(t, transport)
	id, apiKeyEnv := createRefreshProvider(t, server, `{
		"name":"MiMo",
		"endpoints":[{"protocol":"openai_chat_completions","base_url":"https://old.example.test/v1"}]
	}`)
	t.Setenv(apiKeyEnv, "sk-saved")

	list := httptest.NewRequest(http.MethodPost, "/api/model-providers/list-models", bytes.NewReader([]byte(`{
		"provider_id":"`+id+`",
		"endpoints":[{"protocol":"openai_chat_completions","base_url":"https://draft.example.test/proxy/v1"}]
	}`)))
	resp := httptest.NewRecorder()
	server.ServeHTTP(resp, list)
	if resp.Code != http.StatusOK {
		t.Fatalf("list models status %d body %s", resp.Code, resp.Body.String())
	}
	if refreshURL != "https://draft.example.test/v1/models" {
		t.Fatalf("refresh URL = %q, want draft endpoint origin plus /v1/models", refreshURL)
	}
	if authHeader != "Bearer sk-saved" {
		t.Fatalf("authorization = %q", authHeader)
	}
}
