import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { mockApi } from "@/test/mockApi";
import { codexPlugin, mimoProvider, piPlugin, anthropicProvider, piPreset, codexPreset, autoResolvedProfile, renderPage, waitForPentestTaskType } from "@/test/taskLaunchTestHarness";

describe("TaskLaunchPage runner and profile selection", () => {
  it("defaults the Runner to Podman when health reports a Podman-only machine", async () => {
    mockApi({
      "/api/runtime-plugins": { plugins: [codexPlugin] },
      "/api/model-providers": { providers: [mimoProvider] },
      "/api/runtime-profiles": { profiles: [] },
      "/api/skills?": { skills: [] },
      "/api/projects/project-1": {
        id: "project-1",
        name: "Acme",
        description: "",
        kind: "pentest",
        scope: {},
        defaults: { runner: "sandbox" },
        created_at: "",
        updated_at: "",
      },
      "/health": {
        version: "test",
        database: { status: "ok" },
        runner: { container_cli: "podman", engine_kind: "podman", engine_name: "Podman" },
      },
    });

    renderPage();

    await screen.findByRole("option", { name: "MiMo" });
    await userEvent.click(await screen.findByRole("button", { name: /runner/i }));
    expect(screen.getByLabelText("Runner")).toHaveValue("podman");
    expect(screen.getByLabelText("Podman network")).toBeInTheDocument();
  });

  it("omits host activation from sandbox launch after switching back from host", async () => {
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
        return Promise.resolve(
          new Response(
            JSON.stringify({
              profile_id: "resolved-profile",
              created: true,
              profile: autoResolvedProfile,
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      if (url.includes("/api/skills?runtime_profile_id=resolved-profile")) {
        return Promise.resolve(
          new Response(JSON.stringify({ skills: [] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(
          new Response(JSON.stringify({ profiles: [] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          runner?: string;
          run_controls?: { host_activated?: boolean };
        };
        expect(body.runner).toBe("sandbox");
        expect(body.run_controls).not.toHaveProperty("host_activated");
        return Promise.resolve(
          new Response(JSON.stringify({ pass: true, checks: [{ name: "runtime_profile", status: "pass" }] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          runner?: string;
          run_controls?: { host_activated?: boolean };
        };
        expect(body.runner).toBe("sandbox");
        expect(body.run_controls).not.toHaveProperty("host_activated");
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
              defaults: { runner: "sandbox" },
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

    await userEvent.click(await screen.findByRole("button", { name: /runner/i }));
    await userEvent.selectOptions(await screen.findByLabelText("Runner"), "host");
    await userEvent.click(screen.getByLabelText(/explicitly activate the host runner/i));
    await userEvent.selectOptions(screen.getByLabelText("Runner"), "docker");
    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/projects/project-1/tasks"),
        expect.objectContaining({ method: "POST" }),
      );
    });
  });

  it("switches from a Runtime Profile back to direct configuration", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === "string" ? input : input.toString();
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

    await userEvent.click(await screen.findByRole("button", { name: /use a saved Runtime Profile/i }));
    const presetSelect = screen.getByLabelText("Runtime Profile");
    await userEvent.selectOptions(presetSelect, "codex-preset");
    expect(presetSelect).toHaveValue("codex-preset");
    expect(screen.getByLabelText("Runtime")).toBeDisabled();
    expect(screen.getByLabelText("Model")).not.toBeDisabled();
    expect(screen.getByLabelText("Reasoning effort")).not.toBeDisabled();

    await userEvent.selectOptions(presetSelect, "");

    expect(presetSelect).toHaveValue("");
    expect(screen.getByLabelText("Runtime")).not.toBeDisabled();
    expect(screen.getByLabelText("Model provider")).not.toBeDisabled();
  });

  it("lists every launch Runtime Profile and switches the Runtime to the selected Profile", async () => {
    mockApi({
      "/api/runtime-plugins": { plugins: [codexPlugin, piPlugin] },
      "/api/model-providers": { providers: [mimoProvider, anthropicProvider] },
      "/api/runtime-profiles": { profiles: [codexPreset, piPreset] },
      "/api/skills?": { skills: [] },
      "/api/projects/project-1": {
        id: "project-1",
        name: "Acme",
        description: "",
        kind: "pentest",
        scope: {},
        defaults: { runner: "sandbox" },
        created_at: "",
        updated_at: "",
      },
      "/health": {
        version: "test",
        database: { status: "ok" },
        runner: { container_cli: "docker", engine_kind: "docker", engine_name: "Docker" },
      },
    });

    renderPage();

    await screen.findByRole("option", { name: "Anthropic" });
    expect(screen.getByLabelText("Runtime")).toHaveValue("pi");

    await userEvent.click(await screen.findByRole("button", { name: /use a saved Runtime Profile/i }));
    const presetSelect = screen.getByLabelText("Runtime Profile");
    expect(within(presetSelect).getByRole("option", { name: "Codex MCP Preset" })).toBeInTheDocument();
    expect(within(presetSelect).getByRole("option", { name: "Pi Default Preset" })).toBeInTheDocument();
    expect(within(presetSelect).getByRole("group", { name: "Pi" })).toBeInTheDocument();

    await userEvent.selectOptions(presetSelect, "pi-preset");

    expect(presetSelect).toHaveValue("pi-preset");
    expect(screen.getByLabelText("Runtime")).toHaveValue("pi");
    expect(screen.getByLabelText("Runtime")).toBeDisabled();
    expect(screen.getByLabelText("Model provider")).toHaveValue("anthropic");
  });
});
