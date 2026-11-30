package daemon_test

import (
	"net/http"
	"strings"
	"testing"
)

func TestOperatorTrafficLifecycleAPI(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Traffic")
	input := map[string]any{
		"method": "POST", "url": "https://example.com/login?token=secret",
		"request_headers": map[string][]string{"Authorization": {"Bearer secret-token"}},
		"request_body":    `{"password":"secret"}`,
		"response_status": 200, "response_headers": map[string][]string{"Content-Type": {"application/json"}},
		"response_body": `{"ok":true}`, "started_at": "2026-01-02T03:04:05Z", "duration_ms": 42,
	}
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", input)
	if response.Code != http.StatusCreated {
		t.Fatalf("record status %d body %v", response.Code, decoded)
	}
	if decoded["disposition"] != "recorded" {
		t.Fatalf("record result: %#v", decoded)
	}
	exchange, _ := decoded["exchange"].(map[string]any)
	if exchange == nil || exchange["id"] == "" {
		t.Fatalf("exchange missing: %#v", decoded)
	}
	if strings.Contains(exchange["url"].(string), "secret") {
		t.Fatalf("URL was not masked: %#v", exchange)
	}
	exchangeID := exchange["id"].(string)

	response, decoded = assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/traffic/exchanges?q=example&method=post&status_class=2", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("list status %d body %v", response.Code, decoded)
	}
	items, _ := decoded["exchanges"].([]any)
	if len(items) != 1 {
		t.Fatalf("list response: %#v", decoded)
	}

	response, decoded = assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/traffic/exchanges/"+exchangeID, nil)
	if response.Code != http.StatusOK || decoded["id"] != exchangeID {
		t.Fatalf("get status %d body %v", response.Code, decoded)
	}

	response, decoded = assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/traffic/policy", nil)
	if response.Code != http.StatusOK || decoded["enabled"] != true || decoded["defaulted"] != true {
		t.Fatalf("default policy: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPut, "/api/projects/"+projectID+"/traffic/policy", map[string]any{"enabled": false})
	if response.Code != http.StatusOK || decoded["enabled"] != false {
		t.Fatalf("put policy: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", input)
	if response.Code != http.StatusOK || decoded["disposition"] != "disabled" {
		t.Fatalf("disabled record: %d %#v", response.Code, decoded)
	}

	response, _ = assetRequest(t, server, http.MethodDelete, "/api/projects/"+projectID+"/traffic/exchanges/"+exchangeID, nil)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete status %d", response.Code)
	}
}

func TestTrafficHardExclusionAPI(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Traffic")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", map[string]any{
		"method": "POST", "url": "https://api.openai.com/v1/chat/completions", "response_status": 200,
	})
	if response.Code != http.StatusOK || decoded["disposition"] != "excluded" || decoded["reason"] != "model_provider" {
		t.Fatalf("provider exclusion: %d %#v", response.Code, decoded)
	}
	response, decoded = assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/traffic/exchanges", nil)
	items, _ := decoded["exchanges"].([]any)
	if len(items) != 0 {
		t.Fatalf("provider traffic was stored: %#v", decoded)
	}
}

func TestTrafficEvidenceLinksImmutableSnapshot(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Traffic")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/findings", map[string]any{
		"title": "TLS issue", "severity": "medium", "status": "draft",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create finding: %d %#v", response.Code, decoded)
	}
	findingID := decoded["id"].(string)
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges", map[string]any{
		"method": "GET", "url": "https://example.com/admin", "response_status": 200,
		"response_body": `{"token":"secret"}`,
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("record: %d %#v", response.Code, decoded)
	}
	exchangeID := decoded["exchange"].(map[string]any)["id"].(string)
	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/traffic/exchanges/"+exchangeID+"/finding-evidence", map[string]any{"finding_id": findingID})
	if response.Code != http.StatusOK {
		t.Fatalf("link evidence: %d %#v", response.Code, decoded)
	}
	evidence, _ := decoded["evidence"].([]any)
	if len(evidence) != 1 {
		t.Fatalf("evidence missing: %#v", decoded)
	}
	row, _ := evidence[0].(map[string]any)
	if row["artifact_type"] != "http_traffic_exchange" || row["artifact_ref"] == "" || row["sha256"] == "" {
		t.Fatalf("evidence row: %#v", row)
	}
	if strings.Contains(row["snapshot"].(string), "secret") {
		t.Fatalf("snapshot was not masked: %#v", row)
	}
}

func TestTrafficV2RequiresContinuationCapability(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Traffic")
	response, decoded := assetRequest(t, server, http.MethodGet, "/api/v2/projects/"+projectID+"/traffic/exchanges", nil)
	if response.Code != http.StatusUnauthorized && response.Code != http.StatusForbidden {
		t.Fatalf("tokenless v2 status = %d body %#v", response.Code, decoded)
	}
}
