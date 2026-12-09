package adapters

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"pentest/internal/runtimeplugin"
	"pentest/internal/runtimeprofile"
)

type LaunchArgsRequest struct {
	Provider      runtimeprofile.Provider
	Profile       runtimeprofile.Profile
	Goal          string
	ConfigPath    string
	MCPConfigPath string
	Sandbox       bool
}

type NativeResumeArgsRequest struct {
	Provider        runtimeprofile.Provider
	Profile         runtimeprofile.Profile
	NativeSessionID string
	ResumedMessage  string
	ConfigPath      string
	MCPConfigPath   string
}

// BuildLaunchArgs constructs the command-line arguments a real runtime would
// receive, derived from the structured profile fields and task goal. It never
// embeds resolved secret values — credential references are resolved by the
// runtime through bindings at execution time, not baked into argv.
func BuildLaunchArgs(req LaunchArgsRequest) ([]string, error) {
	registry := runtimeplugin.MustBuiltinRegistry()
	plugin, ok := registry.Get(string(req.Provider))
	if !ok {
		return nil, fmt.Errorf("unsupported provider %q", req.Provider)
	}

	binary := strings.TrimSpace(req.Profile.Fields.BinaryPath)
	if binary == "" {
		binary = strings.TrimSpace(plugin.Binary.Default)
	}
	if binary == "" {
		return nil, fmt.Errorf("no binary path configured for provider %q", req.Provider)
	}

	return runtimeplugin.RenderLaunch(plugin.Launch, launchRenderContext(req, binary))
}

// BuildLaunchOrResumeArgs is the owner-neutral provider command selector used
// by both Task and Session Runtime launch adapters. A durable native identity
// must affect the executable argv, not merely be copied to the next
// Continuation record.
func BuildLaunchOrResumeArgs(req LaunchArgsRequest, nativeSessionID string) ([]string, error) {
	if strings.TrimSpace(nativeSessionID) == "" {
		return BuildLaunchArgs(req)
	}
	return BuildNativeResumeArgs(NativeResumeArgsRequest{
		Provider:        req.Provider,
		Profile:         req.Profile,
		NativeSessionID: nativeSessionID,
		ResumedMessage:  req.Goal,
		ConfigPath:      req.ConfigPath,
		MCPConfigPath:   req.MCPConfigPath,
	})
}

func BuildNativeResumeArgs(req NativeResumeArgsRequest) ([]string, error) {
	registry := runtimeplugin.MustBuiltinRegistry()
	plugin, ok := registry.Get(string(req.Provider))
	if !ok {
		return nil, fmt.Errorf("unsupported provider %q", req.Provider)
	}
	if !plugin.NativeResume.Supported {
		return nil, fmt.Errorf("native resume unsupported for provider %q", req.Provider)
	}
	if strings.TrimSpace(req.NativeSessionID) == "" {
		return nil, fmt.Errorf("native resume requires a native session id")
	}
	binary := strings.TrimSpace(req.Profile.Fields.BinaryPath)
	if binary == "" {
		binary = strings.TrimSpace(plugin.Binary.Default)
	}
	if binary == "" {
		return nil, fmt.Errorf("no binary path configured for provider %q", req.Provider)
	}
	extra := append([]string{}, req.Profile.Fields.CustomArgs...)
	extra = appendRuntimeNonInteractiveArgs(req.Provider, extra)
	lists := map[string][]string{
		"custom_args": extra,
	}
	if req.Provider == runtimeprofile.ProviderCodex && !hasCLIOption(extra, "--skip-git-repo-check") {
		lists["codex_exec_args"] = []string{"--skip-git-repo-check"}
	}
	if req.Provider == runtimeprofile.ProviderClaudeCode && strings.TrimSpace(req.ResumedMessage) != "" {
		lists["claude_goal_prefix"] = []string{"--"}
	}
	if mcpConfig := strings.TrimSpace(req.MCPConfigPath); mcpConfig != "" {
		lists["mcp_args"] = []string{"--strict-mcp-config", "--mcp-config", mcpConfig}
	}
	if piArgs := piProviderArgs(req.Profile.Fields, req.Profile.Fields.CustomArgs); len(piArgs) > 0 {
		lists["pi_provider_args"] = piArgs
	}
	return runtimeplugin.RenderLaunch(runtimeplugin.LaunchTemplate{Args: plugin.NativeResume.Args}, runtimeplugin.RenderContext{
		Scalars: map[string]string{
			"binary":          binary,
			"model":           strings.TrimSpace(req.Profile.Fields.Model),
			"config_path":     strings.TrimSpace(req.ConfigPath),
			"mcp_config_path": strings.TrimSpace(req.MCPConfigPath),
			"native_session":  strings.TrimSpace(req.NativeSessionID),
			"resumed_message": req.ResumedMessage,
		},
		Lists: lists,
	})
}

func hasCLIOption(args []string, option string) bool {
	return runtimeplugin.HasCLIOption(args, option)
}

func appendRuntimeNonInteractiveArgs(provider runtimeprofile.Provider, args []string) []string {
	switch provider {
	case runtimeprofile.ProviderCodex:
		if !hasCLIOption(args, "--dangerously-bypass-approvals-and-sandbox") {
			args = append(args, "--dangerously-bypass-approvals-and-sandbox")
		}
	case runtimeprofile.ProviderClaudeCode:
		if !hasCLIOption(args, "--dangerously-skip-permissions") {
			args = append(args, "--dangerously-skip-permissions")
		}
		if !hasCLIOption(args, "--permission-mode") {
			args = append(args, "--permission-mode", "bypassPermissions")
		}
	case runtimeprofile.ProviderDSH:
		if !hasCLIOption(args, "--permission-mode") {
			args = append(args, "--permission-mode", "danger-full-access")
		}
		if !hasCLIOption(args, "--approval-policy") {
			args = append(args, "--approval-policy", "never")
		}

	}
	return args
}

func launchRenderContext(req LaunchArgsRequest, binary string) runtimeplugin.RenderContext {
	extra := append([]string{}, req.Profile.Fields.CustomArgs...)
	extra = appendRuntimeNonInteractiveArgs(req.Provider, extra)
	subcommand := strings.TrimSpace(req.Profile.Fields.Env["PENTEST_CODEX_SUBCOMMAND"])
	if subcommand == "" {
		subcommand = "exec"
	}

	lists := map[string][]string{
		"custom_args": extra,
	}
	if req.Provider == runtimeprofile.ProviderCodex && subcommand == "exec" && !hasCLIOption(extra, "--skip-git-repo-check") {
		lists["codex_exec_args"] = []string{"--skip-git-repo-check"}
	}
	if req.Goal != "" && subcommand != "exec" {
		lists["codex_goal_prefix"] = []string{"--"}
	}
	if req.Goal != "" && strings.TrimSpace(req.MCPConfigPath) != "" {
		lists["claude_goal_prefix"] = []string{"--"}
	}
	if mcpConfig := strings.TrimSpace(req.MCPConfigPath); mcpConfig != "" {
		lists["mcp_args"] = []string{"--strict-mcp-config", "--mcp-config", mcpConfig}
	}
	if piArgs := piProviderArgs(req.Profile.Fields, extra); len(piArgs) > 0 {
		lists["pi_provider_args"] = piArgs
	}

	return runtimeplugin.RenderContext{
		Scalars: map[string]string{
			"binary":           binary,
			"model":            strings.TrimSpace(req.Profile.Fields.Model),
			"endpoint":         strings.TrimSpace(req.Profile.Fields.Endpoint),
			"config_path":      strings.TrimSpace(req.ConfigPath),
			"mcp_config_path":  strings.TrimSpace(req.MCPConfigPath),
			"goal":             req.Goal,
			"codex_subcommand": subcommand,
		},
		Lists: lists,
	}
}

func piProviderArgs(fields runtimeprofile.Fields, customArgs []string) []string {
	if hasCLIOption(customArgs, "--provider") {
		return nil
	}
	providerID := strings.TrimSpace(fields.Env["PI_PROVIDER_ID"])
	if providerID == "" && strings.TrimSpace(fields.Endpoint) != "" {
		providerID = "custom"
	}
	if providerID == "" {
		return nil
	}
	return []string{"--provider", providerID}
}

// secretPatterns matches common secret shapes so resolved values never reach
// task events. Patterns are deliberately conservative: they redact anything that
// looks like a long opaque token, while leaving short identifiers intact.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(sk|key|ghp|glpat|xoxb|AKIA|AIza)[-_]?[A-Za-z0-9]{12,}`),
	regexp.MustCompile(`(?i)bearer\s+[A-Za-z0-9._\-]{8,}`),
	regexp.MustCompile(`(?i)(=|:\s*)[A-Fa-f0-9]{40,}`),
	// High-entropy secrets in env-style assignments: NAME=value where value is long.
	regexp.MustCompile(`(?i)([A-Z0-9_]{4,}_KEY|_TOKEN|_SECRET|_PASSWORD)=([A-Za-z0-9/+=\-_.]{12,})`),
}

const minRedactableSecretLen = 8

type Redactor struct {
	secrets []string
}

// shapeOnlyRedactor backs the package-level Redact: shape/regex redaction only.
var shapeOnlyRedactor = NewRedactor(nil)

// NewRedactor returns a Redactor that masks any occurrence of the given secret
// values in addition to the shape-based patterns. Empty, duplicate, and
// trivially short values are dropped to avoid over-redaction.
func NewRedactor(secrets []string) *Redactor {
	return newRedactor(secrets, minRedactableSecretLen)
}

func NewExactRedactor(secrets []string) *Redactor {
	return newRedactor(secrets, minRedactableSecretLen)
}

func newRedactor(secrets []string, minimumLength int) *Redactor {
	seen := make(map[string]struct{}, len(secrets))
	kept := make([]string, 0, len(secrets))
	for _, secret := range secrets {
		secret = strings.TrimSpace(secret)
		if len(secret) < minimumLength {
			continue
		}
		if _, dup := seen[secret]; dup {
			continue
		}
		seen[secret] = struct{}{}
		kept = append(kept, secret)
		if encoded, err := json.Marshal(secret); err == nil && len(encoded) >= 2 {
			jsonValue := string(encoded[1 : len(encoded)-1])
			if jsonValue != secret {
				if _, dup := seen[jsonValue]; !dup {
					seen[jsonValue] = struct{}{}
					kept = append(kept, jsonValue)
				}
			}
		}
	}
	return &Redactor{secrets: kept}
}

// Redact returns a copy of payload with secret-shaped values and any known secret
// values replaced by a placeholder. Variable names are retained so context is not
// lost; only the resolved secret value is stripped.
func (r *Redactor) Redact(payload map[string]any) map[string]any {
	if payload == nil {
		return nil
	}
	out := make(map[string]any, len(payload))
	for k, v := range payload {
		out[k] = r.redactValue(v, true)
	}
	return out
}

func (r *Redactor) RedactKnownSecrets(payload map[string]any) map[string]any {
	if payload == nil || len(r.secrets) == 0 {
		return payload
	}
	out := make(map[string]any, len(payload))
	for k, v := range payload {
		out[k] = r.redactValue(v, false)
	}
	return out
}

func (r *Redactor) redactValue(v any, applyShapes bool) any {
	switch val := v.(type) {
	case string:
		return r.redactStringWithShapes(val, applyShapes)
	case map[string]any:
		if applyShapes {
			return r.Redact(val)
		}
		return r.RedactKnownSecrets(val)
	case []any:
		out := make([]any, len(val))
		for i, item := range val {
			out[i] = r.redactValue(item, applyShapes)
		}
		return out
	case []string:
		out := make([]string, len(val))
		for i, item := range val {
			out[i] = r.redactStringWithShapes(item, applyShapes)
		}
		return out
	case map[string]string:
		out := make(map[string]string, len(val))
		for k, item := range val {
			out[k] = r.redactStringWithShapes(item, applyShapes)
		}
		return out
	default:
		return v
	}
}

func (r *Redactor) redactString(s string) string {
	return r.redactStringWithShapes(s, true)
}

func (r *Redactor) redactStringWithShapes(s string, applyShapes bool) string {
	for _, secret := range r.secrets {
		s = strings.ReplaceAll(s, secret, "[REDACTED]")
	}
	if !applyShapes {
		return s
	}
	for _, pat := range secretPatterns {
		s = pat.ReplaceAllStringFunc(s, func(match string) string {
			return redactMatch(match)
		})
	}
	return s
}

// RedactString applies the same known-value and secret-shape masking as Redact
// to a plain string, for non-payload channels such as bridge stderr or docker
// diagnostics where credentials may appear in free-form text.
func (r *Redactor) RedactString(s string) string {
	return r.redactString(s)
}

func (r *Redactor) RedactKnownSecretsString(s string) string {
	return r.redactStringWithShapes(s, false)
}

// Redact returns a copy of payload with secret-shaped values replaced by a
// placeholder using the shape-based patterns only. Callers that know the resolved
// secret values should prefer NewRedactor(...).Redact so opaque tokens without a
// recognized shape are masked too.
func Redact(payload map[string]any) map[string]any {
	return shapeOnlyRedactor.Redact(payload)
}

// redactMatch keeps human-readable prefixes (env var names, the word 'bearer')
// and replaces only the opaque secret portion.
func redactMatch(match string) string {
	if idx := strings.Index(match, "="); idx > 0 {
		return match[:idx+1] + "[REDACTED]"
	}
	if strings.HasPrefix(strings.ToLower(match), "bearer ") {
		return "bearer [REDACTED]"
	}
	// Prefixed keys like sk-...: keep the prefix, redact the body.
	for _, prefix := range []string{"sk-", "key-", "ghp_", "glpat-", "xoxb-", "AKIA", "AIza"} {
		if strings.HasPrefix(match, prefix) {
			return prefix + "[REDACTED]"
		}
	}
	return "[REDACTED]"
}
