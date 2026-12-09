import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { codexPlugin, mimoProvider, renderPage, waitForPentestTaskType } from "@/test/taskLaunchTestHarness";

describe("TaskLaunchPage run controls", () => {
  it("sends host-proxy-only sandbox network in launch run controls", async () => {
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
              profile: {
                id: "resolved-profile",
                name: "Codex · MiMo",
                provider: "codex",
                fields: { model_provider_id: "mimo", model_override: "mimo-v2.5-pro" },
                created_at: "",
                updated_at: "",
              },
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
          run_controls?: { sandbox_network?: string };
        };
        expect(body.run_controls?.sandbox_network).toBe("host_proxy_only");
        return Promise.resolve(
          new Response(JSON.stringify({ pass: true, checks: [{ name: "runtime_profile", status: "pass" }] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          run_controls?: { sandbox_network?: string };
        };
        expect(body.run_controls?.sandbox_network).toBe("host_proxy_only");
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
    await userEvent.selectOptions(await screen.findByLabelText("Docker network"), "host_proxy_only");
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


  it("sends a custom sandbox network in launch run controls", async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [mimoProvider] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles/resolve-launch") && method === "POST") {
        return Promise.resolve(new Response(JSON.stringify({
          profile_id: "resolved-profile", created: true,
          profile: { id: "resolved-profile", name: "Codex · MiMo", provider: "codex", fields: { model_provider_id: "mimo", model_override: "mimo-v2.5-pro" }, created_at: "", updated_at: "" },
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/skills?runtime_profile_id=resolved-profile")) {
        return Promise.resolve(new Response(JSON.stringify({ skills: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { run_controls?: { sandbox_network?: string } };
        expect(body.run_controls?.sandbox_network).toBe("vulncastle_eval_dmz");
        return Promise.resolve(new Response(JSON.stringify({ pass: true, checks: [{ name: "runtime_profile", status: "pass" }] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { run_controls?: { sandbox_network?: string } };
        expect(body.run_controls?.sandbox_network).toBe("vulncastle_eval_dmz");
        return Promise.resolve(new Response(JSON.stringify({ id: "task-1" }), { status: 201, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/projects/project-1")) {
        return Promise.resolve(new Response(JSON.stringify({ id: "project-1", name: "Acme", description: "", scope: {}, defaults: { runner: "sandbox" }, created_at: "", updated_at: "" }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();

    await userEvent.click(await screen.findByRole("button", { name: /runner/i }));
    await userEvent.selectOptions(await screen.findByLabelText("Docker network"), "custom");
    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeDisabled());
    await userEvent.type(screen.getByLabelText("Additional Docker network"), "vulncastle_eval_dmz");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining("/api/projects/project-1/tasks"), expect.objectContaining({ method: "POST" }));
    });
  });

  it("includes sandbox VPN TUN in the launch payload when enabled", async () => {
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
              profile: {
                id: "resolved-profile",
                name: "Codex · MiMo",
                provider: "codex",
                fields: { model_provider_id: "mimo", model_override: "mimo-v2.5-pro" },
                created_at: "",
                updated_at: "",
              },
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
          run_controls?: { sandbox_vpn_tun?: boolean; sandbox_network?: string; container_cli?: string };
        };
        expect(body.run_controls?.sandbox_vpn_tun).toBe(true);
        expect(body.run_controls?.sandbox_network).toBeUndefined();
        expect(body.run_controls?.container_cli).toBe("docker");
        return Promise.resolve(
          new Response(JSON.stringify({ pass: true, checks: [{ name: "runtime_profile", status: "pass" }] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          run_controls?: { sandbox_vpn_tun?: boolean; sandbox_network?: string; container_cli?: string };
        };
        expect(body.run_controls?.sandbox_vpn_tun).toBe(true);
        expect(body.run_controls?.sandbox_network).toBeUndefined();
        expect(body.run_controls?.container_cli).toBe("docker");
        return Promise.resolve(
          new Response(JSON.stringify({ id: "task-vpn" }), {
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
    await userEvent.click(await screen.findByRole("checkbox", { name: /vpn tun/i }));
    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Connect OpenVPN");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        expect.stringContaining("/api/projects/project-1/tasks"),
        expect.objectContaining({ method: "POST" }),
      );
    });
  });

  it("sends container_cli podman when Podman runner is selected", async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [mimoProvider] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles/resolve-launch") && method === "POST") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              profile_id: "resolved-profile",
              created: true,
              profile: {
                id: "resolved-profile",
                name: "Codex · MiMo",
                provider: "codex",
                fields: { model_provider_id: "mimo", model_override: "mimo-v2.5-pro" },
                created_at: "",
                updated_at: "",
              },
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      if (url.includes("/api/skills?")) {
        return Promise.resolve(new Response(JSON.stringify({ skills: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(new Response(JSON.stringify({ profiles: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { runner?: string; run_controls?: { container_cli?: string } };
        expect(body.runner).toBe("sandbox");
        expect(body.run_controls?.container_cli).toBe("podman");
        return Promise.resolve(new Response(JSON.stringify({ pass: true, checks: [] }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { runner?: string; run_controls?: { container_cli?: string } };
        expect(body.runner).toBe("sandbox");
        expect(body.run_controls?.container_cli).toBe("podman");
        return Promise.resolve(new Response(JSON.stringify({ id: "task-podman" }), { status: 201, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/projects/project-1")) {
        return Promise.resolve(
          new Response(JSON.stringify({ id: "project-1", name: "Acme", description: "", scope: {}, defaults: { runner: "sandbox" }, created_at: "", updated_at: "" }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }),
        );
      }
      return Promise.resolve(new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } }));
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();
    await userEvent.click(await screen.findByRole("button", { name: /runner/i }));
    await userEvent.selectOptions(await screen.findByLabelText("Runner"), "podman");
    expect(screen.getByText(/Container engine/i)).toBeInTheDocument();
    expect(screen.getByLabelText("Podman network")).toBeInTheDocument();
    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Use podman");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(expect.stringContaining("/api/projects/project-1/tasks"), expect.objectContaining({ method: "POST" }));
    });
  });
});
