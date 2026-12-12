package report

import (
	"strings"
	"testing"
	"time"

	"pentest/internal/finding"
	"pentest/internal/project"
)

func testDocumentProject() project.Project {
	return project.Project{
		ID: "project-1", Name: "ACME Pentest", Description: "External assessment", Kind: project.KindPentest,
		Scope:     project.Scope{Domains: []string{"example.com"}, TestingLimits: []string{"no denial of service"}},
		CreatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC), UpdatedAt: time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
	}
}

func TestBuildDocumentUsesHybridCanonicalShape(t *testing.T) {
	input := Input{
		Title:    "ACME Report",
		Sections: []SectionInput{{ID: "executive_summary", Title: "Executive Summary", Markdown: "Initial **risk** summary"}},
	}
	items := []finding.Finding{{ID: "finding-1", Title: "SQL injection", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh}}
	document := BuildDocument(testDocumentProject(), items, input)
	if document.Schema != DocumentSchema || document.Template != DefaultTemplate {
		t.Fatalf("document identity = %#v", document)
	}
	if document.Project.Description != "External assessment" || document.Scope.Domains[0] != "example.com" {
		t.Fatalf("document lost project context: %#v", document)
	}
	if len(document.Sections) != 1 || document.Sections[0].Markdown != "Initial **risk** summary" {
		t.Fatalf("document sections = %#v", document.Sections)
	}
	if len(document.Findings) != 1 || document.Counts.Total != 1 {
		t.Fatalf("document findings = %#v counts=%#v", document.Findings, document.Counts)
	}
}

func TestDefaultInputContainsWritableSections(t *testing.T) {
	input := DefaultInput(testDocumentProject())
	if input.Title != "ACME Pentest Pentest Report" {
		t.Fatalf("title = %q", input.Title)
	}
	ids := []string{}
	for _, section := range input.Sections {
		ids = append(ids, section.ID)
	}
	want := "executive_summary,methodology,appendix"
	if strings.Join(ids, ",") != want {
		t.Fatalf("section ids = %v", ids)
	}
}

func TestValidateInputRejectsDuplicateSectionIDs(t *testing.T) {
	input := DefaultInput(testDocumentProject())
	input.Sections[1].ID = input.Sections[0].ID
	if err := ValidateInput(input); err == nil {
		t.Fatal("duplicate section IDs accepted")
	}
}
