import { expect, test } from "@playwright/test";

const session = {
  id: "session-open",
  title: "Keyboard baseline session",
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

test("session detail archive undo preserves focus and mutation cardinality", async ({ page }) => {
  const counts = { archive: 0, restore: 0 };
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();
    if (path === "/api/sessions/session-open/archive" && method === "POST") {
      counts.archive += 1;
      await route.fulfill({ json: { ...session, lifecycle: "archived" } });
    } else if (path === "/api/sessions/session-open/restore" && method === "POST") {
      counts.restore += 1;
      await route.fulfill({ json: session });
    } else if (path === "/api/sessions/session-open") {
      await route.fulfill({ json: session });
    } else if (path === "/api/sessions/session-open/timeline") {
      await route.fulfill({ json: { session_id: "session-open", items: [], cursor: 0, has_older: false } });
    } else if (path === "/api/sessions/session-open/transcript") {
      await route.fulfill({ json: { session_id: "session-open", entries: [], cursor: 0, has_older: false } });
    } else if (path === "/api/workspace/navigation") {
      await route.fulfill({ json: { revision: "revision-1", changed: true, projects: [] } });
    } else if (path === "/api/sessions") {
      await route.fulfill({ json: { sessions: [] } });
    } else if (path === "/api/runtime-profiles") {
      await route.fulfill({ json: { profiles: [] } });
    } else if (path === "/api/model-providers") {
      await route.fulfill({ json: { providers: [] } });
    } else if (path === "/api/runtime-plugins") {
      await route.fulfill({ json: { plugins: [] } });
    } else {
      await route.fulfill({ json: {} });
    }
  });

  await page.goto("/sessions/session-open");
  const moreActions = page.getByText("More actions");
  await expect(moreActions).toBeVisible();
  await moreActions.click();
  await page.getByRole("button", { name: "Archive" }).click();

  const undo = page.getByRole("button", { name: /undo archive/i });
  await expect(undo).toBeFocused();
  await expect.poll(() => counts.archive).toBe(1);
  expect(counts.restore).toBe(0);

  await page.keyboard.press("Enter");
  await expect.poll(() => counts.restore).toBe(1);
  expect(counts.archive).toBe(1);
  await expect(moreActions).toBeFocused();
});
