package runner

import (
	"encoding/json"
	"fmt"
	"maps"
	"net"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"pentest/internal/owner"
	"pentest/internal/project"
	"pentest/internal/runtimeprofile"
	"pentest/internal/task"
)

// RuntimeOwnerContext carries one validated owner binding into launch
// projection. Mixed Task/Session identities cannot be represented.
type RuntimeOwnerContext struct {
	BlackboardProtocol   string
	Owner                owner.Contract
	TaskType             task.Type
	MCPURL               string
	APIURL               string
	InterfaceToken       string
	BlackboardMode       string
	ContinuationID       string
	WorkingGraphRoot     string
	WorkingGraphOutbox   string
	WorkingGraphReceipts string
	Provider             runtimeprofile.Provider
	Sandbox              bool
	ScopeSnapshot        project.Scope
}

func taskContextFromProjection(req ProjectionRequest, provider runtimeprofile.Provider, mcpURL string) RuntimeOwnerContext {
	ctx := RuntimeOwnerContext{
		BlackboardProtocol: req.BlackboardProtocol,
		Owner:              req.Owner,
		TaskType:           req.TaskType,
		MCPURL:             mcpURL,
		Provider:           provider,
		Sandbox:            req.Sandbox,
		ScopeSnapshot:      req.ScopeSnapshot,
	}
	return ctx
}

func APIEndpointURL(daemonAddr string, sandbox bool) string {
	host, port := splitListenHostPort(daemonAddr)
	if sandbox {
		host = "host.docker.internal"
	} else if host == "" || host == "0.0.0.0" || host == "[::]" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/api"
}

func MCPEndpointURL(daemonAddr string, sandbox bool) string {
	host, port := splitListenHostPort(daemonAddr)
	if sandbox {
		host = "host.docker.internal"
	} else if host == "" || host == "0.0.0.0" || host == "[::]" || host == "::" {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/mcp"
}

func splitListenHostPort(addr string) (host, port string) {
	addr = strings.TrimSpace(addr)
	if addr == "" {
		return "127.0.0.1", "8787"
	}
	if strings.HasPrefix(addr, "[") {
		if h, p, err := net.SplitHostPort(addr); err == nil {
			return strings.Trim(h, "[]"), p
		}
	}
	if h, p, err := net.SplitHostPort(addr); err == nil {
		return h, p
	}
	return addr, "8787"
}

const HostBrowserMCPName = "host_browser"

func collectMCPServers(profile runtimeprofile.Profile, req ProjectionRequest) ([]runtimeprofile.MCPServer, error) {
	servers := make([]runtimeprofile.MCPServer, 0, len(profile.Fields.MCPServers)+1)
	for _, server := range profile.Fields.MCPServers {
		if strings.TrimSpace(server.Name) != HostBrowserMCPName {
			servers = append(servers, server)
		}
	}
	if req.HostBrowserMCPURL != "" {
		servers = append(servers, runtimeprofile.MCPServer{Name: HostBrowserMCPName, Mode: runtimeprofile.MCPServerExternal, URL: req.HostBrowserMCPURL})
	}
	return servers, nil
}

func writeProjectionContextFiles(layout Layout, req ProjectionRequest, provider runtimeprofile.Provider, mcpURL string) error {
	if req.BlackboardProjection != BlackboardProjectionOmitted {
		return writeTaskContextFiles(layout, taskContextFromProjection(req, provider, mcpURL))
	}
	if !req.Owner.IsTask() {
		return nil
	}
	dir := filepath.Join(layout.Workdir, ".pentest")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("prepare task Scope directory: %w", err)
	}
	return writeTaskScopeFile(dir, req.ScopeSnapshot)
}

func writeTaskContextFiles(layout Layout, ctx RuntimeOwnerContext) error {
	if strings.TrimSpace(ctx.Owner.ID) == "" {
		return nil
	}
	dir := filepath.Join(layout.Workdir, ".pentest")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("prepare task context dir: %w", err)
	}
	payload := map[string]string{}
	if ctx.Owner.ProjectID != "" {
		payload["project_id"] = ctx.Owner.ProjectID
	}
	if ctx.Owner.TaskID != "" {
		payload["task_id"] = ctx.Owner.TaskID
	}
	if ctx.Owner.SessionID != "" {
		payload["session_id"] = ctx.Owner.SessionID
	}
	raw, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return fmt.Errorf("encode task context: %w", err)
	}
	path := filepath.Join(dir, "context.json")
	if err := writeOwnerOnlyFile(path, raw); err != nil {
		return fmt.Errorf("write task context: %w", err)
	}
	if ctx.Owner.IsTask() {
		if err := writeTaskScopeFile(dir, ctx.ScopeSnapshot); err != nil {
			return err
		}
	}
	if err := writeRuntimeSmokeInstructions(layout.Workdir, ctx); err != nil {
		return err
	}
	return nil
}

func writeOwnerOnlyFile(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".runtime-context-*.tmp")
	if err != nil {
		return err
	}
	tmpPath := tmp.Name()
	defer func() { _ = os.Remove(tmpPath) }()
	if err := tmp.Chmod(0o600); err != nil {
		_ = tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmpPath, path)
}

func writeTaskScopeFile(dir string, scope project.Scope) error {
	raw, err := json.MarshalIndent(scope, "", "  ")
	if err != nil {
		return fmt.Errorf("encode task scope: %w", err)
	}
	path := filepath.Join(dir, "scope.json")
	if err := writeOwnerOnlyFile(path, raw); err != nil {
		return fmt.Errorf("write task scope: %w", err)
	}
	return nil
}

func writeRuntimeSmokeInstructions(workdir string, ctx RuntimeOwnerContext) error {
	if ctx.BlackboardProtocol == "fgs" {
		return writeFGSInstructions(workdir, ctx)
	}
	if strings.TrimSpace(ctx.Owner.ID) == "" {
		return nil
	}
	var b strings.Builder
	if ctx.Owner.IsSession() {
		b.WriteString("# Non-Project Session context\n\n")
		b.WriteString("Session authority is supplied by the runtime capability; do not invent a Project identity. No write-capable Blackboard interface is projected. Identifiers are projected as `PENTEST_*` environment variables:\n\n")
		fmt.Fprintf(&b, "- session_id: `%s`\n", ctx.Owner.SessionID)
	} else {
		switch ctx.TaskType {
		case task.TypePentest:
			b.WriteString("# Pentest task context\n\n")
		case task.TypeCTFChallenge:
			b.WriteString("# CTF Challenge task context\n\n")
		default:
			b.WriteString("# Project task context\n\n")
		}
		if instructions := ctx.TaskType.RuntimeInstructions(); instructions != "" {
			b.WriteString(instructions)
			b.WriteString("\n\n")
		}
		b.WriteString("No write-capable Blackboard interface is projected. Owner identifiers are projected as `PENTEST_*` environment variables:\n\n")
		fmt.Fprintf(&b, "- project_id: `%s`\n", ctx.Owner.ProjectID)
	}
	if ctx.Owner.TaskID != "" {
		fmt.Fprintf(&b, "- task_id: `%s`\n", ctx.Owner.TaskID)
	}
	b.WriteString("\nRead `.pentest/context.json` or the matching `PENTEST_*` env vars if needed. If `.pentest/blackboard.json` exists, treat it as a historical read-only snapshot.\n")
	b.WriteString("For black-box web targets, discover APIs with `curl`/httpx first (including frontend bundles); use `agent-browser` when you need DOM, cookies, or interactive flows.\n")
	if ctx.Owner.IsTask() {
		b.WriteString("\n## Authorized scope\n\n")
		b.WriteString("Read `.pentest/scope.json` for the task scope snapshot captured at launch. ")
		b.WriteString("Stay within listed domains, URLs, IPs, ports, exclusions, and testing limits. ")
		b.WriteString("Do not test assets outside this scope until an operator updates the Scope.\n")
	}
	if ctx.Sandbox {
		b.WriteString("\n## Sandbox skills and browser\n\n")
		fmt.Fprintf(&b, "Enabled task skills are linked at `%s/` and materialized under the task-local skills root.\n", SkillsWorkdirRelPath(ctx.Provider))
		b.WriteString("For interactive web testing, use the `agent-browser` CLI.\n")
		if ctx.Owner.IsTask() && ctx.TaskType == task.TypePentest {
			b.WriteString("For visual proof, save a capture with `mkdir -p graph/evidence && agent-browser screenshot graph/evidence/NAME.png` and attach it with `pentestctl findings attach-image`.\n")
		}
		b.WriteString("\n## Host-reachable targets\n\n")
		b.WriteString("Loopback targets (`127.0.0.1`, `localhost`) in your task goal have been rewritten to `host.docker.internal` so you can reach services running on the host. Use the `host.docker.internal` addresses exactly as given; do not try to reinstall or relaunch the target service yourself.\n")
	}
	path := filepath.Join(workdir, "AGENTS.md")
	return writeOwnerOnlyFile(path, []byte(b.String()))
}

func writeClaudeMCPConfig(workdir string, servers []runtimeprofile.MCPServer) error {
	doc := map[string]any{"mcpServers": claudeMCPServers(servers)}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode claude mcp config: %w", err)
	}
	path := filepath.Join(workdir, ".mcp.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("write claude mcp config: %w", err)
	}
	return nil
}

func claudeMCPServers(servers []runtimeprofile.MCPServer) map[string]any {
	out := make(map[string]any, len(servers))
	for _, server := range servers {
		name := strings.TrimSpace(server.Name)
		if name == "" {
			continue
		}
		entry := map[string]any{}
		if url := strings.TrimSpace(server.URL); url != "" {
			entry["type"] = "http"
			entry["url"] = url
		} else if command := strings.TrimSpace(server.Command); command != "" {
			entry["command"] = command
			if len(server.Args) > 0 {
				entry["args"] = server.Args
			}
			if len(server.Env) > 0 {
				entry["env"] = server.Env
			}
		} else {
			continue
		}
		out[name] = entry
	}
	return out
}

func writePiMCPConfig(agentDir string, servers []runtimeprofile.MCPServer) error {
	doc := map[string]any{"mcpServers": piMCPServers(servers)}
	raw, err := json.MarshalIndent(doc, "", "  ")
	if err != nil {
		return fmt.Errorf("encode pi mcp config: %w", err)
	}
	path := filepath.Join(agentDir, "mcp.json")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return fmt.Errorf("write pi mcp config: %w", err)
	}
	return nil
}

func piMCPServers(servers []runtimeprofile.MCPServer) map[string]any {
	out := make(map[string]any, len(servers))
	for _, server := range servers {
		name := strings.TrimSpace(server.Name)
		if name == "" {
			continue
		}
		entry := map[string]any{}
		if url := strings.TrimSpace(server.URL); url != "" {
			entry["transport"] = "streamable-http"
			entry["url"] = url
			entry["lifecycle"] = "eager"
		} else if command := strings.TrimSpace(server.Command); command != "" {
			entry["transport"] = "stdio"
			entry["command"] = command
			if len(server.Args) > 0 {
				entry["args"] = server.Args
			}
			if len(server.Env) > 0 {
				entry["env"] = server.Env
			}
			entry["lifecycle"] = "eager"
		} else {
			continue
		}
		out[name] = entry
	}
	return out
}

func appendCodexMCPTOML(builder *strings.Builder, servers []runtimeprofile.MCPServer) {
	if len(servers) == 0 {
		return
	}
	builder.WriteString("\n[mcp_servers]\n")
	for _, server := range servers {
		name := strings.TrimSpace(server.Name)
		if name == "" {
			continue
		}
		key := tomlKey(name)
		fmt.Fprintf(builder, "\n[mcp_servers.%s]\n", key)
		if url := strings.TrimSpace(server.URL); url != "" {
			fmt.Fprintf(builder, "url = %q\n", url)
			fmt.Fprintf(builder, "enabled = true\n")
			continue
		}
		if command := strings.TrimSpace(server.Command); command != "" {
			fmt.Fprintf(builder, "command = %q\n", command)
			if len(server.Args) > 0 {
				fmt.Fprintf(builder, "args = %s\n", formatTOMLStringArray(server.Args))
			}
			fmt.Fprintf(builder, "enabled = true\n")
			if len(server.Env) > 0 {
				fmt.Fprintf(builder, "\n[mcp_servers.%s.env]\n", key)
				for _, envKey := range slices.Sorted(maps.Keys(server.Env)) {
					fmt.Fprintf(builder, "%s = %q\n", tomlKey(envKey), server.Env[envKey])
				}
			}
		}
	}
}

func tomlKey(name string) string {
	for _, r := range name {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return strconv.Quote(name)
		}
	}
	return name
}

func formatTOMLStringArray(values []string) string {
	quoted := make([]string, len(values))
	for i, value := range values {
		quoted[i] = fmt.Sprintf("%q", value)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// LaunchMCPConfigPath returns the Claude Code --mcp-config path when trusted MCP
// is projected for a task.
func LaunchMCPConfigPath(layout Layout, provider runtimeprofile.Provider, sandbox bool, projection ConfigProjection) string {
	if provider != runtimeprofile.ProviderClaudeCode {
		return ""
	}
	if projection.Config["mcp_servers"] == nil {
		return ""
	}
	hostPath := filepath.Join(layout.Workdir, ".mcp.json")
	return LaunchConfigPath(layout, provider, hostPath, sandbox)
}

func mcpPreview(servers []runtimeprofile.MCPServer) []map[string]any {
	if len(servers) == 0 {
		return nil
	}
	out := make([]map[string]any, 0, len(servers))
	for _, server := range servers {
		entry := map[string]any{
			"name": server.Name,
			"mode": string(server.Mode),
		}
		if server.URL != "" {
			entry["url"] = server.URL
		}
		if server.Command != "" {
			entry["command"] = server.Command
		}
		if len(server.Args) > 0 {
			entry["args"] = server.Args
		}
		out = append(out, entry)
	}
	return out
}
