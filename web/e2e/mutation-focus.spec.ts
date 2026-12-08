import { expect, test, type Page } from "@playwright/test";

const piPlugin = {
  schema_version: 1,
  id: "pi",
  name: "Pi",
  binary: { default: "pi" },
  capabilities: { sandbox: true, host: true, mcp_config: false, streaming_transcript: true, resume: true },
  model_provider: { requirement: "required", supported_protocols: ["anthropic"] },
  profile_schema: { fields: [] },
  config_projection: { primitive: "json" },
  launch: { args: [] },
  transcript: { parser: "pi" },
};

const provider = {
  id: "provider-1",
  name: "Fixture Models",
  base_url: "https://models.example.test",
  protocols: ["anthropic"],
  api_key_env: "FIXTURE_API_KEY",
  catalog: { manual: ["fixture-model"], default_model: "fixture-model" },
};

async function fulfill(route: Parameters<Parameters<Page["route"]>[1]>[0], body: unknown, status = 200) {
  await route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
}

test("created project card receives focus after creation", async ({ page }) => {
  const projects: Record<string, unknown>[] = [{ id: "existing-project", name: "Existing Project", kind: "pentest", description: "", scope: {}, defaults: {}, created_at: "2026-08-01T00:00:00Z", updated_at: "2026-08-01T00:00:00Z" }];
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();
    if (path === "/api/projects" && method === "POST") {
      const body = JSON.parse(route.request().postData() ?? "{}");
      const created = {
        id: "project-created",
        name: body.name,
        kind: body.kind,
        scope: {},
        defaults: {},
        created_at: "2026-08-01T00:00:00Z",
        updated_at: "2026-08-01T00:00:00Z",
      };
      projects.push(created);
      await fulfill(route, created, 201);
    } else if (path === "/api/projects") {
      await fulfill(route, { projects });
    } else if (path === "/api/workspace/navigation") {
      await fulfill(route, { revision: "revision-1", changed: true, projects: [] });
    } else if (path === "/api/sessions") {
      await fulfill(route, { sessions: [] });
    } else {
      await fulfill(route, {});
    }
  });

  await page.goto("/?new=1");
  await page.getByLabel("Search Projects").fill("no-match");
  await page.getByLabel("Project name").fill("Focus project");
  await page.getByLabel("Project kind").selectOption("pentest");
  await page.getByRole("button", { name: "Create" }).click();

  await expect(page.getByRole("link", { name: /open focus project project dashboard/i })).toBeFocused();
  await expect(page.getByLabel("Search Projects")).toHaveValue("");
});

test("saving Scope focuses the dashboard New task action", async ({ page }) => {
  const project = {
    id: "project-1",
    name: "Focus scope project",
    description: "",
    kind: "pentest",
    scope: {},
    defaults: {},
    created_at: "2026-08-01T00:00:00Z",
    updated_at: "2026-08-01T00:00:00Z",
  };
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();
    if (path === "/api/projects/project-1" && method === "PATCH") {
      await fulfill(route, project);
    } else if (path === "/api/projects/project-1") {
      await fulfill(route, project);
    } else if (path === "/api/projects/project-1/scope-expansions") {
      await fulfill(route, { expansions: [] });
    } else if (path === "/api/projects/project-1/dashboard") {
      await fulfill(route, {
        counts: {},
        scope: { ready: true, domains: 1, ips: 0, cidrs: 0, urls: 0, ports: 0, has_notes: false, has_testing_limits: false },
        tasks: [],
        findings: [],
        recent_activity: [],
      });
    } else if (path === "/api/projects/project-1/tasks") {
      await fulfill(route, { tasks: [] });
    } else if (path === "/api/v2/projects/project-1/orchestration/attention") {
      await fulfill(route, { items: [] });
    } else if (path === "/api/workspace/navigation") {
      await fulfill(route, { revision: "revision-1", changed: true, projects: [] });
    } else if (path === "/api/sessions") {
      await fulfill(route, { sessions: [] });
    } else {
      await fulfill(route, {});
    }
  });

  await page.goto("/projects/project-1/scope");
  await page.locator("#scope-domains").fill("verify.invalid");
  await page.getByRole("button", { name: "Save" }).click();

  await expect(page).toHaveURL(/\/projects\/project-1$/);
  await expect(page.getByRole("link", { name: "New task" })).toBeFocused();
});

test("launching a session focuses the detail composer", async ({ page }) => {
  const createdSession = {
    id: "session-created",
    title: "Check verify.invalid",
    lifecycle: "open",
    run_controls: {},
    runtime_controls: {
      native_resume_available: false,
      native_steer_available: false,
      queue_steer_available: true,
      interrupt_steer_available: false,
      native_session_captured: false,
      runtime_provider: "codex",
    },
    runtime_activity: { liveness: "offline" },
    created_at: "2026-08-01T01:00:00Z",
    updated_at: "2026-08-01T01:00:00Z",
    last_activity_at: "2026-08-01T01:00:00Z",
  };
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();
    if (path === "/api/sessions/preflight" && method === "POST") {
      await fulfill(route, { pass: true, checks: [] });
    } else if (path === "/api/sessions" && method === "POST") {
      await fulfill(route, createdSession, 201);
    } else if (path === "/api/sessions" && method === "GET") {
      await fulfill(route, { sessions: [] });
    } else if (path === "/api/sessions/session-created") {
      await fulfill(route, createdSession);
    } else if (path === "/api/sessions/session-created/timeline") {
      await fulfill(route, { session_id: "session-created", items: [], cursor: 0, has_older: false });
    } else if (path === "/api/sessions/session-created/transcript") {
      await fulfill(route, { session_id: "session-created", entries: [], cursor: 0, has_older: false });
    } else if (path === "/api/runtime-plugins") {
      await fulfill(route, { plugins: [piPlugin] });
    } else if (path === "/api/model-providers") {
      await fulfill(route, { providers: [provider] });
    } else if (path === "/api/runtime-profiles") {
      await fulfill(route, { profiles: [] });
    } else if (path === "/api/credential-bindings") {
      await fulfill(route, { bindings: [] });
    } else if (path === "/api/skills") {
      await fulfill(route, { skills: [] });
    } else if (path === "/api/workspace/navigation") {
      await fulfill(route, { revision: "revision-1", changed: true, projects: [] });
    } else {
      await fulfill(route, {});
    }
  });

  await page.goto("/sessions#new-session");
  await page.locator("#session-initial-input").fill("Check verify.invalid");
  const launch = page.getByRole("button", { name: /launch session/i });
  await expect(launch).toBeEnabled();
  await launch.click();

  await expect(page).toHaveURL(/\/sessions\/session-created$/);
  await expect(page.getByRole("textbox", { name: "Session message" })).toBeFocused();
});
