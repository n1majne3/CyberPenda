import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { mockApi } from "@/test/mockApi";
import { codexPlugin, mimoProvider, codexPreset, autoResolvedProfile, renderPage, waitForPentestTaskType } from "@/test/taskLaunchTestHarness";

describe("TaskLaunchPage browser access and blackboard mode", () => {
  it("requires explicit Host Browser enablement without selecting Host Runner", async () => {
    const fetchMock = mockApi({
      "/api/projects/project-1/preflight": { pass: true, checks: [] },
      "/api/projects/project-1/tasks": { id: "browser-task" },
      "/api/runtime-plugins": { plugins: [codexPlugin] },
      "/api/model-providers": { providers: [mimoProvider] },
      "/api/runtime-profiles": { profiles: [codexPreset] },
      "/api/skills": { skills: [] },
      "/api/projects/project-1": { id: "project-1", kind: "pentest", scope: {}, defaults: { runner: "sandbox" } },
      "/health": { runner: { container_cli: "docker" } },
    });
    const user = userEvent.setup();
    renderPage();
    await screen.findByRole("option", { name: "MiMo" });
    await user.click(screen.getByRole("button", { name: /browser access/i }));
    const checkbox = screen.getByRole("checkbox", { name: "Use this computer's browser session" });
    expect(checkbox).not.toBeChecked();
    expect(screen.getByText(/Runtime code can execute in the host browser service/i)).toBeInTheDocument();
    await user.click(checkbox);
    await waitForPentestTaskType();
    await user.type(screen.getByLabelText("What do you want to explore?"), "Inspect the target");
    await user.click(screen.getByRole("button", { name: /^Launch$/i }));
    await screen.findByText("Task detail");
    for (const path of ["preflight", "tasks"]) {
      const call = fetchMock.mock.calls.find(([input, init]) => String(input).endsWith(`/api/projects/project-1/${path}`) && init?.method === "POST");
      expect(call).toBeDefined();
      const body = JSON.parse(String(call?.[1]?.body));
      expect(body.host_browser_enabled).toBe(true);
      expect(body.runner).toBe("sandbox");
      expect(body.run_controls.host_activated).not.toBe(true);
    }
  });

  it("launches a Project Task with Disabled Blackboard Mode", async () => {
    const fetchMock = mockApi({
      "/api/projects/project-1/preflight": { pass: true, checks: [] },
      "/api/projects/project-1/tasks": { id: "task-disabled" },
      "/api/runtime-profiles/resolve-launch": {
        profile_id: "resolved-profile",
        created: true,
        profile: autoResolvedProfile,
      },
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
        runner: { container_cli: "docker", engine_kind: "docker", engine_name: "Docker" },
      },
    });
    const user = userEvent.setup();

    renderPage();

    await screen.findByRole("option", { name: "MiMo" });
    expect(await screen.findByLabelText("Task type")).toHaveTextContent("Pentest");
    await user.type(screen.getByLabelText("What do you want to explore?"), "Inspect the target");
    await user.click(await screen.findByRole("button", { name: /blackboard mode/i }));
    const disabledMode = screen.getByRole("radio", { name: /^Disabled/ });
    expect(disabledMode).toBeEnabled();
    await user.click(disabledMode);
    expect(screen.getByText(/does not receive Blackboard state or Blackboard access/i)).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: /launch/i }));

    await waitFor(() => {
      const call = fetchMock.mock.calls.find(([input, init]) =>
        String(input).endsWith("/api/projects/project-1/tasks") && init?.method === "POST",
      );
      expect(call).toBeDefined();
      const body = JSON.parse(String(call?.[1]?.body ?? "{}"));
      expect(body.run_controls?.blackboard_mode).toBe("disabled");
      expect(body.host_browser_enabled).toBe(false);
    });
  });

  it("launches with FGS and no retired Task Policy controls", async () => {
    const workingGraphPlugin = codexPlugin;
    const fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.includes("/api/runtime-plugins")) {
        return Promise.resolve(new Response(JSON.stringify({ plugins: [workingGraphPlugin] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/model-providers")) {
        return Promise.resolve(new Response(JSON.stringify({ providers: [mimoProvider] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/runtime-profiles/resolve-launch") && method === "POST") {
        return Promise.resolve(new Response(JSON.stringify({
          profile_id: "resolved-profile",
          created: true,
          profile: autoResolvedProfile,
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      if (url.includes("/api/runtime-profiles")) {
        return Promise.resolve(new Response(JSON.stringify({ profiles: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/skills?")) {
        return Promise.resolve(new Response(JSON.stringify({ skills: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/projects/project-1/preflight") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          run_controls?: { blackboard_mode?: string };
        };
        expect(body.run_controls?.blackboard_mode).toBe("working_graph");
        return Promise.resolve(new Response(JSON.stringify({ pass: true, checks: [] }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/projects/project-1/tasks") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as {
          type?: string;
          run_controls?: { blackboard_mode?: string; policy?: { max_wrong_submissions?: number; max_rating_drawdown?: number } };
        };
        expect(body.type).toBe("ctf_challenge");
        expect(body.run_controls?.blackboard_mode).toBe("working_graph");
        expect(body.run_controls?.policy).toBeUndefined();
        return Promise.resolve(new Response(JSON.stringify({ id: "task-1" }), {
          status: 201,
          headers: { "Content-Type": "application/json" },
        }));
      }
      if (url.includes("/api/projects/project-1")) {
        return Promise.resolve(new Response(JSON.stringify({
          id: "project-1",
          name: "Acme",
          description: "",
          kind: "ctf_challenge",
          scope: {},
          defaults: { runner: "sandbox" },
          created_at: "",
          updated_at: "",
        }), { status: 200, headers: { "Content-Type": "application/json" } }));
      }
      return Promise.resolve(new Response(JSON.stringify({}), {
        status: 200,
        headers: { "Content-Type": "application/json" },
      }));
    });
    vi.stubGlobal("fetch", fetchMock);

    renderPage();

    await screen.findByRole("option", { name: "MiMo" });
    const taskType = await screen.findByLabelText("Task type");
    expect(taskType).toHaveTextContent("CTF Challenge");
    expect(taskType).not.toHaveTextContent("Pentest");

    await userEvent.click(await screen.findByRole("button", { name: /blackboard mode/i }));
    expect(screen.getByRole("radio", { name: /^FGS/ })).toHaveAttribute("aria-checked", "true");
    expect(screen.getByText(/publishes Goals, Steps, and Facts/i)).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    expect(screen.queryByText("Task Policy")).not.toBeInTheDocument();
    expect(screen.queryByLabelText("Maximum wrong submissions")).not.toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /launch/i }));

    await waitFor(() => expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining("/api/projects/project-1/tasks"),
      expect.objectContaining({ method: "POST" }),
    ));
  });

  it("shows runtime and model provider controls instead of profile picker", async () => {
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

    expect(await screen.findByLabelText("Runtime")).toBeInTheDocument();
    expect(screen.getByLabelText("Model provider")).toBeInTheDocument();
    expect(screen.getByLabelText("Model")).toBeInTheDocument();
    expect(screen.queryByLabelText("Runtime profile")).not.toBeInTheDocument();
    expect(await screen.findByRole("option", { name: "MiMo" })).toBeInTheDocument();
  });

  it("shows the provider default as an automatic choice instead of selecting the first catalog model", async () => {
    const orderedProvider = {
      ...mimoProvider,
      catalog: { manual: ["catalog-first", "provider-default"], default_model: "provider-default" },
    };
    mockApi({
      "/api/runtime-plugins": { plugins: [codexPlugin] },
      "/api/model-providers": { providers: [orderedProvider] },
      "/api/runtime-profiles": { profiles: [] },
      "/api/projects/project-1": { id: "project-1", name: "Acme", scope: {}, defaults: { runner: "sandbox" }, created_at: "", updated_at: "" },
      "/health": { runner: { container_cli: "docker" } },
    });

    renderPage();

    expect(await screen.findByRole("option", { name: "MiMo" })).toBeInTheDocument();
    expect(screen.getByLabelText("Model")).toHaveValue("");
    expect(screen.getByRole("option", { name: "Use provider default (provider-default)" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "catalog-first" })).toBeInTheDocument();
  });

  it("asks for an explicit model when the provider has no default", async () => {
    const noDefaultProvider = {
      ...mimoProvider,
      catalog: { manual: ["catalog-first"] },
    };
    mockApi({
      "/api/runtime-plugins": { plugins: [codexPlugin] },
      "/api/model-providers": { providers: [noDefaultProvider] },
      "/api/runtime-profiles": { profiles: [] },
      "/api/projects/project-1": { id: "project-1", name: "Acme", scope: {}, defaults: { runner: "sandbox" }, created_at: "", updated_at: "" },
      "/health": { runner: { container_cli: "docker" } },
    });

    renderPage();

    expect(await screen.findByRole("option", { name: "MiMo" })).toBeInTheDocument();
    expect(screen.getByLabelText("Model")).toHaveValue("");
    expect(screen.getByRole("option", { name: "Select model" })).toBeInTheDocument();
  });

  it("offers FGS and Disabled without provider capability gating", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn((input: RequestInfo | URL) => {
        const url = typeof input === "string" ? input : input.toString();
        if (url.includes("/api/runtime-plugins")) {
          return Promise.resolve(new Response(JSON.stringify({ plugins: [codexPlugin] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }));
        }
        if (url.includes("/api/model-providers")) {
          return Promise.resolve(new Response(JSON.stringify({ providers: [mimoProvider] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }));
        }
        if (url.includes("/api/runtime-profiles")) {
          return Promise.resolve(new Response(JSON.stringify({ profiles: [] }), {
            status: 200,
            headers: { "Content-Type": "application/json" },
          }));
        }
        if (url.includes("/api/projects/project-1")) {
          return Promise.resolve(new Response(JSON.stringify({
            id: "project-1", name: "Acme", scope: {}, defaults: { runner: "sandbox" },
            created_at: "", updated_at: "",
          }), { status: 200, headers: { "Content-Type": "application/json" } }));
        }
        return Promise.resolve(new Response(JSON.stringify({}), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        }));
      }),
    );

    renderPage();

    await userEvent.click(await screen.findByRole("button", { name: /blackboard mode/i }));
    expect(screen.getByRole("radio", { name: /^FGS/ })).toBeEnabled();
    expect(screen.queryByRole("radio", { name: /^Interactive/ })).not.toBeInTheDocument();
    expect(screen.getByRole("radio", { name: /^Disabled/ })).toBeEnabled();
    await waitForPentestTaskType();
    await userEvent.type(screen.getByLabelText("What do you want to explore?"), "Run recon");
    await waitFor(() => expect(screen.getByRole("button", { name: /launch/i })).toBeEnabled());
  });
});
