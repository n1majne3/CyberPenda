import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { SessionHomePage } from "./SessionHomePage";

function renderPage(initialEntries = ["/sessions"], view: "open" | "archived" = "open") {
  return render(
    <MemoryRouter initialEntries={initialEntries}>
      <SessionHomePage view={view} />
    </MemoryRouter>,
  );
}

function json(body: unknown) {
  return new Response(JSON.stringify(body), {
    status: 200,
    headers: { "Content-Type": "application/json" },
  });
}

describe("SessionHomePage lifecycle undo", () => {
  it("keeps archive focus in the row and undoes the archive inline", async () => {
    const openSession = {
      id: "session-open",
      title: "Investigate a host",
      lifecycle: "open",
      created_at: "2026-08-01T01:00:00Z",
      updated_at: "2026-08-01T01:00:00Z",
      last_activity_at: "2026-08-01T01:00:00Z",
    };
    let archiveCalls = 0;
    let restoreCalls = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "/api/sessions" || url === "/api/sessions?lifecycle=open") return json({ sessions: [openSession] });
      if (url.includes("/api/sessions/session-open/archive")) {
        archiveCalls += 1;
        return json({ ...openSession, lifecycle: "archived" });
      }
      if (url.includes("/api/sessions/session-open/restore")) {
        restoreCalls += 1;
        return json(openSession);
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions"]);

    const archive = await screen.findByRole("button", { name: /archive investigate a host/i });
    await user.click(archive);

    const undo = await screen.findByRole("button", { name: /undo archive/i });
    expect(undo).toHaveFocus();
    await waitFor(() => expect(archiveCalls).toBe(1));

    await user.click(undo);
    await waitFor(() => expect(restoreCalls).toBe(1));
    expect(await screen.findByRole("button", { name: /archive investigate a host/i })).toHaveFocus();
  });


  it("rolls back a failed archive in place and keeps retry focus", async () => {
    const openSession = {
      id: "session-open",
      title: "Investigate a host",
      lifecycle: "open",
      created_at: "2026-08-01T01:00:00Z",
      updated_at: "2026-08-01T01:00:00Z",
      last_activity_at: "2026-08-01T01:00:00Z",
    };
    let archiveCalls = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "/api/sessions" || url === "/api/sessions?lifecycle=open") return json({ sessions: [openSession] });
      if (url.includes("/api/sessions/session-open/archive")) {
        archiveCalls += 1;
        if (archiveCalls === 1) return new Response("archive failed", { status: 500 });
        return json({ ...openSession, lifecycle: "archived" });
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions"]);

    await user.click(await screen.findByRole("button", { name: /archive investigate a host/i }));
    const retry = await screen.findByRole("button", { name: /retry archive/i });
    expect(retry).toHaveFocus();
    expect(screen.getByRole("alert")).toHaveTextContent(/stayed open/i);

    await user.click(retry);
    await waitFor(() => expect(archiveCalls).toBe(2));
    expect(await screen.findByRole("button", { name: /undo archive/i })).toBeInTheDocument();
  });




  it("rolls back a failed undo and retries it in place", async () => {
    const openSession = {
      id: "session-open",
      title: "Investigate a host",
      lifecycle: "open",
      created_at: "2026-08-01T01:00:00Z",
      updated_at: "2026-08-01T01:00:00Z",
      last_activity_at: "2026-08-01T01:00:00Z",
    };
    let restoreCalls = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "/api/sessions" || url === "/api/sessions?lifecycle=open") return json({ sessions: [openSession] });
      if (url.includes("/api/sessions/session-open/archive")) return json({ ...openSession, lifecycle: "archived" });
      if (url.includes("/api/sessions/session-open/restore")) {
        restoreCalls += 1;
        if (restoreCalls === 1) return new Response(JSON.stringify({ error: "restore unavailable" }), { status: 500, headers: { "Content-Type": "application/json" } });
        return json(openSession);
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions"]);

    await user.click(await screen.findByRole("button", { name: /archive investigate a host/i }));
    await user.click(await screen.findByRole("button", { name: /undo archive/i }));
    const retry = await screen.findByRole("button", { name: /retry undo/i });
    expect(retry).toHaveFocus();
    expect(screen.getByRole("alert")).toHaveTextContent(/remains archived/i);

    await user.click(retry);
    await waitFor(() => expect(restoreCalls).toBe(2));
    expect(await screen.findByRole("button", { name: /archive investigate a host/i })).toHaveFocus();
  });


  it("treats a lifecycle conflict as already in the target state", async () => {
    const openSession = {
      id: "session-open",
      title: "Investigate a host",
      lifecycle: "open",
      created_at: "2026-08-01T01:00:00Z",
      updated_at: "2026-08-01T01:00:00Z",
      last_activity_at: "2026-08-01T01:00:00Z",
    };
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "/api/sessions" || url === "/api/sessions?lifecycle=open") return json({ sessions: [openSession] });
      if (url.includes("/api/sessions/session-open/archive")) {
        return new Response(JSON.stringify({ error: "session is already archived" }), { status: 409, headers: { "Content-Type": "application/json" } });
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions"]);

    await user.click(await screen.findByRole("button", { name: /archive investigate a host/i }));
    expect(await screen.findByRole("button", { name: /undo archive/i })).toBeInTheDocument();
    expect(screen.getByRole("status")).toHaveTextContent(/already archived/i);
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });


  it("treats a runtime stop conflict as an archive failure", async () => {
    const openSession = {
      id: "session-open",
      title: "Investigate a host",
      lifecycle: "open",
      created_at: "2026-08-01T01:00:00Z",
      updated_at: "2026-08-01T01:00:00Z",
      last_activity_at: "2026-08-01T01:00:00Z",
    };
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "/api/sessions" || url === "/api/sessions?lifecycle=open") return json({ sessions: [openSession] });
      if (url.includes("/api/sessions/session-open/archive")) {
        return new Response(JSON.stringify({ error: "runtime failed to stop" }), { status: 409, headers: { "Content-Type": "application/json" } });
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions"]);

    await user.click(await screen.findByRole("button", { name: /archive investigate a host/i }));
    const retry = await screen.findByRole("button", { name: /retry archive/i });
    expect(retry).toHaveFocus();
    expect(screen.getByRole("alert")).toHaveTextContent(/archive failed/i);
    expect(screen.queryByRole("button", { name: /undo archive/i })).not.toBeInTheDocument();
  });


  it("serializes undo requested while archive is still pending", async () => {
    const openSession = {
      id: "session-open",
      title: "Investigate a host",
      lifecycle: "open",
      created_at: "2026-08-01T01:00:00Z",
      updated_at: "2026-08-01T01:00:00Z",
      last_activity_at: "2026-08-01T01:00:00Z",
    };
    let archiveCalls = 0;
    let restoreCalls = 0;
    let finishArchive!: () => void;
    const archiveGate = new Promise<void>((resolve) => { finishArchive = resolve; });
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "/api/sessions" || url === "/api/sessions?lifecycle=open") return json({ sessions: [openSession] });
      if (url.includes("/api/sessions/session-open/archive")) {
        archiveCalls += 1;
        await archiveGate;
        return json({ ...openSession, lifecycle: "archived" });
      }
      if (url.includes("/api/sessions/session-open/restore")) {
        restoreCalls += 1;
        return json(openSession);
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions"]);

    await user.click(await screen.findByRole("button", { name: /archive investigate a host/i }));
    await user.click(await screen.findByRole("button", { name: /undo archive/i }));
    expect(archiveCalls).toBe(1);
    expect(restoreCalls).toBe(0);

    finishArchive();
    await waitFor(() => expect(restoreCalls).toBe(1));
    expect(archiveCalls).toBe(1);
    expect(await screen.findByRole("button", { name: /archive investigate a host/i })).toHaveFocus();
  });


  it("dismisses a completed archive notice without restoring the Session", async () => {
    const openSession = {
      id: "session-open",
      title: "Investigate a host",
      lifecycle: "open",
      created_at: "2026-08-01T01:00:00Z",
      updated_at: "2026-08-01T01:00:00Z",
      last_activity_at: "2026-08-01T01:00:00Z",
    };
    let restoreCalls = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url === "/api/sessions" || url === "/api/sessions?lifecycle=open") return json({ sessions: [openSession] });
      if (url.includes("/api/sessions/session-open/archive")) return json({ ...openSession, lifecycle: "archived" });
      if (url.includes("/api/sessions/session-open/restore")) {
        restoreCalls += 1;
        return json(openSession);
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions"]);

    await user.click(await screen.findByRole("button", { name: /archive investigate a host/i }));
    await user.click(await screen.findByRole("button", { name: /dismiss/i }));
    expect(screen.queryByRole("link", { name: /open investigate a host session/i })).not.toBeInTheDocument();
    expect(screen.getByText("No open sessions")).toBeInTheDocument();
    expect(restoreCalls).toBe(0);
    expect(screen.getByRole("link", { name: /archived sessions/i })).toHaveFocus();
  });


  it("restores an archived Session with inline undo", async () => {
    const archivedSession = {
      id: "session-archived",
      title: "Archived notes",
      lifecycle: "archived",
      created_at: "2026-08-01T02:00:00Z",
      updated_at: "2026-08-01T02:00:00Z",
      last_activity_at: "2026-08-01T02:00:00Z",
    };
    let restoreCalls = 0;
    let archiveCalls = 0;
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const url = typeof input === "string" ? input : input.toString();
      if (url.includes("/api/sessions?lifecycle=archived")) return json({ sessions: [archivedSession] });
      if (url.includes("/api/sessions/session-archived/restore")) {
        restoreCalls += 1;
        return json({ ...archivedSession, lifecycle: "open" });
      }
      if (url.includes("/api/sessions/session-archived/archive")) {
        archiveCalls += 1;
        return json(archivedSession);
      }
      return json({});
    });
    vi.stubGlobal("fetch", fetchMock);
    const user = userEvent.setup();
    renderPage(["/sessions/archived"], "archived");

    await user.click(await screen.findByRole("button", { name: /restore archived notes/i }));
    const undo = await screen.findByRole("button", { name: /undo restore/i });
    expect(undo).toHaveFocus();
    await waitFor(() => expect(restoreCalls).toBe(1));

    await user.click(undo);
    await waitFor(() => expect(archiveCalls).toBe(1));
    expect(await screen.findByRole("button", { name: /restore archived notes/i })).toHaveFocus();
  });

});
