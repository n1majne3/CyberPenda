package runtimeplugin

func BuiltinPlugins() []Plugin {
	commonFields := []ProfileField{
		{Name: "binary_path", Type: "string", Label: "Binary path"},
		{Name: "model", Type: "string", Label: "Model"},
		{Name: "endpoint", Type: "url", Label: "Endpoint"},
		{Name: "custom_args", Type: "string_list", Label: "Custom args"},
		{Name: "env", Type: "env_map", Label: "Environment"},
		{Name: "api_keys", Type: "secret_env_map", Label: "API keys"},
		{Name: "credential_refs", Type: "string_list", Label: "Credential refs"},
		{Name: "runtime_extensions", Type: "runtime_extensions", Label: "Runtime extensions"},
		{Name: "mcp_servers", Type: "mcp_servers", Label: "MCP servers"},
		{Name: "default_runner", Type: "runner", Label: "Default runner"},
		{Name: "sandbox_image", Type: "string", Label: "Sandbox image"},
	}

	return []Plugin{
		{
			SchemaVersion: SchemaVersion,
			ID:            "fake",
			Name:          "Fake",
			Description:   "In-process fake runtime for harness and UI tests.",
			Binary:        Binary{Default: "fake"},
			Capabilities: Capabilities{
				Sandbox:              true,
				Host:                 true,
				StreamingTranscript:  false,
				Resume:               false,
				PersistentSession:    true,
				SendTurn:             true,
				InterruptTurn:        true,
				InterruptThenReplace: true,
				InTurnSteer:          true,
				PermissionResponse:   true,
				ResumeSession:        true,
			},
			ModelProvider:    ModelProvider{Requirement: "none"},
			ProfileSchema:    ProfileSchema{Fields: commonFields},
			ConfigProjection: ConfigProjection{Primitive: "none"},
			Launch:           LaunchTemplate{Args: []string{"{{binary}}", "{{goal}}"}},
			Transcript:       Transcript{Parser: "plain_runtime_output"},
		},
		{
			SchemaVersion: SchemaVersion,
			ID:            "codex",
			Name:          "Codex",
			Description:   "OpenAI Codex CLI runtime provider.",
			Binary:        Binary{Default: "codex", ProfileField: "binary_path"},
			Capabilities: Capabilities{
				Sandbox:              true,
				Host:                 true,
				MCPConfig:            true,
				StreamingTranscript:  true,
				Resume:               true,
				PersistentSession:    true,
				SendTurn:             true,
				InterruptTurn:        true,
				InterruptThenReplace: true,
				InTurnSteer:          true,
				PermissionResponse:   true,
				ResumeSession:        true,
			},
			ModelProvider: ModelProvider{
				Requirement:        "required",
				SupportedProtocols: []string{"openai_responses"},
				ProtocolPreference: []string{"openai_responses"},
			},
			ProfileSchema: codexProfileSchema(commonFields),
			ConfigProjection: ConfigProjection{
				Primitive:  "codex_home",
				ConfigPath: "runtime-home/codex/config.toml",
				ManagedKeys: []ManagedKey{
					{Key: "approval_policy", Field: "non-interactive defaults"},
					{Key: "sandbox_mode", Field: "non-interactive defaults"},
					{Key: "model", Field: "model", Condition: "model_provider_resolved"},
					{Key: "model_context_window", Field: "model", Condition: "model_provider_resolved"},
					{Key: "model_max_output_tokens", Field: "model", Condition: "model_provider_resolved"},
					{Key: "model_catalog_json", Field: "model", Condition: "model_provider_resolved"},
					{Key: "model_provider", Field: "model_provider_id", Condition: "model_provider_resolved"},
					{Key: "model_providers.*", Field: "model_provider_id", Condition: "model_provider_resolved"},
					// In-turn multi-agent keys are managed when the
					// codex_multi_agent structured field projects them.
					{Key: "features.multi_agent", Field: "codex_multi_agent", Condition: "projected"},
					{Key: "features.multi_agent_v2", Field: "codex_multi_agent", Condition: "projected"},
					{Key: "agents.enabled", Field: "codex_multi_agent", Condition: "projected"},
					{Key: "agents.max_concurrent_threads_per_session", Field: "codex_multi_agent", Condition: "projected"},
					{Key: "agents.max_depth", Field: "codex_multi_agent", Condition: "projected"},
				},
			},
			Launch: LaunchTemplate{
				Args: []string{"{{binary}}", "{{codex_subcommand}}", "--model", "{{model}}", "{{codex_exec_args}}", "{{custom_args}}", "{{codex_goal_prefix}}", "{{goal}}"},
			},
			NativeResume: NativeResume{
				Supported:     true,
				SessionSource: "codex_session_jsonl",
				Args:          []string{"{{binary}}", "exec", "--model", "{{model}}", "{{codex_exec_args}}", "{{custom_args}}", "resume", "{{native_session}}", "{{resumed_message}}"},
			},
			ProcessEnv:    map[string]string{"CODEX_HOME": "{{runtime_home}}/codex"},
			CredentialEnv: []string{"OPENAI_API_KEY", "CODEX_API_KEY"},
			Transcript:    Transcript{Parser: "codex_json"},
		},
		{
			SchemaVersion: SchemaVersion,
			ID:            "claude_code",
			Name:          "Claude Code",
			Description:   "Claude Code CLI runtime provider.",
			Binary:        Binary{Default: "claude", ProfileField: "binary_path"},
			Capabilities: Capabilities{
				Sandbox:              true,
				Host:                 true,
				MCPConfig:            true,
				StreamingTranscript:  true,
				Resume:               true,
				PersistentSession:    true,
				SendTurn:             true,
				InterruptTurn:        true,
				InterruptThenReplace: true,
				PermissionResponse:   true,
				ResumeSession:        true,
			},
			ModelProvider: ModelProvider{
				Requirement:        "required",
				SupportedProtocols: []string{"anthropic_messages"},
				ProtocolPreference: []string{"anthropic_messages"},
			},
			ProfileSchema: commonProfileSchema(commonFields),
			ConfigProjection: ConfigProjection{
				Primitive:     "claude_settings",
				ConfigPath:    "runtime-home/claude/settings.json",
				MCPConfigPath: "workdir/.mcp.json",
				ManagedKeys: []ManagedKey{
					{Key: "permissions.allow", Field: "mcp_servers"},
					{Key: "env.ANTHROPIC_BASE_URL", Field: "endpoint", Condition: "model_provider_resolved"},
					{Key: "env.ANTHROPIC_MODEL", Field: "model", Condition: "model_provider_resolved"},
					{Key: "env.ANTHROPIC_API_KEY", Field: "api_keys", Condition: "model_provider_resolved"},
					{Key: "env.ANTHROPIC_AUTH_TOKEN", Field: "api_keys", Condition: "model_provider_resolved"},
				},
			},
			Launch: LaunchTemplate{
				Args: []string{
					"{{binary}}",
					"--model", "{{model}}",
					"--settings", "{{config_path}}",
					"{{mcp_args}}",
					"-p",
					"--output-format", "stream-json",
					"--include-partial-messages",
					"--verbose",
					"{{custom_args}}",
					"{{claude_goal_prefix}}",
					"{{goal}}",
				},
				SingletonOptions: []SingletonOption{
					{Options: []string{"-p", "--print"}, Arity: 0},
					{Options: []string{"--output-format"}, Arity: 1},
					{Options: []string{"--include-partial-messages"}, Arity: 0},
					{Options: []string{"--verbose"}, Arity: 0},
				},
			},
			NativeResume: NativeResume{
				Supported:     true,
				SessionSource: "claude_stream_json",
				Args: []string{
					"{{binary}}",
					"--resume", "{{native_session}}",
					"--model", "{{model}}",
					"--settings", "{{config_path}}",
					"{{mcp_args}}",
					"-p",
					"--output-format", "stream-json",
					"--include-partial-messages",
					"--verbose",
					"{{custom_args}}",
					"{{claude_goal_prefix}}",
					"{{resumed_message}}",
				},
			},
			ProcessEnv:    map[string]string{"CLAUDE_HOME": "{{runtime_home}}/claude"},
			CredentialEnv: []string{"ANTHROPIC_AUTH_TOKEN", "ANTHROPIC_API_KEY"},
			Transcript:    Transcript{Parser: "claude_stream_json"},
		},
		{
			SchemaVersion: SchemaVersion,
			ID:            "dsh",
			Name:          "DeepSeek Harness",
			Description:   "DeepSeek Harness runtime provider through the Agent Client Protocol.",
			Binary:        Binary{Default: "dsh", ProfileField: "binary_path"},
			Capabilities: Capabilities{
				Sandbox:              true,
				Host:                 true,
				MCPConfig:            true,
				StreamingTranscript:  true,
				Resume:               true,
				PersistentSession:    true,
				SendTurn:             true,
				InterruptTurn:        true,
				InterruptThenReplace: true,
				InTurnSteer:          false,
				PermissionResponse:   true,
				ResumeSession:        true,
			},
			ModelProvider: ModelProvider{
				Requirement:        "required",
				SupportedProtocols: []string{"openai_chat_completions", "openai_responses", "anthropic_messages"},
				ProtocolPreference: []string{"openai_chat_completions", "openai_responses", "anthropic_messages"},
			},
			ProfileSchema: dshProfileSchema(commonFields),
			ConfigProjection: ConfigProjection{
				Primitive:     "dsh_patch",
				ConfigPath:    "runtime-home/dsh/cyberpenda.patch.yml",
				MCPConfigPath: "runtime-home/dsh/mcp.json",
			},
			Launch: LaunchTemplate{
				Args: []string{"{{binary}}", "--patch", "{{config_path}}", "--profile", "headless", "--json", "{{custom_args}}", "{{goal}}"},
				SingletonOptions: []SingletonOption{
					{Options: []string{"--profile"}, Arity: 1},
					{Options: []string{"--patch"}, Arity: 1},
				},
			},
			NativeResume: NativeResume{
				Supported:     true,
				SessionSource: "dsh_session",
				Args:          []string{"{{binary}}", "--patch", "{{config_path}}", "--profile", "headless", "--json", "--session-id", "{{native_session}}", "{{custom_args}}", "{{resumed_message}}"},
			},
			ProcessEnv:    map[string]string{"DSH_HOME": "{{runtime_home}}/dsh"},
			CredentialEnv: []string{"DEEPSEEK_API_KEY", "OPENAI_API_KEY", "ANTHROPIC_API_KEY"},
			Transcript:    Transcript{Parser: "dsh_acp_json"},
		},
		{
			SchemaVersion: SchemaVersion,
			ID:            "pi",
			Name:          "Pi",
			Description:   "Pi coding agent runtime provider.",
			Binary:        Binary{Default: "pi", ProfileField: "binary_path"},
			Capabilities: Capabilities{
				Sandbox:              true,
				Host:                 true,
				MCPConfig:            true,
				StreamingTranscript:  true,
				Resume:               true,
				PersistentSession:    true,
				SendTurn:             true,
				InterruptTurn:        true,
				InterruptThenReplace: true,
				InTurnSteer:          true,
				PermissionResponse:   true,
				ResumeSession:        true,
			},
			ModelProvider: ModelProvider{
				Requirement:        "required",
				SupportedProtocols: []string{"openai_chat_completions", "openai_responses", "anthropic_messages"},
				ProtocolPreference: []string{"openai_chat_completions", "openai_responses", "anthropic_messages"},
			},
			ProfileSchema: commonProfileSchema(commonFields),
			ConfigProjection: ConfigProjection{
				Primitive:     "pi_agent",
				ConfigPath:    "runtime-home/pi/agent/models.json",
				MCPConfigPath: "runtime-home/pi/agent/mcp.json",
				ManagedKeys: []ManagedKey{
					{Key: "providers", Field: "model providers (ADR 0015 global projection)"},
				},
			},
			Launch: LaunchTemplate{
				Args: []string{"{{binary}}", "{{pi_provider_args}}", "--model", "{{model}}", "--mode", "json", "{{custom_args}}", "{{goal}}"},
				SingletonOptions: []SingletonOption{
					{Options: []string{"--provider"}, Arity: 1},
					{Options: []string{"--mode"}, Arity: 1},
				},
			},
			NativeResume: NativeResume{
				Supported:     true,
				SessionSource: "pi_json_session",
				Args: []string{
					"{{binary}}",
					"{{pi_provider_args}}",
					"--model", "{{model}}",
					"--mode", "json",
					"--session", "{{native_session}}",
					"{{custom_args}}",
					"{{resumed_message}}",
				},
			},
			ProcessEnv: map[string]string{
				"PI_CODING_AGENT_DIR":         "{{runtime_home}}/pi/agent",
				"PI_CODING_AGENT_SESSION_DIR": "{{runtime_home}}/pi/agent/sessions",
			},
			CredentialEnv: []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY"},
			Transcript:    Transcript{Parser: "pi_json_session"},
		},
	}
}

func commonProfileSchema(fields []ProfileField) ProfileSchema {
	out := make([]ProfileField, len(fields))
	copy(out, fields)
	return ProfileSchema{Fields: out}
}

func dshProfileSchema(fields []ProfileField) ProfileSchema {
	out := make([]ProfileField, 0, len(fields)-1)
	for _, field := range fields {
		if field.Name != "custom_args" {
			out = append(out, field)
		}
	}
	return ProfileSchema{Fields: out}
}

// codexProfileSchema extends the common fields with the Codex-only in-turn
// multi-agent tools control.
func codexProfileSchema(fields []ProfileField) ProfileSchema {
	out := make([]ProfileField, 0, len(fields)+1)
	out = append(out, fields...)
	out = append(out, ProfileField{Name: "codex_multi_agent", Type: "codex_multi_agent", Label: "Multi-agent tools"})
	return ProfileSchema{Fields: out}
}
