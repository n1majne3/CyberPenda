import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { FindingsPage } from "./FindingsPage";

afterEach(() => {
  cleanup();
  vi.restoreAllMocks();
});

const project = {
  id: "project-1",
  name: "Acme External",
  description: "External web assessment",
  kind: "pentest",
  blackboard_protocol: "fgs",
  scope: {
    domains: ["acme.test"],
    ips: [],
    cidrs: [],
    urls: ["https://acme.test/admin"],
    ports: ["443"],
    excluded: [],
    testing_limits: [],
    notes: "",
  },
  defaults: { runner: "sandbox" },
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-02T00:00:00Z",
};

describe("FindingsPage proof basis and counterevidence", () => {
  it("shows proof basis in Findings list, creates with proof basis and counterevidence, and edits counterevidence with visible alert on save error", async () => {
    const scrollIntoView = vi.fn();
    Element.prototype.scrollIntoView = scrollIntoView;
    const baseFinding = {
      id: "finding-1",
      project_id: "project-1",
      title: "Admin panel exposed",
      status: "open",
      severity: "high",
      summary: "Admin route may be reachable.",
      proof: "Static route table shows no auth middleware.",
      proof_basis: "static_unexecuted",
      counterevidence: "Gateway WAF rule may block /admin.",
      impact: "Potential unauthorized admin access.",
      recommendation: "Enforce authentication middleware.",
      fact_anchors: [],
      assets: [],
      evidence: [{
        project_id: "project-1",
        finding_id: "finding-1",
        id: "image-proof",
        artifact_type: "browser_screenshot",
        summary: "XSS dialog visible",
        media_type: "image/png",
        artifact_ref: "findings/project-1/finding-1/hash.png",
        created_at: "2026-01-02T00:00:00Z",
      }],
      created_at: "2026-01-02T00:00:00Z",
      updated_at: "2026-01-02T00:00:00Z",
    };
    let findings = [baseFinding];
    const patchBodies: Record<string, unknown>[] = [];
    const postBodies: Record<string, unknown>[] = [];
    let failNextPatch = true;

    vi.stubGlobal("fetch", vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = typeof input === "string" ? input : input.toString();
      const method = init?.method ?? "GET";
      if (url.endsWith("/api/projects/project-1")) {
        return new Response(JSON.stringify(project), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (url.includes("/api/v2/projects/project-1/fgs")) {
        return new Response(JSON.stringify({
          revision: 1,
          nodes: [{ key: "fact:admin", type: "fact", version: 1, summary: "Admin probe blocked", source: "tool_output", outcome: "blocked" }],
          edges: [],
        }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (url.includes("/api/v2/projects/project-1/assets")) {
        return new Response(JSON.stringify({ assets: [] }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (url.endsWith("/api/projects/project-1/findings") && method === "GET") {
        return new Response(JSON.stringify({ findings }), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      if (url.endsWith("/api/projects/project-1/findings") && method === "POST") {
        const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        postBodies.push(body);
        const created = { ...baseFinding, id: "finding-2", ...body };
        findings = [...findings, created];
        return new Response(JSON.stringify(created), { status: 201, headers: { "Content-Type": "application/json" } });
      }
      if (url.endsWith("/api/projects/project-1/findings/finding-1") && method === "PATCH") {
        const body = JSON.parse(String(init?.body ?? "{}")) as Record<string, unknown>;
        patchBodies.push(body);
        if (failNextPatch) {
          failNextPatch = false;
          return new Response(JSON.stringify({ error: "confirmed Finding cannot use proof_basis static_unexecuted" }), { status: 400, headers: { "Content-Type": "application/json" } });
        }
        const updated = { ...baseFinding, ...body };
        findings = findings.map((item) => item.id === "finding-1" ? updated : item);
        return new Response(JSON.stringify(updated), { status: 200, headers: { "Content-Type": "application/json" } });
      }
      return new Response(JSON.stringify({}), { status: 200, headers: { "Content-Type": "application/json" } });
    }));

    render(
      <MemoryRouter initialEntries={["/projects/project-1/findings"]}>
        <Routes>
          <Route path="/projects/:projectId/findings" element={<FindingsPage />} />
        </Routes>
      </MemoryRouter>,
    );

    expect(await screen.findByText("Admin panel exposed")).toBeInTheDocument();
    expect(screen.getByText("static, not executed")).toBeInTheDocument();
    expect(screen.getByText("blocked")).toBeInTheDocument();
    expect(screen.getByText("tool output")).toBeInTheDocument();

    await userEvent.click(screen.getByRole("button", { name: /^New Finding$/i }));
    await userEvent.type(screen.getByLabelText("Title"), "Lab verified SSRF");
    await userEvent.selectOptions(screen.getByLabelText("Proof basis"), "executed_lab");
    await userEvent.type(screen.getByLabelText("Counterevidence"), "Metadata IP blocked in prod.");
    await userEvent.click(screen.getByRole("button", { name: /Create Finding/i }));

    await waitFor(() => expect(postBodies).toHaveLength(1));
    expect(postBodies[0]).toMatchObject({
      title: "Lab verified SSRF",
      proof_basis: "executed_lab",
      counterevidence: "Metadata IP blocked in prod.",
    });

    await userEvent.click(screen.getByRole("button", { name: /Admin panel exposed/i }));
    const detail = (await screen.findByText("Finding detail")).closest("div")?.parentElement?.parentElement;
    expect(detail).toBeTruthy();
    await userEvent.selectOptions(within(detail!).getByLabelText("Lifecycle status"), "confirmed");
    expect(within(detail!).getByText(/cannot use static, not executed/i)).toBeInTheDocument();
    expect(within(detail!).getByAltText("XSS dialog visible")).toHaveAttribute("src", "/api/projects/project-1/findings/finding-1/evidence/image-proof/artifact");
    await userEvent.click(within(detail!).getByRole("button", { name: /Save Finding/i }));

    expect(await within(detail!).findByRole("alert")).toHaveTextContent(/static_unexecuted/i);
    expect(scrollIntoView).toHaveBeenCalled();

    const counterInput = within(detail!).getByLabelText("Counterevidence");
    await userEvent.clear(counterInput);
    await userEvent.type(counterInput, "Verified no WAF on internal listener.");
    await userEvent.selectOptions(within(detail!).getByLabelText("Proof basis"), "executed_live");
    await userEvent.click(within(detail!).getByRole("button", { name: /Save Finding/i }));

    await waitFor(() => expect(patchBodies).toHaveLength(2));
    expect(patchBodies[1]).toMatchObject({
      status: "confirmed",
      proof_basis: "executed_live",
      counterevidence: "Verified no WAF on internal listener.",
    });
  });
});
