import { expect, test, type Locator, type Page } from "@playwright/test";

const openSession = {
  id: "session-open",
  title: "Keyboard baseline session",
  lifecycle: "open",
  created_at: "2026-08-01T01:00:00Z",
  updated_at: "2026-08-01T01:00:00Z",
  last_activity_at: "2026-08-01T01:00:00Z",
};

async function routeSessions(page: Page, mode: "success" | "failure" | "conflict" | "delay" = "success") {
  const counts = { archive: 0, restore: 0 };
  let releaseArchive!: () => void;
  const archiveGate = new Promise<void>((resolve) => { releaseArchive = resolve; });
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();
    if (path === "/api/sessions" && method === "GET") {
      await route.fulfill({ json: { sessions: [openSession] } });
      return;
    }
    if (path === "/api/sessions/session-open/archive" && method === "POST") {
      counts.archive += 1;
      if (mode === "delay") await archiveGate;
      if (mode === "failure" && counts.archive === 1) {
        await route.fulfill({ status: 500, contentType: "application/json", body: JSON.stringify({ error: "archive unavailable" }) });
        return;
      }
      if (mode === "conflict") {
        await route.fulfill({ status: 409, contentType: "application/json", body: JSON.stringify({ error: "session is already archived" }) });
        return;
      }
      await route.fulfill({ json: { ...openSession, lifecycle: "archived" } });
      return;
    }
    if (path === "/api/sessions/session-open/restore" && method === "POST") {
      counts.restore += 1;
      await route.fulfill({ json: openSession });
      return;
    }
    if (path === "/api/workspace/navigation") {
      await route.fulfill({ json: { revision: "revision-1", changed: true, projects: [] } });
      return;
    }
    if (path === "/api/projects") {
      await route.fulfill({ json: { projects: [] } });
      return;
    }
    await route.fulfill({ json: {} });
  });
  return { counts, releaseArchive: () => releaseArchive() };
}

async function tabUntilFocused(locator: Locator, maxTabs = 32) {
  for (let index = 0; index <= maxTabs; index += 1) {
    if (await locator.evaluate((element) => element === document.activeElement)) return index;
    await locator.page().keyboard.press("Tab");
  }
  throw new Error("target did not receive keyboard focus");
}

test("keyboard-only archive undo preserves focus and mutation cardinality", async ({ page }) => {
  const evidence = await routeSessions(page);
  await page.goto("/sessions");

  const archive = page.getByRole("button", { name: /archive keyboard baseline session/i });
  await expect(archive).toBeVisible();
  await tabUntilFocused(archive);
  await page.keyboard.press("Enter");

  const undo = page.getByRole("button", { name: /undo archive/i });
  await expect(undo).toBeFocused();
  await expect.poll(() => evidence.counts.archive).toBe(1);

  await page.keyboard.press("Enter");
  await expect(archive).toBeFocused();
  await expect.poll(() => evidence.counts.restore).toBe(1);
  expect(evidence.counts.archive).toBe(1);
});

test("keyboard-only archive failure rolls back in place and retries", async ({ page }) => {
  const evidence = await routeSessions(page, "failure");
  await page.goto("/sessions");

  const archive = page.getByRole("button", { name: /archive keyboard baseline session/i });
  await expect(archive).toBeVisible();
  await tabUntilFocused(archive);
  await page.keyboard.press("Enter");

  const retry = page.getByRole("button", { name: /retry archive/i });
  await expect(retry).toBeFocused();
  await expect(page.getByRole("alert")).toContainText("stayed open");

  await page.keyboard.press("Enter");
  await expect(page.getByRole("button", { name: /undo archive/i })).toBeFocused();
  await expect.poll(() => evidence.counts.archive).toBe(2);
});

test("lifecycle conflict is shown as already archived without an error dead end", async ({ page }) => {
  const evidence = await routeSessions(page, "conflict");
  await page.goto("/sessions");

  const archive = page.getByRole("button", { name: /archive keyboard baseline session/i });
  await expect(archive).toBeVisible();
  await tabUntilFocused(archive);
  await page.keyboard.press("Enter");

  await expect(page.getByRole("button", { name: /undo archive/i })).toBeFocused();
  await expect(page.getByRole("status")).toContainText("Already archived");
  await expect(page.getByRole("alert")).toHaveCount(0);
  await expect.poll(() => evidence.counts.archive).toBe(1);
});

test("undo requested during a pending archive is serialized", async ({ page }) => {
  const evidence = await routeSessions(page, "delay");
  await page.goto("/sessions");

  const archive = page.getByRole("button", { name: /archive keyboard baseline session/i });
  await expect(archive).toBeVisible();
  await tabUntilFocused(archive);
  await page.keyboard.press("Enter");
  await page.keyboard.press("Enter");

  expect(evidence.counts.archive).toBe(1);
  expect(evidence.counts.restore).toBe(0);
  evidence.releaseArchive();
  await expect.poll(() => evidence.counts.restore).toBe(1);
  expect(evidence.counts.archive).toBe(1);
  await expect(archive).toBeFocused();
});


test("archive keeps the row and scroll position stable", async ({ page }) => {
  const fillers = Array.from({ length: 30 }, (_, index) => ({
    ...openSession,
    id: `filler-${index}`,
    title: `Filler session ${index}`,
  }));
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    if (path === "/api/sessions" && route.request().method() === "GET") {
      await route.fulfill({ json: { sessions: [...fillers, openSession] } });
      return;
    }
    if (path === "/api/sessions/session-open/archive") {
      await route.fulfill({ json: { ...openSession, lifecycle: "archived" } });
      return;
    }
    if (path === "/api/workspace/navigation") {
      await route.fulfill({ json: { revision: "revision-1", changed: true, projects: [] } });
      return;
    }
    await route.fulfill({ json: {} });
  });
  await page.goto("/sessions");

  const archive = page.getByRole("button", { name: /archive keyboard baseline session/i });
  await archive.scrollIntoViewIfNeeded();
  const scrollBefore = await page.evaluate(() => document.getElementById("main-content")?.scrollTop ?? 0);
  expect(scrollBefore).toBeGreaterThan(0);
  await archive.click();

  await expect(page.getByRole("button", { name: /undo archive/i })).toBeVisible();
  expect(await page.evaluate(() => document.getElementById("main-content")?.scrollTop ?? 0)).toBe(scrollBefore);
  await expect(page.getByRole("link", { name: /open keyboard baseline session/i })).toBeVisible();
});

test("Chinese lifecycle undo copy renders localized controls", async ({ page }) => {
  await routeSessions(page);
  await page.goto("/sessions");
  await page.getByLabel("Language").selectOption("zh-CN");

  const archive = page.getByRole("button", { name: /归档 Keyboard baseline session/i });
  await expect(archive).toBeVisible();
  await archive.click();
  await expect(page.getByRole("button", { name: "撤销归档" })).toBeFocused();
  await expect(page.getByRole("status")).toContainText("已归档");
});
