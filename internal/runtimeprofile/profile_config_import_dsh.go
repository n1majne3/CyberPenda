package runtimeprofile

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func (s *Service) importDSHConfig(existing Profile, rawText string) (ImportConfigResult, error) {
	editedEntries, editedRoot, err := parseDSHImportPatch(rawText)
	if err != nil {
		return ImportConfigResult{}, &ImportConfigError{Provider: existing.Provider, Errors: []ImportConfigKeyError{{Message: fmt.Sprintf("parse config text: %v", err)}}}
	}
	baselineText := ""
	if s.importBaselineProvenance != nil {
		baselineText, _, err = s.importBaselineProvenance(existing)
	} else if s.importBaseline != nil {
		baselineText, err = s.importBaseline(existing)
	}
	if err != nil {
		return ImportConfigResult{}, &ImportConfigError{Provider: existing.Provider, Errors: []ImportConfigKeyError{{Message: fmt.Sprintf("derive generated patch baseline: %v", err)}}}
	}
	baselineEntries, _, err := parseDSHImportPatch(baselineText)
	if err != nil {
		return ImportConfigResult{}, &ImportConfigError{Provider: existing.Provider, Errors: []ImportConfigKeyError{{Message: fmt.Sprintf("parse generated patch baseline: %v", err)}}}
	}
	if len(editedEntries) < len(baselineEntries) {
		return ImportConfigResult{}, dshImportRefusal(existing.Provider, "patch", "generated patch entries may not be deleted")
	}
	for index, generated := range baselineEntries {
		if !reflect.DeepEqual(normalizeComparable(generated), normalizeComparable(editedEntries[index])) {
			return ImportConfigResult{}, dshImportRefusal(existing.Provider, fmt.Sprintf("patch[%d]", index), "generated patch entries are projection-owned; change structured profile fields or append a later overriding patch entry")
		}
	}
	remainder := dshPatchRemainder(rawText, editedRoot, len(baselineEntries), editedEntries)
	fields := existing.Fields
	fields.CustomConfigFile = remainder
	normalized, err := normalizeFields(existing.Provider, fields)
	if err != nil {
		return ImportConfigResult{}, err
	}
	updated := existing
	updated.Fields = normalized
	updated.UpdatedAt = time.Now().UTC()
	fieldsJSON, err := json.Marshal(updated.Fields)
	if err != nil {
		return ImportConfigResult{}, fmt.Errorf("encode fields: %w", err)
	}
	if _, err := s.db.Exec(
		`UPDATE runtime_profiles SET fields_json = ?, updated_at = ? WHERE id = ?`,
		string(fieldsJSON), updated.UpdatedAt.Format(time.RFC3339Nano), updated.ID,
	); err != nil {
		return ImportConfigResult{}, fmt.Errorf("store imported runtime profile fields: %w", err)
	}
	return ImportConfigResult{Profile: updated}, nil
}

func dshImportRefusal(provider Provider, key, message string) *ImportConfigError {
	return &ImportConfigError{Provider: provider, Errors: []ImportConfigKeyError{{Key: key, Field: "structured projection", Message: message}}}
}

func parseDSHImportPatch(raw string) ([]any, *yaml.Node, error) {
	entries, err := ParseDSHPatchEntries(raw)
	if err != nil {
		return nil, nil, err
	}
	var root yaml.Node
	if err := yaml.Unmarshal([]byte(raw), &root); err != nil {
		return nil, nil, err
	}
	return entries, &root, nil
}

func dshPatchRemainder(raw string, root *yaml.Node, generatedCount int, entries []any) string {
	if root == nil || len(root.Content) == 0 {
		return ""
	}
	sequence := root.Content[0]
	if sequence.Kind != yaml.SequenceNode || len(sequence.Content) <= generatedCount {
		return ""
	}
	firstCustom := sequence.Content[generatedCount]
	lines := strings.SplitAfter(raw, "\n")
	start := firstCustom.Line - 1
	if start < 0 || start >= len(lines) {
		return ""
	}
	if !strings.HasPrefix(strings.TrimSpace(lines[start]), "-") {
		if generatedCount >= len(entries) {
			return ""
		}
		rawEntries, err := yaml.Marshal(entries[generatedCount:])
		if err != nil {
			return ""
		}
		return string(rawEntries)
	}
	for start > 0 {
		previous := strings.TrimSpace(lines[start-1])
		if previous != "" && !strings.HasPrefix(previous, "#") {
			break
		}
		start--
	}
	return strings.Join(lines[start:], "")
}
