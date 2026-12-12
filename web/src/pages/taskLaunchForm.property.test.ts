import { describe, expect, it } from "vitest";
import type { ModelProvider } from "@/lib/api";
import { automaticLaunchModel, launchSelectionPayload, modelsForProvider } from "./taskLaunchForm";

function randomStream(seed: number) {
  let state = seed >>> 0;
  return () => {
    state = (state * 1664525 + 1013904223) >>> 0;
    return state / 0x100000000;
  };
}

function text(random: () => number, alphabet: string, length: number) {
  let value = "";
  for (let index = 0; index < length; index += 1) {
    value += alphabet[Math.floor(random() * alphabet.length)];
  }
  return value;
}

function modelName(random: () => number) {
  return `model-${text(random, "abcdefghijklmnopqrstuvwxyz0123456789-._", 1 + Math.floor(random() * 18))}`;
}

function whitespace(random: () => number) {
  return text(random, " \t\n", Math.floor(random() * 4));
}

describe("taskLaunchForm properties", () => {
  it("provider model catalogs stay trimmed unique complete and keep an unknown default first", () => {
    const random = randomStream(11);
    for (let iteration = 0; iteration < 200; iteration += 1) {
      const manual = Array.from({ length: Math.floor(random() * 7) }, () => `${whitespace(random)}${modelName(random)}${whitespace(random)}`);
      const refreshed = Array.from({ length: Math.floor(random() * 7) }, () => `${whitespace(random)}${modelName(random)}${whitespace(random)}`);
      const defaultModel = random() < 0.8 ? `${whitespace(random)}${modelName(random)}${whitespace(random)}` : "";
      const provider: ModelProvider = {
        id: "provider",
        name: "Provider",
        base_url: "https://provider.example.test",
        protocols: ["openai_responses"],
        api_key_env: "PROVIDER_API_KEY",
        catalog: { manual, refreshed, default_model: defaultModel },
      };

      const models = modelsForProvider(provider);
      const validInputs = [...manual, ...refreshed].map((model) => model.trim()).filter(Boolean);
      expect(new Set(models).size).toBe(models.length);
      expect(models.every((model) => model.trim() === model && model !== "")).toBe(true);
      for (const model of validInputs) {
        expect(models).toContain(model);
      }
      const trimmedDefault = defaultModel.trim();
      if (trimmedDefault) {
        expect(models).toContain(trimmedDefault);
        if (!validInputs.includes(trimmedDefault)) {
          expect(models[0]).toBe(trimmedDefault);
        }
      }
    }
  });

  it("automatic launch resolution never turns a provider default into an override", () => {
    const random = randomStream(12);
    for (let iteration = 0; iteration < 200; iteration += 1) {
      const defaultModel = `${whitespace(random)}${modelName(random)}${whitespace(random)}`;
      const override = `${whitespace(random)}${modelName(random)}${whitespace(random)}`;
      const provider: ModelProvider = {
        id: "provider",
        name: "Provider",
        base_url: "https://provider.example.test",
        protocols: ["openai_responses"],
        api_key_env: "PROVIDER_API_KEY",
        catalog: { default_model: defaultModel },
      };
      const profile = {
        id: "profile",
        name: "Profile",
        provider: "codex",
        fields: { model_override: override },
        created_at: "",
        updated_at: "",
      };
      expect(automaticLaunchModel(provider, profile, false)).toBe(defaultModel.trim());
      expect(automaticLaunchModel(provider, profile, true)).toBe(override.trim());
    }
  });

  it("launch payloads preserve the selected authority and omit blank overrides", () => {
    const random = randomStream(13);
    for (let iteration = 0; iteration < 200; iteration += 1) {
      const runtime = ` ${text(random, "abcd", 1 + Math.floor(random() * 8))} `;
      const providerId = ` ${text(random, "pqrs", 1 + Math.floor(random() * 8))} `;
      const overrideBlank = random() < 0.5;
      const override = overrideBlank ? whitespace(random) : ` ${modelName(random)} `;
      const presetId = random() < 0.5 ? ` ${text(random, "xyz", 1 + Math.floor(random() * 8))} ` : "";
      const payload = launchSelectionPayload(presetId, {
        runtime,
        modelProviderId: providerId,
        modelOverride: override,
        reasoningEffort: "",
      });
      if (presetId.trim()) {
        expect(payload).toMatchObject({ runtime_profile_id: presetId.trim() });
        expect(payload).not.toHaveProperty("runtime_plugin_id");
        expect(payload).not.toHaveProperty("model_provider_id");
      } else {
        expect(payload).toMatchObject({
          runtime_plugin_id: runtime.trim(),
          model_provider_id: providerId.trim(),
        });
        expect(payload).not.toHaveProperty("runtime_profile_id");
      }
      if (overrideBlank) {
        expect(payload).not.toHaveProperty("model");
      } else {
        expect(payload).toMatchObject({ model: override.trim() });
      }
    }
  });
});
