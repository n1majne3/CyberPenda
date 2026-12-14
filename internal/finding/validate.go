package finding

import (
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	gocvss31 "github.com/pandatix/go-cvss/31"
	gocvss40 "github.com/pandatix/go-cvss/40"
)

const (
	maxFindingTextBytes = 64 << 10
	maxSnapshotBytes    = 256 << 10
	maxFindingLinks     = 200
	maxFindingEvidence  = 100
)

var findingKeyPattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._:/-]{0,159}$`)

func normalizeInput(input Input) Input {
	input.Title = strings.TrimSpace(input.Title)
	input.SourceKey = strings.TrimSpace(input.SourceKey)
	input.Category = strings.TrimSpace(input.Category)
	input.ProofBasis = ProofBasis(strings.TrimSpace(string(input.ProofBasis)))
	if input.Status == "" {
		input.Status = StatusDraft
	}
	input.References = normalizeReferences(input.References)
	return input
}

func normalizeReferences(values []string) []string {
	if values == nil {
		return []string{}
	}
	normalized := make([]string, 0, len(values))
	for _, value := range values {
		value = strings.TrimSpace(value)
		if value != "" {
			normalized = append(normalized, value)
		}
	}
	return normalized
}

func ValidateInput(input Input) error {
	input = normalizeInput(input)
	if err := validateKeys("fact", input.FactKeys); err != nil {
		return err
	}
	if err := validateKeys("asset", input.AssetIDs); err != nil {
		return err
	}
	if err := validateEvidenceInputs(input.Evidence); err != nil {
		return err
	}
	return validateFindingFields(Finding{
		Title: input.Title, Status: input.Status, Severity: input.Severity, SourceKey: input.SourceKey,
		Category: input.Category, Summary: input.Summary, Description: input.Description, Proof: input.Proof,
		ProofBasis: input.ProofBasis, Counterevidence: input.Counterevidence,
		Impact: input.Impact, Recommendation: input.Recommendation, ReproductionSteps: input.ReproductionSteps,
		References: input.References, CVSSVersion: input.CVSSVersion, CVSSVector: input.CVSSVector,
	})
}

func validateFindingFields(item Finding) error {
	if !validStatus(item.Status) || !validSeverity(item.Severity) || !validProofBasis(item.ProofBasis) {
		return ErrInvalidInput
	}
	if item.Title == "" || len(item.Title) > 240 || strings.ContainsAny(item.Title, "\r\n") {
		return ErrInvalidInput
	}
	if item.SourceKey != "" && !findingKeyPattern.MatchString(item.SourceKey) {
		return ErrInvalidInput
	}
	for _, value := range []string{item.Category, item.Summary, item.Description, item.Proof, item.Counterevidence, item.Impact, item.Recommendation, item.ReproductionSteps} {
		if len(value) > maxFindingTextBytes || !utf8.ValidString(value) {
			return ErrInvalidInput
		}
	}
	if len(item.References) > 100 {
		return ErrInvalidInput
	}
	seenReferences := map[string]bool{}
	for _, value := range item.References {
		if value == "" || len(value) > 2048 || !utf8.ValidString(value) || strings.ContainsAny(value, "\r\n") || seenReferences[value] {
			return ErrInvalidInput
		}
		seenReferences[value] = true
	}
	if item.CVSSVersion == "" && item.CVSSVector == "" {
		return validateConfirmedContent(item)
	}
	if item.CVSSVersion == "" || item.CVSSVector == "" {
		return ErrInvalidInput
	}
	if item.CVSSVersion != strings.TrimSpace(item.CVSSVersion) || item.CVSSVector != strings.TrimSpace(item.CVSSVector) {
		return ErrInvalidInput
	}
	switch item.CVSSVersion {
	case "4.0":
		if _, err := gocvss40.ParseVector(item.CVSSVector); err != nil {
			return ErrInvalidInput
		}
	case "3.1":
		if _, err := gocvss31.ParseVector(item.CVSSVector); err != nil {
			return ErrInvalidInput
		}
	default:
		return ErrInvalidInput
	}
	return validateConfirmedContent(item)
}

func validateConfirmedContent(item Finding) error {
	switch item.Status {
	case StatusConfirmed, StatusFixed, StatusRetested:
		if strings.TrimSpace(item.Proof) == "" || strings.TrimSpace(item.Impact) == "" || strings.TrimSpace(item.Recommendation) == "" {
			return ErrInvalidInput
		}
		if item.ProofBasis == ProofBasisStaticUnexecuted {
			return fmt.Errorf("%w: confirmed Finding cannot use proof_basis static_unexecuted; execute live or lab reproduction or keep status draft/open", ErrInvalidInput)
		}
	}
	return nil
}

func validateRuntimeProofBasis(item Finding, origin Origin) error {
	if origin.Kind != OriginRuntime {
		return nil
	}
	switch item.Status {
	case StatusConfirmed, StatusFixed, StatusRetested:
		if item.ProofBasis != ProofBasisExecutedLive && item.ProofBasis != ProofBasisExecutedLab {
			return fmt.Errorf("%w: Runtime confirmed Finding requires proof_basis executed_live or executed_lab", ErrInvalidInput)
		}
	}
	return nil
}

func validateKeys(kind string, values []string) error {
	if len(values) > maxFindingLinks {
		return ErrInvalidInput
	}
	seen := map[string]bool{}
	for _, value := range values {
		if kind == "fact" {
			if !findingKeyPattern.MatchString(value) {
				return ErrInvalidInput
			}
		} else if strings.TrimSpace(value) == "" || strings.ContainsAny(value, " \t\r\n") {
			return ErrInvalidInput
		}
		if seen[value] {
			return ErrInvalidInput
		}
		seen[value] = true
	}
	return nil
}

func validateEvidenceInputs(inputs []EvidenceInput) error {
	if len(inputs) > maxFindingEvidence {
		return ErrInvalidInput
	}
	seen := map[string]bool{}
	for _, input := range inputs {
		if input.ID != "" {
			if !findingKeyPattern.MatchString(input.ID) || seen[input.ID] {
				return ErrInvalidInput
			}
			seen[input.ID] = true
		}
		if strings.TrimSpace(input.ArtifactType) == "" || len(input.ArtifactType) > 120 || strings.ContainsAny(input.ArtifactType, "\r\n") {
			return ErrInvalidInput
		}
		if strings.TrimSpace(input.Summary) == "" || len(input.Summary) > maxFindingTextBytes || !utf8.ValidString(input.Summary) {
			return ErrInvalidInput
		}
		if strings.TrimSpace(input.ArtifactRef) == "" && strings.TrimSpace(input.Snapshot) == "" {
			return ErrInvalidInput
		}
		if len(input.ArtifactRef) > 2048 || len(input.Snapshot) > maxSnapshotBytes || len(input.MediaType) > 160 {
			return ErrInvalidInput
		}
		if !utf8.ValidString(input.ArtifactRef) || !utf8.ValidString(input.Snapshot) || !utf8.ValidString(input.MediaType) {
			return ErrInvalidInput
		}
		if input.Size < 0 {
			return ErrInvalidInput
		}
		if input.SHA256 != "" {
			raw, err := hex.DecodeString(input.SHA256)
			if err != nil || len(raw) != 32 || input.SHA256 != strings.ToLower(input.SHA256) {
				return ErrInvalidInput
			}
		}
		if input.CapturedAt != "" {
			if _, err := time.Parse(time.RFC3339Nano, input.CapturedAt); err != nil {
				return ErrInvalidInput
			}
		}
	}
	return nil
}

func evidenceInputEqual(existing Evidence, input EvidenceInput) bool {
	return existing.ID == input.ID &&
		existing.ArtifactType == input.ArtifactType &&
		existing.Summary == input.Summary &&
		existing.MediaType == input.MediaType &&
		existing.ArtifactRef == input.ArtifactRef &&
		existing.SHA256 == input.SHA256 &&
		existing.Size == input.Size &&
		existing.CapturedAt == input.CapturedAt &&
		existing.Snapshot == input.Snapshot
}

func applyPatch(item Finding, patch Patch) Finding {
	if patch.Title != nil {
		item.Title = strings.TrimSpace(*patch.Title)
	}
	if patch.SourceSnapshot != nil {
		item.SourceSnapshot = *patch.SourceSnapshot
	}
	if patch.Status != nil {
		item.Status = *patch.Status
	}
	if patch.Severity != nil {
		item.Severity = *patch.Severity
	}
	if patch.Category != nil {
		item.Category = strings.TrimSpace(*patch.Category)
	}
	if patch.Summary != nil {
		item.Summary = *patch.Summary
	}
	if patch.Description != nil {
		item.Description = *patch.Description
	}
	if patch.Proof != nil {
		item.Proof = *patch.Proof
	}
	if patch.ProofBasis != nil {
		item.ProofBasis = ProofBasis(strings.TrimSpace(string(*patch.ProofBasis)))
	}
	if patch.Counterevidence != nil {
		item.Counterevidence = *patch.Counterevidence
	}
	if patch.Impact != nil {
		item.Impact = *patch.Impact
	}
	if patch.Recommendation != nil {
		item.Recommendation = *patch.Recommendation
	}
	if patch.ReproductionSteps != nil {
		item.ReproductionSteps = *patch.ReproductionSteps
	}
	if patch.References != nil {
		item.References = normalizeReferences(*patch.References)
	}
	if patch.CVSSVersion != nil {
		item.CVSSVersion = *patch.CVSSVersion
	}
	if patch.CVSSVector != nil {
		item.CVSSVector = *patch.CVSSVector
	}
	return item
}
