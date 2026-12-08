import { describe, it, expect, vi } from "vitest";
import { render, waitFor, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { ProjectListPage } from "./ProjectListPage";
import { WorkspaceSidebar } from "@/components/WorkspaceSidebar";
import { ThemeProvider } from "@/components/ThemeProvider";
import { mockApi } from "@/test/mockApi";

function renderPage() {
  return render(
    <MemoryRouter>
      <ProjectListPage />
    </MemoryRouter>,
  );
}

describe("ProjectListPage", () => {
  it("shows a concise loading state before projects resolve", () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(
        () =>
          new Promise<Response>(() => {
          }),
      ),
    );

    renderPage();

    const status = screen.getByRole("status", { name: /loading projects/i });
    expect(status).toHaveClass("rounded-lg", "border", "bg-card", "text-muted-foreground");
  });

  it("renders the heading and new-project button", async () => {
    mockApi({ "/api/projects": { projects: [] } });
    const { findByText } = renderPage();
    expect(screen.getByRole("heading", { level: 1, name: "Projects" })).toBeInTheDocument();
    expect(await findByText("No projects")).toBeInTheDocument();
  });

  it("opens project creation when the sidebar new-project route is selected", async () => {
    mockApi({ "/api/projects": { projects: [] } });

    render(
      <MemoryRouter initialEntries={["/?new=1"]}>
        <ProjectListPage />
      </MemoryRouter>,
    );

    expect(await screen.findByLabelText("Project name")).toBeInTheDocument();
	expect(screen.getByLabelText("Project kind")).toHaveValue("");
	expect(screen.getByRole("button", { name: /^create$/i })).toBeDisabled();
  });

  it("creates a CTF Challenge Project with an explicit Project kind and focuses its card", async () => {
    const user = userEvent.setup();
    const requests: Array<{ url: string; body: unknown }> = [];
    const projects: Array<Record<string, unknown>> = [];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === "string" ? input : input.toString();
        if (init?.method === "POST") {
          requests.push({ url, body: JSON.parse(String(init.body)) as unknown });
          const created = { id: "ctf-1", name: "Arena", kind: "ctf_challenge", scope: {}, defaults: {}, created_at: "2026-01-02T00:00:00Z", updated_at: "2026-01-02T00:00:00Z" };
          projects.push(created);
          return new Response(JSON.stringify(created), {
            status: 201,
            headers: { "Content-Type": "application/json" },
          });
        }
        return new Response(JSON.stringify({ projects }), {
          status: 200,
          headers: { "Content-Type": "application/json" },
        });
      }),
    );

    render(
      <MemoryRouter initialEntries={["/?new=1"]}>
        <ProjectListPage />
      </MemoryRouter>,
    );

    await user.type(await screen.findByLabelText("Project name"), "Arena");
    await user.selectOptions(screen.getByLabelText("Project kind"), "ctf_challenge");
    await user.click(screen.getByRole("button", { name: /^create$/i }));

    await waitFor(() => expect(requests).toHaveLength(1));
    expect(requests[0]).toEqual({
      url: "/api/projects",
      body: { name: "Arena", kind: "ctf_challenge", scope: {} },
    });
    expect(await screen.findByRole("link", { name: /open arena project dashboard/i })).toHaveFocus();
  });

  it("clears an active search so the created Project card can receive focus", async () => {
    const user = userEvent.setup();
    const projects: Array<Record<string, unknown>> = [
      { id: "existing", name: "Existing Project", kind: "pentest", description: "", scope: {}, defaults: {}, created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-01T00:00:00Z" },
    ];
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === "POST") {
          const body = JSON.parse(String(init.body)) as { name: string; kind: string };
          const created = { id: "created", name: body.name, kind: body.kind, description: "", scope: {}, defaults: {}, created_at: "2026-01-02T00:00:00Z", updated_at: "2026-01-02T00:00:00Z" };
          projects.push(created);
          return new Response(JSON.stringify(created), { status: 201, headers: { "Content-Type": "application/json" } });
        }
        return new Response(JSON.stringify({ projects }), { headers: { "Content-Type": "application/json" } });
      }),
    );

    renderPage();
    const search = await screen.findByRole("searchbox", { name: /search projects/i });
    await user.type(search, "no-match");
    await user.click(screen.getByRole("button", { name: /new project/i }));
    await user.type(await screen.findByLabelText("Project name"), "Created Project");
    await user.selectOptions(screen.getByLabelText("Project kind"), "pentest");
    await user.click(screen.getByRole("button", { name: /^create$/i }));

    expect(await screen.findByRole("link", { name: /open created project project dashboard/i })).toHaveFocus();
    expect(screen.getByRole("searchbox", { name: /search projects/i })).toHaveValue("");
  });

  it("refreshes the Workspace Sidebar Projects after a Project is created", async () => {
    const user = userEvent.setup();
    const projects: Array<Record<string, unknown>> = [];
    const json = (body: unknown, status = 200) =>
      new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
    vi.stubGlobal(
      "fetch",
      vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
        const url = typeof input === "string" ? input : input.toString();
        if (url === "/api/projects" && init?.method === "POST") {
          const created = {
            id: "project-new",
            name: "Sidebar Project",
            kind: "pentest",
            scope: {},
            defaults: {},
            created_at: "2026-11-21T00:00:00Z",
            updated_at: "2026-11-21T00:00:00Z",
          };
          projects.push(created);
          return json(created, 201);
        }
        if (url.startsWith("/api/workspace/navigation")) {
          return json({
            projects: projects.map((item) => ({ ...item, last_activity_at: item.updated_at, tasks: [] })),
          });
        }
        if (url.startsWith("/api/sessions")) return json({ sessions: [] });
        return json({ projects });
      }),
    );

    render(
      <ThemeProvider>
        <MemoryRouter initialEntries={["/?new=1"]}>
          <WorkspaceSidebar />
          <ProjectListPage />
        </MemoryRouter>
      </ThemeProvider>,
    );

    const sidebar = screen.getByRole("navigation", { name: "Primary routes" });
    expect(await within(sidebar).findByText("No projects")).toBeInTheDocument();

    await user.type(await screen.findByLabelText("Project name"), "Sidebar Project");
    await user.selectOptions(screen.getByLabelText("Project kind"), "pentest");
    await user.click(screen.getByRole("button", { name: /^create$/i }));

    expect(await within(sidebar).findByRole("region", { name: /sidebar project/i })).toBeInTheDocument();
    expect(within(sidebar).queryByText("No projects")).not.toBeInTheDocument();
  });

  it("renders Geist project cards with scan metadata that does not rely on color alone", async () => {
    mockApi({
      "/api/projects": {
        projects: [
          {
            id: "p1",
            name: "Acme External",
            kind: "ctf_challenge",
            description: "web app test",
            scope: {
              domains: ["acme.test"],
              ips: ["203.0.113.10"],
              testing_limits: ["business hours", "no destructive payloads"],
              notes: "Coordinate with the blue team.",
            },
            defaults: {},
            created_at: "",
            updated_at: "",
          },
        ],
      },
    });

    renderPage();

    const link = await screen.findByRole("link", { name: /open acme external project dashboard/i });
    expect(link).toHaveClass("rounded-lg", "focus-visible:ring-2");
    expect(link).toHaveClass("rounded-lg", "border", "bg-card");
    expect(screen.getByText("Scope ready")).toBeInTheDocument();
    expect(screen.getByText("CTF Challenge")).toBeInTheDocument();
    expect(screen.getByText("1 domain")).toBeInTheDocument();
    expect(screen.getByText("1 IP")).toBeInTheDocument();
    expect(screen.getByText("2 testing limits")).toBeInTheDocument();
    expect(screen.getByText("Scope notes")).toBeInTheDocument();
  });

  it("shows newest projects first", async () => {
    mockApi({
      "/api/projects": {
        projects: [
          {
            id: "older",
            name: "Older Project",
            description: "",
            scope: {},
            defaults: {},
            created_at: "2026-01-01T00:00:00Z",
            updated_at: "2026-01-01T00:00:00Z",
          },
          {
            id: "newer",
            name: "Newer Project",
            description: "",
            scope: {},
            defaults: {},
            created_at: "2026-01-02T00:00:00Z",
            updated_at: "2026-01-02T00:00:00Z",
          },
        ],
      },
    });

    renderPage();

    const links = await screen.findAllByRole("link", { name: /open .* project dashboard/i });
    expect(links.map((link) => link.getAttribute("aria-label"))).toEqual([
      "Open Newer Project project dashboard",
      "Open Older Project project dashboard",
    ]);
  });

  it("uses an empty state with neutral treatment and a visible create action", async () => {
    mockApi({ "/api/projects": { projects: [] } });

    renderPage();

    const status = await screen.findByRole("status", { name: /no projects/i });
    expect(status).toHaveClass("rounded-lg", "border-dashed", "bg-card");
    expect(within(status).getByRole("button", { name: /new project/i })).toBeInTheDocument();
  });

  it("uses an alert state when project discovery fails", async () => {
    vi.stubGlobal(
      "fetch",
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: "daemon unavailable" }), {
            status: 503,
            statusText: "Service Unavailable",
            headers: { "Content-Type": "application/json" },
          }),
        ),
      ),
    );

    renderPage();

    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Couldn't load projects");
    expect(alert).toHaveTextContent("daemon unavailable");
    expect(alert).toHaveClass("rounded-lg", "border-destructive/25", "bg-card");
  });

  it("exposes a launch affordance (new project button)", async () => {
    mockApi({ "/api/projects": { projects: [] } });
    const { getAllByRole } = renderPage();
    await waitFor(() => {
      expect(getAllByRole("button", { name: /new project/i }).length).toBeGreaterThan(0);
    });
  });
});
