import { useState } from "react";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";
import { afterEach, expect, it, vi } from "vitest";
import { WorkspaceCommandPalette } from "./WorkspaceCommandPalette";

afterEach(() => {
  vi.unstubAllGlobals();
  vi.restoreAllMocks();
});

function LocationEcho() {
  const location = useLocation();
  return <output data-testid="location">{location.pathname}{location.search}{location.hash}</output>;
}

function Harness({ initialEntry }: { initialEntry: string }) {
  const [open, setOpen] = useState(false);
  return (
    <MemoryRouter initialEntries={[initialEntry]}>
      <button type="button" onClick={() => setOpen(true)}>open palette</button>
      <WorkspaceCommandPalette open={open} onOpenChange={setOpen} />
      <LocationEcho />
    </MemoryRouter>
  );
}

it("opens with Ctrl+K, filters commands, and navigates to the context command", async () => {
  const user = userEvent.setup();
  render(<Harness initialEntry="/projects/project-1/tasks" />);

  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  fireEvent.keyDown(window, { key: "k", ctrlKey: true });
  const input = await screen.findByRole("combobox", { name: /command palette/i });
  expect(input).toHaveFocus();
  expect(screen.getByText("Edit Scope")).toBeInTheDocument();

  await user.type(input, "scope");
  expect(screen.getByText("Edit Scope")).toBeInTheDocument();
  expect(screen.queryByText("Runtime profiles")).not.toBeInTheDocument();
  await user.keyboard("{Enter}");

  await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/projects/project-1/scope"));
  expect(screen.queryByRole("combobox", { name: /command palette/i })).not.toBeInTheDocument();
});

it("shows session-context commands without project commands", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  render(<Harness initialEntry="/sessions/session-1" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Show timeline")).toBeInTheDocument();
  expect(screen.getByText("Open archived Sessions")).toBeInTheDocument();
  expect(screen.queryByText("Edit Scope")).not.toBeInTheDocument();

  await user.click(screen.getByText("Show timeline"));
  await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/sessions/session-1?view=timeline"));
});

it("shows capability-aware challenge and blackboard commands", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/projects/project-1/tasks/task-1") return Response.json({ challenge_history_available: true });
    if (url === "/api/sessions/session-1") {
      return Response.json({ blackboard_protocol: "fgs", run_controls: { blackboard_mode: "read_write" } });
    }
    return Response.json({});
  }));
  Element.prototype.scrollIntoView = vi.fn();

  const taskView = render(<Harness initialEntry="/projects/project-1/tasks/task-1" />);
  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Open Challenge history")).toBeInTheDocument();
  await user.click(screen.getByText("Open Challenge history"));
  await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/projects/project-1/tasks/task-1/challenges"));
  taskView.unmount();

  render(<Harness initialEntry="/sessions/session-1" />);
  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Show Blackboard")).toBeInTheDocument();
  await user.click(screen.getByText("Show Blackboard"));
  await waitFor(() => expect(screen.getByTestId("location")).toHaveTextContent("/sessions/session-1?view=blackboard"));
});

it("filters project result commands by project kind", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    if (String(input) === "/api/projects/project-1") return Response.json({ kind: "ctf_challenge" });
    return Response.json({});
  }));
  Element.prototype.scrollIntoView = vi.fn();
  render(<Harness initialEntry="/projects/project-1/tasks" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Solution")).toBeInTheDocument();
  expect(screen.getByText("Evidence")).toBeInTheDocument();
  expect(screen.queryByText("Findings")).not.toBeInTheDocument();
  expect(screen.queryByText("Report")).not.toBeInTheDocument();
});

it("restores the invoking control focus on Escape", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  render(<Harness initialEntry="/projects/project-1/tasks" />);

  const openButton = screen.getByRole("button", { name: "open palette" });
  await user.click(openButton);
  expect(await screen.findByRole("combobox", { name: /command palette/i })).toHaveFocus();
  await user.keyboard("{Escape}");

  await waitFor(() => expect(openButton).toHaveFocus());
});

it("shows status-filtered task mutation commands and dispatches the selected command", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/projects/project-1/tasks/task-1") return Response.json({ status: "running", challenge_history_available: false });
    if (url === "/api/projects/project-1") return Response.json({ kind: "pentest" });
    return Response.json({});
  }));
  const events: CustomEvent[] = [];
  const listener = (event: Event) => events.push(event as CustomEvent);
  window.addEventListener("cyberpenda:runtime-owner-command", listener);
  render(<Harness initialEntry="/projects/project-1/tasks/task-1" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  const stop = await screen.findByText("Stop task");
  expect(screen.queryByText("Resume task")).not.toBeInTheDocument();
  await user.click(stop);

  expect(events).toHaveLength(1);
  expect(events[0].detail).toEqual({ action: "stop", ownerKind: "task", ownerId: "task-1" });
  window.removeEventListener("cyberpenda:runtime-owner-command", listener);
});

it("does not restore invoking control focus after a mutation command", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/projects/project-1/tasks/task-1") return Response.json({ status: "stopped", challenge_history_available: false });
    if (url === "/api/projects/project-1") return Response.json({ kind: "pentest" });
    return Response.json({});
  }));
  render(<Harness initialEntry="/projects/project-1/tasks/task-1" />);

  const openButton = screen.getByRole("button", { name: "open palette" });
  await user.click(openButton);
  await user.click(await screen.findByText("Resume task"));

  await waitFor(() => expect(openButton).not.toHaveFocus());
});

it("shows Resume task only for an inactive task", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/projects/project-1/tasks/task-1") return Response.json({ status: "stopped", challenge_history_available: false });
    if (url === "/api/projects/project-1") return Response.json({ kind: "pentest" });
    return Response.json({});
  }));
  render(<Harness initialEntry="/projects/project-1/tasks/task-1" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Resume task")).toBeInTheDocument();
  expect(screen.queryByText("Stop task")).not.toBeInTheDocument();
});

it("shows lifecycle-filtered session mutation commands without a bare session resume", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/sessions/session-1") {
      return Response.json({
        lifecycle: "open",
        blackboard_protocol: "legacy",
        latest_continuation: { status: "stopped" },
      });
    }
    return Response.json({});
  }));
  const events: CustomEvent[] = [];
  const listener = (event: Event) => events.push(event as CustomEvent);
  window.addEventListener("cyberpenda:runtime-owner-command", listener);
  render(<Harness initialEntry="/sessions/session-1" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  const archive = await screen.findByText("Archive session");
  expect(screen.queryByText("Restore session")).not.toBeInTheDocument();
  expect(screen.queryByText("Resume session")).not.toBeInTheDocument();
  await user.click(archive);

  expect(events).toHaveLength(1);
  expect(events[0].detail).toEqual({ action: "archive", ownerKind: "session", ownerId: "session-1" });
  window.removeEventListener("cyberpenda:runtime-owner-command", listener);
});

it("shows Restore session for an archived session", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    if (String(input) === "/api/sessions/session-1") return Response.json({ lifecycle: "archived", blackboard_protocol: "legacy" });
    return Response.json({});
  }));
  render(<Harness initialEntry="/sessions/session-1" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Restore session")).toBeInTheDocument();
  expect(screen.queryByText("Archive session")).not.toBeInTheDocument();
});

it("does not offer task mutations on the Challenge history subpage", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/projects/project-1/tasks/task-1") return Response.json({ status: "stopped", challenge_history_available: true });
    if (url === "/api/projects/project-1") return Response.json({ kind: "pentest" });
    return Response.json({});
  }));
  render(<Harness initialEntry="/projects/project-1/tasks/task-1/challenges" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Open Challenge history")).toBeInTheDocument();
  expect(screen.queryByText("Resume task")).not.toBeInTheDocument();
  expect(screen.queryByText("Stop task")).not.toBeInTheDocument();
});

it("does not offer session mutations on the Blackboard subpage", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    if (String(input) === "/api/sessions/session-1") {
      return Response.json({
        lifecycle: "open",
        blackboard_protocol: "fgs",
        run_controls: { blackboard_mode: "read_write" },
        latest_continuation: { status: "stopped" },
      });
    }
    return Response.json({});
  }));
  render(<Harness initialEntry="/sessions/session-1/blackboard" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Show Blackboard")).toBeInTheDocument();
  expect(screen.queryByText("Archive session")).not.toBeInTheDocument();
  expect(screen.queryByText("Stop session")).not.toBeInTheDocument();
});

it("keeps navigation as the empty-search default before mutation commands", async () => {
  const user = userEvent.setup();
  vi.stubGlobal("ResizeObserver", class { observe() {} unobserve() {} disconnect() {} });
  Element.prototype.scrollIntoView = vi.fn();
  vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
    const url = String(input);
    if (url === "/api/projects/project-1/tasks/task-1") return Response.json({ status: "stopped", challenge_history_available: false });
    if (url === "/api/projects/project-1") return Response.json({ kind: "pentest" });
    return Response.json({});
  }));
  render(<Harness initialEntry="/projects/project-1/tasks/task-1" />);

  await user.click(screen.getByRole("button", { name: "open palette" }));
  expect(await screen.findByText("Resume task")).toBeInTheDocument();
  const options = screen.getAllByRole("option");
  expect(options[0]).toHaveTextContent("Show conversation");
});
