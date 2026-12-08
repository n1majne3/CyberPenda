import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { expect, it, vi } from "vitest";
import { SessionDetailPage } from "./SessionDetailPage";

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

it("archives and undoes a Session detail inline with focus recovery", async () => {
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
    if (url === "/api/sessions/session-1/archive") {
      calls.push("archive");
      return json({ ...openSession, lifecycle: "archived" });
    }
    if (url === "/api/sessions/session-1/restore") {
      calls.push("restore");
      return json(openSession);
    }
    if (url === "/api/sessions/session-1/transcript") return json({ entries: [] });
    if (url === "/api/sessions/session-1/timeline") return json({ items: [] });
    if (url === "/api/sessions/session-1") return json(openSession);
    return json({});
  }));
  const user = userEvent.setup();
  render(<MemoryRouter initialEntries={["/sessions/session-1"]}><Routes>
    <Route path="/sessions/:sessionId" element={<SessionDetailPage />} />
  </Routes></MemoryRouter>);

  const moreActions = await screen.findByText("More actions");
  await user.click(moreActions);
  await user.click(screen.getByRole("button", { name: "Archive" }));

  const undo = await screen.findByRole("button", { name: /undo archive/i });
  expect(undo).toHaveFocus();
  expect(screen.getAllByRole("status")[0]).toHaveTextContent(/archived/i);

  await user.click(undo);
  await waitFor(() => expect(calls).toEqual(["archive", "restore"]));
  await waitFor(() => expect(screen.getByText("More actions")).toHaveFocus());
});

it("continues polling after restore becomes undoable", async () => {
  const archivedSession = {
    id: "session-1",
    title: "Investigate service",
    lifecycle: "archived",
    created_at: "2026-08-01T01:00:00Z",
    updated_at: "2026-08-01T01:00:00Z",
    last_activity_at: "2026-08-01T01:00:00Z",
  };
  let detailGets = 0;
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/sessions/session-1/restore") return json({ ...archivedSession, lifecycle: "open" });
    if (url === "/api/sessions/session-1/transcript") return json({ entries: [] });
    if (url === "/api/sessions/session-1/timeline") return json({ items: [] });
    if (url === "/api/sessions/session-1") {
      detailGets += 1;
      return json(archivedSession);
    }
    return json({});
  }));
  const user = userEvent.setup();
  render(<MemoryRouter initialEntries={["/sessions/session-1"]}><Routes>
    <Route path="/sessions/:sessionId" element={<SessionDetailPage />} />
  </Routes></MemoryRouter>);

  await user.click(await screen.findByText("More actions"));
  await user.click(screen.getByRole("button", { name: "Restore" }));
  expect(await screen.findByRole("button", { name: /undo restore/i })).toHaveFocus();

  const completedLoads = detailGets;
  await waitFor(() => expect(detailGets).toBeGreaterThan(completedLoads), { timeout: 4500 });
});
