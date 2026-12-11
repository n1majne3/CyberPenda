import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderPage } from "./ModelProvidersPage.testSupport";

describe("ModelProvidersPage reverted draft listings", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("restores a saved default when the draft connection is reverted", async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes("/api/model-providers/list-models") && init?.method === "POST") {
        return Promise.resolve(new Response(JSON.stringify({ models: ["draft-model"] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [{
          id: "hub", name: "Hub", base_url: "https://old.example.test/v1",
          endpoints: [{ protocol: "openai_chat_completions", base_url: "https://old.example.test/v1" }],
          api_key_env: "HUB_API_KEY", catalog: { refreshed: ["saved-model"], default_model: "saved-model" },
          created_at: "2026-07-08T00:00:00Z", updated_at: "2026-07-08T00:00:00Z",
        }] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/credential-bindings")) {
        return Promise.resolve(new Response(JSON.stringify({ bindings: [{
          id: "binding", credential_ref: "HUB_API_KEY", scope: "global",
          source: { kind: "literal", value: "[configured]", destination_env: "HUB_API_KEY" },
          created_at: "2026-07-08T00:00:00Z", updated_at: "2026-07-08T00:00:00Z",
        }] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();
    const baseURL = await screen.findByLabelText("Base URL");
    expect(screen.getByLabelText("Default model")).toHaveValue("saved-model");

    await userEvent.clear(baseURL);
    await userEvent.type(baseURL, "https://draft.example.test/v1");
    await userEvent.clear(screen.getByLabelText("API key"));
    await userEvent.type(screen.getByLabelText("API key"), "sk-draft");
    await userEvent.click(screen.getByRole("button", { name: "List models" }));
    await screen.findByRole("option", { name: "draft-model" });

    await userEvent.clear(baseURL);
    await userEvent.type(baseURL, "https://old.example.test/v1");
    await userEvent.clear(screen.getByLabelText("API key"));

    await waitFor(() => expect(screen.getByLabelText("Default model")).toHaveValue("saved-model"));
  });

  it("keeps an unavailable saved default visible after draft invalidation", async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes("/api/model-providers/list-models") && init?.method === "POST") {
        return Promise.resolve(new Response(JSON.stringify({ models: ["saved-model"] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [{
          id: "hub", name: "Hub", base_url: "https://old.example.test/v1",
          endpoints: [{ protocol: "openai_chat_completions", base_url: "https://old.example.test/v1" }],
          api_key_env: "HUB_API_KEY", catalog: { refreshed: [], default_model: "saved-model" },
          created_at: "2026-07-08T00:00:00Z", updated_at: "2026-07-08T00:00:00Z",
        }] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/credential-bindings")) {
        return Promise.resolve(new Response(JSON.stringify({ bindings: [{
          id: "binding", credential_ref: "HUB_API_KEY", scope: "global",
          source: { kind: "literal", value: "[configured]", destination_env: "HUB_API_KEY" },
          created_at: "2026-07-08T00:00:00Z", updated_at: "2026-07-08T00:00:00Z",
        }] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();
    const baseURL = await screen.findByLabelText("Base URL");
    expect(screen.getByLabelText("Default model")).toHaveValue("saved-model");

    await userEvent.clear(baseURL);
    await userEvent.type(baseURL, "https://draft.example.test/v1");
    await userEvent.clear(screen.getByLabelText("API key"));
    await userEvent.type(screen.getByLabelText("API key"), "sk-draft");
    await userEvent.click(screen.getByRole("button", { name: "List models" }));
    await screen.findByRole("option", { name: "saved-model" });

    await userEvent.clear(baseURL);
    await userEvent.type(baseURL, "https://changed.example.test/v1");
    expect(screen.getByLabelText("Default model")).toHaveValue("saved-model");
  });

});
