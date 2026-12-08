import { expect, test, type Page } from "@playwright/test";

const project = {
  id: "project-1",
  name: "Mobile launch project",
  description: "",
  kind: "pentest",
  scope: {},
  defaults: {},
  created_at: "2026-08-01T00:00:00Z",
  updated_at: "2026-08-01T00:00:00Z",
};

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

const modelProvider = {
  id: "provider-1",
  name: "Fixture Models",
  base_url: "https://models.example.test",
  protocols: ["anthropic"],
  api_key_env: "FIXTURE_API_KEY",
  catalog: { manual: ["fixture-model"], default_model: "fixture-model" },
};

async function routeLaunchPage(page: Page) {
  let preflightRequests = 0;
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/projects/project-1/preflight" && route.request().method() === "POST") preflightRequests += 1;
    let body = "{}";
    if (path === "/api/projects/project-1/preflight") body = JSON.stringify({ pass: false, checks: [] });
    if (path === "/api/runtime-plugins") body = JSON.stringify({ plugins: [piPlugin] });
    if (path === "/api/model-providers") body = JSON.stringify({ providers: [modelProvider] });
    if (path === "/api/runtime-profiles") body = JSON.stringify({ profiles: [] });
    if (path === "/api/projects/project-1") body = JSON.stringify(project);
    if (path === "/api/projects/project-1/dashboard") body = JSON.stringify({ counts: {} });
    if (path === "/api/v2/projects/project-1/orchestration/attention") body = JSON.stringify({ items: [] });
    if (path === "/api/credential-bindings") body = JSON.stringify({ bindings: [] });
    if (path === "/api/skills") body = JSON.stringify({ skills: [] });
    await route.fulfill({ status: 200, contentType: "application/json", body });
  });
  return { preflightRequests: () => preflightRequests };
}

test("mobile launch action is visible before scrolling", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  await routeLaunchPage(page);

  await page.goto("/projects/project-1/tasks/new");
  const launch = page.getByRole("button", { name: "Launch" });
  await expect(launch).toBeDisabled();

  const box = await launch.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.y).toBeLessThan(844);
  expect(box!.y + box!.height).toBeGreaterThan(0);
});

test("desktop launch action stays in the summary rail", async ({ page }) => {
  await page.setViewportSize({ width: 1280, height: 900 });
  await routeLaunchPage(page);

  await page.goto("/projects/project-1/tasks/new");
  const launch = page.getByRole("button", { name: "Launch" });
  await expect(launch).toBeVisible();

  const box = await launch.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.x).toBeGreaterThan(640);
});

test("mobile navigation backdrop prevents accidental launch", async ({ page }) => {
  await page.setViewportSize({ width: 390, height: 844 });
  const evidence = await routeLaunchPage(page);

  await page.goto("/projects/project-1/tasks/new");
  await page.getByLabel("What do you want to explore?").fill("Check verify.invalid");
  const launch = page.getByRole("button", { name: "Launch" });
  await expect(launch).toBeEnabled();
  const box = await launch.boundingBox();
  expect(box).not.toBeNull();

  await page.getByLabel("Open navigation").click();
  await expect(page.getByLabel("Dismiss navigation")).toBeVisible();
  await page.mouse.click(Math.max(230, box!.x + box!.width - 20), box!.y + box!.height / 2);

  await expect(page.getByLabel("Open navigation")).toBeVisible();
  expect(evidence.preflightRequests()).toBe(0);
});
