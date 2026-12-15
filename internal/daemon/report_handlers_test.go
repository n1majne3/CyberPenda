package daemon_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/daemon"
)

func newReportHTTPServer(t *testing.T) *daemon.Server {
	t.Helper()
	server, _ := newReportHTTPServerWithRoot(t)
	return server
}

func newReportHTTPServerWithRoot(t *testing.T) (*daemon.Server, string) {
	t.Helper()
	root := t.TempDir()
	server, err := daemon.NewServer(daemon.Config{
		Version: "test", DBPath: filepath.Join(root, "test.db"), RuntimeRoot: filepath.Join(root, "runs"), ArtifactRoot: filepath.Join(root, "artifacts"),
		ReportPDFRenderer: "definitely-missing-renderer", DisableBuiltinSkills: true,
	})
	if err != nil {
		t.Fatalf("NewServer: %v", err)
	}
	t.Cleanup(func() { _ = server.Close() })
	return server, root
}

func TestOperatorReportDocumentRenderAndDownloadAPI(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")

	response, decoded := assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/report/document", nil)
	if response.Code != http.StatusOK || decoded["title"] != "Acme Pentest Report" {
		t.Fatalf("document status %d body %#v", response.Code, decoded)
	}
	sections, _ := decoded["sections"].([]any)
	if len(sections) != 3 {
		t.Fatalf("default sections: %#v", decoded)
	}

	response, decoded = assetRequest(t, server, http.MethodPut, "/api/projects/"+projectID+"/report/document", map[string]any{
		"title":    "Acme Security Assessment",
		"sections": []map[string]any{{"id": "executive_summary", "title": "Executive Summary", "markdown": "Initial **risk** summary"}, {"id": "methodology", "title": "Methodology"}, {"id": "appendix", "title": "Appendix"}},
	})
	if response.Code != http.StatusOK {
		t.Fatalf("put document status %d body %#v", response.Code, decoded)
	}

	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/findings", map[string]any{
		"title": "SQL injection", "severity": "high", "status": "confirmed", "proof": "Verified marker", "impact": "Database disclosure", "recommendation": "Use parameterized queries",
	})
	if response.Code != http.StatusCreated {
		t.Fatalf("create finding status %d body %#v", response.Code, decoded)
	}

	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/report/render", map[string]any{"pdf": true})
	if response.Code != http.StatusCreated {
		t.Fatalf("render status %d body %#v", response.Code, decoded)
	}
	if decoded["status"] != "pdf_unavailable" || decoded["revision"] != float64(1) {
		t.Fatalf("snapshot response: %#v", decoded)
	}
	snapshotID, _ := decoded["id"].(string)
	if snapshotID == "" {
		t.Fatalf("missing snapshot id: %#v", decoded)
	}

	for _, format := range []string{"html", "json"} {
		request := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/report/snapshots/"+snapshotID+"/download?format="+format, nil)
		recorder := httptest.NewRecorder()
		server.ServeHTTP(recorder, request)
		body := recorder.Body.String()
		if recorder.Code != http.StatusOK || !strings.Contains(body, "SQL injection") {
			t.Fatalf("%s download status %d body %.300s", format, recorder.Code, body)
		}
	}
	request := httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/report/snapshots/"+snapshotID+"/download?format=pdf", nil)
	recorder := httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusConflict {
		t.Fatalf("unavailable pdf status %d body %s", recorder.Code, recorder.Body.String())
	}

	request = httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/report/preview", nil)
	recorder = httptest.NewRecorder()
	server.ServeHTTP(recorder, request)
	if recorder.Code != http.StatusOK || !strings.Contains(recorder.Body.String(), "Initial <strong>risk</strong> summary") {
		t.Fatalf("preview status %d body %.300s", recorder.Code, recorder.Body.String())
	}
}

func TestReportV2RequiresContinuationCapability(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	response, decoded := assetRequest(t, server, http.MethodPost, "/api/v2/projects/"+projectID+"/report/render", map[string]any{"pdf": true})
	if response.Code == http.StatusOK || response.Code == http.StatusCreated {
		t.Fatalf("tokenless v2 render succeeded: %#v", decoded)
	}
	if response.Code != http.StatusUnauthorized && response.Code != http.StatusForbidden {
		t.Fatalf("tokenless v2 status = %d body %#v", response.Code, decoded)
	}
}

func TestNessusImportCreatesTraceableFindingsAndRenders(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	nessus := `<?xml version="1.0"?>
<NessusClientData_v2><Report name="scan"><ReportHost name="203.0.113.10"><ReportItem port="443" svc_name="www" protocol="tcp" severity="3" pluginID="10001" pluginName="Weak TLS configuration" pluginFamily="General">
<synopsis>TLS accepts weak cipher suites</synopsis><description>The remote service supports cipher suites that disclose session traffic.</description><solution>Disable weak cipher suites.</solution><plugin_output>TLSv1.0 enabled</plugin_output><see_also>https://owasp.org/transport-layer-protection&#10;https://nvd.nist.gov/</see_also><cvss3_vector>CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:U/C:L/I:N/A:N</cvss3_vector>
</ReportItem></ReportHost></Report></NessusClientData_v2>`
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+projectID+"/report/import/nessus", strings.NewReader(nessus))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusCreated {
		t.Fatalf("import status %d body %q", response.Code, response.Body.String())
	}
	var imported map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &imported); err != nil {
		t.Fatal(err)
	}
	if imported["created"] != float64(1) || imported["updated"] != float64(0) {
		t.Fatalf("unexpected import counts: %#v", imported)
	}

	response, decoded := assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/findings", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("findings status %d body %v", response.Code, decoded)
	}
	findings, _ := decoded["findings"].([]any)
	if len(findings) != 1 {
		t.Fatalf("findings: %#v", decoded)
	}
	item, _ := findings[0].(map[string]any)
	if item["title"] != "Weak TLS configuration on 203.0.113.10:443/tcp" || item["cvss_version"] != "3.1" || item["proof"] != "TLSv1.0 enabled" {
		t.Fatalf("imported finding: %#v", item)
	}
	evidence, _ := item["evidence"].([]any)
	if len(evidence) != 1 {
		t.Fatalf("evidence: %#v", item)
	}
	evidenceItem, _ := evidence[0].(map[string]any)
	if evidenceItem["artifact_type"] != "nessus_plugin_output" || !strings.Contains(fmt.Sprint(evidenceItem["artifact_ref"]), "imports/") {
		t.Fatalf("evidence is not traceable to raw import: %#v", evidenceItem)
	}

	request = httptest.NewRequest(http.MethodPost, "/api/projects/"+projectID+"/report/import/nessus", strings.NewReader(nessus))
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	imported = map[string]any{}
	if err := json.Unmarshal(response.Body.Bytes(), &imported); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusCreated || imported["created"] != float64(0) || imported["updated"] != float64(1) {
		t.Fatalf("reimport status %d body %#v", response.Code, imported)
	}

	response, decoded = assetRequest(t, server, http.MethodPost, "/api/projects/"+projectID+"/report/render", nil)
	if response.Code != http.StatusCreated || decoded["status"] != "pdf_unavailable" {
		t.Fatalf("render status %d body %#v", response.Code, decoded)
	}
	request = httptest.NewRequest(http.MethodGet, "/api/projects/"+projectID+"/report/snapshots/"+fmt.Sprint(decoded["id"])+"/download?format=html", nil)
	response = httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "Weak TLS configuration") || !strings.Contains(response.Body.String(), "TLSv1.0 enabled") {
		t.Fatalf("rendered HTML status %d body %.300s", response.Code, response.Body.String())
	}
}

func importNessusHTTP(t *testing.T, server *daemon.Server, projectID, nessus string) (int, map[string]any) {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/api/projects/"+projectID+"/report/import/nessus", strings.NewReader(nessus))
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	decoded := map[string]any{}
	_ = json.Unmarshal(response.Body.Bytes(), &decoded)
	return response.Code, decoded
}

func listFindingsHTTP(t *testing.T, server *daemon.Server, projectID string) []any {
	t.Helper()
	response, decoded := assetRequest(t, server, http.MethodGet, "/api/projects/"+projectID+"/findings", nil)
	if response.Code != http.StatusOK {
		t.Fatalf("findings status %d body %#v", response.Code, decoded)
	}
	items, _ := decoded["findings"].([]any)
	return items
}

func TestNessusImportKeepsDistinctPluginsAndAnalystEdits(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	nessus := `<NessusClientData_v2><Report name="scan"><ReportHost name="WEB01.">
<ReportItem port="443" protocol="tcp" severity="2" pluginID="1" pluginName="TLS finding" pluginFamily="General"><description>First plugin</description><solution>Fix one</solution><plugin_output>first output</plugin_output></ReportItem>
<ReportItem port="443" protocol="tcp" severity="3" pluginID="2" pluginName="TLS finding" pluginFamily="General"><description>Second plugin</description><solution>Fix two</solution><plugin_output>second output</plugin_output></ReportItem>
<ReportItem port="80" protocol="tcp" severity="1" pluginID="3" pluginName="Missing output finding" pluginFamily="General"><description>Scanner metadata without plugin output.</description><solution>Review service</solution></ReportItem>
</ReportHost></Report></NessusClientData_v2>`
	code, imported := importNessusHTTP(t, server, projectID, nessus)
	if code != http.StatusCreated || imported["created"] != float64(3) {
		t.Fatalf("import status %d body %#v", code, imported)
	}
	items := listFindingsHTTP(t, server, projectID)
	if len(items) != 3 {
		t.Fatalf("findings after collision import: %#v", items)
	}
	var first map[string]any
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if item["proof"] == "first output" {
			first = item
		}
	}
	if first == nil {
		t.Fatalf("first plugin finding missing: %#v", items)
	}
	firstID := fmt.Sprint(first["id"])
	firstEvidence, _ := first["evidence"].([]any)
	originalEvidence, _ := firstEvidence[0].(map[string]any)
	originalArtifactRef := fmt.Sprint(originalEvidence["artifact_ref"])
	response, patched := assetRequest(t, server, http.MethodPatch, "/api/projects/"+projectID+"/findings/"+firstID, map[string]any{
		"title": "Analyst confirmed TLS exposure", "status": "confirmed", "severity": "critical", "description": "Analyst description", "impact": "Session disclosure", "recommendation": "Disable TLSv1", "reproduction_steps": "1. Connect with openssl", "proof": "Analyst verified proof",
	})
	if response.Code != http.StatusOK {
		t.Fatalf("patch status %d body %#v", response.Code, patched)
	}

	changed := strings.Replace(nessus, "first output", "first output\nrepeat scan", 1)
	code, imported = importNessusHTTP(t, server, projectID, changed)
	if code != http.StatusCreated || imported["created"] != float64(0) || imported["updated"] != float64(3) {
		t.Fatalf("reimport status %d body %#v", code, imported)
	}
	items = listFindingsHTTP(t, server, projectID)
	if len(items) != 3 {
		t.Fatalf("findings after reimport: %#v", items)
	}
	var saved map[string]any
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if fmt.Sprint(item["id"]) == firstID {
			saved = item
		}
	}
	if saved == nil || saved["title"] != "Analyst confirmed TLS exposure" || saved["status"] != "confirmed" || saved["impact"] != "Session disclosure" || saved["reproduction_steps"] != "1. Connect with openssl" || saved["proof"] != "Analyst verified proof" || saved["severity"] != "critical" {
		t.Fatalf("analyst edits were not preserved: %#v", saved)
	}
	savedEvidence, _ := saved["evidence"].([]any)
	artifactRefs := map[string]bool{}
	for _, rawEvidence := range savedEvidence {
		evidenceItem, _ := rawEvidence.(map[string]any)
		artifactRefs[fmt.Sprint(evidenceItem["artifact_ref"])] = true
	}
	if len(savedEvidence) != 2 || !artifactRefs[originalArtifactRef] {
		t.Fatalf("original and latest scan evidence not preserved: %#v", savedEvidence)
	}
	var missingOutput map[string]any
	for _, raw := range items {
		item, _ := raw.(map[string]any)
		if strings.Contains(fmt.Sprint(item["title"]), "Missing output finding") {
			missingOutput = item
		}
	}
	if missingOutput == nil {
		t.Fatalf("finding without plugin output missing: %#v", items)
	}
}

func TestNessusImportNormalizesIPv6AndRejectsInvalidScansBeforeWrites(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	nessus := `<NessusClientData_v2><Report name="scan"><ReportHost name="2001:0db8:0000:0000:0000:0000:0000:0001">
<ReportItem port="443" protocol="tcp" severity="2" pluginID="1" pluginName="IPv6 service" pluginFamily="General"><description>IPv6 finding</description><solution>Fix</solution><plugin_output>output</plugin_output></ReportItem>
</ReportHost></Report></NessusClientData_v2>`
	code, imported := importNessusHTTP(t, server, projectID, nessus)
	if code != http.StatusCreated || imported["created"] != float64(1) {
		t.Fatalf("IPv6 import status %d body %#v", code, imported)
	}

	invalid := `<NessusClientData_v2><Report name="scan"><ReportHost name="web02">
<ReportItem port="443" protocol="tcp" severity="2" pluginID="1" pluginName="Valid first" pluginFamily="General"><description>Valid</description><solution>Fix</solution><plugin_output>output</plugin_output></ReportItem>
<ReportItem port="443" protocol="tcp" severity="9" pluginID="2" pluginName="Invalid severity" pluginFamily="General"><description>Invalid</description><solution>Fix</solution><plugin_output>output</plugin_output></ReportItem>
</ReportHost></Report></NessusClientData_v2>`
	code, _ = importNessusHTTP(t, server, projectID, invalid)
	if code == http.StatusCreated {
		t.Fatalf("invalid scan imported")
	}
	items := listFindingsHTTP(t, server, projectID)
	if len(items) != 1 {
		t.Fatalf("invalid import wrote partial findings: %#v", items)
	}
}

func TestNessusRescanUpdatesUnreviewedDraftSeverity(t *testing.T) {
	server := newReportHTTPServer(t)
	projectID := createAssetHTTPProject(t, server, "Acme")
	template := `<NessusClientData_v2><Report name="scan"><ReportHost name="web01"><ReportItem port="443" protocol="tcp" severity="SEVERITY" pluginID="1" pluginName="TLS finding" pluginFamily="General"><description>TLS</description><solution>Fix</solution><plugin_output>output</plugin_output></ReportItem></ReportHost></Report></NessusClientData_v2>`
	code, imported := importNessusHTTP(t, server, projectID, strings.Replace(template, "SEVERITY", "3", 1))
	if code != http.StatusCreated || imported["created"] != float64(1) {
		t.Fatalf("initial import status %d body %#v", code, imported)
	}
	items := listFindingsHTTP(t, server, projectID)
	initial, _ := items[0].(map[string]any)
	response, patched := assetRequest(t, server, http.MethodPatch, "/api/projects/"+projectID+"/findings/"+fmt.Sprint(initial["id"]), map[string]any{"impact": "Analyst draft impact", "reproduction_steps": "Analyst draft steps"})
	if response.Code != http.StatusOK {
		t.Fatalf("draft patch status %d body %#v", response.Code, patched)
	}
	code, imported = importNessusHTTP(t, server, projectID, strings.Replace(template, "SEVERITY", "1", 1))
	if code != http.StatusCreated || imported["updated"] != float64(1) {
		t.Fatalf("rescan import status %d body %#v", code, imported)
	}
	items = listFindingsHTTP(t, server, projectID)
	if len(items) != 1 {
		t.Fatalf("findings: %#v", items)
	}
	item, _ := items[0].(map[string]any)
	if item["severity"] != "low" || item["status"] != "draft" || item["impact"] != "Analyst draft impact" || item["reproduction_steps"] != "Analyst draft steps" {
		t.Fatalf("draft rescan merge wrong: %#v", item)
	}
}
