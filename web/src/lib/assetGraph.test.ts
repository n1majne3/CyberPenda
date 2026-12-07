import { describe, expect, it } from "vitest";
import type { ProjectAsset } from "./assetTypes";
import { buildAssetForest, filterAssetIDsWithAncestors } from "./assetGraph";

function asset(input: Partial<ProjectAsset> & Pick<ProjectAsset, "id" | "type" | "normalized_value">): ProjectAsset {
  return {
    project_id: "project-1",
    value: input.normalized_value,
    first_seen_at: "2026-01-01T00:00:00Z",
    last_seen_at: "2026-01-01T00:00:00Z",
    created_at: "2026-01-01T00:00:00Z",
    updated_at: "2026-01-01T00:00:00Z",
    scope_status: "in_scope",
    covered: false,
    goal_count: 0,
    step_count: 0,
    fact_count: 0,
    anchors: [],
    ...input,
  };
}

describe("buildAssetForest", () => {
  it("nests children under durable parents and keeps missing parents as roots", () => {
    const root = asset({ id: "root", type: "root_domain", normalized_value: "example.com" });
    const service = asset({ id: "service", type: "service", normalized_value: "example.com:443", parent_id: "root" });
    const endpoint = asset({ id: "endpoint", type: "endpoint", normalized_value: "https://example.com/login", parent_id: "service" });
    const orphan = asset({ id: "orphan", type: "ip", normalized_value: "192.0.2.10", parent_id: "missing" });

    const forest = buildAssetForest([endpoint, orphan, service, root]);

    expect(forest.map((node) => node.asset.id)).toEqual(["root", "orphan"]);
    expect(forest[0].children[0].asset.id).toBe("service");
    expect(forest[0].children[0].children[0].asset.id).toBe("endpoint");
  });

  it("breaks parent cycles instead of recursing forever", () => {
    const a = asset({ id: "a", type: "service", normalized_value: "a", parent_id: "b" });
    const b = asset({ id: "b", type: "service", normalized_value: "b", parent_id: "a" });

    const forest = buildAssetForest([a, b]);
    const ids = forest.flatMap(function flatten(node): string[] {
      return [node.asset.id, ...node.children.flatMap(flatten)];
    });

    expect(ids.sort()).toEqual(["a", "b"]);
  });
});

describe("filterAssetIDsWithAncestors", () => {
  it("keeps matching descendants and the ancestors needed to reach them", () => {
    const root = asset({ id: "root", type: "root_domain", normalized_value: "example.com" });
    const service = asset({ id: "service", type: "service", normalized_value: "example.com:443", parent_id: "root" });
    const endpoint = asset({ id: "endpoint", type: "endpoint", normalized_value: "https://example.com/login", parent_id: "service" });
    const other = asset({ id: "other", type: "endpoint", normalized_value: "https://example.com/admin", parent_id: "service" });

    const visible = filterAssetIDsWithAncestors([root, service, endpoint, other], (item) => item.id === "endpoint");

    expect([...visible].sort()).toEqual(["endpoint", "root", "service"]);
  });
});
