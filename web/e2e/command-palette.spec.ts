import { expect, test } from "@playwright/test";

test("command palette is discoverable, keyboard-searchable, and context-aware", async ({ page }) => {
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/workspace/navigation") {
      await route.fulfill({ json: { revision: "revision-1", changed: true, projects: [] } });
    } else if (path === "/api/sessions") {
      await route.fulfill({ json: { sessions: [] } });
    } else {
      await route.fulfill({ json: {} });
    }
  });

  await page.goto("/projects/project-1/tasks");
  await expect(page.getByRole("button", { name: "Open command palette" })).toBeVisible();

  await page.keyboard.press("Control+k");
  const input = page.getByRole("combobox", { name: "Command palette" });
  await expect(input).toBeFocused();
  await expect(page.getByRole("option", { name: "Edit Scope" })).toBeVisible();

  await input.fill("scope");
  await expect(page.getByRole("option", { name: "Edit Scope" })).toBeVisible();
  await expect(page.getByRole("option", { name: "Runtime profiles" })).toHaveCount(0);
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(/\/projects\/project-1\/scope$/);
  await expect(input).toHaveCount(0);
});

test("command palette restores invoking control focus on Escape", async ({ page }) => {
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/workspace/navigation") {
      await route.fulfill({ json: { revision: "revision-1", changed: true, projects: [] } });
    } else if (path === "/api/sessions") {
      await route.fulfill({ json: { sessions: [] } });
    } else {
      await route.fulfill({ json: {} });
    }
  });

  await page.goto("/projects/project-1/tasks");
  const openButton = page.getByRole("button", { name: "Open command palette" });
  await openButton.click();
  await expect(page.getByRole("combobox", { name: "Command palette" })).toBeFocused();

  await page.keyboard.press("Escape");

  await expect(page.getByRole("combobox", { name: "Command palette" })).toHaveCount(0);
  await expect(openButton).toBeFocused();
});

test("New session command leaves focus in the creation prompt", async ({ page }) => {
  await page.route("**/api/**", async (route) => {
    const path = new URL(route.request().url()).pathname;
    if (path === "/api/workspace/navigation") {
      await route.fulfill({ json: { revision: "revision-1", changed: true, projects: [] } });
    } else if (path === "/api/sessions") {
      await route.fulfill({ json: { sessions: [] } });
    } else {
      await route.fulfill({ json: {} });
    }
  });

  await page.goto("/sessions");
  await page.getByRole("button", { name: "Open command palette" }).click();
  await page.getByRole("option", { name: "New session" }).click();

  await expect(page).toHaveURL(/\/sessions#new-session$/);
  await expect(page.locator("#session-initial-input")).toBeFocused();
});
