import { expect, test, type Page } from "@playwright/test";

type JsonBody = Record<string, unknown>;

function json(route: { fulfill: (options: { status?: number; contentType?: string; body: string }) => Promise<void> }, body: unknown, status = 200) {
  return route.fulfill({ status, contentType: "application/json", body: JSON.stringify(body) });
}

const continuation = {
  id: "continuation-1",
  task_id: "task-1",
  session_id: "session-1",
  number: 1,
  runtime_profile_id: "profile-1",
  runtime_provider: "codex",
  runner: "host",
  native_session_id: "native-1",
  started_at: "2026-08-01T00:00:00Z",
  updated_at: "2026-08-01T00:01:00Z",
};

function ownerFixture(owner: "task" | "session", status: string): JsonBody {
  const base = {
    status,
    runner: "host",
    runtime_profile_id: "profile-1",
    run_controls: {},
    runtime_controls: {
      native_resume_available: true,
      resume_available: true,
      queue_steer_available: true,
      interrupt_steer_available: false,
      native_session_captured: true,
      same_runtime_provider_only: true,
      runtime_provider: "codex",
    },
    active_continuation: status === "running" ? { ...continuation, status } : undefined,
    latest_continuation: { ...continuation, status },
    created_at: "2026-08-01T00:00:00Z",
    updated_at: "2026-08-01T00:01:00Z",
  };
  if (owner === "task") {
    return { ...base, id: "task-1", project_id: "project-1", goal: "Focus mutation owner", scope_snapshot: {} };
  }
  return { ...base, id: "session-1", title: "Focus mutation session", lifecycle: "open", last_activity_at: "2026-08-01T00:01:00Z" };
}

async function installOwnerRoutes(page: Page, owner: "task" | "session", state: { status: string; failStop?: boolean; stopDelayMs?: number; ownerGetFailuresRemaining?: number; ownerGetFailuresAfterStop?: number }) {
  const ownerPath = owner === "task" ? "/api/projects/project-1/tasks/task-1" : "/api/sessions/session-1";
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();
    if (path === `${ownerPath}/stop` && method === "POST") {
      if (state.stopDelayMs) await new Promise((resolve) => setTimeout(resolve, state.stopDelayMs));
      if (state.failStop) await json(route, { error: "runtime stop unavailable" }, 503);
      else {
        state.status = "stopped";
        if (state.ownerGetFailuresAfterStop) state.ownerGetFailuresRemaining = state.ownerGetFailuresAfterStop;
        await json(route, {});
      }
    } else if (path === `${ownerPath}/resume` && method === "POST") {
      state.status = "running";
      await json(route, {});
    } else if (path === ownerPath) {
      if (state.ownerGetFailuresRemaining) {
        state.ownerGetFailuresRemaining -= 1;
        await json(route, { error: "refresh unavailable" }, 503);
      } else {
        await json(route, ownerFixture(owner, state.status));
      }
    } else if (path === `${ownerPath}/timeline`) {
      await json(route, owner === "task" ? { task_id: "task-1", items: [], cursor: 0, has_older: false } : { session_id: "session-1", items: [], cursor: 0, has_older: false });
    } else if (path === `${ownerPath}/transcript`) {
      await json(route, owner === "task" ? { task_id: "task-1", entries: [], cursor: 0, has_older: false } : { session_id: "session-1", entries: [], cursor: 0, has_older: false });
    } else if (path === "/api/projects/project-1/tasks/task-1/finish-readiness") {
      await json(route, { ready_to_finish: false, blockers: [] });
    } else if (path === "/api/projects/project-1") {
      await json(route, { id: "project-1", name: "Focus project", kind: "pentest", scope: {}, defaults: {}, created_at: "2026-08-01T00:00:00Z", updated_at: "2026-08-01T00:00:00Z" });
    } else if (path === "/api/runtime-profiles") {
      await json(route, { profiles: [{ id: "profile-1", name: "Codex", provider: "codex", fields: {} }] });
    } else if (path === "/api/model-providers") {
      await json(route, { providers: [] });
    } else if (path === "/api/runtime-plugins") {
      await json(route, { plugins: [] });
    } else if (path === "/api/workspace/navigation") {
      await json(route, { revision: "revision-1", changed: true, projects: [] });
    } else if (path === "/api/sessions") {
      await json(route, { sessions: [] });
    } else {
      await json(route, {});
    }
  });
}

async function openTask(page: Page, status: string) {
  const state = { status };
  await installOwnerRoutes(page, "task", state);
  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Focus mutation owner" })).toBeVisible();
  return state;
}

test("direct stop moves focus to Resume when a Task stops", async ({ page }) => {
  await openTask(page, "running");
  await page.getByRole("button", { name: "Stop task" }).focus();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop task?" })).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");

  await expect(page.getByRole("button", { name: "Resume", exact: true })).toBeFocused();
});

test("direct resume moves focus to the Task message composer", async ({ page }) => {
  await openTask(page, "stopped");
  await page.getByRole("button", { name: "Resume", exact: true }).focus();
  await page.keyboard.press("Enter");

  await expect(page.getByRole("textbox", { name: "Task message" })).toBeFocused();
});

test("command stop moves focus to Resume when a Task stops", async ({ page }) => {
  await openTask(page, "running");
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("stop");
  await expect(page.getByRole("option", { name: /Stop (task|session)/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop task?" })).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");

  await expect(page.getByRole("button", { name: "Resume", exact: true })).toBeFocused();
});

async function resumeFromPalette(page: Page) {
  const resume = page.getByRole("option", { name: "Resume task" });
  await expect(resume).toBeVisible();
  await page.getByRole("combobox", { name: "Command palette" }).fill("resume");
  await expect(resume).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Enter");
}

test("command resume moves focus to the Task message composer", async ({ page }) => {
  await openTask(page, "stopped");
  await page.keyboard.press("Control+k");
  await resumeFromPalette(page);

  await expect(page.getByRole("textbox", { name: "Task message" })).toBeFocused();
});

test("topbar command resume moves focus to the Task message composer", async ({ page }) => {
  await openTask(page, "stopped");
  await page.getByRole("button", { name: "Open command palette" }).click();
  await resumeFromPalette(page);

  await expect(page.getByRole("textbox", { name: "Task message" })).toBeFocused();
});

test("stopping a Session moves focus to the composer because resume needs a message", async ({ page }) => {
  const state = { status: "running" };
  await installOwnerRoutes(page, "session", state);
  await page.goto("/sessions/session-1");
  await expect(page.getByRole("heading", { name: "Focus mutation session" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("stop");
  await expect(page.getByRole("option", { name: /Stop (task|session)/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop session?" })).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");

  await expect(page.getByRole("textbox", { name: "Session message" })).toBeFocused();
});

test("does not steal intentional composer focus while a stop settles", async ({ page }) => {
  const state = { status: "running", stopDelayMs: 400 };
  await installOwnerRoutes(page, "task", state);
  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Focus mutation owner" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("stop");
  await expect(page.getByRole("option", { name: /Stop (task|session)/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop task?" })).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");

  const composer = page.getByRole("textbox", { name: "Task message" });
  await composer.click();
  await expect(page.getByRole("button", { name: "Resume", exact: true })).toBeVisible();
  await expect(composer).toBeFocused();
});

test("mutation refresh failure focuses the live-refresh retry action", async ({ page }) => {
  const state = { status: "running", ownerGetFailuresAfterStop: 2 };
  await installOwnerRoutes(page, "task", state);
  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Focus mutation owner" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("stop");
  await expect(page.getByRole("option", { name: /Stop (task|session)/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop task?" })).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");

  await expect(page.getByText("Live refresh failed: refresh unavailable")).toBeVisible();
  await expect(page.getByRole("button", { name: "Retry" })).toBeFocused();
});

test("command stop failure returns focus to the Stop control", async ({ page }) => {
  const state = { status: "running", failStop: true };
  await installOwnerRoutes(page, "task", state);
  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Focus mutation owner" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("stop");
  await expect(page.getByRole("option", { name: /Stop (task|session)/ })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop task?" })).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");

  await expect(page.getByRole("alert").filter({ hasText: "runtime stop unavailable" })).toBeVisible();
  await expect(page.getByRole("button", { name: "Stop task" })).toBeFocused();
});
