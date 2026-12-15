import { expect, test } from "@playwright/test";

test("DSH shows only the efforts saved for the selected model", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1440, height: 960 });
  const provider = {
    id: "atlas", name: "Atlas Lab", base_url: "https://models.example.test/v1",
    api_key_env: "ATLAS_API_KEY", protocols: ["openai_chat_completions"],
    catalog: {
      manual: ["atlas-chat", "atlas-mini", "atlas-text"], default_model: "atlas-chat",
      reasoning_efforts: {} as Record<string, string[]>,
    },
  };
  const dsh = {
    id: "dsh", name: "DeepSeek Harness",
    model_provider: { requirement: "required", supported_protocols: provider.protocols },
    capabilities: { sandbox: true, host: true }, profile_schema: { fields: [] },
  };
  const routes: Record<string, unknown> = {
    "/api/model-providers": { providers: [provider] },
    "/api/runtime-plugins": { plugins: [dsh] },
    "/api/credential-bindings": { bindings: [] },
    "/api/sessions": { sessions: [] },
    "/api/runtime-profiles": { profiles: [] },
    "/api/skills": { skills: [] },
  };
  await page.route("**/health", (route) => route.fulfill({ json: { version: "test" } }));
  await page.route("**/api/**", async (route) => {
    const request = route.request();
    const path = new URL(request.url()).pathname;
    if (request.method() === "PATCH" && path === "/api/model-providers/atlas") {
      provider.catalog = request.postDataJSON().catalog;
      return route.fulfill({ json: provider });
    }
    await route.fulfill({ json: routes[path] ?? {} });
  });
  async function capture(name: string) {
    await page.evaluate(() => document.fonts.ready);
    await testInfo.attach(name, {
      body: await page.screenshot({ animations: "disabled", caret: "hide" }),
      contentType: "image/png",
    });
  }

  await page.goto("/model-providers");
  for (const label of ["atlas-chat high", "atlas-chat max", "atlas-mini low", "atlas-mini high", "atlas-text no reasoning"]) {
    await page.getByLabel(label, { exact: true }).check();
  }
  const saved = page.waitForResponse((response) =>
    response.request().method() === "PATCH" && response.url().endsWith("/api/model-providers/atlas"),
  );
  await page.getByRole("button", { name: "Save provider" }).click();
  expect((await saved).ok()).toBe(true);
  expect(provider.catalog.reasoning_efforts).toEqual({
    "atlas-chat": ["high", "max"], "atlas-mini": ["low", "high"], "atlas-text": [],
  });
  await page.reload();
  await expect(page.getByLabel("atlas-chat max", { exact: true })).toBeChecked();
  await expect(page.getByLabel("atlas-text no reasoning", { exact: true })).toBeChecked();
  await page.getByRole("button", { name: "Save provider" }).scrollIntoViewIfNeeded();
  await capture("model-catalog");

  await page.goto("/sessions#new-session");
  await page.locator("#launch-runtime").selectOption("dsh");
  await page.locator("#session-initial-input").fill("Summarize the release notes in two sentences.");
  await page.locator("#main-content").evaluate((element) => element.scrollTo({ top: 0, behavior: "instant" }));
  const model = page.locator("#launch-model");
  const options = page.getByRole("group", { name: "Reasoning effort", exact: true }).getByRole("button");
  const summary = page.locator("#new-session aside");
  await model.selectOption("atlas-chat");
  await expect(options).toHaveText(["Default effort", "high", "max"]);
  await page.getByRole("button", { name: "max", exact: true }).click();
  await expect(summary.getByText("max", { exact: true })).toBeVisible();
  await capture("chat-efforts");

  await model.selectOption("atlas-mini");
  await expect(options).toHaveText(["Default effort", "low", "high"]);
  await expect(options.first()).toHaveAttribute("aria-pressed", "true");
  await expect(summary.getByText("Default effort", { exact: true })).toBeVisible();
  await capture("mini-efforts");

  await model.selectOption("atlas-text");
  await expect(options).toHaveText(["Default effort"]);
  await expect(options.first()).toHaveAttribute("aria-pressed", "true");
  await capture("no-reasoning");
});
