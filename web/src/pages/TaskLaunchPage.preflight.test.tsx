import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { codexPlugin, mimoProvider, codexPreset, autoResolvedProfile, renderPage, waitForPentestTaskType } from "@/test/taskLaunchTestHarness";

describe("TaskLaunchPage preflight and model selection", () => {
  it("shows container engine and sandbox runtime root in the Sandbox environment preflight section", async () => {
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
        if (url.includes("/api/runtime-profiles")) {
          return Promise.resolve(
            new Response(JSON.stringify({ profiles: [] }), {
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
                  { name: "runner", status: "pass" },
                  {
                    name: "container_engines",
                    status: "pass",
                    detail: "docker: OrbStack via docker; podman: unavailable",
                  },
                  { name: "container_engine", status: "pass", detail: "selected docker — OrbStack via docker" },
                  {
                    name: "sandbox_runtime_root",
                    status: "pass",
                    detail: "writable; sandbox bind source /tmp/runs",
                  },
                  {
                    name: "sandbox_vpn_tun",
                    status: "pass",
                    detail: "OrbStack can grant /dev/net/tun and NET_ADMIN at container create",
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
      }),
    );

    renderPage();
    await waitForPentestTaskType();
    await userEvent.type(await screen.findByLabelText("What do you want to explore?"), "Probe sandbox env");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    expect(await screen.findByText("Container environment")).toBeInTheDocument();
    const section = document.querySelector('[data-preflight-section="sandbox-environment"]');
    expect(section).not.toBeNull();
    expect(section).toHaveTextContent("Selected engine");
    expect(section).toHaveTextContent("OrbStack via docker");
    expect(section).toHaveTextContent("Runtime root");
    expect(section).toHaveTextContent("sandbox bind source /tmp/runs");
    expect(section).toHaveTextContent("VPN TUN");
    expect(document.querySelector('[data-preflight-check="container_engine"]')).not.toBeNull();
    expect(document.querySelector('[data-preflight-check="sandbox_runtime_root"]')).not.toBeNull();
    expect(document.querySelector('[data-preflight-check="sandbox_vpn_tun"]')).not.toBeNull();
  });

  it("resolves launch profile for simple path and shows model provider preview after preflight", async () => {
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
        if (url.includes("/api/runtime-profiles")) {
          return Promise.resolve(
            new Response(JSON.stringify({ profiles: [codexPreset] }), {
              status: 200,
              headers: { "Content-Type": "application/json" },
            }),
          );
        }
        if (url.includes("/api/projects/project-1/preflight")) {
          return Promise.resolve(
            new Response(
              JSON.stringify({
                pass: true,
                checks: [
                  { name: "runtime_profile", status: "pass" },
                  { name: "model_provider", status: "pass", detail: "mimo-v2.5-pro via MIMO_API_KEY" },
                ],
                model_provider: {
                  model_provider_id: "mimo",
                  model_provider_name: "MiMo",
                  endpoint_base_url: "https://endpoint.example.test/v1",
                  base_url: "https://alias.example.test/v1",
                  protocol: "openai_responses",
                  model: "mimo-v2.5-pro",
                  api_key_env: "MIMO_API_KEY",
                  api_key_source: "generated_env",
                },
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
      }),
    );

    renderPage();

    const presetToggle = await screen.findByRole("button", { name: /use a saved Runtime Profile/i });
    expect(presetToggle).toHaveAttribute("aria-expanded", "false");
    await userEvent.click(presetToggle);
    expect(presetToggle).toHaveAttribute("aria-expanded", "true");
    await userEvent.selectOptions(screen.getByLabelText("Runtime Profile"), "");

    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    const preview = await screen.findByText("Model provider", { selector: "p" });
    expect(preview.parentElement).toHaveTextContent("MiMo");
    expect(preview.parentElement).toHaveTextContent(/mimo-v2\.5-pro via openai_responses/);
    expect(preview.parentElement).toHaveTextContent("https://endpoint.example.test/v1");
    expect(preview.parentElement).not.toHaveTextContent("https://alias.example.test/v1");
    expect(preview.parentElement).toHaveTextContent("API key: generated_env via MIMO_API_KEY");
  });

  it("sends the canonical model field when direct configuration changes", async () => {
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
          new Response(
            JSON.stringify({
              providers: [
                {
                  ...mimoProvider,
                  catalog: { manual: ["mimo-v2-flash", "mimo-v2-pro"], default_model: "mimo-v2-flash" },
                },
              ],
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              profiles: [
                {
                  ...codexPreset,
                  fields: { model_provider_id: "mimo", model_override: "mimo-v2-flash" },
                },
              ],
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { model?: string; model_override?: string };
        expect(body.model).toBe("mimo-v2-pro");
        expect(body.model_override).toBeUndefined();
        return Promise.resolve(
          new Response(
            JSON.stringify({
              pass: true,
              checks: [{ name: "model_provider", status: "pass" }],
              model_provider: {
                model_provider_id: "mimo",
                model_provider_name: "MiMo",
                model: "mimo-v2-pro",
                protocol: "openai_responses",
                api_key_env: "MIMO_API_KEY",
              },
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

    const modelSelect = await screen.findByLabelText("Model");
    await screen.findByRole("option", { name: "mimo-v2-pro" });
    await userEvent.selectOptions(modelSelect, "mimo-v2-pro");
    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    expect(await screen.findByText("Model provider", { selector: "p" })).toBeInTheDocument();
  });

  it("previews codex multi-agent tools from preflight", async () => {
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
              created: false,
              profile: {
                ...autoResolvedProfile,
                fields: {
                  ...autoResolvedProfile.fields,
                  codex_multi_agent: { state: "on", max_concurrent_threads_per_session: 4, max_depth: 2 },
                },
              },
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              pass: true,
              checks: [{ name: "model_provider", status: "pass" }],
              codex_multi_agent: { state: "on", max_concurrent_threads_per_session: 4, max_depth: 2 },
            }),
            { status: 200, headers: { "Content-Type": "application/json" } },
          ),
        );
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        return Promise.resolve(new Response(() => {}));
      }
      if (url.includes("/api/projects/project-1")) {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              id: "project-1",
              name: "Acme",
              description: "",
              kind: "pentest",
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

    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    expect(await screen.findByText("Codex multi-agent tools", { selector: "p" })).toBeInTheDocument();
    expect(await screen.findByText("Spawn tools on for this launch")).toBeInTheDocument();
    expect(await screen.findByText("max threads 4 · max depth 2")).toBeInTheDocument();
    expect(
      await screen.findByText("Spawn stays a model tool inside the runtime turn; CyberPenda schedules no subagents."),
    ).toBeInTheDocument();
  });
});
