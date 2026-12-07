import { cleanup, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, describe, expect, it, vi } from "vitest";
import { AssetsPage } from "./AssetsPage";
import { mockApi } from "@/test/mockApi";

afterEach(() => { cleanup(); vi.restoreAllMocks(); });

const project = {
  id: "project-1", name: "Acme External", description: "External assessment", kind: "pentest",
  blackboard_protocol: "fgs", scope: {}, defaults: {}, created_at: "", updated_at: "",
};
const root = {
  id: "asset-root", project_id: "project-1", type: "root_domain", value: "example.com", normalized_value: "example.com",
  host: "example.com", first_seen_at: "2026-01-01T00:00:00Z", last_seen_at: "2026-01-01T00:00:00Z", created_at: "", updated_at: "",
  scope_status: "in_scope", covered: false, goal_count: 0, step_count: 0, fact_count: 0, anchors: [],
};
const endpoint = {
  ...root,
  id: "asset-endpoint", type: "endpoint", value: "https://example.com/login", normalized_value: "https://example.com/login",
  scheme: "https", host: "example.com", port: 443, path: "/login", parent_id: "asset-root", covered: true, fact_count: 1,
  anchors: [{ project_id: "project-1", asset_id: "asset-endpoint", node_key: "fact:login", node_type: "fact", actor_id: "runtime", created_at: "2026-01-01T00:00:00Z" }],
};
const coverage = {
  schema: "project-asset-coverage/v1", project_id: "project-1", total_assets: 2, in_scope_assets: 2,
  covered_in_scope_assets: 1, coverage_percent: 50, out_of_scope_assets: 0, excluded_assets: 0,
  uncovered_in_scope_asset_ids: ["asset-root"],
};

function renderPage() {
  return render(
    <MemoryRouter initialEntries={["/projects/project-1/assets"]}>
      <Routes><Route path="/projects/:projectId/assets" element={<AssetsPage />} /></Routes>
    </MemoryRouter>,
  );
}

function mockAssetsPage(assets = [root, endpoint]) {
  return mockApi({
    "/api/projects/project-1/dashboard": { counts: {} },
    "/api/projects/project-1/assets/coverage": coverage,
    "/api/projects/project-1/assets": { assets },
    "/api/projects/project-1": project,
  });
}

describe("AssetsPage", () => {
  it("shows inventory, coverage, hierarchy, and durable anchors", async () => {
    mockAssetsPage();
    renderPage();
    expect(await screen.findByRole("heading", { name: "Acme External" })).toBeInTheDocument();
    expect(screen.getByText("In-scope coverage")).toBeInTheDocument();
    expect(screen.getByText("50%")).toBeInTheDocument();
    expect(screen.getAllByText("https://example.com/login").length).toBeGreaterThan(0);
    expect(screen.getByText("1/2 assets have Fact anchors")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "https://example.com/login" }));
    const detail = await screen.findByText("Durable FGS anchors");
    expect(detail).toBeInTheDocument();
    expect(screen.getByText("fact:login")).toBeInTheDocument();
    expect(screen.getByText("Covered by Fact evidence")).toBeInTheDocument();
  });

  it("opens asset details from the keyboard", async () => {
    mockAssetsPage();
    renderPage();
    const trigger = await screen.findByRole("button", { name: "https://example.com/login" });
    trigger.focus();
    await userEvent.keyboard("{Enter}");
    expect(await screen.findByText("Durable FGS anchors")).toBeInTheDocument();
    expect(screen.getByText("fact:login")).toBeInTheDocument();
  });

  it("shows a hierarchical coverage graph and selects graph nodes", async () => {
    mockAssetsPage();
    renderPage();

    const graph = await screen.findByRole("tree", { name: "Asset coverage graph" });
    expect(within(graph).getByRole("treeitem", { name: /^example\.com/ })).toHaveAttribute("aria-expanded", "true");
    expect(within(graph).getByText("Uncovered")).toBeInTheDocument();

    await userEvent.click(within(graph).getByRole("treeitem", { name: /https:\/\/example\.com\/login/ }));

    expect(await screen.findByText("Durable FGS anchors")).toBeInTheDocument();
    expect(screen.getByText("fact:login")).toBeInTheDocument();
  });

  it("moves graph focus with tree arrow keys", async () => {
    const user = userEvent.setup();
    mockAssetsPage();
    renderPage();

    const graph = await screen.findByRole("tree", { name: "Asset coverage graph" });
    const rootItem = within(graph).getByRole("treeitem", { name: /^example\.com/ });
    const endpointItem = within(graph).getByRole("treeitem", { name: /https:\/\/example\.com\/login/ });

    rootItem.focus();
    await user.keyboard("{ArrowDown}");
    expect(endpointItem).toHaveFocus();
    await user.keyboard("{ArrowUp}");
    expect(rootItem).toHaveFocus();
    await user.keyboard("{ArrowRight}");
    expect(endpointItem).toHaveFocus();
    await user.keyboard("{ArrowLeft}");
    expect(rootItem).toHaveFocus();
  });

  it("nests expanded graph branches inside their parent tree item", async () => {
    mockAssetsPage();
    renderPage();

    const graph = await screen.findByRole("tree", { name: "Asset coverage graph" });
    const rootItem = within(graph).getByRole("treeitem", { name: /^example\.com/ });
    const endpointItem = within(graph).getByRole("treeitem", { name: /^https:\/\/example\.com\/login/ });
    expect(rootItem).toHaveAccessibleName("example.com Root domain In scope Uncovered No anchors");
    expect(within(rootItem).getByRole("group")).toContainElement(endpointItem);
  });

  it("activates graph child pagination from the keyboard", async () => {
    const user = userEvent.setup();
    const manyEndpoints = Array.from({ length: 17 }, (_, index) => {
      const suffix = String(index + 1).padStart(2, "0");
      return {
        ...endpoint,
        id: `asset-endpoint-${suffix}`,
        value: `https://example.com/ep${suffix}`,
        normalized_value: `https://example.com/ep${suffix}`,
        path: `/ep${suffix}`,
        covered: false,
        fact_count: 0,
        anchors: [],
      };
    });
    mockAssetsPage([root, ...manyEndpoints]);
    renderPage();

    const graph = await screen.findByRole("tree", { name: "Asset coverage graph" });
    expect(within(graph).queryByRole("treeitem", { name: /^https:\/\/example\.com\/ep09/ })).not.toBeInTheDocument();

    within(graph).getByRole("treeitem", { name: "Show 8 more of 9 hidden children" }).focus();
    await user.keyboard("{Enter}");
    expect(within(graph).getByRole("treeitem", { name: /^https:\/\/example\.com\/ep09/ })).toBeInTheDocument();
    expect(within(graph).queryByRole("treeitem", { name: /^https:\/\/example\.com\/ep17/ })).not.toBeInTheDocument();

    within(graph).getByRole("treeitem", { name: "Show 1 more of 1 hidden children" }).focus();
    await user.keyboard(" ");
    expect(within(graph).getByRole("treeitem", { name: /^https:\/\/example\.com\/ep17/ })).toBeInTheDocument();
  });

  it("collapses and expands graph branches", async () => {
    const user = userEvent.setup();
    mockAssetsPage();
    renderPage();

    const graph = await screen.findByRole("tree", { name: "Asset coverage graph" });
    expect(within(graph).getByRole("treeitem", { name: /https:\/\/example\.com\/login/ })).toBeInTheDocument();

    const collapseControl = graph.querySelector('[data-asset-expander="asset-root"]');
    expect(collapseControl).not.toBeNull();
    await user.click(collapseControl as HTMLElement);
    expect(within(graph).queryByRole("treeitem", { name: /https:\/\/example\.com\/login/ })).not.toBeInTheDocument();
    expect(within(graph).getByRole("treeitem", { name: /^example\.com/ })).toHaveAttribute("aria-expanded", "false");

    const expandControl = graph.querySelector('[data-asset-expander="asset-root"]');
    expect(expandControl).not.toBeNull();
    await user.click(expandControl as HTMLElement);
    expect(within(graph).getByRole("treeitem", { name: /https:\/\/example\.com\/login/ })).toBeInTheDocument();
  });

  it("filters inventory by search text", async () => {
    mockAssetsPage();
    renderPage();
    await screen.findAllByText("https://example.com/login");
    await userEvent.type(screen.getByPlaceholderText("Host, service, or path"), "login");
    const table = screen.getByRole("table");
    expect(within(table).getByText("https://example.com/login")).toBeInTheDocument();
    expect(within(table).getAllByRole("row")).toHaveLength(2);
  });

  it("imports all assets from a selected source Project", async () => {
    const user = userEvent.setup();
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const url = String(input);
      if (url.endsWith("/api/projects")) return new Response(JSON.stringify({ projects: [project, { ...project, id: "project-2", name: "Red Team" }] }));
      if (url.endsWith("/api/projects/project-1/assets/import")) {
        expect(JSON.parse(String(init?.body))).toEqual({ source_project_id: "project-2" });
        return new Response(JSON.stringify({ assets: [], created: 2, updated: 1 }));
      }
      if (url.includes("/assets/coverage")) return new Response(JSON.stringify(coverage));
      if (url.includes("/assets")) return new Response(JSON.stringify({ assets: [root, endpoint] }));
      if (url.includes("/dashboard")) return new Response(JSON.stringify({ counts: {} }));
      return new Response(JSON.stringify(project));
    });
    vi.stubGlobal("fetch", fetchMock);
    renderPage();
    await user.click(await screen.findByRole("button", { name: /import assets/i }));
    const source = await screen.findByLabelText(/source project/i);
    expect(source).toHaveValue("project-2");
    await user.click(screen.getByRole("button", { name: "Import all assets" }));
    expect(await screen.findByRole("status")).toHaveTextContent("Imported 2 new assets; 1 already existed.");
    expect(within(screen.getByRole("status")).queryByText(/failed/i)).not.toBeInTheDocument();
  });
});
