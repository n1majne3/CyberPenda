package daemon_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOperatorFindingCRUDAndExportAPI(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")

	response, decoded := assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/findings", map[string]any{
		"title": "Weak TLS configuration", "severity": "medium", "summary": "TLS policy accepts weak cipher suites.",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create status %d body %v", response.Code, decoded)
	}
	id, _ := decoded["id"].(string)
	if id == "" || decoded["status"] != "draft" {
		t.Fatalf("created Finding: %#v", decoded)
	}

	response, decoded = assetRequest(t, server, http.MethodPatch, "/api/projects/"+projectID+"/findings/"+id, map[string]any{
		"status": "open", "proof": "TLS scan accepted a weak cipher.", "impact": "Traffic can be downgraded.", "recommendation": "Disable weak cipher suites.",
	})
	if response.Code != http.StatusOK || decoded["status"] != "open" {
		t.Fatalf("patch status %d body %v", response.Code, decoded)
	}

	response, decoded = assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/findings", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("list status %d body %v", response.Code, decoded)
	}
	items, _ := decoded["findings"].([]any)
	if len(items) != 1 {
		t.Fatalf("list response: %#v", decoded)
	}

	for _, format := range []string{"markdown", "json"} {
		request := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/findings/export?format="+format, nil)
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		body := recorder.Body.String()
		if recorder.Code != http.StatusOK || !strings.Contains(body, "Weak TLS configuration") {
			t.Fatalf("%s export status %d body %s", format, recorder.Code, body)
		}
		if format == "markdown" && !strings.Contains(body, "## Open Findings") {
			t.Fatalf("Markdown export missing lifecycle group: %s", body)
		}
		if format == "json" && !strings.Contains(body, `"schema": "project-findings-report/v1"`) {
			t.Fatalf("JSON export missing schema: %s", body)
		}
	}

	response, _ = assetRequest(t, server, http.MethodDelete, "/api/projects/"+projectID+"/findings/"+id, nil)
	if response.Code != http.StatusNoContent {
		t.Fatalf("delete status %d", response.Code)
	}
	response, _ = assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/findings/"+id, nil)
	if response.Code != http.StatusNotFound {
		t.Fatalf("deleted read status %d", response.Code)
	}
}

func TestFindingV2RequiresContinuationCapability(t *testing.T) {
	server := newAssetHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	response, decoded := assetRequest(t, server, http.MethodGet, "/api/v2/projects/"+projectID+"/findings", nil)
	if response.Code == http.StatusOK {
		t.Fatalf("tokenless v2 read succeeded: %#v", decoded)
	}
	if response.Code != http.StatusUnauthorized && response.Code != http.StatusForbidden {
		t.Fatalf("tokenless v2 status = %d body %#v", response.Code, decoded)
	}
}
