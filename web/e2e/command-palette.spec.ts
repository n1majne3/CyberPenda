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
  status: "running",
  native_session_id: "native-1",
  started_at: "2026-08-01T00:00:00Z",
  updated_at: "2026-08-01T00:01:00Z",
};

function taskFixture(status: string): JsonBody {
  return {
    id: "task-1",
    project_id: "project-1",
    goal: "Inspect command mutations",
    status,
    runner: "host",
    runtime_profile_id: "profile-1",
    run_controls: {},
    scope_snapshot: {},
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
}

function sessionFixture(status: string, lifecycle = "open"): JsonBody {
  return {
    id: "session-1",
    title: "Command mutation session",
    lifecycle,
    run_controls: {},
    runtime_controls: {
      native_resume_available: true,
      native_steer_available: false,
      queue_steer_available: true,
      interrupt_steer_available: false,
      native_session_captured: true,
      runtime_provider: "codex",
    },
    active_continuation: status === "running" ? { ...continuation, status } : undefined,
    latest_continuation: { ...continuation, status },
    created_at: "2026-08-01T00:00:00Z",
    updated_at: "2026-08-01T00:01:00Z",
    last_activity_at: "2026-08-01T00:01:00Z",
  };
}

async function installDetailRoutes(page: import("@playwright/test").Page, owner: "task" | "session", ownerBody: JsonBody, mutation?: { path: string; status?: number; body?: unknown; onPost?: () => void }) {
  const ownerPath = owner === "task" ? "/api/projects/project-1/tasks/task-1" : "/api/sessions/session-1";
  await page.route("**/api/**", async (route) => {
    const url = new URL(route.request().url());
    const path = url.pathname;
    const method = route.request().method();
    if (mutation && path === mutation.path && method === "POST") {
      mutation.onPost?.();
      await json(route, mutation.body ?? {}, mutation.status ?? 200);
    } else if (path === ownerPath) {
      await json(route, ownerBody);
    } else if (path === `${ownerPath}/timeline`) {
      await json(route, owner === "task" ? { task_id: "task-1", items: [], cursor: 0, has_older: false } : { session_id: "session-1", items: [], cursor: 0, has_older: false });
    } else if (path === `${ownerPath}/transcript`) {
      await json(route, owner === "task" ? { task_id: "task-1", entries: [], cursor: 0, has_older: false } : { session_id: "session-1", entries: [], cursor: 0, has_older: false });
    } else if (path === "/api/projects/project-1/tasks/task-1/finish-readiness") {
      await json(route, { ready_to_finish: false, blockers: [] });
    } else if (path === "/api/projects/project-1") {
      await json(route, { id: "project-1", name: "Command project", kind: "pentest", scope: {}, defaults: {}, created_at: "2026-08-01T00:00:00Z", updated_at: "2026-08-01T00:00:00Z" });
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

test("Archive session command mutates the current session and shows inline undo", async ({ page }) => {
  let archivePosts = 0;
  await installDetailRoutes(page, "session", sessionFixture("stopped"), {
    path: "/api/sessions/session-1/archive",
    onPost: () => { archivePosts += 1; },
  });

  await page.goto("/sessions/session-1");
  await expect(page.getByRole("heading", { name: "Command mutation session" })).toBeVisible();
  await page.keyboard.press("Control+k");
  const input = page.getByRole("combobox", { name: "Command palette" });
  await input.fill("archive");
  const command = page.getByRole("option", { name: "Archive session" });
  await expect(command).toBeVisible();
  await page.keyboard.press("Enter");

  await expect.poll(() => archivePosts).toBe(1);
  await expect(page.getByRole("button", { name: "Undo archive" })).toBeFocused();
});


test("Restore session command mutates an archived session and shows inline undo", async ({ page }) => {
  let restorePosts = 0;
  await installDetailRoutes(page, "session", sessionFixture("stopped", "archived"), {
    path: "/api/sessions/session-1/restore",
    onPost: () => { restorePosts += 1; },
  });

  await page.goto("/sessions/session-1");
  await expect(page.getByRole("heading", { name: "Command mutation session" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("restore");
  await expect(page.getByRole("option", { name: "Restore session" })).toBeVisible();
  await page.keyboard.press("Enter");

  await expect.poll(() => restorePosts).toBe(1);
  await expect(page.getByRole("button", { name: "Undo restore" })).toBeFocused();
});

test("Stop task command opens the existing consequence dialog before mutation", async ({ page }) => {
  let stopPosts = 0;
  await installDetailRoutes(page, "task", taskFixture("running"), {
    path: "/api/projects/project-1/tasks/task-1/stop",
    onPost: () => { stopPosts += 1; },
  });

  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Inspect command mutations" })).toBeVisible();
  await page.keyboard.press("Control+k");
  const input = page.getByRole("combobox", { name: "Command palette" });
  await input.fill("stop");
  await expect(page.getByRole("option", { name: "Stop task" })).toBeVisible();
  await page.keyboard.press("Enter");

  await expect(page.getByRole("alertdialog", { name: "Stop task?" })).toBeVisible();
  expect(stopPosts).toBe(0);
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await expect.poll(() => stopPosts).toBe(1);
});


test("Stop session command posts to the current session runtime", async ({ page }) => {
  let stopPosts = 0;
  await installDetailRoutes(page, "session", sessionFixture("running"), {
    path: "/api/sessions/session-1/stop",
    onPost: () => { stopPosts += 1; },
  });

  await page.goto("/sessions/session-1");
  await expect(page.getByRole("heading", { name: "Command mutation session" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("stop");
  await expect(page.getByRole("option", { name: "Stop session" })).toBeVisible();
  await page.keyboard.press("Enter");

  await expect(page.getByRole("alertdialog", { name: "Stop session?" })).toBeVisible();
  expect(stopPosts).toBe(0);
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");
  await expect.poll(() => stopPosts).toBe(1);
});

test("Resume task command is available only for an inactive task and posts one resume", async ({ page }) => {
  let resumePosts = 0;
  await installDetailRoutes(page, "task", taskFixture("stopped"), {
    path: "/api/projects/project-1/tasks/task-1/resume",
    onPost: () => { resumePosts += 1; },
  });

  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Inspect command mutations" })).toBeVisible();
  await page.keyboard.press("Control+k");
  const input = page.getByRole("combobox", { name: "Command palette" });
  await input.fill("resume");
  await expect(page.getByRole("option", { name: "Resume task" })).toBeVisible();
  await expect(page.getByRole("option", { name: "Stop task" })).toHaveCount(0);
  await page.keyboard.press("Enter");

  await expect.poll(() => resumePosts).toBe(1);
});

test("mutation command failure shows the short backend error in the detail surface", async ({ page }) => {
  let stopPosts = 0;
  await installDetailRoutes(page, "task", taskFixture("running"), {
    path: "/api/projects/project-1/tasks/task-1/stop",
    status: 503,
    body: { error: "runtime stop unavailable" },
    onPost: () => { stopPosts += 1; },
  });

  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Inspect command mutations" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await page.getByRole("combobox", { name: "Command palette" }).fill("stop");
  await expect(page.getByRole("option", { name: "Stop task" })).toBeVisible();
  await page.keyboard.press("Enter");
  await expect(page.getByRole("alertdialog", { name: "Stop task?" })).toBeVisible();
  await page.keyboard.press("Tab");
  await page.keyboard.press("Enter");

  await expect.poll(() => stopPosts).toBe(1);
  await expect(page.getByRole("alert").filter({ hasText: "runtime stop unavailable" })).toBeVisible();
});

test("empty command search navigates before it mutates an inactive task", async ({ page }) => {
  let resumePosts = 0;
  await installDetailRoutes(page, "task", taskFixture("stopped"), {
    path: "/api/projects/project-1/tasks/task-1/resume",
    onPost: () => { resumePosts += 1; },
  });

  await page.goto("/projects/project-1/tasks/task-1");
  await expect(page.getByRole("heading", { name: "Inspect command mutations" })).toBeVisible();
  await page.keyboard.press("Control+k");
  await expect(page.getByRole("option", { name: "Resume task" })).toBeVisible();
  await page.keyboard.press("Enter");

  await expect(page).toHaveURL(/\/projects\/project-1\/tasks\/task-1\?view=conversation$/);
  expect(resumePosts).toBe(0);
});

test("task mutation commands are not offered on Challenge history", async ({ page }) => {
  await installDetailRoutes(page, "task", { ...taskFixture("stopped"), challenge_history_available: true });

  await page.goto("/projects/project-1/tasks/task-1/challenges");
  await page.keyboard.press("Control+k");
  await expect(page.getByRole("option", { name: "Open Challenge history" })).toBeVisible();
  await expect(page.getByRole("option", { name: "Resume task" })).toHaveCount(0);
  await expect(page.getByRole("option", { name: "Stop task" })).toHaveCount(0);
});
