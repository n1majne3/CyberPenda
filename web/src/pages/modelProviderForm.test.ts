import { describe, expect, it } from "vitest";
import {
  buildModelProviderPayload,
  canSubmitModelProvider,
  endpointBaseURLForProtocol,
  endpointValidationErrors,
  providerToModelProviderForm,
} from "./modelProviderForm";

const quickSetupForm = (
  baseURL: string,
  protocols: string[],
  endpointBaseURLs: Record<string, string> = {},
  name = "Hub",
) => ({ name, base_url: baseURL, protocols, endpoint_base_urls: endpointBaseURLs });

it("round-trips effort overrides and drops removed models", () => {
  const form = providerToModelProviderForm({
    id: "test", name: "Test", api_key_env: "TEST_KEY", base_url: "https://example.test",
    protocols: ["openai_responses"], created_at: "", updated_at: "",
    catalog: { manual: ["plain"], refreshed: ["a", "b"], reasoning_efforts: { plain: [], a: ["low"], b: ["high"] } },
  });
  expect(buildModelProviderPayload(form, ["b"]).catalog.reasoning_efforts).toEqual({ plain: [], b: ["high"] });
  expect(buildModelProviderPayload({ ...form, reasoning_efforts: {} }).catalog.reasoning_efforts).toEqual({});
});

describe("canSubmitModelProvider", () => {
  it("requires an API key when creating a provider", () => {
    expect(
      canSubmitModelProvider(
        { name: "MiMo", base_url: "https://api.example.test/v1", api_key: "", protocols: ["openai_responses"], endpoint_base_urls: {} },
        true,
      ),
    ).toBe(false);
    expect(
      canSubmitModelProvider(
        { name: "MiMo", base_url: "https://api.example.test/v1", api_key: "sk-test", protocols: ["openai_responses"], endpoint_base_urls: {} },
        true,
      ),
    ).toBe(true);
  });

  it("allows saving an existing provider without re-entering an API key", () => {
    expect(
      canSubmitModelProvider(
        { name: "MiMo", base_url: "https://api.example.test/v1", api_key: "", protocols: ["openai_responses"], endpoint_base_urls: {} },
        false,
      ),
    ).toBe(true);
  });

  it("allows creating a draft provider before endpoints are configured", () => {
    const form = {
      name: "Draft",
      base_url: "",
      api_key: "sk-test",
      protocols: [],
      endpoint_base_urls: {},
      manual_models: "",
      default_model: "",
    };

    expect(canSubmitModelProvider(form, true)).toBe(true);
    expect(buildModelProviderPayload(form)).toMatchObject({
      name: "Draft",
      base_url: "",
      endpoints: [],
    });
  });

  it("builds endpoint payloads from shared quick setup and per-protocol overrides", () => {
    const payload = buildModelProviderPayload({
      name: "Split Provider",
      base_url: "https://hub.example.test/v1/",
      protocols: ["openai_responses", "anthropic_messages", "openai_chat_completions"],
      endpoint_base_urls: {
        openai_chat_completions: "https://hub.example.test/api/coding/paas/v4/",
      },
      manual_models: "gpt-5\nclaude-sonnet",
      default_model: "gpt-5",
      api_key: "sk-test",
    });

    expect(payload).toEqual({
      name: "Split Provider",
      base_url: "https://hub.example.test/v1",
      endpoints: [
        { protocol: "openai_responses", base_url: "https://hub.example.test/v1" },
        { protocol: "anthropic_messages", base_url: "https://hub.example.test" },
        { protocol: "openai_chat_completions", base_url: "https://hub.example.test/api/coding/paas/v4" },
      ],
      catalog: {
        manual: ["gpt-5", "claude-sonnet"],
        default_model: "gpt-5",
      },
    });
  });

  it("round-trips catalog limit overrides and omits empty follow-cache fields", () => {
    const payload = buildModelProviderPayload({
      name: "Limits",
      base_url: "https://api.example.test/v1",
      protocols: ["openai_chat_completions"],
      endpoint_base_urls: {},
      manual_models: "gpt-reasoning\ncached-model",
      default_model: "gpt-reasoning",
      refreshed_models: [],
      api_key: "sk-test",
      limits: {
        "gpt-reasoning": { context_window: "1048576", max_output_tokens: "128000" },
        "cached-model": { context_window: "", max_output_tokens: "" },
      },
    });
    expect(payload.catalog).toEqual({
      manual: ["gpt-reasoning", "cached-model"],
      default_model: "gpt-reasoning",
      limits: { "gpt-reasoning": { context_window: 1048576, max_output_tokens: 128000 } },
    });

    const form = providerToModelProviderForm({
      id: "limits",
      name: "Limits",
      base_url: "https://api.example.test/v1",
      api_key_env: "LIMITS_API_KEY",
      catalog: {
        manual: ["gpt-reasoning"],
        default_model: "gpt-reasoning",
        limits: { "gpt-reasoning": { context_window: 1048576, max_output_tokens: 128000 } },
      },
    });
    expect(form.limits["gpt-reasoning"]).toEqual({ context_window: "1048576", max_output_tokens: "128000" });
  });

  it("only replaces the refreshed catalog and stale limits after an explicit draft listing", () => {
    const form = {
      name: "Limits",
      base_url: "https://api.example.test/v1",
      protocols: ["openai_chat_completions"],
      endpoint_base_urls: {},
      manual_models: "",
      default_model: "",
      refreshed_models: ["stored-model"],
      api_key: "sk-test",
      limits: {
        "stored-model": { context_window: "1000", max_output_tokens: "" },
      },
    };

    const unrelatedSave = buildModelProviderPayload(form);
    expect(unrelatedSave.catalog).not.toHaveProperty("refreshed");
    expect(unrelatedSave.catalog).toMatchObject({
      limits: { "stored-model": { context_window: 1000 } },
    });

    const draftSave = buildModelProviderPayload(form, ["draft-model"]);
    expect(draftSave.catalog).toEqual({
      manual: [],
      refreshed: ["draft-model"],
      limits: {},
    });

    const unavailableSavedDefault = buildModelProviderPayload({
      ...form,
      refreshed_models: ["new-model"],
      default_model: "stored-model",
    });
    expect(unavailableSavedDefault.catalog).toMatchObject({ default_model: "stored-model" });
  });


  it("hydrates forms from endpoint-backed providers without provider-level protocols", () => {
    const form = providerToModelProviderForm({
      id: "split",
      name: "Split",
      base_url: "",
      api_key_env: "SPLIT_API_KEY",
      endpoints: [
        { protocol: "openai_responses", base_url: "https://api.example.test/v1" },
        { protocol: "anthropic_messages", base_url: "https://api.example.test/api/anthropic" },
      ],
      catalog: { manual: ["gpt"], default_model: "gpt" },
    });

    expect(form.protocols).toEqual(["openai_responses", "anthropic_messages"]);
    expect(form.base_url).toBe("https://api.example.test/v1");
    expect(form.endpoint_base_urls).toEqual({
      openai_responses: "https://api.example.test/v1",
      anthropic_messages: "https://api.example.test/api/anthropic",
    });
  });

  describe("quick setup endpoint derivation", () => {
    it("uses the shared provider base URL as-is for OpenAI Chat Completions and Responses", () => {
      const form = quickSetupForm("https://hub.example.test/v1", ["openai_chat_completions", "openai_responses"]);
      expect(endpointBaseURLForProtocol(form, "openai_chat_completions")).toBe("https://hub.example.test/v1");
      expect(endpointBaseURLForProtocol(form, "openai_responses")).toBe("https://hub.example.test/v1");
    });

    it.each(["/v1", "/v2"])(
      "derives Anthropic Messages by removing the final path segment for %s",
      (version) => {
        const form = quickSetupForm(`https://hub.example.test${version}`, ["anthropic_messages"]);
        expect(endpointBaseURLForProtocol(form, "anthropic_messages")).toBe("https://hub.example.test");
      },
    );

    it("removes only the final non-empty path segment for deeper paths", () => {
      const form = quickSetupForm("https://api.example.test/api/coding/paas/v4", ["anthropic_messages"]);
      expect(endpointBaseURLForProtocol(form, "anthropic_messages")).toBe("https://api.example.test/api/coding/paas");
    });

    it("leaves a host-only shared base URL unchanged for Anthropic Messages", () => {
      const form = quickSetupForm("https://hub.example.test", ["anthropic_messages"]);
      expect(endpointBaseURLForProtocol(form, "anthropic_messages")).toBe("https://hub.example.test");
    });

    it("normalizes trailing slashes before deriving any protocol endpoint", () => {
      const form = quickSetupForm("https://hub.example.test/v1/", ["openai_responses", "anthropic_messages"]);
      expect(endpointBaseURLForProtocol(form, "openai_responses")).toBe("https://hub.example.test/v1");
      expect(endpointBaseURLForProtocol(form, "anthropic_messages")).toBe("https://hub.example.test");
    });

    it("prefers an explicit per-protocol override over the derived value", () => {
      const form = quickSetupForm(
        "https://hub.example.test/v1",
        ["anthropic_messages"],
        { anthropic_messages: "https://hub.example.test/api/anthropic" },
      );
      expect(endpointBaseURLForProtocol(form, "anthropic_messages")).toBe("https://hub.example.test/api/anthropic");
    });
  });

  describe("endpoint validation messaging", () => {
    it("reports a protocol-specific duplicate protocol error", () => {
      const errors = endpointValidationErrors(
        quickSetupForm("https://api.example.test/v1", ["openai_responses", "openai_responses"], {}, "Bad"),
      );
      expect(errors.openai_responses).toMatch(/openai_responses/);
      expect(errors.openai_responses).toMatch(/duplicate/i);
    });

    it("reports a protocol-specific missing base URL error when the shared base URL is blank", () => {
      const errors = endpointValidationErrors(
        quickSetupForm("", ["openai_responses"], {}, "Bad"),
      );
      expect(errors.openai_responses).toMatch(/openai_responses/);
      expect(errors.openai_responses).toMatch(/required/i);
    });

    it("names the affected protocol when a base URL is not absolute", () => {
      const errors = endpointValidationErrors(
        quickSetupForm("api.example.test/v1", ["openai_responses"], {}, "Bad"),
      );
      expect(errors.openai_responses).toMatch(/openai_responses/);
      expect(errors.openai_responses).toMatch(/scheme and host/i);
    });
  });

  it("reports protocol-specific operation suffix validation errors", () => {
    const errors = endpointValidationErrors({
      name: "Bad",
      base_url: "https://api.example.test/v1/responses/",
      protocols: ["openai_responses"],
      endpoint_base_urls: {},
      manual_models: "",
      default_model: "",
      api_key: "sk-test",
    });

    expect(errors.openai_responses).toMatch(/openai_responses/);
    expect(
      canSubmitModelProvider(
        { name: "Bad", base_url: "https://api.example.test/v1/responses/", api_key: "sk-test", protocols: ["openai_responses"], endpoint_base_urls: {} },
        true,
      ),
    ).toBe(false);
  });

  it("rejects Anthropic operation suffixes before quick setup derivation", () => {
    const form = {
      name: "Bad",
      base_url: "https://api.example.test/v1/messages/",
      protocols: ["anthropic_messages"],
      endpoint_base_urls: {},
      manual_models: "",
      default_model: "",
      api_key: "sk-test",
    };

    const errors = endpointValidationErrors(form);

    expect(errors.anthropic_messages).toMatch(/anthropic_messages/);
    expect(errors.anthropic_messages).toMatch(/operation suffix/i);
    expect(canSubmitModelProvider(form, true)).toBe(false);
  });
});
