import type { ProjectAsset } from "./assetTypes";

export interface AssetForestNode {
  asset: ProjectAsset;
  children: AssetForestNode[];
}

const typeOrder: Record<ProjectAsset["type"], number> = {
  root_domain: 0,
  subdomain: 1,
  ip: 2,
  service: 3,
  endpoint: 4,
};

function compareAssets(a: ProjectAsset, b: ProjectAsset): number {
  const typeDelta = typeOrder[a.type] - typeOrder[b.type];
  if (typeDelta !== 0) return typeDelta;
  if (a.covered !== b.covered) return a.covered ? -1 : 1;
  return a.normalized_value.localeCompare(b.normalized_value);
}

export function buildAssetForest(assets: ProjectAsset[]): AssetForestNode[] {
  const byID = new Map(assets.map((asset) => [asset.id, asset]));
  const childrenByParent = new Map<string, ProjectAsset[]>();
  const rootCandidates: ProjectAsset[] = [];

  for (const asset of assets) {
    const parent = asset.parent_id ? byID.get(asset.parent_id) : undefined;
    if (!parent || parent.id === asset.id) {
      rootCandidates.push(asset);
      continue;
    }
    const siblings = childrenByParent.get(parent.id);
    if (siblings) siblings.push(asset);
    else childrenByParent.set(parent.id, [asset]);
  }

  const included = new Set<string>();
  const buildNode = (asset: ProjectAsset, path: ReadonlySet<string>): AssetForestNode => {
    included.add(asset.id);
    const nextPath = new Set(path);
    nextPath.add(asset.id);
    const children = (childrenByParent.get(asset.id) ?? [])
      .filter((child) => !nextPath.has(child.id))
      .sort(compareAssets)
      .map((child) => buildNode(child, nextPath));
    return { asset, children };
  };

  const roots = rootCandidates.sort(compareAssets).map((asset) => buildNode(asset, new Set()));
  for (const asset of [...assets].sort(compareAssets)) {
    if (!included.has(asset.id)) roots.push(buildNode(asset, new Set()));
  }
  return roots;
}

export function filterAssetIDsWithAncestors(
  assets: ProjectAsset[],
  includeAsset: (asset: ProjectAsset) => boolean,
): Set<string> {
  const byID = new Map(assets.map((asset) => [asset.id, asset]));
  const visible = new Set<string>();
  for (const asset of assets) {
    if (!includeAsset(asset)) continue;
    let current: ProjectAsset | undefined = asset;
    const seen = new Set<string>();
    while (current && !seen.has(current.id)) {
      visible.add(current.id);
      seen.add(current.id);
      current = current.parent_id ? byID.get(current.parent_id) : undefined;
    }
  }
  return visible;
}
