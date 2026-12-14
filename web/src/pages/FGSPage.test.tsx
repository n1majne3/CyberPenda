import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, it, vi } from "vitest";
import { FGSBoard } from "./FGSPage";

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

it("shows accepted Goal, Step, and Fact relationships and node history", async () => {
  vi.stubGlobal("fetch", vi.fn(async (input: string) => new Response(JSON.stringify(
    input.endsWith("/history") ? [{ key: "goal:check", type: "goal", version: 1, title: "Check access", state: "open" }] : {
      revision: 2,
      nodes: [
        { key: "goal:check", type: "goal", version: 1, title: "Check access", state: "open", success_criteria: "Access result is known" },
        { key: "step:read", type: "step", version: 1, action: "Read health", state: "done" },
        { key: "fact:ok", type: "fact", version: 1, summary: "Health is ok" },
      ], edges: [{ from: "step:read", to: "goal:check", relation: "toward" }, { from: "step:read", to: "fact:ok", relation: "produces" }],
    }), { status: 200, headers: { "Content-Type": "application/json" } })));
  render(<FGSBoard scope="sessions" id="session-1" />);
  expect(await screen.findByText("Health is ok")).toBeInTheDocument();
  expect(screen.getByText(/Accepted revision 2/)).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: /Check access/ }));
  expect(screen.getByText("Access result is known")).toBeInTheDocument();
  await userEvent.click(screen.getByRole("button", { name: "History" }));
  expect(await screen.findByText("Version 1")).toBeInTheDocument();
});

it("displays Fact provenance, observation scope, and Step handoff details", async () => {
  vi.stubGlobal("fetch", vi.fn(async (input: string) => new Response(JSON.stringify(
    input.endsWith("/status") ? { action_required: 0, receipts: [] } : {
      revision: 3,
      nodes: [
        { key: "goal:auth", type: "goal", version: 1, title: "Test auth bypass", state: "open", success_criteria: "Auth boundary verified" },
        {
          key: "step:probe",
          type: "step",
          version: 1,
          action: "Probe admin endpoint",
          state: "open",
          executor: "worker-api",
          handoff: {
            target: "https://acme.test/api/admin",
            scope: "GET/POST with low-priv token",
            do_not_repeat: ["port scan", "TLS fingerprint"],
            expected_output: "HTTP status and JSON error body",
          },
        },
        {
          key: "fact:denied",
          type: "fact",
          version: 1,
          summary: "Anonymous GET /api/admin returned 403",
          source: "tool_output",
          outcome: "negative",
          observation_scope: {
            target: "https://acme.test",
            path: "/api/admin",
            method: "GET",
            actor: "anonymous",
            status: "403",
            untested: ["POST method", "low-priv user token"],
          },
        },
      ],
      edges: [
        { from: "step:probe", to: "goal:auth", relation: "toward" },
        { from: "step:probe", to: "fact:denied", relation: "produces" },
      ],
    }), { status: 200, headers: { "Content-Type": "application/json" } })));

  render(<FGSBoard scope="projects" id="project-1" />);
  expect(await screen.findByText("Anonymous GET /api/admin returned 403")).toBeInTheDocument();
  expect(screen.getByText("negative")).toBeInTheDocument();
  expect(screen.getByText("tool output")).toBeInTheDocument();
  expect(screen.getByText("worker-api")).toBeInTheDocument();

  await userEvent.click(screen.getByRole("button", { name: /Anonymous GET \/api\/admin returned 403/ }));
  expect(screen.getByText("Observation scope")).toBeInTheDocument();
  expect(screen.getByText("https://acme.test")).toBeInTheDocument();
  expect(screen.getByText("/api/admin")).toBeInTheDocument();
  expect(screen.getByText("GET")).toBeInTheDocument();
  expect(screen.getByText("anonymous")).toBeInTheDocument();
  expect(screen.getByText("403")).toBeInTheDocument();
  expect(screen.getByText("POST method")).toBeInTheDocument();
  expect(screen.getByText("low-priv user token")).toBeInTheDocument();

  await userEvent.click(screen.getByRole("button", { name: /Probe admin endpoint/ }));
  expect(screen.getByText("Handoff")).toBeInTheDocument();
  expect(screen.getByText("https://acme.test/api/admin")).toBeInTheDocument();
  expect(screen.getByText("GET/POST with low-priv token")).toBeInTheDocument();
  expect(screen.getByText("HTTP status and JSON error body")).toBeInTheDocument();
  expect(screen.getByText("port scan")).toBeInTheDocument();
  expect(screen.getByText("TLS fingerprint")).toBeInTheDocument();
});
