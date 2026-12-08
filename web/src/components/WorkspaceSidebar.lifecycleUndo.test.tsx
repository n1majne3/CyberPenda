import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { WorkspaceSidebar } from "./WorkspaceSidebar";

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

it("archives and undoes a sidebar Session inline with focus recovery", async () => {
  const openSession = {
    id: "session-1",
    title: "Investigate service",
    lifecycle: "open",
    created_at: "2026-08-01T01:00:00Z",
    updated_at: "2026-08-01T01:00:00Z",
    last_activity_at: "2026-08-01T01:00:00Z",
  };
  const calls: string[] = [];
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/workspace/navigation") return json({ projects: [] });
    if (url === "/api/sessions?limit=5") return json({ sessions: [openSession] });
    if (url === "/api/sessions/session-1/archive") {
      calls.push("archive");
      return json({ ...openSession, lifecycle: "archived" });
    }
    if (url === "/api/sessions/session-1/restore") {
      calls.push("restore");
      return json(openSession);
    }
    return json({});
  }));
  const user = userEvent.setup();
  render(<MemoryRouter initialEntries={["/sessions"]}><WorkspaceSidebar /></MemoryRouter>);

  await user.click(await screen.findByRole("button", { name: /more actions for investigate service/i }));
  await user.click(screen.getByRole("menuitem", { name: /archive/i }));

  const undo = await screen.findByRole("button", { name: /undo archive/i });
  expect(undo).toHaveFocus();
  expect(screen.getByRole("status")).toHaveTextContent(/archived/i);

  await user.click(undo);
  await waitFor(() => expect(calls).toEqual(["archive", "restore"]));
  await waitFor(() => expect(screen.getByRole("button", { name: /more actions for investigate service/i })).toHaveFocus());
});

it("keeps sidebar archive Undo available after automatic refresh", async () => {
  const openSession = {
    id: "session-1",
    title: "Investigate service",
    lifecycle: "open",
    active_continuation: { id: "continuation-1", number: 1, status: "running", runtime_provider: "codex", runner: "host" },
    created_at: "2026-08-01T01:00:00Z",
    updated_at: "2026-08-01T01:00:00Z",
    last_activity_at: "2026-08-01T01:00:00Z",
  };
  let archived = false;
  let listGets = 0;
  let resolveArchive: (() => void) | undefined;
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/workspace/navigation") return json({ projects: [] });
    if (url === "/api/sessions?limit=5") {
      listGets += 1;
      return json({ sessions: archived ? [] : [openSession] });
    }
    if (url === "/api/sessions/session-1/archive") {
      await new Promise<void>((resolve) => { resolveArchive = resolve; });
      archived = true;
      return json({ ...openSession, lifecycle: "archived" });
    }
    return json({});
  }));
  const user = userEvent.setup();
  render(<MemoryRouter initialEntries={["/sessions/session-1"]}><WorkspaceSidebar /></MemoryRouter>);

  await user.click(await screen.findByRole("button", { name: /more actions for investigate service/i }));
  await user.click(screen.getByRole("menuitem", { name: /archive/i }));
  const loadsAtArchive = listGets;
  await waitFor(() => expect(listGets).toBeGreaterThan(loadsAtArchive), { timeout: 3500 });
  resolveArchive?.();
  const undo = await screen.findByRole("button", { name: /undo archive/i });
  expect(undo).toHaveFocus();

  const loadsAtUndo = listGets;
  await waitFor(() => expect(listGets).toBeGreaterThan(loadsAtUndo), { timeout: 3500 });
  expect(screen.getByRole("button", { name: /undo archive/i })).toBeVisible();

  await user.click(screen.getByRole("button", { name: /dismiss/i }));
  await waitFor(() => expect(screen.queryByText("Investigate service")).not.toBeInTheDocument());
});

it("moves focus to the sessions outlet after dismissing an archived row", async () => {
  const openSession = {
    id: "session-1",
    title: "Investigate service",
    lifecycle: "open",
    created_at: "2026-08-01T01:00:00Z",
    updated_at: "2026-08-01T01:00:00Z",
    last_activity_at: "2026-08-01T01:00:00Z",
  };
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/workspace/navigation") return json({ projects: [] });
    if (url === "/api/sessions?limit=5") return json({ sessions: [openSession] });
    if (url === "/api/sessions/session-1/archive") return json({ ...openSession, lifecycle: "archived" });
    return json({});
  }));
  const user = userEvent.setup();
  render(<MemoryRouter initialEntries={["/sessions"]}><WorkspaceSidebar /></MemoryRouter>);

  await user.click(await screen.findByRole("button", { name: /more actions for investigate service/i }));
  await user.click(screen.getByRole("menuitem", { name: /archive/i }));
  await user.click(await screen.findByRole("button", { name: /dismiss/i }));

  await waitFor(() => expect(document.activeElement).toBe(screen.getByText(/recent sessions/i)));
  expect(screen.queryByRole("button", { name: /more actions for investigate service/i })).not.toBeInTheDocument();
});
