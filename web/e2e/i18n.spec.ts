import { expect, test } from "@playwright/test";

test("the workspace language switcher selects and persists Chinese", async ({ page }) => {
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/projects") {
      await route.fulfill({ json: { projects: [] } });
    } else if (path === "/api/sessions") {
      await route.fulfill({ json: { sessions: [] } });
    } else if (path === "/api/workspace/navigation") {
      await route.fulfill({ json: { revision: "revision-1", changed: true, projects: [] } });
    } else {
      await route.fulfill({ json: {} });
    }
  });

  await page.goto("/");
  await expect(page.getByRole("heading", { name: "Projects" })).toBeVisible();

  await page.getByLabel("Language").selectOption("zh-CN");
  await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN");
  await expect(page.getByRole("heading", { name: "项目" })).toBeVisible();
  await expect(page.getByRole("link", { name: "新建项目" }).first()).toBeVisible();
  await expect(page.getByText("没有项目", { exact: true }).first()).toBeVisible();

  await page.reload();
  await expect(page.locator("html")).toHaveAttribute("lang", "zh-CN");
  await expect(page.getByRole("heading", { name: "项目" })).toBeVisible();
  await expect(page.getByLabel("语言")).toHaveValue("zh-CN");
});
