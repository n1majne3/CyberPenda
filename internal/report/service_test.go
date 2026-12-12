package report

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"pentest/internal/finding"
	"pentest/internal/project"
	"pentest/internal/store"
)

type fakePDFRenderer struct {
	calls int
	fail  error
}

func (renderer *fakePDFRenderer) Name() string { return "fake-pdf" }
func (renderer *fakePDFRenderer) Render(_ context.Context, _, outputPDF string) error {
	renderer.calls++
	if renderer.fail != nil {
		return renderer.fail
	}
	return os.WriteFile(outputPDF, []byte("%PDF-1.7\n"), 0o600)
}

func newReportService(t *testing.T) (*Service, *finding.Service, project.Project, string) {
	t.Helper()
	db, err := store.Open(":memory:")
	if err != nil {
		t.Fatalf("open Store: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	projects := project.NewService(db)
	found, err := projects.Create("ACME", "External test", project.Scope{Domains: []string{"example.com"}}, project.Defaults{})
	if err != nil {
		t.Fatalf("create Project: %v", err)
	}
	findings := finding.NewService(db, projects)
	root := t.TempDir()
	return NewService(db, projects, findings, root, &fakePDFRenderer{}), findings, found, root
}

func operatorOrigin() finding.Origin {
	return finding.Origin{Kind: finding.OriginOperator, ActorID: "tester"}
}

func TestReportInputDefaultsAndPersists(t *testing.T) {
	service, _, found, _ := newReportService(t)
	input, err := service.GetInput(context.Background(), found.ID)
	if err != nil {
		t.Fatalf("GetInput: %v", err)
	}
	if input.Title != "ACME Pentest Report" || len(input.Sections) != 3 {
		t.Fatalf("default input = %#v", input)
	}
	input.Sections[0].Markdown = "Executive **summary**"
	if err := service.PutInput(context.Background(), found.ID, input, operatorOrigin()); err != nil {
		t.Fatalf("PutInput: %v", err)
	}
	loaded, err := service.GetInput(context.Background(), found.ID)
	if err != nil {
		t.Fatalf("GetInput after write: %v", err)
	}
	if loaded.Sections[0].Markdown != "Executive **summary**" {
		t.Fatalf("loaded input = %#v", loaded)
	}
}

func TestRenderCreatesImmutableSnapshotAndRerenderIsIdempotent(t *testing.T) {
	service, findings, found, root := newReportService(t)
	_, err := findings.Create(context.Background(), found.ID, finding.Input{
		Title: "SQL injection", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh,
		Proof: "Verified with a marker.", Impact: "Database disclosure", Recommendation: "Use parameterized queries",
	}, operatorOrigin())
	if err != nil {
		t.Fatalf("create Finding: %v", err)
	}
	first, err := service.Render(context.Background(), found.ID, operatorOrigin(), RenderOptions{PDF: true})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if first.ID == "" || first.Revision != 1 || first.Status != SnapshotPDFRendered || first.Renderer != "fake-pdf" {
		t.Fatalf("snapshot = %#v", first)
	}
	artifactDir := filepath.Join(root, first.ArtifactDir)
	for _, name := range []string{"document.json", "report.html", "report.pdf"} {
		raw, err := os.ReadFile(filepath.Join(artifactDir, name))
		if err != nil || len(raw) == 0 {
			t.Fatalf("artifact %s err=%v len=%d", name, err, len(raw))
		}
	}
	documentJSON, err := os.ReadFile(filepath.Join(artifactDir, "document.json"))
	if err != nil {
		t.Fatalf("read document: %v", err)
	}
	var document Document
	if err := json.Unmarshal(documentJSON, &document); err != nil {
		t.Fatalf("parse document: %v", err)
	}
	if document.Findings[0].Title != "SQL injection" || document.Scope.Domains[0] != "example.com" {
		t.Fatalf("canonical document = %#v", document)
	}
	html, err := os.ReadFile(filepath.Join(artifactDir, "report.html"))
	if err != nil {
		t.Fatalf("read html: %v", err)
	}
	if !strings.Contains(string(html), "SQL injection") || !strings.Contains(string(html), "@page") {
		t.Fatalf("html output missing report content: %s", html)
	}
	second, err := service.Render(context.Background(), found.ID, operatorOrigin(), RenderOptions{PDF: true})
	if err != nil {
		t.Fatalf("second Render: %v", err)
	}
	if second.ID != first.ID || second.Revision != first.Revision {
		t.Fatalf("rerender not idempotent: first=%#v second=%#v", first, second)
	}
}

func TestRenderRecordsPDFUnavailableWithoutLosingHTML(t *testing.T) {
	service, _, found, root := newReportService(t)
	service.renderer = &fakePDFRenderer{fail: ErrPDFRendererUnavailable}
	snapshot, err := service.Render(context.Background(), found.ID, operatorOrigin(), RenderOptions{PDF: true})
	if err != nil {
		t.Fatalf("Render: %v", err)
	}
	if snapshot.Status != SnapshotPDFUnavailable {
		t.Fatalf("snapshot = %#v", snapshot)
	}
	if _, err := os.Stat(filepath.Join(root, snapshot.ArtifactDir, "report.html")); err != nil {
		t.Fatalf("html missing: %v", err)
	}
	if _, err := os.Stat(filepath.Join(root, snapshot.ArtifactDir, "report.pdf")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("pdf unexpected stat err=%v", err)
	}
}

func TestRenderFailureCanProduceANewImmutableSnapshotAfterRetry(t *testing.T) {
	service, _, found, root := newReportService(t)
	service.renderer = &fakePDFRenderer{fail: ErrPDFRendererUnavailable}
	first, err := service.Render(context.Background(), found.ID, operatorOrigin(), RenderOptions{PDF: true})
	if err != nil {
		t.Fatalf("first Render: %v", err)
	}
	service.renderer = &fakePDFRenderer{}
	second, err := service.Render(context.Background(), found.ID, operatorOrigin(), RenderOptions{PDF: true})
	if err != nil {
		t.Fatalf("second Render: %v", err)
	}
	if first.ID == second.ID || first.Revision != 1 || second.Revision != 2 || second.Status != SnapshotPDFRendered {
		t.Fatalf("snapshots first=%#v second=%#v", first, second)
	}
	for _, snapshot := range []Snapshot{first, second} {
		if _, err := os.Stat(filepath.Join(root, snapshot.ArtifactDir, "report.html")); err != nil {
			t.Fatalf("snapshot artifact missing for %s: %v", snapshot.ID, err)
		}
	}
	third, err := service.Render(context.Background(), found.ID, operatorOrigin(), RenderOptions{PDF: true})
	if err != nil {
		t.Fatalf("third Render: %v", err)
	}
	if third.ID != second.ID {
		t.Fatalf("successful render not reused: second=%#v third=%#v", second, third)
	}
}
