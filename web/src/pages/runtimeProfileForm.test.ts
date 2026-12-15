import { describe, expect, it } from "vitest";
import type { ModelProvider, RuntimePlugin } from "@/lib/api";
import {
  applyModelProviderSelection,
  buildProfileFields,
  displayReasoningEffort,
  displayReasoningEffortForProvider,
  modelReasoning,
  REASONING_EFFORT_VALUES,
  isModelProviderCompatibleWithRuntime,
  profileListModelHint,
  selectableModelProviders,
  showLegacyModelFields,
  type RuntimeProfileFormInput,
  usesModelProvider,
} from "./runtimeProfileForm";

const codexPlugin: RuntimePlugin = {
  schema_version: 1,
  id: "codex",
  name: "Codex",
  binary: { default: "codex" },
  capabilities: { sandbox: true, host: true, mcp_config: true, streaming_transcript: true, resume: true },
  model_provider: {
    requirement: "required",
    supported_protocols: ["openai_responses"],
    protocol_preference: ["openai_responses"],
  },
  profile_schema: {
      fields: [
        { name: "model", type: "string", label: "Model" },
        { name: "endpoint", type: "url", label: "Endpoint" },
        { name: "api_keys", type: "secret_env_map", label: "API keys" },
      ],
    },
  config_projection: { primitive: "codex_home" },
  launch: { args: ["codex"] },
  transcript: { parser: "codex_json" },
};

const plugins = [codexPlugin];

it("uses the capabilities of the selected model and clears stale effort", () => {
  const provider: ModelProvider = {
    id: "fixture", name: "Fixture", base_url: "https://example.test", api_key_env: "TEST_API_KEY",
    catalog: { default_model: "chat", reasoning_efforts: { chat: ["low", "medium"], plain: [] } },
  };
  expect(modelReasoning("dsh", provider, "", "medium")).toEqual({ options: ["", "low", "medium"], value: "medium" });
  expect(modelReasoning("dsh", provider, "chat", "max").value).toBe("");
  expect(modelReasoning("dsh", provider, "legacy", "max")).toEqual({ options: [""], value: "" });
  expect(modelReasoning("pi", provider, "plain", "high")).toEqual({ options: [""], value: "" });
  expect(modelReasoning("pi", provider, "chat", "max")).toEqual({ options: ["low", "medium"], value: "low" });
});

const mimoChatProvider: ModelProvider = {
  id: "mimo",
  name: "Mimo",
  base_url: "https://token-plan-cn.xiaomimimo.com/v1",
  protocols: ["openai_chat_completions"],
  api_key_env: "MIMO_API_KEY",
  catalog: { manual: ["mimo-v2-flash"], default_model: "mimo-v2-flash" },
  created_at: "",
  updated_at: "",
};

const responsesProvider: ModelProvider = {
  id: "openai-proxy",
  name: "OpenAI Proxy",
  base_url: "https://api.example.test/v1",
  protocols: ["openai_responses"],
  api_key_env: "OPENAI_PROXY_API_KEY",
  catalog: { manual: ["gpt-5"], default_model: "gpt-5" },
  created_at: "",
  updated_at: "",
};

const anthropicProvider: ModelProvider = {
  id: "anthropic",
  name: "Anthropic",
  base_url: "https://api.anthropic.com",
  protocols: ["anthropic_messages"],
  api_key_env: "ANTHROPIC_API_KEY",
  catalog: { manual: ["claude-sonnet"], default_model: "claude-sonnet" },
  created_at: "",
  updated_at: "",
};

describe("runtimeProfileForm", () => {
  it("detects model provider usage", () => {
    expect(usesModelProvider("mimo")).toBe(true);
    expect(usesModelProvider("")).toBe(false);
  });

  it("hides legacy model fields when a model provider is selected", () => {
    expect(showLegacyModelFields({ model_provider_id: "mimo" })).toBe(false);
    expect(showLegacyModelFields({ model_provider_id: "" })).toBe(true);
  });

  it("omits legacy model-service fields when saving with a model provider", () => {
    const fields = buildProfileFields(
      {
        name: "codex",
        provider: "codex",
        binary_path: "",
        model: "gpt-5",
        endpoint: "https://legacy.example.test/v1",
        model_provider_id: "mimo",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "xhigh",
        custom_args: "",
        env: "",
        api_key_env: "OPENAI_API_KEY",
        api_key: "sk-secret",
        runtime_extensions: [],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "codex-api-key",
      },
      plugins,
    );

    expect(fields.model_provider_id).toBe("mimo");
    expect(fields.model).toBeUndefined();
    expect(fields.endpoint).toBeUndefined();
    expect(fields.api_keys).toBeUndefined();
    expect(fields.credential_refs).toEqual(["codex-api-key"]);
    expect(fields.reasoning_effort).toBe("xhigh");
  });

  it("persists catalog extension install metadata in profile fields", () => {
    const fields = buildProfileFields(
      {
        name: "Pi Catalog",
        provider: "pi",
        binary_path: "",
        model: "claude-sonnet-4",
        endpoint: "https://api.example.test/anthropic",
        model_provider_id: "",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "high",
        custom_args: "",
        env: "",
        api_key_env: "ANTHROPIC_API_KEY",
        api_key: "sk-test",
        runtime_extensions: [
          {
            id: "npm:pi-mcp-adapter",
            enabled: true,
            config: "registry=pi.dev/packages\ninstall_ref=npm:pi-mcp-adapter\nsource_url=https://pi.dev/packages/pi-mcp-adapter",
          },
        ],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "",
      },
      plugins,
    );

    expect(fields.runtime_extensions).toEqual([
      {
        id: "npm:pi-mcp-adapter",
        enabled: true,
        config: {
          registry: "pi.dev/packages",
          install_ref: "npm:pi-mcp-adapter",
          source_url: "https://pi.dev/packages/pi-mcp-adapter",
        },
      },
    ]);
  });

  it("clears legacy fields when selecting a model provider", () => {
    expect(
      applyModelProviderSelection(
        {
          model_provider_id: "",
          model: "gpt-5",
          endpoint: "https://legacy.example.test/v1",
          api_key_env: "OPENAI_API_KEY",
          api_key: "sk-secret",
          model_provider_protocol: "",
          model_override: "",
          reasoning_effort: "medium",
        },
        "mimo",
      ),
    ).toEqual({
      model_provider_id: "mimo",
      model: "",
      endpoint: "",
      api_key_env: "",
      api_key: "",
      model_provider_protocol: "",
      model_override: "",
      reasoning_effort: "medium",
    });
  });

  it("exposes exactly five reasoning effort values and displays high for missing storage", () => {
    expect([...REASONING_EFFORT_VALUES]).toEqual(["low", "medium", "high", "xhigh", "max"]);
    expect(displayReasoningEffort("")).toBe("high");
    expect(displayReasoningEffort(undefined)).toBe("high");
    expect(displayReasoningEffort("xhigh")).toBe("xhigh");
  });


  it("keeps missing DSH reasoning effort unspecified while other runtimes default high", () => {
    expect(displayReasoningEffortForProvider("dsh", "")).toBe("");
    expect(displayReasoningEffortForProvider("dsh", undefined)).toBe("");
    expect(displayReasoningEffortForProvider("codex", "")).toBe("high");
    expect(displayReasoningEffortForProvider("dsh", "low")).toBe("low");
  });

  it("keeps the codex multi-agent control unset by default", () => {
    const fields = buildProfileFields(
      {
        name: "codex",
        provider: "codex",
        binary_path: "",
        model: "",
        endpoint: "",
        model_provider_id: "mimo",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "high",
        custom_args: "",
        env: "",
        api_key_env: "",
        api_key: "",
        runtime_extensions: [],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "",
      },
      plugins,
    );
    expect(fields.codex_multi_agent).toBeUndefined();
  });

  it("persists the codex multi-agent control with caps from the form", () => {
    const fields = buildProfileFields(
      {
        name: "codex",
        provider: "codex",
        binary_path: "",
        model: "",
        endpoint: "",
        model_provider_id: "mimo",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "high",
        custom_args: "",
        env: "",
        api_key_env: "",
        api_key: "",
        runtime_extensions: [],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "",
        codex_multi_agent_state: "on",
        codex_multi_agent_max_threads: "4",
        codex_multi_agent_max_depth: "2",
      },
      plugins,
    );
    expect(fields.codex_multi_agent).toEqual({
      enabled: true,
      max_concurrent_threads_per_session: 4,
      max_depth: 2,
    });
  });

  it("does not silently coerce codex multi-agent integer inputs", () => {
    const form: RuntimeProfileFormInput = {
      name: "codex",
      provider: "codex",
      binary_path: "",
      model: "",
      endpoint: "",
      model_provider_id: "mimo",
      model_provider_protocol: "",
      model_override: "",
      reasoning_effort: "high",
      custom_args: "",
      env: "",
      api_key_env: "",
      api_key: "",
      runtime_extensions: [],
      mcp_servers: "",
      default_runner: "sandbox",
      sandbox_image: "",
      credential_refs: "",
      codex_multi_agent_state: "on",
      codex_multi_agent_max_threads: "",
      codex_multi_agent_max_depth: "",
    };

    expect(() =>
      buildProfileFields({ ...form, codex_multi_agent_max_threads: "1.5" }, plugins),
    ).toThrow("Codex multi-agent max concurrent threads per session must be a positive integer");
    expect(() =>
      buildProfileFields({ ...form, codex_multi_agent_max_depth: "-2" }, plugins),
    ).toThrow("Codex multi-agent max depth must be a positive integer");
    expect(
      buildProfileFields({ ...form, codex_multi_agent_max_threads: "1e1" }, plugins).codex_multi_agent,
    ).toEqual({ enabled: true, max_concurrent_threads_per_session: 10 });
  });

  it("omits the Codex-only multi-agent control for another runtime", () => {
    const fields = buildProfileFields(
      {
        name: "pi",
        provider: "pi",
        binary_path: "",
        model: "",
        endpoint: "",
        model_provider_id: "",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "high",
        custom_args: "",
        env: "",
        api_key_env: "",
        api_key: "",
        runtime_extensions: [],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "",
        codex_multi_agent_state: "on",
        codex_multi_agent_max_threads: "4",
        codex_multi_agent_max_depth: "2",
      },
      plugins,
    );

    expect(fields.codex_multi_agent).toBeUndefined();
  });

  it("persists the enabled multi-agent control without empty caps and the explicit off choice", () => {
    const fields = buildProfileFields(
      {
        name: "codex",
        provider: "codex",
        binary_path: "",
        model: "",
        endpoint: "",
        model_provider_id: "mimo",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "high",
        custom_args: "",
        env: "",
        api_key_env: "",
        api_key: "",
        runtime_extensions: [],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "",
        codex_multi_agent_state: "on",
        codex_multi_agent_max_threads: "",
        codex_multi_agent_max_depth: "",
      },
      plugins,
    );
    expect(fields.codex_multi_agent).toEqual({ enabled: true });

    const offFields = buildProfileFields(
      {
        name: "codex",
        provider: "codex",
        binary_path: "",
        model: "",
        endpoint: "",
        model_provider_id: "mimo",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "high",
        custom_args: "",
        env: "",
        api_key_env: "",
        api_key: "",
        runtime_extensions: [],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "",
        codex_multi_agent_state: "off",
        codex_multi_agent_max_threads: "",
        codex_multi_agent_max_depth: "",
      },
      plugins,
    );
    expect(offFields.codex_multi_agent).toEqual({ enabled: false });
  });

  it("persists explicit high when the form shows the default for a missing stored value", () => {
    const fields = buildProfileFields(
      {
        name: "codex",
        provider: "codex",
        binary_path: "",
        model: "",
        endpoint: "",
        model_provider_id: "mimo",
        model_provider_protocol: "",
        model_override: "",
        reasoning_effort: "high",
        custom_args: "",
        env: "",
        api_key_env: "",
        api_key: "",
        runtime_extensions: [],
        mcp_servers: "",
        default_runner: "sandbox",
        sandbox_image: "",
        credential_refs: "",
      },
      plugins,
    );
    expect(fields.reasoning_effort).toBe("high");
  });

  it("shows provider model hint in profile list when model provider is bound", () => {
    expect(
      profileListModelHint(
        {
          model_provider_id: "mimo",
          model_override: "mimo-v2-flash",
          model: "gpt-5",
        },
        [mimoChatProvider],
      ),
    ).toBe("mimo-v2-flash via Mimo");
    expect(profileListModelHint({ model: "gpt-5" }, [])).toBe("gpt-5");
  });

  it("filters model providers to those compatible with the selected runtime", () => {
    const providers = [mimoChatProvider, responsesProvider, anthropicProvider];

    expect(isModelProviderCompatibleWithRuntime(mimoChatProvider, codexPlugin)).toBe(false);
    expect(isModelProviderCompatibleWithRuntime(responsesProvider, codexPlugin)).toBe(true);
    expect(isModelProviderCompatibleWithRuntime(anthropicProvider, codexPlugin)).toBe(false);

    expect(selectableModelProviders(providers, codexPlugin).map((provider) => provider.id)).toEqual(["openai-proxy"]);
  });

  it("keeps a stale incompatible provider visible when already selected", () => {
    const providers = [mimoChatProvider, responsesProvider];

    expect(
      selectableModelProviders(providers, codexPlugin, "mimo").map((provider) => provider.id),
    ).toEqual(["openai-proxy", "mimo"]);
  });
});
