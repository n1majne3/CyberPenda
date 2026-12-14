package report

import (
	"fmt"
	"strings"

	"pentest/internal/finding"
)

func RenderFindingsMarkdown(report finding.Report) string {
	var output strings.Builder
	if isV2Multiline(report.Project.Name) {
		output.WriteString("# Project Findings Report\n\n")
		writeV2NamedValue(&output, "Project", report.Project.Name)
	} else {
		output.WriteString("# ")
		output.WriteString(escapeV2Markdown(report.Project.Name))
		output.WriteString(" Findings Report\n\n")
	}
	writeV2Label(&output, "Schema", report.Schema)
	writeV2Label(&output, "Total findings", fmt.Sprintf("%d", report.Counts.Total))
	output.WriteString("\n")
	sections := []struct {
		status  finding.Status
		heading string
	}{
		{finding.StatusConfirmed, "Confirmed Findings"},
		{finding.StatusOpen, "Open Findings"},
		{finding.StatusDraft, "Draft Findings"},
		{finding.StatusFixed, "Fixed Findings"},
		{finding.StatusRetested, "Retested Findings"},
		{finding.StatusDismissed, "Dismissed Findings"},
	}
	for _, section := range sections {
		items := []finding.Finding{}
		for _, item := range report.Findings {
			if item.Status == section.status {
				items = append(items, item)
			}
		}
		writeFindingSection(&output, section.heading, items)
	}
	return strings.TrimRight(output.String(), "\n") + "\n"
}

func writeFindingSection(output *strings.Builder, heading string, items []finding.Finding) {
	output.WriteString("## ")
	output.WriteString(heading)
	output.WriteString("\n\n")
	if len(items) == 0 {
		output.WriteString("_No records._\n\n")
		return
	}
	for _, item := range items {
		if isV2Multiline(item.Title) {
			output.WriteString("### Finding\n\n")
			writeV2NamedValue(output, "Title", item.Title)
		} else {
			output.WriteString("### ")
			output.WriteString(escapeV2Markdown(item.Title))
			output.WriteString("\n\n")
		}
		writeV2Label(output, "ID", item.ID)
		writeV2Label(output, "Status", string(item.Status))
		writeV2Label(output, "Severity", string(item.Severity))
		writeV2OptionalLabel(output, "Category", item.Category)
		if item.CVSSVersion != "" {
			writeV2Label(output, "CVSS", item.CVSSVersion+" "+item.CVSSVector)
		}
		writeV2OptionalLabel(output, "Summary", item.Summary)
		writeV2Paragraph(output, item.Description)
		writeV2OptionalLabel(output, "Proof", item.Proof)
		writeV2OptionalLabel(output, "Proof Basis", string(item.ProofBasis))
		writeV2OptionalLabel(output, "Counterevidence", item.Counterevidence)
		writeV2OptionalLabel(output, "Impact", item.Impact)
		writeV2OptionalLabel(output, "Recommendation", item.Recommendation)
		writeV2OptionalLabel(output, "Reproduction Steps", item.ReproductionSteps)
		writeFindingReferences(output, item.References)
		writeFindingAssets(output, item.Assets)
		writeFindingFacts(output, item.FactAnchors)
		writeFindingEvidence(output, item.Evidence)
		output.WriteString("\n")
	}
}

func writeFindingReferences(output *strings.Builder, references []string) {
	if len(references) == 0 {
		return
	}
	output.WriteString("\n**References**\n\n")
	for _, reference := range references {
		output.WriteString("- ")
		output.WriteString(escapeV2Markdown(reference))
		output.WriteString("\n")
	}
}

func writeFindingAssets(output *strings.Builder, assets []finding.AssetLink) {
	if len(assets) == 0 {
		return
	}
	output.WriteString("\n**Linked Project Assets**\n\n")
	for _, asset := range assets {
		output.WriteString("- ")
		output.WriteString(escapeV2Markdown(asset.AssetValue))
		output.WriteString(" (`")
		output.WriteString(escapeV2Markdown(asset.AssetID))
		output.WriteString("`, ")
		output.WriteString(escapeV2Markdown(asset.AssetType))
		output.WriteString(")\n")
	}
}

func writeFindingFacts(output *strings.Builder, anchors []finding.FactAnchor) {
	if len(anchors) == 0 {
		return
	}
	output.WriteString("\n**FGS Fact Anchors**\n\n")
	for _, anchor := range anchors {
		output.WriteString("- ")
		output.WriteString(escapeV2Markdown(anchor.Summary))
		output.WriteString(" (`")
		output.WriteString(escapeV2Markdown(anchor.FactKey))
		output.WriteString("`, version ")
		output.WriteString(fmt.Sprintf("%d", anchor.Version))
		output.WriteString(")")
		if anchor.Body != "" {
			output.WriteString(": ")
			output.WriteString(escapeV2Markdown(anchor.Body))
		}
		output.WriteString("\n")
	}
}

func writeFindingSnapshotBlock(output *strings.Builder, value string) {
	normalized := strings.ReplaceAll(strings.ReplaceAll(value, "\r\n", "\n"), "\r", "\n")
	longestRun, currentRun := 0, 0
	for _, char := range normalized {
		if char == '`' {
			currentRun++
			if currentRun > longestRun {
				longestRun = currentRun
			}
		} else {
			currentRun = 0
		}
	}
	fenceLength := longestRun + 1
	if fenceLength < 3 {
		fenceLength = 3
	}
	fence := strings.Repeat("`", fenceLength)
	output.WriteString(fence)
	output.WriteString("\n")
	output.WriteString(normalized)
	if !strings.HasSuffix(normalized, "\n") {
		output.WriteString("\n")
	}
	output.WriteString(fence)
	output.WriteString("\n")
}

func writeFindingEvidence(output *strings.Builder, evidence []finding.Evidence) {
	if len(evidence) == 0 {
		return
	}
	output.WriteString("\n**Evidence**\n\n")
	for _, item := range evidence {
		output.WriteString("- ")
		output.WriteString(escapeV2Markdown(item.Summary))
		output.WriteString(" (`")
		output.WriteString(escapeV2Markdown(item.ID))
		output.WriteString("`, ")
		output.WriteString(escapeV2Markdown(item.ArtifactType))
		output.WriteString(")\n")
		if item.ArtifactRef != "" {
			output.WriteString("  - Artifact: `")
			output.WriteString(escapeV2Markdown(item.ArtifactRef))
			output.WriteString("`\n")
		}
		if item.SHA256 != "" {
			output.WriteString("  - SHA-256: `")
			output.WriteString(escapeV2Markdown(item.SHA256))
			output.WriteString("`\n")
		}
		if item.CapturedAt != "" {
			output.WriteString("  - Captured: ")
			output.WriteString(escapeV2Markdown(item.CapturedAt))
			output.WriteString("\n")
		}
		if item.Snapshot != "" {
			output.WriteString("  - Snapshot:\n\n")
			writeFindingSnapshotBlock(output, item.Snapshot)
		}
	}
}
