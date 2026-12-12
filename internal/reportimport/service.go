package reportimport

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"pentest/internal/asset"
	"pentest/internal/finding"
)

type ImportResult struct {
	Created  int               `json:"created"`
	Updated  int               `json:"updated"`
	Findings []finding.Finding `json:"findings"`
}

type Service struct {
	assets      *asset.Service
	findings    *finding.Service
	artifactDir string
}

func NewService(assets *asset.Service, findings *finding.Service, artifactDir string) *Service {
	return &Service{assets: assets, findings: findings, artifactDir: artifactDir}
}

func writeImportArtifact(root, projectID string, data []byte) (string, string, int64, error) {
	sum := sha256.Sum256(data)
	hash := hex.EncodeToString(sum[:])
	relative := filepath.Join("imports", projectID, hash, "nessus.xml")
	path := filepath.Join(root, relative)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", "", 0, err
	}
	if _, err := os.Stat(path); os.IsNotExist(err) {
		tmp := path + ".tmp"
		if err := os.WriteFile(tmp, data, 0o600); err != nil {
			return "", "", 0, err
		}
		if err := os.Rename(tmp, path); err != nil {
			return "", "", 0, err
		}
	}
	return filepath.ToSlash(relative), hash, int64(len(data)), nil
}

func assetOrigin(origin finding.Origin) asset.Origin {
	kind := asset.OriginOperator
	if origin.Kind == finding.OriginRuntime {
		kind = asset.OriginRuntime
	}
	return asset.Origin{Kind: kind, ActorID: origin.ActorID, TaskID: origin.TaskID, ContinuationID: origin.ContinuationID}
}

func sourceSnapshotFromInput(input finding.Input) finding.SourceSnapshot {
	return finding.SourceSnapshot{
		Title: input.Title, Severity: input.Severity, Category: input.Category, Summary: input.Summary,
		Description: input.Description, Proof: input.Proof, Impact: input.Impact, Recommendation: input.Recommendation,
		ReproductionSteps: input.ReproductionSteps, References: append([]string(nil), input.References...),
		CVSSVersion: input.CVSSVersion, CVSSVector: input.CVSSVector,
	}
}

func mergeScannerString(current, previous, incoming string) string {
	if current == previous {
		return incoming
	}
	return current
}

func mergeScannerSeverity(current, previous, incoming finding.Severity) finding.Severity {
	if current == previous {
		return incoming
	}
	return current
}

func sameStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func mergeImportedInput(current finding.Finding, input finding.Input) finding.Input {
	previous := current.SourceSnapshot
	mergedSnapshot := previous
	mergedSnapshot.References = append([]string(nil), previous.References...)
	input.Status = current.Status
	if current.Status != finding.StatusDraft {
		input.Title = current.Title
		input.Severity = current.Severity
		input.Category = current.Category
		input.Summary = current.Summary
		input.Description = current.Description
		input.Proof = current.Proof
		input.Impact = current.Impact
		input.Recommendation = current.Recommendation
		input.ReproductionSteps = current.ReproductionSteps
		input.CVSSVersion = current.CVSSVersion
		input.CVSSVector = current.CVSSVector
	} else {
		input.Title = mergeScannerString(current.Title, previous.Title, input.Title)
		input.Severity = mergeScannerSeverity(current.Severity, previous.Severity, input.Severity)
		input.Category = mergeScannerString(current.Category, previous.Category, input.Category)
		input.Summary = mergeScannerString(current.Summary, previous.Summary, input.Summary)
		input.Description = mergeScannerString(current.Description, previous.Description, input.Description)
		input.Proof = mergeScannerString(current.Proof, previous.Proof, input.Proof)
		input.Impact = mergeScannerString(current.Impact, previous.Impact, input.Impact)
		input.Recommendation = mergeScannerString(current.Recommendation, previous.Recommendation, input.Recommendation)
		input.ReproductionSteps = mergeScannerString(current.ReproductionSteps, previous.ReproductionSteps, input.ReproductionSteps)
		if current.Title == previous.Title {
			mergedSnapshot.Title = input.Title
		}
		if current.Severity == previous.Severity {
			mergedSnapshot.Severity = input.Severity
		}
		if current.Category == previous.Category {
			mergedSnapshot.Category = input.Category
		}
		if current.Summary == previous.Summary {
			mergedSnapshot.Summary = input.Summary
		}
		if current.Description == previous.Description {
			mergedSnapshot.Description = input.Description
		}
		if current.Proof == previous.Proof {
			mergedSnapshot.Proof = input.Proof
		}
		if current.Impact == previous.Impact {
			mergedSnapshot.Impact = input.Impact
		}
		if current.Recommendation == previous.Recommendation {
			mergedSnapshot.Recommendation = input.Recommendation
		}
		if current.ReproductionSteps == previous.ReproductionSteps {
			mergedSnapshot.ReproductionSteps = input.ReproductionSteps
		}
		cvssEdited := current.CVSSVersion != previous.CVSSVersion || current.CVSSVector != previous.CVSSVector
		if cvssEdited {
			input.CVSSVersion = current.CVSSVersion
			input.CVSSVector = current.CVSSVector
		} else {
			mergedSnapshot.CVSSVersion = input.CVSSVersion
			mergedSnapshot.CVSSVector = input.CVSSVector
		}
	}
	seen := map[string]bool{}
	merged := make([]string, 0, len(current.References)+len(input.References))
	referenceSource := append(current.References, input.References...)
	if sameStrings(current.References, previous.References) {
		referenceSource = input.References
		mergedSnapshot.References = append([]string(nil), input.References...)
	}
	for _, reference := range referenceSource {
		if !seen[reference] {
			seen[reference] = true
			merged = append(merged, reference)
		}
	}
	input.References = merged
	input.Evidence = mergeImportedEvidence(current.Evidence, input.Evidence)
	input.SourceSnapshot = mergedSnapshot
	return input
}

func evidenceInputFromExisting(item finding.Evidence) finding.EvidenceInput {
	return finding.EvidenceInput{
		ID: item.ID, ArtifactType: item.ArtifactType, Summary: item.Summary, MediaType: item.MediaType,
		ArtifactRef: item.ArtifactRef, SHA256: item.SHA256, Size: item.Size, CapturedAt: item.CapturedAt, Snapshot: item.Snapshot,
	}
}

func mergeImportedEvidence(existing []finding.Evidence, imported []finding.EvidenceInput) []finding.EvidenceInput {
	merged := append([]finding.EvidenceInput(nil), imported...)
	seen := map[string]bool{}
	for _, item := range imported {
		seen[item.ID] = true
	}
	var original *finding.Evidence
	for index := range existing {
		item := &existing[index]
		if strings.HasPrefix(item.ID, "nessus-") && (original == nil || item.CreatedAt.Before(original.CreatedAt)) {
			original = item
		}
	}
	if original != nil && !seen[original.ID] {
		seen[original.ID] = true
		merged = append(merged, evidenceInputFromExisting(*original))
	}
	for _, item := range existing {
		if strings.HasPrefix(item.ID, "nessus-") || seen[item.ID] {
			continue
		}
		seen[item.ID] = true
		merged = append(merged, evidenceInputFromExisting(item))
	}
	return merged
}

func patchFromInput(input finding.Input) finding.Patch {
	return finding.Patch{
		Title: &input.Title, Status: &input.Status, Severity: &input.Severity, Category: &input.Category,
		Summary: &input.Summary, Description: &input.Description, Proof: &input.Proof, Impact: &input.Impact,
		Recommendation: &input.Recommendation, ReproductionSteps: &input.ReproductionSteps, References: &input.References,
		CVSSVersion: &input.CVSSVersion, CVSSVector: &input.CVSSVector, AssetIDs: &input.AssetIDs, Evidence: &input.Evidence, SourceSnapshot: &input.SourceSnapshot,
	}
}

func (s *Service) ImportNessus(ctx context.Context, projectID string, data []byte, origin finding.Origin) (ImportResult, error) {
	items, err := parseNessus(data)
	if err != nil {
		return ImportResult{}, err
	}
	artifactRef, artifactHash, artifactSize, err := writeImportArtifact(s.artifactDir, projectID, data)
	if err != nil {
		return ImportResult{}, err
	}
	const validationAssetID = "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	for _, item := range items {
		input, inputErr := findingInputForNessus(item, validationAssetID, artifactRef, artifactHash, artifactSize)
		if inputErr != nil {
			return ImportResult{}, inputErr
		}
		if inputErr = finding.ValidateInput(input); inputErr != nil {
			return ImportResult{}, inputErr
		}
	}
	hosts := map[string]bool{}
	inputs := []asset.Input{}
	for _, item := range items {
		if !hosts[item.host] {
			hosts[item.host] = true
			inputs = append(inputs, nessusAssetInput(item.host))
		}
	}
	assetsResult, err := s.assets.Upsert(ctx, projectID, inputs, assetOrigin(origin))
	if err != nil {
		return ImportResult{}, err
	}
	assetIDs := map[string]string{}
	for _, view := range assetsResult.Assets {
		assetIDs[normalizedNessusHost(view.Value)] = view.ID
	}
	existing, err := s.findings.List(ctx, projectID)
	if err != nil {
		return ImportResult{}, err
	}
	bySourceKey := map[string]finding.Finding{}
	for _, item := range existing {
		if item.SourceKey != "" {
			bySourceKey[item.SourceKey] = item
		}
	}
	result := ImportResult{Findings: []finding.Finding{}}
	for _, imported := range items {
		assetID := assetIDs[normalizedNessusHost(imported.host)]
		if assetID == "" {
			return ImportResult{}, fmt.Errorf("imported asset missing for %s", imported.host)
		}
		input, err := findingInputForNessus(imported, assetID, artifactRef, artifactHash, artifactSize)
		if err != nil {
			return ImportResult{}, err
		}
		var saved finding.Finding
		if current, ok := bySourceKey[input.SourceKey]; ok {
			input = mergeImportedInput(current, input)
			saved, err = s.findings.Update(ctx, projectID, current.ID, patchFromInput(input), origin)
			result.Updated++
		} else {
			saved, err = s.findings.Create(ctx, projectID, input, origin)
			result.Created++
		}
		if err != nil {
			return ImportResult{}, err
		}
		result.Findings = append(result.Findings, saved)
	}
	return result, nil
}
