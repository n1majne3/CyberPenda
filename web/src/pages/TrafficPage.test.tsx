import { act, cleanup, fireEvent, render, screen } from "@testing-library/react";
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

function jsonResponse(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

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

  it("ignores stale loadMore rows after the filters change", async () => {
    const user = userEvent.setup();
    const initial = Array.from({ length: 200 }, (_, index) => ({
      ...exchange,
      id: `initial-${index}`,
      host: `initial-${index}.example`,
      created_at: `2026-01-02T03:04:${String(59 - (index % 50)).padStart(2, "0")}Z`,
    }));
    const filtered = { ...exchange, id: "filtered-row", host: "filtered.example" };
    const stale = { ...exchange, id: "stale-row", host: "stale.example" };
    let resolveOlder!: (response: Response) => void;
    const olderResponse = new Promise<Response>((resolve) => { resolveOlder = resolve; });
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL) => {
      const url = String(input);
      if (url.includes("/dashboard")) return jsonResponse({ counts: {} });
      if (url.includes("/traffic/policy")) return jsonResponse(policy);
      if (url.includes("/traffic/exchanges") && url.includes("before_created_at")) return olderResponse;
      if (url.includes("/traffic/exchanges") && url.includes("q=filtered")) return jsonResponse({ exchanges: [filtered] });
      if (url.includes("/traffic/exchanges")) return jsonResponse({ exchanges: initial });
      return jsonResponse(project);
    }));
    renderPage();
    await user.click(await screen.findByRole("button", { name: "Load older exchanges" }));
    fireEvent.change(screen.getByPlaceholderText("Search URL, host, method, task, or continuation"), { target: { value: "filtered" } });
    expect(await screen.findByText("filtered.example/login")).toBeInTheDocument();
    await act(async () => {
      resolveOlder(jsonResponse({ exchanges: [stale] }));
      await olderResponse;
    });
    expect(screen.queryByText("stale.example/login")).not.toBeInTheDocument();
  });

  it("refreshes the current filter after a delete finishes late", async () => {
    const user = userEvent.setup();
    const filteredRequests: string[] = [];
    let deleted = false;
    let resolveDelete!: (response: Response) => void;
    const deleteResponse = new Promise<Response>((resolve) => { resolveDelete = resolve; });
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if ((init?.method ?? "GET") === "DELETE") return deleteResponse;
      if (url.includes("/dashboard")) return jsonResponse({ counts: {} });
      if (url.includes("/traffic/policy")) return jsonResponse(policy);
      if (url.includes("/traffic/exchanges") && url.includes("q=filtered")) {
        filteredRequests.push(url);
        return jsonResponse({ exchanges: deleted ? [] : [exchange] });
      }
      if (url.includes("/traffic/exchanges")) return jsonResponse({ exchanges: deleted ? [] : [exchange] });
      return jsonResponse(project);
    }));
    renderPage();
    await user.click(await screen.findByRole("button", { name: /delete/i }));
    fireEvent.change(screen.getByPlaceholderText("Search URL, host, method, task, or continuation"), { target: { value: "filtered" } });
    expect(await screen.findByText("example.com/login")).toBeInTheDocument();
    await act(async () => {
      deleted = true;
      resolveDelete(new Response(null, { status: 204 }));
      await deleteResponse;
    });
    expect(await screen.findByText("No HTTP traffic recorded")).toBeInTheDocument();
    expect(screen.queryByText("example.com/login")).not.toBeInTheDocument();
    expect(filteredRequests.length).toBeGreaterThanOrEqual(2);
  });

  it("does not reload the old filter after a delete finishes late", async () => {
    const user = userEvent.setup();
    const listRequests: string[] = [];
    let resolveDelete!: (response: Response) => void;
    const deleteResponse = new Promise<Response>((resolve) => { resolveDelete = resolve; });
    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if ((init?.method ?? "GET") === "DELETE") return deleteResponse;
      if (url.includes("/dashboard")) return jsonResponse({ counts: {} });
      if (url.includes("/traffic/policy")) return jsonResponse(policy);
      if (url.includes("/traffic/exchanges")) {
        listRequests.push(url);
        return jsonResponse({ exchanges: url.includes("q=filtered") ? [] : [exchange] });
      }
      return jsonResponse(project);
    }));
    renderPage();
    await user.click(await screen.findByRole("button", { name: /delete/i }));
    fireEvent.change(screen.getByPlaceholderText("Search URL, host, method, task, or continuation"), { target: { value: "filtered" } });
    expect(await screen.findByText("No HTTP traffic recorded")).toBeInTheDocument();
    const filteredRequestIndex = listRequests.findIndex((url) => url.includes("q=filtered"));
    await act(async () => {
      resolveDelete(new Response(null, { status: 204 }));
      await deleteResponse;
    });
    await act(async () => { await Promise.resolve(); });
    const laterRequests = listRequests.slice(filteredRequestIndex + 1);
    expect(laterRequests.every((url) => url.includes("q=filtered"))).toBe(true);
    expect(screen.queryByText("example.com/login")).not.toBeInTheDocument();
  });
});
