package reportimport

import (
	"testing"

	"pentest/internal/finding"
)

func mergeFixture() (finding.Finding, finding.Input) {
	current := finding.Finding{
		Title: "Scanner title", Status: finding.StatusDraft, Severity: finding.SeverityHigh, Category: "General",
		Summary: "summary", Description: "description", Proof: "proof", Recommendation: "fix",
		References: []string{"scanner-ref"}, CVSSVersion: "3.1", CVSSVector: "CVSS:3.1/AV:N/AC:H/PR:N/UI:N/S:U/C:L/I:N/A:N",
	}
	current.SourceSnapshot = finding.SourceSnapshot{
		Title: current.Title, Severity: current.Severity, Category: current.Category, Summary: current.Summary,
		Description: current.Description, Proof: current.Proof, Recommendation: current.Recommendation,
		References: []string{"scanner-ref"}, CVSSVersion: current.CVSSVersion, CVSSVector: current.CVSSVector,
	}
	incoming := finding.Input{
		Title: "Scanner title", Severity: finding.SeverityLow, Category: "General",
		Summary: "new summary", Description: "new description", Proof: "new proof", Recommendation: "new fix",
		References: []string{}, CVSSVersion: "", CVSSVector: "",
	}
	return current, incoming
}

func TestMergeImportedInputKeepsCorrectedCVSSPair(t *testing.T) {
	current, incoming := mergeFixture()
	current.CVSSVector = "CVSS:3.1/AV:N/AC:L/PR:N/UI:N/S:U/C:L/I:N/A:N"
	merged := mergeImportedInput(current, incoming)
	if merged.CVSSVersion != "3.1" || merged.CVSSVector != current.CVSSVector {
		t.Fatalf("cvss pair version=%q vector=%q", merged.CVSSVersion, merged.CVSSVector)
	}
}

func TestMergeImportedInputDoesNotAdvanceFrozenScannerBaseline(t *testing.T) {
	current, incoming := mergeFixture()
	current.Status = finding.StatusConfirmed
	merged := mergeImportedInput(current, incoming)
	if merged.Severity != finding.SeverityHigh || merged.SourceSnapshot.Severity != finding.SeverityHigh {
		t.Fatalf("frozen severity=%q baseline=%q", merged.Severity, merged.SourceSnapshot.Severity)
	}
	returned := current
	returned.Status = finding.StatusDraft
	returned.SourceSnapshot = merged.SourceSnapshot
	merged = mergeImportedInput(returned, incoming)
	if merged.Severity != finding.SeverityLow {
		t.Fatalf("draft severity after return = %q", merged.Severity)
	}
}

func TestMergeImportedInputKeepsAnalystReferences(t *testing.T) {
	current, incoming := mergeFixture()
	current.Status = finding.StatusConfirmed
	current.References = []string{"scanner-ref", "analyst-ref"}
	merged := mergeImportedInput(current, incoming)
	if len(merged.References) != 2 || merged.References[1] != "analyst-ref" {
		t.Fatalf("references=%v", merged.References)
	}
}

func TestMergeImportedInputReplacesUneditedScannerReferences(t *testing.T) {
	current, incoming := mergeFixture()
	incoming.References = []string{"new-scanner-ref"}
	merged := mergeImportedInput(current, incoming)
	if len(merged.References) != 1 || merged.References[0] != "new-scanner-ref" {
		t.Fatalf("references=%v", merged.References)
	}
}
