import { describe, expect, it } from "vitest";
import type { ModelProvider, RuntimePlugin, RuntimeProfile } from "@/lib/api";
import {
  canLaunch,
  defaultLaunchForm,
  formFromPreset,
  initialLaunchState,
  launchRuntimes,
  launchSelectionPayload,
  modelsForProvider,
  presetMatchesRuntime,
  launchableProfiles,
  launchSelectionFromProfile,
} from "./taskLaunchForm";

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
  profile_schema: { fields: [] },
  config_projection: { primitive: "codex_home" },
  launch: { args: ["codex"] },
  transcript: { parser: "codex_json" },
};

const piPlugin: RuntimePlugin = {
  ...codexPlugin,
  id: "pi",
  name: "Pi",
  model_provider: {
    requirement: "required",
    supported_protocols: ["anthropic_messages"],
    protocol_preference: ["anthropic_messages"],
  },
};

const dshPlugin: RuntimePlugin = {
  ...codexPlugin,
  id: "dsh",
  name: "DeepSeek Harness",
};

const hermesPlugin: RuntimePlugin = {
  ...codexPlugin,
  id: "hermes",
  name: "Hermes",
  config_projection: { primitive: "hermes_home" },
  transcript: { parser: "hermes_acp" },
};

const fakePlugin: RuntimePlugin = {
  ...codexPlugin,
  id: "fake",
  name: "Fake",
};

const mimoProvider: ModelProvider = {
  id: "mimo",
  name: "MiMo",
  base_url: "https://api.example.test/v1",
  protocols: ["openai_responses"],
  api_key_env: "MIMO_API_KEY",
  catalog: { manual: ["mimo-v2-flash", "mimo-v2-pro"], default_model: "mimo-v2-flash" },
};

const anthropicProvider: ModelProvider = {
  id: "anthropic",
  name: "Anthropic",
  base_url: "https://api.anthropic.com",
  protocols: ["anthropic_messages"],
  api_key_env: "ANTHROPIC_API_KEY",
  catalog: { default_model: "claude-sonnet-4" },
};

describe("taskLaunchForm", () => {
  it("excludes fake and retired Hermes runtimes and includes DSH from launch runtimes", () => {
    const runtimes = launchRuntimes([codexPlugin, piPlugin, dshPlugin, hermesPlugin, fakePlugin]);
    expect(runtimes.map((plugin) => plugin.id)).toEqual(["codex", "pi", "dsh"]);
  });

  it("requires goal, runtime, and model provider for auto-resolved launches", () => {
    expect(canLaunch("scan target", { runtime: "codex", modelProviderId: "mimo" })).toBe(true);
    expect(canLaunch("", { runtime: "codex", modelProviderId: "mimo" })).toBe(false);
    expect(canLaunch("scan target", { runtime: "", modelProviderId: "mimo" })).toBe(false);
    expect(canLaunch("scan target", { runtime: "codex", modelProviderId: "" })).toBe(false);
  });

  it("allows saved legacy presets to launch without a model provider", () => {
    const preset: RuntimeProfile = {
      id: "legacy-preset",
      name: "Legacy Codex",
      provider: "codex",
      fields: {
        model: "gpt-5",
        endpoint: "https://legacy.example.test/v1",
        default_runner: "sandbox",
      },
      created_at: "",
      updated_at: "",
    };

    const form = formFromPreset(preset, "sandbox");

    expect(form.modelProviderId).toBe("");
    expect(canLaunch("scan target", form, { presetId: "legacy-preset" })).toBe(true);
  });

  it("lists provider models with default first", () => {
    expect(modelsForProvider(mimoProvider)).toEqual(["mimo-v2-flash", "mimo-v2-pro"]);
    expect(modelsForProvider(anthropicProvider)).toEqual(["claude-sonnet-4"]);
  });

  it("leaves the direct model absent until the user explicitly overrides the provider default", () => {
    const orderedProvider: ModelProvider = {
      ...mimoProvider,
      catalog: { manual: ["catalog-first", "provider-default"], default_model: "provider-default" },
    };
    const state = initialLaunchState({ plugins: [codexPlugin], modelProviders: [orderedProvider], profiles: [] });
    expect(state.form.modelOverride).toBe("");
    const payload = launchSelectionPayload("", state.form);
    expect(payload).not.toHaveProperty("model");
    expect(payload).toMatchObject({
      runtime_plugin_id: "codex",
      model_provider_id: "mimo",
    });
  });

  it("does not convert preset model resolution into a launch override", () => {
    const withoutOverride: RuntimeProfile = {
      id: "profile-default",
      name: "Provider default",
      provider: "codex",
      fields: { model_provider_id: "mimo" },
      created_at: "",
      updated_at: "",
    };
    const withOverride: RuntimeProfile = {
      ...withoutOverride,
      id: "profile-model",
      fields: { model_provider_id: "mimo", model_override: "mimo-v2-pro" },
    };
    for (const preset of [withoutOverride, withOverride]) {
      expect(formFromPreset(preset, "sandbox").modelOverride).toBe("");
      expect(launchSelectionPayload(preset.id, formFromPreset(preset, "sandbox"))).not.toHaveProperty("model");
    }
  });

  it("builds direct configuration payload with canonical model", () => {
    expect(
      launchSelectionPayload("", {
        runtime: "codex",
        modelProviderId: "mimo",
        modelOverride: "mimo-v2-pro",
        reasoningEffort: "high",
      }),
    ).toEqual({
      runtime_plugin_id: "codex",
      model_provider_id: "mimo",
      model: "mimo-v2-pro",
      reasoning_effort: "high",
    });
  });

  it("builds profile launch payload with owner-local model and reasoning overrides", () => {
    expect(
      launchSelectionPayload("profile-1", {
        runtime: "codex",
        modelProviderId: "mimo",
        modelOverride: "mimo-v2-pro",
        reasoningEffort: "xhigh",
      }),
    ).toEqual({
      runtime_profile_id: "profile-1",
      model: "mimo-v2-pro",
      reasoning_effort: "xhigh",
    });
  });


  it("keeps DSH reasoning effort unspecified unless selected", () => {
    const dshProfile: RuntimeProfile = {
      id: "dsh-profile",
      name: "DSH",
      provider: "dsh",
      fields: { model_provider_id: "mimo" },
      created_at: "",
      updated_at: "",
    };
    expect(launchSelectionFromProfile(dshProfile).reasoningEffort).toBe("");
    expect(formFromPreset(dshProfile, "sandbox").reasoningEffort).toBe("");
    expect(
      launchSelectionPayload("", {
        runtime: "dsh",
        modelProviderId: "mimo",
        modelOverride: "mimo-v2-pro",
        reasoningEffort: "",
      }),
    ).toEqual({
      runtime_plugin_id: "dsh",
      model_provider_id: "mimo",
      model: "mimo-v2-pro",
    });
  });

  it("derives launch selection from an existing profile", () => {
    const profile: RuntimeProfile = {
      id: "profile-1",
      name: "Codex · MiMo",
      provider: "codex",
      fields: {
        model_provider_id: "mimo",
        model_override: "mimo-v2-pro",
        reasoning_effort: "xhigh",
        default_runner: "host",
      },
      created_at: "",
      updated_at: "",
    };
    expect(launchSelectionFromProfile(profile)).toEqual({
      runtime: "codex",
      modelProviderId: "mimo",
      modelOverride: "mimo-v2-pro",
      reasoningEffort: "xhigh",
      runner: "host",
    });
  });

  it("inherits profile reasoning effort or high when building launch form", () => {
    const missingEffort: RuntimeProfile = {
      id: "profile-missing",
      name: "Codex",
      provider: "codex",
      fields: { model_provider_id: "mimo" },
      created_at: "",
      updated_at: "",
    };
    expect(launchSelectionFromProfile(missingEffort).reasoningEffort).toBe("high");
    expect(formFromPreset(missingEffort, "sandbox").reasoningEffort).toBe("high");
  });

  it("lists launch profiles for every launch runtime without filtering by the selected runtime", () => {
    const profiles: RuntimeProfile[] = [
      {
        id: "codex-preset",
        name: "Codex MCP",
        provider: "codex",
        fields: { model_provider_id: "mimo", mcp_servers: "[]" },
        created_at: "",
        updated_at: "",
      },
      {
        id: "pi-preset",
        name: "Pi Default",
        provider: "pi",
        fields: { model_provider_id: "anthropic" },
        created_at: "",
        updated_at: "",
      },
      {
        id: "hermes-preset",
        name: "Hermes Retired",
        provider: "hermes",
        fields: {},
        created_at: "",
        updated_at: "",
      },
    ];
    expect(launchableProfiles(profiles).map((profile) => profile.id)).toEqual(["codex-preset", "pi-preset"]);
    expect(presetMatchesRuntime("codex-preset", profiles, "codex")).toBe(true);
    expect(presetMatchesRuntime("codex-preset", profiles, "pi")).toBe(false);
  });

  it("lists every persisted profile because automatic profiles no longer exist", () => {
    const profiles: RuntimeProfile[] = [
      {
        id: "codex-preset",
        name: "Codex MCP",
        provider: "codex",
        fields: { model_provider_id: "mimo" },
        created_at: "",
        updated_at: "",
      },
      {
        id: "codex-auto",
        name: "Codex · MiMo",
        provider: "codex",
        fields: { model_provider_id: "mimo" },
        created_at: "",
        updated_at: "",
      },
    ];
    expect(launchableProfiles(profiles).map((profile) => profile.id)).toEqual(["codex-preset", "codex-auto"]);
    expect(presetMatchesRuntime("codex-auto", profiles, "codex")).toBe(true);
  });

  it("builds launch form from a selected preset", () => {
    const preset: RuntimeProfile = {
      id: "codex-preset",
      name: "Codex MCP",
      provider: "codex",
      fields: {
        model_provider_id: "mimo",
        model_override: "mimo-v2-pro",
        default_runner: "host",
      },
      created_at: "",
      updated_at: "",
    };
    expect(formFromPreset(preset, "sandbox")).toEqual({
      runtime: "codex",
      modelProviderId: "mimo",
      modelOverride: "",
      reasoningEffort: "high",
      runner: "sandbox",
    });
  });

  it("always initializes direct configuration because Projects have no Profile default", () => {
    const profiles: RuntimeProfile[] = [
      {
        id: "codex-preset",
        name: "Codex MCP",
        provider: "codex",
        fields: { model_provider_id: "mimo", model_override: "mimo-v2-pro" },
        created_at: "",
        updated_at: "",
      },
    ];
    const state = initialLaunchState({
      plugins: [codexPlugin, piPlugin],
      modelProviders: [mimoProvider, anthropicProvider],
      profiles,
      projectRunner: "sandbox",
    });
    expect(state.presetId).toBe("");
    expect(state.presetOpen).toBe(false);
    expect(state.form.runtime).toBe("pi");
    expect(state.form.modelProviderId).toBe("anthropic");
  });

  it("defaults the launch runtime to Pi when Pi is available", () => {
    const form = defaultLaunchForm({
      plugins: [codexPlugin, piPlugin],
      modelProviders: [mimoProvider, anthropicProvider],
    });
    expect(form.runtime).toBe("pi");
    expect(form.modelProviderId).toBe("anthropic");
    expect(form.modelOverride).toBe("");
  });

  it("skips a compatible provider that has no selectable model", () => {
    const form = defaultLaunchForm({
      plugins: [piPlugin],
      modelProviders: [{ ...anthropicProvider, id: "incomplete", catalog: {} }, anthropicProvider],
    });
    expect(form.modelProviderId).toBe("anthropic");
    expect(form.modelOverride).toBe("");
  });

  it("falls back to the first launch runtime when Pi is unavailable", () => {
    const form = defaultLaunchForm({
      plugins: [codexPlugin],
      modelProviders: [mimoProvider],
    });
    expect(form.runtime).toBe("codex");
    expect(form.modelProviderId).toBe("mimo");
  });
});
