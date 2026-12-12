package report

import (
	"strings"
	"testing"

	"pentest/internal/finding"
)

func TestFindingsMarkdownIncludesReproductionStepsAndReferences(t *testing.T) {
	markdown := RenderFindingsMarkdown(finding.Report{
		Project: finding.ReportProject{Name: "ACME"},
		Findings: []finding.Finding{{
			Title: "SQL injection", Status: finding.StatusConfirmed, Severity: finding.SeverityHigh,
			ReproductionSteps: "1. Submit marker", References: []string{"https://owasp.org/sql-injection"},
		}},
	})
	for _, want := range []string{"Reproduction Steps", "1\\. Submit marker", "References", "https://owasp\\.org/sql\\-injection"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("Markdown missing %q:\n%s", want, markdown)
		}
	}
}
