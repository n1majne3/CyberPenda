package report

import (
	"crypto/sha256"
	"fmt"
	"strings"
	"testing"
	"time"

	"pentest/internal/finding"
)

func TestRenderDocumentHTMLCreatesPrintReport(t *testing.T) {
	input := Input{
		Title: "ACME Report",
		Sections: []SectionInput{
			{ID: "executive_summary", Title: "Executive Summary", Markdown: "Initial **risk** summary"},
			{ID: "methodology", Title: "Methodology", Markdown: "1. Enumerate\n2. Verify"},
		},
	}
	items := []finding.Finding{{
		ID: "finding-1", Title: "SQL injection", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh,
		Description: "A login parameter is injectable.", Proof: "```http\nPOST /login HTTP/1.1\n```",
		Impact: "Database disclosure", Recommendation: "Use parameterized queries", ReproductionSteps: "1. Submit marker", References: []string{"https://owasp.org/sql-injection"},
		Evidence: []finding.Evidence{{ID: "evidence-1", ArtifactType: "http", Summary: "login response", ArtifactRef: "evidence/http.txt", SHA256: strings.Repeat("a", 64), Snapshot: "HTTP/1.1 200 OK"}},
	}}
	document := BuildDocument(testDocumentProject(), items, input)
	generatedAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	html, err := RenderDocumentHTML(document, generatedAt)
	if err != nil {
		t.Fatalf("RenderDocumentHTML: %v", err)
	}
	for _, want := range []string{
		"<!doctype html>", "@page", "CyberPenda Confidential", "Page \" counter(page) \" of \" counter(pages)",
		"target-counter", "ACME Report", "Executive Summary", "<strong>risk</strong>", "SQL injection",
		"Use parameterized queries", "Reproduction steps", "Submit marker", "https://owasp.org/sql-injection", "HTTP/1.1 200 OK", "evidence/http.txt", "Page",
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("HTML missing %q:\n%s", want, html)
		}
	}
	if !strings.Contains(html, "<span style=") {
		t.Fatalf("HTML does not contain syntax-highlighted code spans:\n%s", html)
	}
	if strings.Contains(html, "javascript:") || strings.Contains(html, "<script>") {
		t.Fatalf("HTML contains active attacker-controlled content:\n%s", html)
	}
}

func TestRenderDocumentHTMLOmitsRawMarkdownHTML(t *testing.T) {
	input := DefaultInput(testDocumentProject())
	input.Sections[0].Markdown = "<script>alert(1)</script>\n\n[x](javascript:alert(1))\n\n![tracking pixel](https://attacker.example/pixel.png)"
	document := BuildDocument(testDocumentProject(), nil, input)
	html, err := RenderDocumentHTML(document, time.Now().UTC())
	if err != nil {
		t.Fatalf("RenderDocumentHTML: %v", err)
	}
	if strings.Contains(html, "<script>") || strings.Contains(html, "javascript:") || strings.Contains(html, "src=\"https://attacker.example/pixel.png\"") {
		t.Fatalf("HTML contains active or remotely loaded content:\n%s", html)
	}
	if !strings.Contains(html, "external image not embedded") {
		t.Fatalf("HTML does not preserve a visible external-image reference:\n%s", html)
	}
}

func TestRenderDocumentHTMLRejectsMislabeledEmbeddedImages(t *testing.T) {
	svgPayload := "PHN2ZyB4bWxucz0iaHR0cDovL3d3dy53My5vcmcvMjAwMC9zdmciPjxpbWFnZSBocmVmPSJodHRwOi8vYXR0YWNrZXIuZXhhbXBsZS9waXhlbCIvPjwvc3ZnPg=="
	input := DefaultInput(testDocumentProject())
	input.Sections[0].Markdown = "![mislabeled](data:image/png;base64," + svgPayload + ")"
	document := BuildDocument(testDocumentProject(), nil, input)
	html, err := RenderDocumentHTML(document, time.Now().UTC())
	if err != nil {
		t.Fatalf("RenderDocumentHTML: %v", err)
	}
	if strings.Contains(html, svgPayload) {
		t.Fatalf("HTML preserves a mislabeled embedded image:\n%s", html)
	}
	if !strings.Contains(html, "embedded image not embedded") {
		t.Fatalf("HTML does not preserve a visible invalid-image reference:\n%s", html)
	}
}

func TestRenderDocumentHTMLKeepsValidEmbeddedPNG(t *testing.T) {
	validPNG := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	input := DefaultInput(testDocumentProject())
	input.Sections[0].Markdown = "![valid](data:image/png;base64," + validPNG + ")"
	document := BuildDocument(testDocumentProject(), nil, input)
	html, err := RenderDocumentHTML(document, time.Now().UTC())
	if err != nil {
		t.Fatalf("RenderDocumentHTML: %v", err)
	}
	if !strings.Contains(html, "src=\"data:image/png;base64,"+validPNG+"\"") {
		t.Fatalf("HTML drops a valid embedded PNG:\n%s", html)
	}
}

func TestRenderDocumentHTMLKeepsURLEscapedEmbeddedPNG(t *testing.T) {
	validPNG := "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="
	escapedPNG := strings.ReplaceAll(validPNG, "=", "%3D")
	input := DefaultInput(testDocumentProject())
	input.Sections[0].Markdown = "![valid](data:image/png;base64," + escapedPNG + ")"
	document := BuildDocument(testDocumentProject(), nil, input)
	html, err := RenderDocumentHTML(document, time.Now().UTC())
	if err != nil {
		t.Fatalf("RenderDocumentHTML: %v", err)
	}
	if !strings.Contains(html, "src=\"data:image/png;base64,"+escapedPNG+"\"") {
		t.Fatalf("HTML drops a URL-escaped embedded PNG:\n%s", html)
	}
}

func TestCanonicalDocumentAndHTMLGoldenHashes(t *testing.T) {
	input := Input{
		Title: "ACME Report",
		Sections: []SectionInput{
			{ID: "executive_summary", Title: "Executive Summary", Markdown: "Initial **risk** summary"},
			{ID: "methodology", Title: "Methodology", Markdown: "1. Enumerate\n2. Verify"},
		},
	}
	items := []finding.Finding{{
		ID: "finding-1", ProjectID: "project-1", Title: "SQL injection", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh,
		Description: "A login parameter is injectable.", Proof: "```http\nPOST /login HTTP/1.1\n```",
		Impact: "Database disclosure", Recommendation: "Use parameterized queries", ReproductionSteps: "1. Submit marker",
		References: []string{"https://owasp.org/sql-injection"},
		CreatedAt:  time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), UpdatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}}
	document := BuildDocument(testDocumentProject(), items, input)
	canonical, err := CanonicalDocumentJSON(document)
	if err != nil {
		t.Fatalf("CanonicalDocumentJSON: %v", err)
	}
	generatedAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	html, err := RenderDocumentHTML(document, generatedAt)
	if err != nil {
		t.Fatalf("RenderDocumentHTML: %v", err)
	}
	if fmt.Sprintf("%x", sha256.Sum256(canonical)) != "23803bae5d5769a10824caf30526ac919e5c5bc166fb91ebc4f64270a0d4c2a1" || fmt.Sprintf("%x", sha256.Sum256([]byte(html))) != "1c6473fb7a532a08c95070eeb4cde85bf37ad93e985d16d2cd2b60c530ea7d48" {
		t.Fatalf("golden output changed: canonical=%x html=%x", sha256.Sum256(canonical), sha256.Sum256([]byte(html)))
	}
}
