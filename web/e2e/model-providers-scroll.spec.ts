import { expect, test } from "@playwright/test";

test("the mouse wheel reaches the last model and Save in a long catalog", async ({ page }, testInfo) => {
  await page.setViewportSize({ width: 1280, height: 700 });
  const provider = {
    id: "fixture", name: "Fixture", base_url: "https://example.test/v1",
    protocols: ["openai_chat_completions"], api_key_env: "FIXTURE_API_KEY",
    catalog: { manual: Array.from({ length: 35 }, (_, index) => "model-" + (100 + index)) },
  };
  await page.route("**/api/**", (route) => {
    const path = new URL(route.request().url()).pathname;
    const json = path === "/api/model-providers" ? { providers: [provider] } : {};
    return route.fulfill({ json });
  });
  await page.goto("/model-providers");
  const last = page.getByLabel("model-134 max output tokens");
  await expect(last).toBeAttached();
  await expect(last).not.toBeInViewport();
  const detail = page.getByTestId("model-providers-settings-detail");
  const box = await detail.boundingBox();
  await page.mouse.move(box!.x + box!.width / 2, 510);
  await page.mouse.wheel(0, 30000);
  await expect(last).toBeInViewport();
  await expect(page.getByRole("button", { name: "Save provider" })).toBeInViewport();
  await testInfo.attach("catalog-scroll", {
    body: await page.screenshot({ animations: "disabled", caret: "hide" }),
    contentType: "image/png",
  });
});
