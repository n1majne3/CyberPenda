import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { codexPlugin, mimoProvider, codexPreset, legacyCodexPreset, renderPage, waitForPentestTaskType } from "@/test/taskLaunchTestHarness";

describe("TaskLaunchPage presets and direct configuration", () => {
  it("ignores removed project Runtime Profile defaults and uses direct configuration", async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(
          new Response(JSON.stringify({ plugins: [codexPlugin] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(
          new Response(JSON.stringify({ providers: [mimoProvider] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/runtime-profiles/resolve-launch") && method === "POST") {
        return Promise.reject(new Error("resolve-launch should not be called for preset launch"));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(
          new Response(JSON.stringify({ profiles: [codexPreset] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { runtime_profile_id?: string; runtime_plugin_id?: string };
        expect(body.runtime_profile_id).toBeUndefined();
        expect(body.runtime_plugin_id).toBe("codex");
        return Promise.resolve(
          new Response(
            JSON.stringify({
              pass: true,
              checks: [
                { name: "runtime_profile", status: "pass" },
                { name: "skills", status: "pass", detail: "1 enabled skill(s)" },
              ],
              skills: [{ id: "recon-helper", name: "Recon Helper" }],
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        return new Promise<Response>(() => {});
      }
      if (url.includes("/api/projects/project-1")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              id: "project-1",
              name: "Acme",
              description: "",
              scope: {},
              defaults: { runtime_profile: "codex-preset", runner: "sandbox" },
              created_at: "",
              updated_at: "",
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      return Promise.resolve(
        new Response(JSON.stringify({}), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      );
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();

    await screen.findByRole("option", { name: "MiMo" });
    await userEvent.click(screen.getByRole("button", { name: /use a saved Runtime Profile/i }));
    expect(screen.getByLabelText("Runtime Profile")).toHaveValue("");
    expect(screen.getByLabelText("Runtime")).not.toBeDisabled();
    expect(screen.getByLabelText("Model provider")).not.toBeDisabled();

    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    await userEvent.click(await screen.findByRole("button", { name: /skills/i }));
    expect(await screen.findByText(/No matching skills profile yet\./i)).toBeInTheDocument();
    expect(fetchMock).not.toHaveBeenCalledWith(
      expect.stringContaining("/api/runtime-profiles/resolve-launch"),
      expect.objectContaining({ method: "POST" }),
    );
  });

  it("launches a saved legacy preset without model providers", async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(
          new Response(JSON.stringify({ plugins: [codexPlugin] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(
          new Response(JSON.stringify({ providers: [] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/runtime-profiles/resolve-launch") && method === "POST") {
        return Promise.reject(new Error("resolve-launch should not be called for preset launch"));
      }
      if (url.includes("/api/skills?runtime_profile_id=legacy-preset")) {
        return Promise.resolve(
          new Response(JSON.stringify({ skills: [] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(
          new Response(JSON.stringify({ profiles: [legacyCodexPreset] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { runtime_profile_id?: string };
        expect(body.runtime_profile_id).toBe("legacy-preset");
        return Promise.resolve(
          new Response(JSON.stringify({ pass: true, checks: [{ name: "runtime_profile", status: "pass" }] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { runtime_profile_id?: string };
        expect(body.runtime_profile_id).toBe("legacy-preset");
        return Promise.resolve(
          new Response(JSON.stringify({ id: "task-1" }), {
            status: 201,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              id: "project-1",
              name: "Acme",
              description: "",
              scope: {},
              defaults: { runtime_profile: "legacy-preset", runner: "sandbox" },
              created_at: "",
              updated_at: "",
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      return Promise.resolve(
        new Response(JSON.stringify({}), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }),
      );
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();

    await userEvent.click(await screen.findByRole("button", { name: /use a saved Runtime Profile/i }));
    await userEvent.selectOptions(screen.getByLabelText("Runtime Profile"), "legacy-preset");
    expect(screen.getByLabelText("Runtime Profile")).toHaveValue("legacy-preset");
    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run legacy recon");

    const launchButton = screen.getByRole("button", { name: /launch/i });
    expect(launchButton).not.toBeDisabled();
    await userEvent.click(launchButton);

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/projects/project-1/tasks"),
        expect.objectContaining({ method: "POST" }),
      );
    });
    expect(fetchMock).not.toHaveBeenCalledWith(
      expect.stringContaining("/api/runtime-profiles/resolve-launch"),
      expect.objectContaining({ method: "POST" }),
    );
  });

  it("shows runtime extension preview from preflight for preset launches", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === "string" ? input : input.toString();
        const method = init?.method ?? "GET";
        if (url.includes("/api/runtime-plugins")) {
          return Promise.resolve(
            new Response(JSON.stringify({ plugins: [codexPlugin] }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        if (url.includes("/api/model-providers")) {
          return Promise.resolve(
            new Response(JSON.stringify({ providers: [mimoProvider] }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        if (url.includes("/api/runtime-profiles")) {
          return Promise.resolve(
            new Response(JSON.stringify({ profiles: [codexPreset] }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                pass: true,
                checks: [
                  { name: "runtime_profile", status: "pass" },
                  { name: "runtime_extensions", status: "pass", detail: "1 enabled runtime extension(s)" },
                ],
                runtime_extensions: [
                  {
                    id: "npm:pi-mcp-adapter",
                    source: "catalog",
                    install_ref: "npm:pi-mcp-adapter",
                    registry: "pi.dev/packages",
                  },
                ],
              }),
              { status: 200, headers: { "Content-Type": "application/json" } },
            ),
          );
        }
        if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
          return new Promise<Response>(() => {});
        }
        if (url.includes("/api/projects/project-1")) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                id: "project-1",
                name: "Acme",
                description: "",
                scope: {},
                defaults: { runtime_profile: "codex-preset", runner: "sandbox" },
                created_at: "",
                updated_at: "",
              }),
              { status: 200, headers: { "Content-Type": "application/json" } },
            ),
          );
        }
        return Promise.resolve(
          new Response(JSON.stringify({}), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }),
    );

    renderPage();

    await waitForPentestTaskType();
    await userEvent.type(await screen.findByLabelText("What do you want to explore?"), "Run with extension");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    expect(await screen.findByText("Runtime extensions")).toBeInTheDocument();
    expect(screen.getAllByText("npm:pi-mcp-adapter").length).toBeGreaterThan(0);
    expect(screen.getByText("Install: npm:pi-mcp-adapter")).toBeInTheDocument();
  });
});
