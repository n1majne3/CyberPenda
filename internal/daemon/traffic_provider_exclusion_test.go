package daemon_test

import (
	"net/http"
	"testing"
)

func TestModelProviderEditsKeepTrafficExcluded(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Traffic")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/model-providers", map[string]any{
		"name":      "Provider",
		"endpoints": []map[string]any{{"protocol": "openai_chat_completions", "base_url": "https://provider.example/v1"}},
		"catalog":   map[string]any{"manual": []string{"model"}, "default_model": "model"},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create provider: %d %#v", response.Code, decoded)
	}
	providerID, _ := decoded["id"].(string)
	if providerID == "" {
		t.Fatalf("provider id missing: %#v", decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPatch, "/api/model-providers/"+providerID, map[string]any{
		"endpoints": []map[string]any{{"protocol": "openai_chat_completions", "base_url": "https://replacement.example/v1"}},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("patch provider: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", map[string]any{
		"method": "POST", "url": "https://provider.example/v1/chat/completions", "response_status": 200,
	})
	if response.Code != http.StatusOK || decoded["disposition"] != "excluded" || decoded["reason"] != "model_provider" {
		t.Fatalf("old provider traffic: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/traffic/exchanges", nil)
	items, _ := decoded["exchanges"].([]any)
	if len(items) != 0 {
		t.Fatalf("old provider traffic stored: %#v", decoded)
	}
}

func TestAnthropicBackfilledProviderEditKeepsTrafficExcluded(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Traffic")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/model-providers", map[string]any{
		"name":      "Anthropic Provider",
		"base_url":  "https://provider.example/api/v1",
		"protocols": []string{"anthropic_messages"},
		"catalog":   map[string]any{"manual": []string{"model"}, "default_model": "model"},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create provider: %d %#v", response.Code, decoded)
	}
	providerID, _ := decoded["id"].(string)
	response, decoded = assetRequest(t, server, http.MethodPatch, "/api/model-providers/"+providerID, map[string]any{
		"endpoints": []map[string]any{{"protocol": "anthropic_messages", "base_url": "https://replacement.example/api"}},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("patch provider: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", map[string]any{
		"method": "POST", "url": "https://provider.example/api/messages", "response_status": 200,
	})
	if response.Code != http.StatusOK || decoded["disposition"] != "excluded" || decoded["reason"] != "model_provider" {
		t.Fatalf("old backfilled provider traffic: %d %#v", response.Code, decoded)
	}
}

func TestUnsavedProviderURLsDoNotExcludeTraffic(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Traffic")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/model-providers", map[string]any{
		"name":      "Invalid Provider",
		"endpoints": []map[string]any{{"protocol": "openai_chat_completions", "base_url": "https://rejected.example/v1/chat/completions"}},
		"catalog":   map[string]any{"manual": []string{"model"}, "default_model": "model"},
	})
	if response.Code != http.StatusBadRequest {
		t.Fatalf("invalid provider status: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", map[string]any{
		"method": "POST", "url": "https://rejected.example/v1/chat/completions", "response_status": 200,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("rejected provider traffic was excluded: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/model-providers", map[string]any{
		"name":      "Split Provider",
		"base_url":  "https://shared.example/base",
		"endpoints": []map[string]any{{"protocol": "openai_chat_completions", "base_url": "https://provider.example/v1"}},
		"catalog":   map[string]any{"manual": []string{"model"}, "default_model": "model"},
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("split provider status: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", map[string]any{
		"method": "GET", "url": "https://shared.example/base/status", "response_status": 200,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("discarded base URL traffic was excluded: %d %#v", response.Code, decoded)
	}
}
