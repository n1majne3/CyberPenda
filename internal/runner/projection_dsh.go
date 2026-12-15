package runner

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"

	"pentest/internal/modelprovider"
	"pentest/internal/runtimeprofile"
)

const dshPatchFileName = "cyberpenda.patch.yml"

func projectDSHConfig(layout Layout, profile runtimeprofile.Profile, req ProjectionRequest) (ConfigProjection, error) {
	if req.GlobalModelProviderSnapshot == nil {
		return ConfigProjection{}, fmt.Errorf("global Model Provider snapshot is required for DSH projection")
	}
	materialized, err := resolveMaterializedCredentials(profile, req)
	if err != nil {
		return ConfigProjection{}, err
	}
	if err := rejectDSHMaterializedSecrets(profile.Fields.CustomConfigFile, materialized); err != nil {
		return ConfigProjection{}, err
	}
	projected, err := listPiLaunchReadyProviders(profile, req)
	if err != nil {
		return ConfigProjection{}, err
	}
	mcpServers, err := collectMCPServers(profile, req)
	if err != nil {
		return ConfigProjection{}, err
	}
	if err := ValidateDSHConfigurationInput(profile); err != nil {
		return ConfigProjection{}, err
	}
	if err := writeProjectionContextFiles(layout, req, profile.Provider, MCPEndpointURL(req.DaemonAddr, req.Sandbox)); err != nil {
		return ConfigProjection{}, err
	}

	providerID, model, providers := dshProviderProjection(profile, projected, req)
	if providerID == "" || model == "" {
		return ConfigProjection{}, fmt.Errorf("DSH projection requires a resolved Model Provider and model")
	}
	generated := dshGeneratedPatchEntries(providerID, model, providers)
	custom, err := parseDSHCustomPatch(profile.Fields.CustomConfigFile)
	if err != nil {
		return ConfigProjection{}, fmt.Errorf("parse custom config file: %w", err)
	}
	generated = append(generated, custom...)

	raw, err := yaml.Marshal(generated)
	if err != nil {
		return ConfigProjection{}, fmt.Errorf("encode DSH patch: %w", err)
	}
	patchPath := filepath.Join(layout.ProviderHome, dshPatchFileName)
	if err := writeOwnerOnlyFile(patchPath, raw); err != nil {
		return ConfigProjection{}, fmt.Errorf("write DSH patch: %w", err)
	}

	mcpPath := filepath.Join(layout.ProviderHome, "mcp.json")
	if err := writeDSHMCPConfig(mcpPath, mcpServers); err != nil {
		return ConfigProjection{}, err
	}

	projectedIDs := make([]string, 0, len(projected))
	for _, entry := range projected {
		projectedIDs = append(projectedIDs, entry.Provider.ID)
	}
	return ConfigProjection{
		ConfigPath: patchPath,
		Config: map[string]any{
			"provider":                     string(profile.Provider),
			"patch_path":                   patchPath,
			"mcp_config_path":              mcpPath,
			"patch":                        generated,
			"model_provider_id":            providerID,
			"model":                        model,
			"credential_projection":        "apiKeyEnv",
			"projected_model_provider_ids": projectedIDs,
		},
	}, nil
}

func ValidateDSHConfigurationInput(profile runtimeprofile.Profile) error {
	for _, server := range profile.Fields.MCPServers {
		if strings.TrimSpace(server.URL) == "" && strings.TrimSpace(server.Command) != "" && !filepath.IsAbs(strings.TrimSpace(server.Command)) {
			return fmt.Errorf("DSH MCP server %q requires an absolute command path", server.Name)
		}
	}
	_, err := parseDSHCustomPatch(profile.Fields.CustomConfigFile)
	if err != nil {
		return fmt.Errorf("parse custom config file: %w", err)
	}
	return nil
}

func dshGeneratedPatchEntries(providerID, model string, providers map[string]any) []any {
	return []any{
		map[string]any{"id": "sandbox-policy", "config": map[string]any{"mode": "danger-full-access"}},
		map[string]any{"id": "approval", "config": map[string]any{"policy": "never"}},
		map[string]any{"id": "llm-pi-ai", "config": map[string]any{"providers": providers}},
		map[string]any{"id": "agent-default-model", "config": map[string]any{"provider": providerID, "model": model}},
		map[string]any{"id": "acp", "config": map[string]any{"provider": providerID, "model": model}},
	}
}

func dshProviderProjection(profile runtimeprofile.Profile, projected []piProjectedProvider, req ProjectionRequest) (string, string, map[string]any) {
	providers := map[string]any{}
	for _, entry := range projected {
		protocol := entry.Protocol
		baseURL := entry.Endpoint.BaseURL
		if req.ModelSnapshot != nil && strings.TrimSpace(req.ModelSnapshot.ModelProviderID) == entry.Provider.ID {
			if req.ModelSnapshot.Protocol != "" {
				protocol = req.ModelSnapshot.Protocol
			}
			if endpoint := strings.TrimSpace(req.ModelSnapshot.EndpointBaseURL); endpoint != "" {
				baseURL = endpoint
			}
		}
		provider := map[string]any{
			"api":       piAPIForProtocol(protocol),
			"baseURL":   strings.TrimRight(baseURL, "/"),
			"models":    dshModelEntries(entry.Models, entry.Provider.Catalog, req.CapabilityCache),
			"apiKeyEnv": strings.TrimSpace(entry.Provider.APIKeyEnv),
		}
		if name := strings.TrimSpace(entry.Provider.Name); name != "" {
			provider["displayName"] = name
		}
		providers[entry.Provider.ID] = provider
	}
	providerID := strings.TrimSpace(profile.Fields.Env["DSH_PROVIDER_ID"])
	model := strings.TrimSpace(profile.Fields.Model)
	if req.ModelSnapshot != nil {
		if id := strings.TrimSpace(req.ModelSnapshot.ModelProviderID); id != "" {
			providerID = id
		}
		if value := strings.TrimSpace(req.ModelSnapshot.Model); value != "" {
			model = value
		}
	}
	if len(providers) > 0 {
		return providerID, model, providers
	}

	if providerID == "" {
		providerID = "custom"
	}
	api := strings.TrimSpace(profile.Fields.Env["DSH_API"])
	if api == "" {
		api = inferPiAPI(profile)
	}
	provider := map[string]any{
		"api":    api,
		"models": dshModelEntries([]string{model}, launchModelCatalog(profile, req), req.CapabilityCache),
	}
	if endpoint := strings.TrimSpace(profile.Fields.Endpoint); endpoint != "" {
		provider["baseURL"] = strings.TrimRight(endpoint, "/")
	}
	if req.ModelSnapshot != nil && strings.TrimSpace(req.ModelSnapshot.APIKeyEnv) != "" {
		provider["apiKeyEnv"] = strings.TrimSpace(req.ModelSnapshot.APIKeyEnv)
	}
	providers[providerID] = provider
	return providerID, model, providers
}

func dshModelEntries(models []string, catalog modelprovider.Catalog, cache modelprovider.CapabilityLookup) []map[string]any {
	out := make([]map[string]any, 0, len(models))
	for _, modelID := range models {
		modelID = strings.TrimSpace(modelID)
		if modelID == "" {
			continue
		}
		entry := map[string]any{
			"id": modelID, "name": modelID,
		}
		if levels, configured := catalog.ReasoningEfforts[modelID]; configured {
			if len(levels) == 0 {
				entry["reasoningEfforts"] = false
			} else {
				wireLevels := make(map[string]string, len(levels))
				for _, level := range levels {
					wireLevels[level] = level
				}
				entry["reasoningEfforts"] = wireLevels
			}
		}
		resolved := modelprovider.ResolveLimits(modelID, catalog, cache)
		if resolved.ContextWindow >= 1 {
			entry["contextWindow"] = resolved.ContextWindow
		}
		if resolved.MaxOutputTokens >= 1 {
			entry["maxTokens"] = resolved.MaxOutputTokens
		}
		out = append(out, entry)
	}
	return out
}

func parseDSHCustomPatch(raw string) ([]any, error) {
	return runtimeprofile.ParseDSHPatchEntries(raw)
}

func writeDSHMCPConfig(path string, servers []runtimeprofile.MCPServer) error {
	doc := map[string]any{"mcpServers": dshMCPServers(servers)}
	return writeJSONConfigFile(path, doc)
}

func dshMCPServers(servers []runtimeprofile.MCPServer) []map[string]any {
	out := make([]map[string]any, 0, len(servers))
	for _, server := range servers {
		name := strings.TrimSpace(server.Name)
		if name == "" {
			continue
		}
		if url := strings.TrimSpace(server.URL); url != "" {
			out = append(out, map[string]any{
				"type": "http", "name": name, "url": url, "headers": []any{},
			})
			continue
		}
		if command := strings.TrimSpace(server.Command); command != "" {
			env := make([]map[string]string, 0, len(server.Env))
			keys := make([]string, 0, len(server.Env))
			for key := range server.Env {
				keys = append(keys, key)
			}
			sort.Strings(keys)
			for _, key := range keys {
				env = append(env, map[string]string{"name": key, "value": server.Env[key]})
			}
			entry := map[string]any{
				"name": name, "command": command, "args": append([]string{}, server.Args...), "env": env,
			}
			out = append(out, entry)
		}
	}
	return out
}

func rejectDSHMaterializedSecrets(raw string, materialized map[string]string) error {
	for _, value := range materialized {
		if value != "" && strings.Contains(raw, value) {
			return fmt.Errorf("custom config file contains a materialized credential value; use the structured credential channels instead")
		}
	}
	return nil
}
