package daemon_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"mime/multipart"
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

func findingImageUploadRequest(t *testing.T, method, target string, raw []byte, fields map[string]string) *http.Request {
	t.Helper()
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	for key, value := range fields {
		if err := writer.WriteField(key, value); err != nil {
			t.Fatal(err)
		}
	}
	part, err := writer.CreateFormFile("file", "screenshot.png")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	request := httptest.NewRequest(method, target, &body)
	request.Header.Set("Content-Type", writer.FormDataContentType())
	return request
}

func testPNG(t *testing.T) []byte {
	t.Helper()
	raw, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestFindingImageEvidenceUploadAndArtifactAPI(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/findings", map[string]any{
		"title": "Reflected XSS", "severity": "high", "status": "draft",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create finding: %d %#v", response.Code, decoded)
	}
	findingID := decoded["id"].(string)
	png := testPNG(t)
	target := "/api/projects/" + projectID + "/findings/" + findingID + "/evidence/image"
	request := findingImageUploadRequest(t, http.MethodPost, target, png, map[string]string{"summary": "XSS dialog visible"})
	uploadResponse := httptest.NewRecorder()
	server.ServeHTTP(uploadResponse, request)
	if uploadResponse.Code != http.StatusCreated {
		t.Fatalf("upload status %d body %s", uploadResponse.Code, uploadResponse.Body.String())
	}
	var updated map[string]any
	if err := json.Unmarshal(uploadResponse.Body.Bytes(), &updated); err != nil {
		t.Fatal(err)
	}
	evidence, _ := updated["evidence"].([]any)
	if len(evidence) != 1 {
		t.Fatalf("evidence missing: %#v", updated)
	}
	row, _ := evidence[0].(map[string]any)
	if row["artifact_type"] != "browser_screenshot" || row["media_type"] != "image/png" || row["artifact_ref"] == "" || row["sha256"] == "" {
		t.Fatalf("image evidence row: %#v", row)
	}
	evidenceID := row["id"].(string)

	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/report/render", nil)
	if response.Code != http.StatusCreated {
		t.Fatalf("render report: %d %#v", response.Code, decoded)
	}
	reportRequest := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/report/snapshots/"+fmt.Sprint(decoded["id"])+"/download?format=html", nil)
	reportResponse := httptest.NewRecorder()
	server.ServeHTTP(reportResponse, reportRequest)
	if reportResponse.Code != http.StatusOK || !strings.Contains(reportResponse.Body.String(), "data:image/png;base64,"+base64.StdEncoding.EncodeToString(png)) {
		t.Fatalf("report does not embed image evidence: status %d len %d", reportResponse.Code, reportResponse.Body.Len())
	}

	artifactRequest := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/findings/"+findingID+"/evidence/"+evidenceID+"/artifact", nil)
	artifactResponse := httptest.NewRecorder()
	server.ServeHTTP(artifactResponse, artifactRequest)
	if artifactResponse.Code != http.StatusOK || artifactResponse.Header().Get("Content-Type") != "image/png" || !bytes.Equal(artifactResponse.Body.Bytes(), png) {
		t.Fatalf("artifact status %d type %q len %d", artifactResponse.Code, artifactResponse.Header().Get("Content-Type"), artifactResponse.Body.Len())
	}

	repeat := httptest.NewRecorder()
	server.ServeHTTP(repeat, findingImageUploadRequest(t, http.MethodPost, target, png, map[string]string{"summary": "XSS dialog visible"}))
	if repeat.Code != http.StatusCreated {
		t.Fatalf("repeat upload status %d body %s", repeat.Code, repeat.Body.String())
	}
	var repeated map[string]any
	if err := json.Unmarshal(repeat.Body.Bytes(), &repeated); err != nil {
		t.Fatal(err)
	}
	if items, _ := repeated["evidence"].([]any); len(items) != 1 {
		t.Fatalf("repeat upload duplicated evidence: %#v", repeated)
	}
}

func TestFindingImageEvidenceRejectsNonImageAndV2AcceptsOperator(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/findings", map[string]any{
		"title": "Reflected XSS", "severity": "high", "status": "draft",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create finding: %d %#v", response.Code, decoded)
	}
	findingID := decoded["id"].(string)
	bad := httptest.NewRecorder()
	server.ServeHTTP(bad, findingImageUploadRequest(t, http.MethodPost, "/api/projects/"+projectID+"/findings/"+findingID+"/evidence/image", []byte("<html>proof</html>"), nil))
	if bad.Code != http.StatusBadRequest {
		t.Fatalf("non-image status %d body %s", bad.Code, bad.Body.String())
	}

	request := findingImageUploadRequest(t, http.MethodPost, "/api/v2/projects/"+projectID+"/findings/"+findingID+"/evidence/image", testPNG(t), map[string]string{"summary": "operator browser proof"})
	request.Header.Set("Authorization", "Bearer "+server.GeneratedOperatorToken())
	v2 := httptest.NewRecorder()
	server.ServeHTTP(v2, request)
	if v2.Code != http.StatusCreated {
		t.Fatalf("v2 upload status %d body %s", v2.Code, v2.Body.String())
	}
}
