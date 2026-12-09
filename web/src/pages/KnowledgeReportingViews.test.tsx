import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";
import { mockApi } from "@/test/mockApi";
import { EvidencePage } from "./EvidencePage";
import { FindingsPage } from "./FindingsPage";
import { ReportPage } from "./ReportPage";
import { ScopeEditorPage } from "./ScopeEditorPage";
import { SolutionPage } from "./SolutionPage";

function renderRoute(path: string, element: React.ReactElement, routePath: string) {
  return render(
    <MemoryRouter initialEntries={[path]}>
      <Routes>
        <Route path={routePath} element={element} />
        {routePath.includes("blackboard") && (
          <>
            <Route path="/projects/:projectId/blackboard" element={element} />
            <Route path="/projects/:projectId/blackboard/*" element={element} />
          </>
        )}
      </Routes>
    </MemoryRouter>,
  );
}

const project = {
  id: "project-1",
  name: "Acme External",
  description: "External web assessment",
  kind: "pentest",
  scope: {
    domains: ["acme.test"],
    ips: ["203.0.113.5"],
    cidrs: [],
    urls: ["https://acme.test/admin"],
    ports: ["443"],
    excluded: ["mail.acme.test"],
    testing_limits: ["Business hours only"],
    notes: "Coordinate with ops.",
  },
  defaults: { runner: "sandbox" },
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
};

describe("knowledge and reporting views", () => {
  it("renders the Scope editor with Geist hierarchy and explicit safety states", async () => {
    mockApi({
      "/api/projects/project-1": project,
      "/api/projects/project-1/scope-expansions": { expansions: [] },
      "/api/runtime-profiles": { profiles: [] },
    });

    renderRoute("/projects/project-1/scope", <ScopeEditorPage />, "/projects/:projectId/scope");

    expect(await screen.findByRole("heading", { name: /^Scope$/i })).toHaveClass(
      "tracking-[-1px]",
    );
    expect(screen.getByText("Project defaults").closest("details")).toHaveClass(
      "rounded-lg",
      "border",
      "p-4",
    );
    expect(screen.getByText("Out-of-scope assets")).toBeInTheDocument();
    expect(screen.getByText("non-actionable")).toHaveClass("border-warning/25", "bg-warning/10");
    expect(screen.getByLabelText("Default runner").closest("div")?.parentElement).toHaveClass(
      "grid-cols-1",
      "sm:grid-cols-2",
    );
  });

  it("proposes and approves a Scope Expansion before it changes Project Scope", async () => {
    const pending = {
      id: "scope-expansion-1",
      project_id: "project-1",
      addition: { domains: ["api.acme.test"] },
      discovery_source: "Runtime discovery",
      reason: "A related API host responded",
      risk: "Low",
      status: "proposed",
      created_at: "2026-01-03T00:00:00Z",
    };
    let expansions: unknown[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.endsWith("/scope-expansions") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as { addition?: { domains?: string[] } };
        expect(body.addition?.domains).toEqual(["api.acme.test"]);
        expansions = [pending];
        return new Response(JSON.stringify(pending), { status: 201, headers: { "Content-Type": "application/json" } });
      }
      if (url.endsWith("/scope-expansions") && method === "GET") {
        return new Response(JSON.stringify({ expansions }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (url.includes("/scope-expansions/scope-expansion-1/approve") && method === "POST") {
        expansions = [{ ...pending, status: "approved" }];
        return new Response(JSON.stringify({ expansion: expansions[0], project: { ...project, scope: { ...project.scope, domains: ["acme.test", "api.acme.test"] } } }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (url.includes("/api/runtime-profiles")) {
        return new Response(JSON.stringify({ profiles: [] }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      return new Response(JSON.stringify(project), { status: 200, headers: { "Content-Type": "application/json" } });
    });
    vi.stubGlobal("fetch", fetchMock);
    renderRoute("/projects/project-1/scope", <ScopeEditorPage />, "/projects/:projectId/scope");

    await userEvent.selectOptions(await screen.findByLabelText("Expansion field"), "domains");
    await userEvent.type(screen.getByLabelText("Proposed addition"), "api.acme.test");
    await userEvent.type(screen.getByLabelText("Discovery source"), "Runtime discovery");
    await userEvent.type(screen.getByLabelText("Expansion reason"), "A related API host responded");
    await userEvent.type(screen.getByLabelText("Expansion risk"), "Low");
    await userEvent.click(screen.getByRole("button", { name: /Propose Scope Expansion/i }));

    const queue = await screen.findByRole("region", { name: /Scope Expansion proposals/i });
    expect(within(queue).getByText(/domains: api\.acme\.test/i)).toBeInTheDocument();
    expect((screen.getByLabelText("Domains") as HTMLTextAreaElement).value).not.toContain("api.acme.test");
    await userEvent.click(within(queue).getByRole("button", { name: /Approve/i }));
    await waitFor(() => expect((screen.getByLabelText("Domains") as HTMLTextAreaElement).value).toContain("api.acme.test"));
  });

  it("renders standalone Findings with detail and export controls", async () => {
    mockApi({
      "/api/projects/project-1/findings": { findings: [{
        id: "finding-1", project_id: "project-1", title: "Admin panel exposed", status: "confirmed", severity: "high",
        summary: "The admin panel is reachable without sufficient access control.", proof: "GET /admin returned 200.",
        impact: "Administrative functions are exposed.", recommendation: "Require strong authentication.",
        fact_anchors: [{ project_id: "project-1", finding_id: "finding-1", fact_key: "fact:admin", fact_version: 2, fact_summary: "Admin route responds", created_at: "2026-01-02T00:00:00Z" }],
        assets: [{ project_id: "project-1", finding_id: "finding-1", asset_id: "asset-1", asset_type: "endpoint", asset_value: "https://acme.test/admin", created_at: "2026-01-02T00:00:00Z" }],
        evidence: [{ project_id: "project-1", finding_id: "finding-1", id: "evidence:proof", artifact_type: "http_response", summary: "Admin response", artifact_ref: "traffic/1", snapshot: "HTTP/1.1 200 OK", created_at: "2026-01-02T00:00:00Z" }],
        created_at: "2026-01-02T00:00:00Z", updated_at: "2026-01-02T00:00:00Z",
      }] },
      "/api/projects/project-1": project,
    });

    renderRoute("/projects/project-1/findings", <FindingsPage />, "/projects/:projectId/findings");

    expect(await screen.findByText("Admin panel exposed")).toBeInTheDocument();
    expect(screen.getAllByText("confirmed").length).toBeGreaterThan(0);
    expect(screen.getAllByText("high").length).toBeGreaterThan(0);
    expect(screen.getByRole("button", { name: /Export Markdown/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Export JSON/i })).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: /Admin panel exposed/i }));
    expect(await screen.findByText("Finding detail")).toBeInTheDocument();
    expect(screen.getByText("https://acme.test/admin")).toBeInTheDocument();
    expect(screen.getByText("fact:admin · version 2")).toBeInTheDocument();
    expect(screen.getByText("HTTP/1.1 200 OK")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^Markdown$/i })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /^JSON$/i })).toBeInTheDocument();
  });


  it("shows accepted FGS Facts and linked assets on the Findings page", async () => {
    mockApi({
      "/api/projects/project-1": { ...project, blackboard_protocol: "fgs" },
      "/api/projects/project-1/findings": { findings: [] },
      "/api/v2/projects/project-1/fgs": {
        revision: 2,
        nodes: [
          { key: "goal:dmz", type: "goal", state: "done", title: "Validate DMZ", accepted_at: "2026-01-02T00:00:00Z", owner_kind: "project", owner_id: "project-1", continuation_id: "operator-read" },
          { key: "step:web", type: "step", state: "done", goal: "goal:dmz", action: "Validate web", accepted_at: "2026-01-02T00:00:00Z", owner_kind: "project", owner_id: "project-1", continuation_id: "operator-read" },
          { key: "fact:lfi", type: "fact", step: "step:web", summary: "Web LFI verified", body: "GET /?page=notes returned file contents.", accepted_at: "2026-01-02T00:00:00Z", owner_kind: "project", owner_id: "project-1", continuation_id: "operator-read" },
        ],
        edges: [],
      },
      "/api/v2/projects/project-1/assets": { assets: [{
        id: "asset-1", project_id: "project-1", type: "endpoint", value: "http://web-01/", normalized_value: "http://web-01/",
        first_seen_at: "2026-01-02T00:00:00Z", last_seen_at: "2026-01-02T00:00:00Z", created_at: "2026-01-02T00:00:00Z", updated_at: "2026-01-02T00:00:00Z",
        scope_status: "in_scope", covered: true, goal_count: 0, step_count: 0, fact_count: 1,
        anchors: [{ project_id: "project-1", asset_id: "asset-1", node_key: "fact:lfi", node_type: "fact", created_at: "2026-01-02T00:00:00Z" }],
      }] },
    });

    renderRoute("/projects/project-1/findings", <FindingsPage />, "/projects/:projectId/findings");

    expect(await screen.findByText("Accepted FGS Facts")).toBeInTheDocument();
    expect(screen.getByText("Web LFI verified")).toBeInTheDocument();
    expect(screen.getByText("http://web-01/")).toBeInTheDocument();
    expect(screen.getByText("fact:lfi")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: /^New Finding$/i }));
    await userEvent.type(screen.getByLabelText("Category"), "draft category");
    await userEvent.type(screen.getByLabelText("Impact"), "draft impact");
    await userEvent.click(screen.getByRole("button", { name: /Use in New Finding/i }));

    expect((screen.getByLabelText("Title") as HTMLInputElement).value).toBe("Web LFI verified");
    expect((screen.getByLabelText("Category") as HTMLInputElement).value).toBe("");
    expect((screen.getByLabelText("Impact") as HTMLTextAreaElement).value).toBe("");
    expect((screen.getByLabelText("FGS Fact keys") as HTMLInputElement).value).toBe("fact:lfi");
    expect((screen.getByLabelText("Project Asset IDs") as HTMLInputElement).value).toBe("asset-1");
  });

  it("prefills a valid Finding title from a multiline oversized Fact summary", async () => {
    const longSummary = `First line\n${"x".repeat(300)}`;
    mockApi({
      "/api/projects/project-1": { ...project, blackboard_protocol: "fgs" },
      "/api/projects/project-1/findings": { findings: [] },
      "/api/v2/projects/project-1/fgs": {
        revision: 2,
        nodes: [{ key: "fact:long", type: "fact", state: "accepted", summary: longSummary, body: longSummary }],
        edges: [],
      },
      "/api/v2/projects/project-1/assets": { assets: [] },
    });

    renderRoute("/projects/project-1/findings", <FindingsPage />, "/projects/:projectId/findings");
    await userEvent.click(await screen.findByRole("button", { name: /Use in New Finding/i }));

    const title = (screen.getByLabelText("Title") as HTMLInputElement).value;
    expect(title).not.toContain("\n");
    expect(new TextEncoder().encode(title).length).toBeLessThanOrEqual(240);
    expect(title.startsWith("First line")).toBe(true);
  });

  it("renders Evidence from the v2 Snapshot by Blackboard Key", async () => {
    mockApi({
      "/api/v2/projects/project-1/blackboard/snapshot": {
        schema: "runtime-blackboard/v2",
        semantics: "work is active; knowledge is current; history and details are available by key",
        revision: 1,
        work: {},
        knowledge: {
          evidence: {
            "evidence:http-admin": {
              version: 1,
              status: "available",
              artifact_type: "http-response",
              summary: "Admin response capture",
            },
          },
        },
        relations: [],
      },
      "/api/projects/project-1": project,
    });

    renderRoute("/projects/project-1/evidence", <EvidencePage />, "/projects/:projectId/evidence");

    const artifact = await screen.findByRole("link", { name: /Admin response capture/i });
    expect(artifact).toHaveAttribute(
      "href",
      "/projects/project-1/blackboard/records/evidence%3Ahttp-admin",
    );
    expect(screen.getByText("available")).toBeInTheDocument();
  });

  it("Evidence row link uses Blackboard Key only", async () => {
    mockApi({
      "/api/v2/projects/project-1/blackboard/snapshot": {
        schema: "runtime-blackboard/v2",
        semantics: "work is active; knowledge is current; history and details are available by key",
        revision: 1,
        work: {},
        knowledge: {
          evidence: {
            "evidence:pcap-1": {
              version: 1,
              status: "available",
              artifact_type: "pcap",
              summary: "Traffic capture",
            },
          },
        },
        relations: [],
      },
      "/api/projects/project-1": project,
    });

    renderRoute("/projects/project-1/evidence", <EvidencePage />, "/projects/:projectId/evidence");

    const link = await screen.findByRole("link", { name: /Traffic capture/i });
    expect(link).toHaveAttribute(
      "href",
      "/projects/project-1/blackboard/records/evidence%3Apcap-1",
    );
    expect(link.getAttribute("href")).not.toContain("uuid");
  });

  it("renders Report from v2 JSON with Blackboard Key links and markdown preview", async () => {
    mockApi({
      "/api/v2/projects/project-1/reports/pentest?format=json": {
        schema: "pentest-report/v2",
        project: { name: "Acme External", description: "External assessment" },
        confirmed_findings: [
          {
            key: "finding:admin-exposed",
            title: "Admin panel exposed",
            status: "confirmed",
            severity: "high",
            cvss_pending: false,
            supporting_facts: [
              {
                key: "fact:admin-facing",
                category: "exposure",
                summary: "Admin is internet-facing",
                confidence: "confirmed",
                scope_status: "in_scope",
              },
            ],
            contradictions: [
              {
                key: "fact:maybe-internal",
                category: "recon",
                summary: "May only be internal",
                confidence: "tentative",
                scope_status: "unknown",
              },
            ],
            evidence: [
              {
                key: "evidence:http-admin",
                status: "available",
                artifact_type: "http-response",
                summary: "Admin response capture",
              },
            ],
          },
        ],
        unconfirmed_findings: [],
        confirmed_facts: [
          {
            key: "fact:admin-facing",
            category: "exposure",
            summary: "Admin is internet-facing",
            confidence: "confirmed",
            scope_status: "in_scope",
          },
        ],
        tentative_facts: [
          {
            key: "fact:maybe-internal",
            category: "recon",
            summary: "May only be internal",
            confidence: "tentative",
            scope_status: "unknown",
          },
        ],
      },
      "/api/v2/projects/project-1/reports/pentest?format=markdown": {
        schema: "report-markdown/v2",
        markdown: "# Acme External Pentest Report\n\n## Confirmed Findings\n\n_No records._\n",
      },
      "/api/projects/project-1": project,
    });

    renderRoute("/projects/project-1/report", <ReportPage />, "/projects/:projectId/report");

    expect(await screen.findByRole("heading", { name: "Report", level: 1 })).toBeInTheDocument();
    await userEvent.click(await screen.findByText("Supporting records"));
    const findingLink = await screen.findByRole("link", { name: /Admin panel exposed/i });
    expect(findingLink).toHaveAttribute(
      "href",
      "/projects/project-1/blackboard/records/finding%3Aadmin-exposed",
    );
    expect(screen.getByRole("link", { name: /evidence:http-admin/i })).toHaveAttribute(
      "href",
      "/projects/project-1/blackboard/records/evidence%3Ahttp-admin",
    );
    const confirmedFactLinks = await screen.findAllByRole("link", {
      name: /Admin is internet-facing/i,
    });
    expect(confirmedFactLinks.length).toBeGreaterThanOrEqual(1);
    for (const link of confirmedFactLinks) {
      expect(link).toHaveAttribute(
        "href",
        "/projects/project-1/blackboard/records/fact%3Aadmin-facing",
      );
    }
    const tentativeFactLinks = screen.getAllByRole("link", { name: /May only be internal/i });
    expect(tentativeFactLinks.length).toBeGreaterThanOrEqual(1);
    for (const link of tentativeFactLinks) {
      expect(link).toHaveAttribute(
        "href",
        "/projects/project-1/blackboard/records/fact%3Amaybe-internal",
      );
    }
    expect(screen.getByRole("heading", { name: /Report preview/i })).toBeInTheDocument();
    expect(screen.getByText(/Acme External Pentest Report/i)).toBeInTheDocument();
  });

  it("renders CTF Solution Facts with Blackboard Key links", async () => {
    mockApi({
      "/api/v2/projects/ctf-1/reports/ctf-solution?format=json": {
        schema: "ctf-solution/v2",
        project: { name: "Flag CTF" },
        solved: true,
        verified_flags: [
          {
            key: "solution:flag",
            kind: "flag",
            status: "verified",
            summary: "Recovered flag",
            value: "FLAG{ok}",
          },
        ],
        candidate_flags: [],
        answers: [],
        procedures: [],
        confirmed_facts: [
          {
            key: "fact:parser-clue",
            category: "challenge",
            summary: "Parser accepts reversed hex",
            confidence: "confirmed",
            scope_status: "in_scope",
          },
        ],
        tentative_facts: [
          {
            key: "fact:maybe-token",
            category: "challenge",
            summary: "Maybe another token exists",
            confidence: "tentative",
            scope_status: "unknown",
          },
        ],
        evidence: [],
      },
      "/api/v2/projects/ctf-1/reports/ctf-solution?format=markdown": {
        schema: "report-markdown/v2",
        markdown: "# Flag CTF CTF Solution\n\n## Solved Status\n\nSolved: yes\n",
      },
      "/api/projects/ctf-1": {
        ...project,
        id: "ctf-1",
        name: "Flag CTF",
        kind: "ctf_challenge",
      },
    });

    renderRoute("/projects/ctf-1/solution", <SolutionPage />, "/projects/:projectId/solution");

    expect(
      await screen.findByRole("heading", { name: /Flag CTF/i }),
    ).toBeInTheDocument();
    expect(screen.getByText("Solved")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: /Parser accepts reversed hex/i })).toHaveAttribute(
      "href",
      "/projects/ctf-1/blackboard/records/fact%3Aparser-clue",
    );
    expect(screen.getByRole("link", { name: /Maybe another token exists/i })).toHaveAttribute(
      "href",
      "/projects/ctf-1/blackboard/records/fact%3Amaybe-token",
    );
  });
});
