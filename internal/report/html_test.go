package report

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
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

func TestRenderDocumentHTMLEmbedsManagedFindingImageEvidence(t *testing.T) {
	root := t.TempDir()
	png, err := base64.StdEncoding.DecodeString("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==")
	if err != nil {
		t.Fatal(err)
	}
	artifactRef := "findings/project-1/finding-1/proof.png"
	artifactPath := filepath.Join(root, filepath.FromSlash(artifactRef))
	if err := os.MkdirAll(filepath.Dir(artifactPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(artifactPath, png, 0600); err != nil {
		t.Fatal(err)
	}
	items := []finding.Finding{{
		ID: "finding-1", Title: "XSS", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh,
		Proof: "Verified in browser", Impact: "Script execution", Recommendation: "Encode output",
		Evidence: []finding.Evidence{{ID: "image-proof", ArtifactType: "browser_screenshot", Summary: "dialog visible", MediaType: "image/png", ArtifactRef: artifactRef, SHA256: "c414cd0e204de974f73753c7e28d7638e7b3691bb8b1a2bab6b25bb7fed7ce77"}},
	}}
	document := BuildDocument(testDocumentProject(), items, DefaultInput(testDocumentProject()))
	html, err := RenderDocumentHTMLWithArtifactRoot(document, time.Now().UTC(), root)
	if err != nil {
		t.Fatalf("RenderDocumentHTMLWithArtifactRoot: %v", err)
	}
	if !strings.Contains(html, `src="data:image/png;base64,`+base64.StdEncoding.EncodeToString(png)+`"`) || !strings.Contains(html, `class="evidence-image"`) {
		t.Fatalf("HTML does not embed finding image evidence:\n%s", html)
	}
	if err := os.WriteFile(artifactPath, append([]byte{}, png...), 0600); err != nil {
		t.Fatal(err)
	}
	html, err = RenderDocumentHTMLWithArtifactRoot(document, time.Now().UTC(), root)
	if err != nil {
		t.Fatalf("rerender after unchanged write: %v", err)
	}
	if !strings.Contains(html, `src="data:image/png;base64,`+base64.StdEncoding.EncodeToString(png)+`"`) {
		t.Fatal("valid digest no longer embedded")
	}
	if err := os.WriteFile(artifactPath, append([]byte{}, png[:len(png)-1]...), 0600); err != nil {
		t.Fatal(err)
	}
	html, err = RenderDocumentHTMLWithArtifactRoot(document, time.Now().UTC(), root)
	if err != nil {
		t.Fatalf("rerender after tamper: %v", err)
	}
	if strings.Contains(html, `src="data:image/png;base64,`) {
		t.Fatal("tampered image evidence embedded")
	}

	if err := os.WriteFile(artifactPath, png, 0600); err != nil {
		t.Fatal(err)
	}
	otherProject := testDocumentProject()
	otherProject.ID = "project-2"
	ownedRef := "findings/project-2/finding-1/proof.png"
	ownedPath := filepath.Join(root, filepath.FromSlash(ownedRef))
	if err := os.MkdirAll(filepath.Dir(ownedPath), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(ownedPath, png, 0600); err != nil {
		t.Fatal(err)
	}
	items[0].Evidence[0].ArtifactRef = ownedRef
	items[0].Evidence = append(items[0].Evidence, finding.Evidence{ID: "cross-project", ArtifactType: "browser_screenshot", Summary: "borrowed", MediaType: "image/png", ArtifactRef: artifactRef, SHA256: "c414cd0e204de974f73753c7e28d7638e7b3691bb8b1a2bab6b25bb7fed7ce77"})
	html, err = RenderDocumentHTMLWithArtifactRoot(BuildDocument(otherProject, items, DefaultInput(otherProject)), time.Now().UTC(), root)
	if err != nil {
		t.Fatalf("render cross-project reference: %v", err)
	}
	if count := strings.Count(html, `src="data:image/png;base64,`); count != 1 {
		t.Fatalf("cross-project artifact embedded %d images, want only the owned image", count)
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
	if fmt.Sprintf("%x", sha256.Sum256(canonical)) != "23803bae5d5769a10824caf30526ac919e5c5bc166fb91ebc4f64270a0d4c2a1" || fmt.Sprintf("%x", sha256.Sum256([]byte(html))) != "dfaf3b47a79a8fbeb687aba889cf83709449f3e2559c14a6050fe0a7e89e10b5" {
		t.Fatalf("golden output changed: canonical=%x html=%x", sha256.Sum256(canonical), sha256.Sum256([]byte(html)))
	}
}
