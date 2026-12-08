package runtimeprofile

import (
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/BurntSushi/toml"

	"pentest/internal/configtext"
)

// importBaselineText derives the Managed Config Key comparison baseline by
// rendering the profile's current provider-native config through the
// injected projector. No projector means no managed keys exist to compare,
// so an empty baseline is correct.

func (s *Service) importBaselineText(profile Profile, format string) (map[string]any, error) {
	if s.importBaseline == nil {
		return map[string]any{}, nil
	}
	projected, err := s.importBaseline(profile)
	if err != nil {
		return nil, err
	}
	baseline, err := parseConfigDocument(format, projected)
	if err != nil {
		return nil, fmt.Errorf("parse projected baseline: %w", err)
	}
	return baseline, nil
}

// generatedRedactionPlaceholder is the value the preview renders for
// credential-derived env keys. Import treats it as daemon provenance.
const generatedRedactionPlaceholder = "[REDACTED]"

// isGeneratedRedaction reports whether the edited path carries the daemon's
// own redaction placeholder for a credential-derived baseline entry.
func isGeneratedRedaction(baseline map[string]any, path, value string) bool {
	if value != generatedRedactionPlaceholder {
		return false
	}
	current, ok := lookupPath(baseline, path)
	if !ok {
		return false
	}
	text, ok := current.(string)
	return ok && text == generatedRedactionPlaceholder
}

// importBaselineWithProvenance derives the Managed Config Key baseline plus
// the config paths the daemon itself generated (credential-derived env keys
// rendered as placeholders).
func (s *Service) importBaselineWithProvenance(profile Profile, format string) (map[string]any, []string, error) {
	if s.importBaselineProvenance != nil {
		projected, generated, err := s.importBaselineProvenance(profile)
		if err != nil {
			return nil, nil, err
		}
		baseline, err := parseConfigDocument(format, projected)
		if err != nil {
			return nil, nil, fmt.Errorf("parse projected baseline: %w", err)
		}
		return baseline, generated, nil
	}
	baseline, err := s.importBaselineText(profile, format)
	return baseline, nil, err
}

func parseConfigDocument(format, raw string) (map[string]any, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return map[string]any{}, nil
	}
	var doc map[string]any
	var err error
	switch format {
	case "json":
		err = json.Unmarshal([]byte(trimmed), &doc)
	case "toml":
		doc = map[string]any{}
		err = toml.Unmarshal([]byte(trimmed), &doc)
	default:
		return nil, fmt.Errorf("unknown config format %q", format)
	}
	if err != nil {
		return nil, err
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return doc, nil
}

func lookupPath(doc map[string]any, path string) (any, bool) {
	if doc == nil || path == "" {
		return nil, false
	}
	parts := strings.Split(path, ".")
	var current any = doc
	for _, part := range parts {
		asMap, ok := current.(map[string]any)
		if !ok {
			return nil, false
		}
		next, exists := asMap[part]
		if !exists {
			return nil, false
		}
		current = next
	}
	return current, true
}

func managedValueUnchanged(baseline map[string]any, path string, value any) bool {
	current, ok := lookupPath(baseline, path)
	if !ok {
		return false
	}
	return valuesMatchBaseline(path, current, value)
}

func valuesMatchBaseline(path string, baselineValue, editedValue any) bool {
	return reflect.DeepEqual(normalizeComparable(baselineValue), normalizeComparable(editedValue))
}

func normalizeComparable(value any) any {
	switch typed := value.(type) {
	case map[string]any:
		out := make(map[string]any, len(typed))
		for key, item := range typed {
			out[key] = normalizeComparable(item)
		}
		return out
	case []any:
		out := make([]any, len(typed))
		for i, item := range typed {
			out[i] = normalizeComparable(item)
		}
		return out
	default:
		return value
	}
}

func stripUnchangedManagedKeys(remaining map[string]any, declarations []managedKeyDeclaration, baseline map[string]any, resolved bool) ([]string, bool) {
	stripped := false
	var strippedKeys []string
	var walk func(prefix string, node map[string]any)
	walk = func(prefix string, node map[string]any) {
		for key, value := range node {
			path := key
			if prefix != "" {
				path = prefix + "." + key
			}
			if declaration, matched := managedKeyForPath(declarations, path, resolved); matched && managedKeyActive(declaration, baseline, path) {
				if managedValueUnchanged(baseline, path, value) {
					delete(node, key)
					strippedKeys = append(strippedKeys, path)
					stripped = true
					continue
				}
			}
			if child, ok := value.(map[string]any); ok {
				walk(path, child)
				if len(child) == 0 {
					delete(node, key)
					stripped = true
				}
			}
		}
	}
	walk("", remaining)
	return strippedKeys, stripped
}

func managedKeyActive(declaration managedKeyDeclaration, baseline map[string]any, path string) bool {
	if declaration.Condition != "projected" {
		return true
	}
	_, projected := lookupPath(baseline, path)
	return projected
}

// managedKeyForPath reports whether the dotted path is covered by a managed
// key declaration. A "*" declaration segment matches one path level; a
// declaration that names a whole subtree ("providers") covers every deeper
// path under it.
func managedKeyForPath(declarations []managedKeyDeclaration, path string, providerResolved bool) (managedKeyDeclaration, bool) {
	for _, declaration := range declarations {
		if declaration.Condition == "model_provider_resolved" && !providerResolved {
			continue
		}
		if managedPathCovers(declaration.Key, path) {
			return declaration, true
		}
	}
	return managedKeyDeclaration{}, false
}

func managedPathCovers(managed, path string) bool {
	managedParts := strings.Split(managed, ".")
	pathParts := strings.Split(path, ".")
	if len(managedParts) > len(pathParts) {
		return false
	}
	for i, part := range managedParts {
		if part == "*" {
			continue
		}
		if part != pathParts[i] {
			return false
		}
	}
	return true
}

// mapImportConfigDocument syncs structured-expressible keys into the profile
// fields and renders the remainder back as provider-native text.
func (s *Service) mapImportConfigDocument(profile Profile, doc map[string]any, rawText string, declarations []managedKeyDeclaration, baseline map[string]any, generatedPaths []string) (Fields, string, []string) {
	fields := profile.Fields
	var mapped []string

	remaining := make(map[string]any, len(doc))
	for key, value := range doc {
		remaining[key] = value
	}

	if existingEnvMappable(profile.Provider) {
		if envNode, ok := remaining["env"].(map[string]any); ok {
			// The edited env map replaces the structured env wholesale — Story 6:
			// keys removed in the editor are removed from the structured field,
			// so raw edit → import round-trips instead of patching. Generated
			// redaction placeholders are daemon provenance, never operator
			// input: they drop out instead of persisting into Fields.Env.
			fields.Env = make(map[string]string, len(envNode))
			for envKey, envValue := range envNode {
				text, ok := envValue.(string)
				if !ok {
					continue
				}
				// Credential-generated paths are daemon output; they drop
				// out of the structured env regardless of their value.
				if slices.Contains(generatedPaths, "env."+envKey) {
					continue
				}
				fields.Env[envKey] = text
			}
			mapped = append(mapped, "env")
			delete(remaining, "env")
		} else if _, present := remaining["env"]; !present {
			fields.Env = nil
			mapped = append(mapped, "env")
		}
		// Without a Model Provider, ANTHROPIC_MODEL / ANTHROPIC_BASE_URL are
		// projections of the structured Model / Endpoint fields. Consume them
		// back so one open→import cycle does not freeze derived values into
		// Fields.Env and dethrone the structured form (Story 6). With a Model
		// Provider they stay Managed Keys and refuse above.
		if profile.Provider == ProviderClaudeCode && strings.TrimSpace(profile.Fields.ModelProviderID) == "" {
			// Absence of the key clears the structured field so deletion
			// round-trips, mirroring the Codex model mapping.
			if value, present := fields.Env["ANTHROPIC_MODEL"]; present {
				fields.Model = value
				mapped = append(mapped, "env.ANTHROPIC_MODEL")
			} else if strings.TrimSpace(fields.Model) != "" {
				fields.Model = ""
				mapped = append(mapped, "env.ANTHROPIC_MODEL")
			}
			delete(fields.Env, "ANTHROPIC_MODEL")
			if value, present := fields.Env["ANTHROPIC_BASE_URL"]; present {
				fields.Endpoint = value
				mapped = append(mapped, "env.ANTHROPIC_BASE_URL")
			} else if strings.TrimSpace(fields.Endpoint) != "" {
				fields.Endpoint = ""
				mapped = append(mapped, "env.ANTHROPIC_BASE_URL")
			}
			delete(fields.Env, "ANTHROPIC_BASE_URL")
		}
	}

	// A top-level Codex `model` maps into the structured model
	// field whenever it is not a Managed Config Key (model provider resolved)
	// — the structured form stays the single source of truth. Absence of
	// the key in the edited document clears the structured field so
	// deletion round-trips.
	if profile.Provider == ProviderCodex && strings.TrimSpace(profile.Fields.ModelProviderID) == "" {
		if model, ok := remaining["model"].(string); ok {
			fields.Model = strings.TrimSpace(model)
			mapped = append(mapped, "model")
			delete(remaining, "model")
		} else if _, present := remaining["model"]; !present && strings.TrimSpace(fields.Model) != "" {
			fields.Model = ""
			mapped = append(mapped, "model")
		}
	}

	// Catalog-sourced plugins the editor round-trips through enabledPlugins
	// map back into the structured Runtime Extensions field; unknown refs
	// stay in the remainder for the provider to resolve. The editor map is
	// the full set of catalog plugins: false and absence both drop the
	// structured entry, and known refs never linger in the remainder.
	if profile.Provider == ProviderClaudeCode {
		kept := make([]RuntimeExtensionRef, 0, len(profile.Fields.RuntimeExtensions))
		for _, existing := range profile.Fields.RuntimeExtensions {
			if s.isKnownInstallRef(existing.Config["install_ref"]) {
				continue
			}
			kept = append(kept, existing)
		}
		if plugins, ok := remaining["enabledPlugins"].(map[string]any); ok {
			for ref, value := range plugins {
				if !s.isKnownInstallRef(ref) {
					continue
				}
				delete(plugins, ref)
				mapped = append(mapped, "enabledPlugins."+ref)
				enabled, isBool := value.(bool)
				if !isBool || !enabled {
					continue
				}
				on := true
				kept = append(kept, RuntimeExtensionRef{
					ID:      pluginIDFromInstallRef(ref),
					Enabled: &on,
					Config:  map[string]string{"install_ref": ref},
				})
			}
			if len(plugins) == 0 {
				delete(remaining, "enabledPlugins")
			}
		} else {
			mapped = append(mapped, "enabledPlugins")
		}
		fields.RuntimeExtensions = kept
	}

	resolved := strings.TrimSpace(profile.Fields.ModelProviderID) != ""
	// MCP config sections are harness-generated at projection (trusted
	// server injection) and out of scope for the Custom Config File. They
	// never persist into the remainder; the structured MCPServers field is
	// their only source of truth.
	if _, present := remaining["mcp_servers"]; present {
		delete(remaining, "mcp_servers")
		mapped = append(mapped, "mcp_servers")
	}
	strippedKeys, stripped := stripUnchangedManagedKeys(remaining, declarations, baseline, resolved)

	// The operator's raw text is preserved verbatim — comments and
	// formatting included — whenever nothing mapped or stripped away.
	if len(mapped) == 0 && !stripped {
		return fields, rawText, mapped
	}
	// Line surgery drops the lines of mapped and stripped keys; comments
	// and formatting on the surviving lines stay byte-for-byte.
	dropped := append([]string{}, mapped...)
	dropped = append(dropped, strippedKeys...)
	remainder := s.renderRemainderVerbatim(profile.Provider, remaining, dropped, rawText, baseline)
	return fields, remainder, mapped
}

// renderRemainderVerbatim keeps the operator's raw text whenever a
// line-based edit can express the mapping: lines carrying mapped or
// stripped top-level keys drop out, everything else (comments, blank
// lines, formatting) survives untouched. When the shape defeats line
// surgery, fall back to re-encoding the parsed remainder.
func (s *Service) renderRemainderVerbatim(provider Provider, remaining map[string]any, dropped []string, rawText string, baseline map[string]any) string {
	if len(remaining) == 0 {
		return ""
	}
	if len(dropped) == 0 {
		return rawText
	}
	if importConfigFormat(provider) == "json" {
		if edited, err := configtext.RenderJSONTarget(rawText, remaining); err == nil {
			return edited
		}
		return renderRemainder(provider, remaining)
	}
	if importConfigFormat(provider) == "toml" {
		if edited, err := configtext.RenderTOMLTarget(rawText, remaining); err == nil {
			return edited
		}
		return renderRemainder(provider, remaining)
	}
	return renderRemainder(provider, remaining)
}

// pluginIDFromInstallRef derives a stable Runtime Extension ID from a
// catalog install ref ("plugin@marketplace" → "plugin").
func pluginIDFromInstallRef(ref string) string {
	if at := strings.Index(ref, "@"); at > 0 {
		return ref[:at]
	}
	return ref
}

// existingEnvMappable reports whether the provider's main config carries an
// env map that maps onto the structured env field.
func existingEnvMappable(provider Provider) bool {
	return provider == ProviderClaudeCode
}

// renderRemainder re-encodes the un-mappable remainder as provider-native
// text, preserving the operator's format expectations.
func renderRemainder(provider Provider, remaining map[string]any) string {
	if len(remaining) == 0 {
		return ""
	}
	switch importConfigFormat(provider) {
	case "json":
		raw, err := json.MarshalIndent(remaining, "", "  ")
		if err != nil {
			return ""
		}
		return string(raw)
	case "toml":
		var b strings.Builder
		if err := toml.NewEncoder(&b).Encode(remaining); err != nil {
			return ""
		}
		return b.String()
	default:
		return ""
	}
}
