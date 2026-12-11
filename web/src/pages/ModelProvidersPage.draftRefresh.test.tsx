import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, describe, expect, it, vi } from "vitest";
import { renderPage } from "./ModelProvidersPage.testSupport";

describe("ModelProvidersPage repeated draft listings", () => {
  afterEach(() => {
    vi.restoreAllMocks();
    vi.unstubAllGlobals();
  });

  it("drops a default removed by a later draft listing", async () => {
    let listings = 0;
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.includes("/api/model-providers/list-models") && init?.method === "POST") {
        listings += 1;
        const models = listings === 1 ? ["old-model"] : ["new-model"];
        return Promise.resolve(new Response(JSON.stringify({ models }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers") && init?.method === "POST") {
        const body = JSON.parse(String(init.body));
        return Promise.resolve(new Response(JSON.stringify({
          id: "hub", name: body.name, base_url: body.base_url, endpoints: body.endpoints, api_key_env: "HUB_API_KEY",
          catalog: body.catalog, created_at: "2026-07-08T00:00:00Z", updated_at: "2026-07-08T00:00:00Z",
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/credential-bindings")) {
        return Promise.resolve(new Response(JSON.stringify({ bindings: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();
    await screen.findByText("No model providers yet.");
    await userEvent.type(await screen.findByLabelText("Name"), "Hub");
    await userEvent.type(screen.getByLabelText("Base URL"), "https://hub.example.test/v1");
    await userEvent.type(screen.getByLabelText("API key"), "sk-draft");
    await userEvent.click(screen.getByRole("checkbox", { name: "openai_chat_completions" }));

    await userEvent.click(screen.getByRole("button", { name: "List models" }));
    await userEvent.selectOptions(await screen.findByLabelText("Default model"), "old-model");
    await userEvent.click(screen.getByRole("button", { name: "List models" }));
    await screen.findByRole("option", { name: "new-model" });

    expect(screen.queryByRole("option", { name: "old-model" })).not.toBeInTheDocument();
    expect(screen.getByLabelText("Default model")).toHaveValue("");

    await userEvent.click(screen.getByRole("button", { name: "Create provider" }));
    await waitFor(() => {
      expect(fetchMock.mock.calls.some(([input, init]) => {
        if (!String(input).includes("/api/model-providers") || String(input).includes("list-models") || init?.method !== "POST") return false;
        const body = JSON.parse(String(init.body));
        return body.catalog?.refreshed?.includes("new-model") && !("default_model" in body.catalog);
      })).toBe(true);
    });
  });
});
