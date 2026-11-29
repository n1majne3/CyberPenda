import { cleanup, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { TrafficPage } from "./TrafficPage";
import { mockApi } from "@/test/mockApi";

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const project = {
  id: "project-1", name: "Acme External", description: "", kind: "pentest",
  blackboard_protocol: "fgs", scope: {}, defaults: {}, created_at: "", updated_at: "",
};
const exchange = {
  id: "exchange-1", project_id: "project-1", owner_kind: "task", task_id: "task-123456789", session_id: "",
  continuation_id: "continuation-1", actor_id: "runtime:pi", method: "POST", url: "https://example.com/login",
  scheme: "https", host: "example.com", port: 443, path: "/login", query: "",
  request_headers: { Authorization: ["[redacted]"] }, request_body: "{\"password\":\"[redacted]\"}",
  request_body_truncated: false, request_body_bytes: 28,
  response_status: 200, response_headers: { "Content-Type": ["application/json"] }, response_body: "{\"ok\":true}",
  response_body_truncated: false, response_body_bytes: 11,
  started_at: "2026-01-02T03:04:05Z", duration_ms: 42, asset_id: "", error: "",
  masked_fields: ["request_headers.authorization", "request_body"], masker: "default-local-redaction/v1",
  created_at: "2026-01-02T03:04:06Z",
};
const policy = { owner_kind: "project", owner_id: "project-1", enabled: true, defaulted: true, updated_by_kind: "", updated_by_actor_id: "", updated_at: "" };

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/projects/project-1/traffic"]}>
      <Routes><Route path="/projects/:projectId/traffic" element={<TrafficPage />} /></Routes>
    </MemoryRouter>,
  );
}

function mockTrafficPage() {
  return mockApi({
    "/api/projects/project-1/dashboard": { counts: {} },
    "/api/projects/project-1/traffic/policy": policy,
    "/api/projects/project-1/traffic/exchanges": { exchanges: [exchange] },
    "/api/projects/project-1": project,
  });
}

describe("TrafficPage", () => {
  it("shows masked exchange evidence in the list and detail", async () => {
    mockTrafficPage();
    renderPage();
    expect(await screen.findByRole("heading", { name: "Acme External" })).toBeInTheDocument();
    expect(screen.getByText("example.com/login")).toBeInTheDocument();
    expect(screen.getByText("Recording enabled")).toBeInTheDocument();
    expect(screen.getByText("Masked before storage: request_headers.authorization, request_body")).toBeInTheDocument();
    expect(screen.getAllByText(/\[redacted\]/).length).toBeGreaterThan(0);
    expect(screen.getByText("default-local-redaction/v1")).toBeInTheDocument();
  });

  it("toggles the Project recording policy", async () => {
    const user = userEvent.setup();
    const calls: Array<{ url: string; method: string; body: unknown }> = [];
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      calls.push({ url, method: init?.method ?? "GET", body: init?.body ? JSON.parse(String(init.body)) : undefined });
      let body: unknown = project;
      if (url.includes("/dashboard")) body = { counts: {} };
      else if (url.includes("/traffic/policy")) body = (init?.method === "PUT" ? { ...policy, enabled: false, defaulted: false } : policy);
      else if (url.includes("/traffic/exchanges")) body = { exchanges: [exchange] };
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    }));
    renderPage();
    await user.click(await screen.findByRole("button", { name: "Disable recording" }));
    expect(await screen.findByText("HTTP traffic recording is disabled.")).toBeInTheDocument();
    expect(calls.some((call) => call.method === "PUT" && call.url.includes("/traffic/policy") && (call.body as { enabled?: boolean }).enabled === false)).toBe(true);
  });

  it("deletes the selected exchange manually", async () => {
    const user = userEvent.setup();
    const calls: string[] = [];
    let deleted = false;
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      calls.push(`${init?.method ?? "GET"} ${url}`);
      if ((init?.method ?? "GET") === "DELETE") { deleted = true; return new Response(null, { status: 204 }); }
      let body: unknown = project;
      if (url.includes("/dashboard")) body = { counts: {} };
      else if (url.includes("/traffic/policy")) body = policy;
      else if (url.includes("/traffic/exchanges")) body = { exchanges: deleted ? [] : [exchange] };
      return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
    }));
    renderPage();
    await user.click(await screen.findByRole("button", { name: /delete/i }));
    expect(await screen.findByText("HTTP traffic exchange deleted.")).toBeInTheDocument();
    expect(calls.some((call) => call === "DELETE /api/projects/project-1/traffic/exchanges/exchange-1")).toBe(true);
  });
});
