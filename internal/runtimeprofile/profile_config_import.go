package runtimeprofile

import (
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"gopkg.in/yaml.v3"
)

// ImportConfigRequest carries the edited provider-native config text for a
// Profile Config Import. The Managed Config Key baseline is derived by the
// service from the injected projector — never from this request — so a
// client cannot forge it.
type ImportConfigRequest struct {
	ConfigText string
}

type ImportConfigKeyError struct {
	Key     string `json:"key"`
	Field   string `json:"field,omitempty"`
	Message string `json:"message"`
}

// ImportConfigError collects every refusal from one Profile Config Import.
// Nothing is persisted when it is returned.
type ImportConfigError struct {
	Provider Provider               `json:"provider"`
	Errors   []ImportConfigKeyError `json:"errors"`
}

func (e *ImportConfigError) Error() string {
	if e == nil || len(e.Errors) == 0 {
		return "profile config import refused"
	}
	parts := make([]string, 0, len(e.Errors))
	for _, keyErr := range e.Errors {
		if keyErr.Field != "" {
			parts = append(parts, fmt.Sprintf("%s: %s (owned by the %s field)", keyErr.Key, keyErr.Message, keyErr.Field))
			continue
		}
		parts = append(parts, fmt.Sprintf("%s: %s", keyErr.Key, keyErr.Message))
	}
	return fmt.Sprintf("profile config import refused: %s", strings.Join(parts, "; "))
}

// ValidateOverlaySecrets refuses a Custom Config File that contains a
// secret-shaped value or a secret-named key. Every write path (Create,
// Update, Import) runs this so a Runtime Profile never stores secret values.
func ValidateOverlaySecrets(raw string) error {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if secretValuePattern.MatchString(trimmed) {
		return fmt.Errorf("custom config file contains a secret-shaped value; use the structured credential channels instead")
	}
	if doc := parseOverlayAny(trimmed); doc != nil {
		if err := scanSecretNodes(doc); err != nil {
			return err
		}
	}
	return nil
}

// ValidateCustomConfigFile validates provider-native shape and secret policy
// before a Runtime Profile persists its Custom Config File.
func ValidateCustomConfigFile(provider Provider, raw string) error {
	if err := ValidateOverlaySecrets(raw); err != nil {
		return err
	}
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil
	}
	if provider == ProviderDSH {
		_, err := ParseDSHPatchEntries(trimmed)
		return err
	}
	if importConfigFormat(provider) == "json" {
		var doc map[string]any
		if err := json.Unmarshal([]byte(trimmed), &doc); err != nil || doc == nil {
			return fmt.Errorf("Custom Config File must be a JSON object")
		}
	}
	return nil
}

func parseOverlayAny(raw string) map[string]any {
	var doc map[string]any
	if err := json.Unmarshal([]byte(raw), &doc); err == nil && doc != nil {
		return doc
	}
	doc = map[string]any{}
	if err := toml.Unmarshal([]byte(raw), &doc); err == nil && len(doc) > 0 {
		return doc
	}
	doc = map[string]any{}
	if err := yaml.Unmarshal([]byte(raw), &doc); err == nil && len(doc) > 0 {
		return doc
	}
	return nil
}

func scanSecretNodes(node any) error {
	switch typed := node.(type) {
	case map[string]any:
		for key, value := range typed {
			if secretKeyPattern.MatchString(key) {
				return fmt.Errorf("custom config file key %q looks like a secret; use the API keys structured field instead", key)
			}
			if text, ok := value.(string); ok && secretValuePattern.MatchString(text) {
				return fmt.Errorf("custom config file contains a secret-shaped value; use the structured credential channels instead")
			}
			if err := scanSecretNodes(value); err != nil {
				return err
			}
		}
	case []any:
		for _, item := range typed {
			if err := scanSecretNodes(item); err != nil {
				return err
			}
		}
	}
	return nil
}

type ImportConfigResult struct {
	Profile    Profile
	MappedKeys []string
}

// secretKeyPattern matches key names that look like credential material. It
// mirrors the runner projection secret env key pattern, which is not
// importable from this package (import cycle); keep the two in sync.
var secretKeyPattern = regexp.MustCompile(`(?i)(token|api[_-]?key|secret|password|auth)`)

// secretValuePattern matches credential-shaped values from the providers
// CyberPenda projects. The editor renders redacted configs, so a value like
// this in imported text is a secret that must return to the structured
// credential channels instead of the stored overlay.
var secretValuePattern = regexp.MustCompile(`(?i)\b(sk-ant-api|sk-proj-|sk-svcacct-|sk-None-|sk-[A-Za-z0-9_-]{20,}|ghp_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{22,}|xox[baprs]-[A-Za-z0-9-]{10,}|AKIA[0-9A-Z]{16})`)

// managedKeyDeclarations carries the Managed Config Key declarations the
// runtime plugin manifests own. The daemon injects them from the registry so
// policy stays data declared per Runtime Plugin Manifest, not a second
// hardcoded copy inside import logic.
type managedKeyDeclaration struct {
	Key       string
	Field     string
	Condition string
}

// ManagedKeyDeclaration is the injection shape the daemon passes from a
// Runtime Plugin Manifest into the Profile Config Import service.
type ManagedKeyDeclaration = managedKeyDeclaration

// SetManagedKeyDeclarations injects the Managed Config Key declarations the
// Runtime Plugin Manifests declare, keyed by provider.
func (s *Service) SetManagedKeyDeclarations(declarations map[Provider][]ManagedKeyDeclaration) {
	s.managedKeys = declarations
}

// SetImportBaseline injects the daemon-side projector that renders the
// current provider-native config for a profile. ImportConfig derives the
// Managed Config Key baseline from it, so the baseline is authoritative and
// never client-supplied.
func (s *Service) SetImportBaseline(projector func(Profile) (string, error)) {
	s.importBaseline = projector
}

// SetImportBaselineProvenance injects the daemon-side projector together with
// the config paths the daemon itself generated — credential-derived env keys
// rendered as placeholders. Import treats those paths as credential-channel
// output instead of guessing provenance from a sentinel value.
func (s *Service) SetImportBaselineProvenance(projector func(Profile) (string, []string, error)) {
	s.importBaselineProvenance = projector
	s.importBaseline = func(profile Profile) (string, error) {
		text, _, err := projector(profile)
		return text, err
	}
}

// SetKnownInstallRefs injects the resolver that reports the install refs
// the runtime extension catalog currently offers, so imports map known
// plugins back into the structured Runtime Extensions field instead of the
// Custom Config File.
func (s *Service) SetKnownInstallRefs(resolver func() []string) {
	s.knownInstallRefs = resolver
}

func (s *Service) knownInstallRefList() []string {
	if s == nil || s.knownInstallRefs == nil {
		return nil
	}
	return s.knownInstallRefs()
}

func (s *Service) isKnownInstallRef(ref string) bool {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return false
	}
	if slices.Contains(s.knownInstallRefList(), ref) {
		return true
	}
	// Official Claude marketplace plugins are catalog-known without a
	// network fetch: warp@claude-code-warp stays unknown remainder.
	return strings.HasSuffix(ref, "@claude-plugins-official")
}

func importConfigFormat(provider Provider) string {
	switch provider {
	case ProviderCodex:
		return "toml"
	case ProviderClaudeCode, ProviderPi:
		return "json"
	default:
		return ""
	}
}

// ImportConfig runs one Profile Config Import: it parses the edited text,
// syncs keys structured fields express into those fields, refuses Managed
// Config Key changes and secret-shaped values, and stores the remainder as
// the Custom Config File in the same persisted step.
func (s *Service) ImportConfig(id string, request ImportConfigRequest) (ImportConfigResult, error) {
	existing, err := s.Get(id)
	if err != nil {
		return ImportConfigResult{}, err
	}
	if existing.Provider == ProviderDSH {
		return s.importDSHConfig(existing, request.ConfigText)
	}
	format := importConfigFormat(existing.Provider)
	if format == "" {
		return ImportConfigResult{}, &ImportConfigError{
			Provider: existing.Provider,
			Errors: []ImportConfigKeyError{{
				Key:     "",
				Message: fmt.Sprintf("provider %s has no config projection to import", existing.Provider),
			}},
		}
	}

	doc, err := parseConfigDocument(format, request.ConfigText)
	if err != nil {
		return ImportConfigResult{}, &ImportConfigError{
			Provider: existing.Provider,
			Errors: []ImportConfigKeyError{{
				Key:     "",
				Message: fmt.Sprintf("parse config text: %v", err),
			}},
		}
	}
	if doc == nil {
		doc = map[string]any{}
	}

	baseline, generatedPaths, err := s.importBaselineWithProvenance(existing, format)
	if err != nil {
		return ImportConfigResult{}, &ImportConfigError{
			Provider: existing.Provider,
			Errors: []ImportConfigKeyError{{
				Key:     "",
				Message: fmt.Sprintf("derive managed key baseline: %v", err),
			}},
		}
	}
	if refusal := s.refuseImportProblems(existing, doc, baseline, generatedPaths); refusal != nil {
		return ImportConfigResult{}, refusal
	}

	fields, remainder, mapped := s.mapImportConfigDocument(existing, doc, request.ConfigText, s.managedKeys[existing.Provider], baseline, generatedPaths)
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
	return ImportConfigResult{Profile: updated, MappedKeys: mapped}, nil
}

// refuseImportProblems collects active managed-key changes and secret-shaped
// values from the parsed document. A declaration with the "projected"
// condition is active only when the structured baseline projects that path;
// absent paths remain overlay-owned. Unchanged active keys are not a change.
// Nil means the document is importable.
func (s *Service) refuseImportProblems(profile Profile, doc, baseline map[string]any, generatedPaths []string) *ImportConfigError {
	var problems []ImportConfigKeyError
	managed := s.managedKeys[profile.Provider]
	resolved := strings.TrimSpace(profile.Fields.ModelProviderID) != ""

	var walk func(prefix string, node any)
	walk = func(prefix string, node any) {
		switch typed := node.(type) {
		case map[string]any:
			for key, value := range typed {
				path := key
				if prefix != "" {
					path = prefix + "." + key
				}
				if declaration, matched := managedKeyForPath(managed, path, resolved); matched && managedKeyActive(declaration, baseline, path) {
					if !managedValueUnchanged(baseline, path, value) {
						problems = append(problems, ImportConfigKeyError{
							Key:     path,
							Field:   declaration.Field,
							Message: "managed key is re-derived at every config projection; change the structured field instead",
						})
					}
					continue
				}
				// Credential-generated paths carry daemon provenance: the value
				// must stay the placeholder. Replacement or deletion is a
				// credential-channel change, never operator env data.
				if slices.Contains(generatedPaths, path) {
					text, isText := value.(string)
					if !isText || text != generatedRedactionPlaceholder {
						problems = append(problems, ImportConfigKeyError{
							Key:     path,
							Field:   "credentials",
							Message: "credential-generated value must stay redacted; change the credential binding instead",
						})
					}
					continue
				}
				// MCP config sections are out of scope for the Custom Config
				// File. The generated section may be stripped silently; any
				// drift must go through the structured MCPServers field.
				if key == "mcp_servers" && prefix == "" {
					if !managedValueUnchanged(baseline, "mcp_servers", value) {
						problems = append(problems, ImportConfigKeyError{
							Key:     "mcp_servers",
							Field:   "mcp_servers",
							Message: "MCP config is harness-generated; change the structured MCP servers field instead",
						})
					}
					continue
				}
				if secretKeyPattern.MatchString(key) {
					problems = append(problems, ImportConfigKeyError{
						Key:     path,
						Message: "key looks like a secret; use the API keys structured field instead",
					})
					continue
				}
				if text, ok := value.(string); ok && secretValuePattern.MatchString(text) {
					problems = append(problems, ImportConfigKeyError{
						Key:     path,
						Message: "value looks like a secret-shaped credential; use the structured credential channels instead",
					})
					continue
				}
				walk(path, value)
			}
		case []any:
			for _, item := range typed {
				walk(prefix, item)
			}
		}
	}
	walk("", doc)

	var walkBaseline func(prefix string, node any)
	// walkBaseline refuses a Managed Config Key that vanished from the
	// edited document. Non-managed keys may be deleted freely.
	walkBaseline = func(prefix string, node any) {
		switch typed := node.(type) {
		case map[string]any:
			for key, value := range typed {
				path := key
				if prefix != "" {
					path = prefix + "." + key
				}
				declaration, matched := managedKeyForPath(managed, path, resolved)
				if matched {
					if _, present := lookupPath(doc, path); !present {
						problems = append(problems, ImportConfigKeyError{
							Key:     path,
							Field:   declaration.Field,
							Message: "managed key is re-derived at every config projection; deleting it is not allowed",
						})
					}
					continue
				}
				walkBaseline(path, value)
			}
		case []any:
			for _, item := range typed {
				walkBaseline(prefix, item)
			}
		}
	}

	// Deletion check: a Managed Config Key present in the baseline but
	// missing from the edited document is a change, too.
	walkBaseline("", baseline)

	// Credential-generated paths must survive the edit: deleting one is a
	// credential-channel change, not an env cleanup.
	for _, path := range generatedPaths {
		if _, present := lookupPath(doc, path); !present {
			problems = append(problems, ImportConfigKeyError{
				Key:     path,
				Field:   "credentials",
				Message: "credential-generated value must stay redacted; change the credential binding instead",
			})
		}
	}

	if len(problems) == 0 {
		return nil
	}
	sort.Slice(problems, func(i, j int) bool { return problems[i].Key < problems[j].Key })
	return &ImportConfigError{Provider: profile.Provider, Errors: problems}
}
