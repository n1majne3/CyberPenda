import { useMemo, useRef, useState } from "react";
import { CheckCircle2, ChevronRight, CircleDashed } from "lucide-react";
import { Badge, Card, CardDescription, CardTitle } from "@/components/ui";
import { buildAssetForest, type AssetForestNode } from "@/lib/assetGraph";
import { assetScopeLabels, assetScopeVariant, assetTypeLabels } from "@/lib/assetPresentation";
import type { ProjectAsset } from "@/lib/assetTypes";
import { cn } from "@/lib/utils";

const childPageSize = 8;

const typeDotClasses: Record<ProjectAsset["type"], string> = {
  root_domain: "bg-indigo-500",
  subdomain: "bg-blue-500",
  ip: "bg-cyan-600",
  service: "bg-amber-500",
  endpoint: "bg-rose-500",
};

interface AssetCoverageGraphProps {
  assets: ProjectAsset[];
  selectedID: string;
  onSelect: (assetID: string) => void;
}

type VisibleTreeRow = {
  id: string;
  kind: "asset" | "more";
  parentID?: string;
};

function moreRowID(assetID: string): string {
  return `asset-more-${encodeURIComponent(assetID)}`;
}

export function AssetCoverageGraph({ assets, selectedID, onSelect }: AssetCoverageGraphProps) {
  const forest = useMemo(() => buildAssetForest(assets), [assets]);
  const [collapsedIDs, setCollapsedIDs] = useState<ReadonlySet<string>>(new Set());
  const [childLimits, setChildLimits] = useState<Record<string, number>>({});
  const [focusedID, setFocusedID] = useState<string | null>(null);
  const nodeRefs = useRef(new Map<string, HTMLDivElement>());

  const toggleCollapsed = (assetID: string) => {
    setCollapsedIDs((current) => {
      const next = new Set(current);
      if (next.has(assetID)) next.delete(assetID);
      else next.add(assetID);
      return next;
    });
  };

  const showMoreChildren = (assetID: string) => {
    setChildLimits((current) => ({ ...current, [assetID]: (current[assetID] ?? childPageSize) + childPageSize }));
  };

  const visibleNodes = useMemo(() => {
    const rows: VisibleTreeRow[] = [];
    const visit = (node: AssetForestNode, parentID?: string) => {
      rows.push({ id: node.asset.id, kind: "asset", parentID });
      if (node.children.length === 0 || collapsedIDs.has(node.asset.id)) return;
      const childLimit = childLimits[node.asset.id] ?? childPageSize;
      const visibleChildren = node.children.slice(0, childLimit);
      visibleChildren.forEach((child) => visit(child, node.asset.id));
      if (node.children.length > visibleChildren.length) {
        rows.push({ id: moreRowID(node.asset.id), kind: "more", parentID: node.asset.id });
      }
    };
    forest.forEach((node) => visit(node));
    return rows;
  }, [forest, collapsedIDs, childLimits]);

  const focusableID = visibleNodes.some((row) => row.id === focusedID)
    ? focusedID
    : visibleNodes[0]?.id;

  const focusNode = (rowID: string) => {
    setFocusedID(rowID);
    nodeRefs.current.get(rowID)?.focus();
  };

  const focusOffsetNode = (rowID: string, offset: number) => {
    const index = visibleNodes.findIndex((row) => row.id === rowID);
    const target = visibleNodes[index + offset];
    if (target) focusNode(target.id);
  };

  const focusFirstChild = (assetID: string) => {
    const index = visibleNodes.findIndex((row) => row.id === assetID);
    const target = visibleNodes[index + 1];
    if (target?.kind === "asset" && target.parentID === assetID) focusNode(target.id);
  };

  const renderNode = (node: AssetForestNode, depth: number, parentID?: string) => {
    const { asset } = node;
    const hasChildren = node.children.length > 0;
    const collapsed = collapsedIDs.has(asset.id);
    const expanded = hasChildren && !collapsed;
    const childLimit = childLimits[asset.id] ?? childPageSize;
    const visibleChildren = node.children.slice(0, childLimit);
    const hiddenChildCount = node.children.length - visibleChildren.length;
    const anchorSummary = asset.anchors.length === 0
      ? "No anchors"
      : `${asset.fact_count} Facts · ${asset.step_count} Steps · ${asset.goal_count} Goals`;
    const treeItemID = `asset-node-${encodeURIComponent(asset.id)}`;
    const childGroupID = `${treeItemID}-children`;
    const typeLabel = assetTypeLabels[asset.type] ?? asset.type;
    const scopeLabel = assetScopeLabels[asset.scope_status] ?? asset.scope_status;
    const coverageLabel = asset.covered ? "Covered" : "Uncovered";
    const accessibilityLabel = `${asset.normalized_value} ${typeLabel} ${scopeLabel} ${coverageLabel} ${anchorSummary}`;
    const moreTreeItemID = moreRowID(asset.id);
    const moreLabel = `Show ${Math.min(childPageSize, hiddenChildCount)} more of ${hiddenChildCount} hidden children`;
    const revealMoreChildren = () => {
      showMoreChildren(asset.id);
      if (node.children.length <= childLimit + childPageSize) focusNode(asset.id);
    };

    return (
      <div
        key={asset.id}
        role="treeitem"
        aria-label={accessibilityLabel}
        aria-selected={selectedID === asset.id}
        aria-expanded={hasChildren ? expanded : undefined}
        aria-level={depth + 1}
        id={treeItemID}
        ref={(element) => {
          if (element) nodeRefs.current.set(asset.id, element);
          else nodeRefs.current.delete(asset.id);
        }}
        tabIndex={asset.id === focusableID ? 0 : -1}
        className="min-w-0 cursor-pointer rounded-lg focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
        onClick={(event) => {
          event.stopPropagation();
          onSelect(asset.id);
        }}
        onFocus={(event) => {
          event.stopPropagation();
          setFocusedID(asset.id);
        }}
        onKeyDown={(event) => {
          event.stopPropagation();
          if (event.key === "Enter" || event.key === " ") {
            event.preventDefault();
            onSelect(asset.id);
          }
          if (event.key === "ArrowDown") {
            event.preventDefault();
            focusOffsetNode(asset.id, 1);
          }
          if (event.key === "ArrowUp") {
            event.preventDefault();
            focusOffsetNode(asset.id, -1);
          }
          if (hasChildren && event.key === "ArrowRight") {
            event.preventDefault();
            if (collapsed) toggleCollapsed(asset.id);
            else focusFirstChild(asset.id);
          }
          if (event.key === "ArrowLeft") {
            event.preventDefault();
            if (hasChildren && !collapsed) toggleCollapsed(asset.id);
            else if (parentID) focusNode(parentID);
          }
        }}
      >
        <div className="flex min-w-0 items-start gap-1">
          {hasChildren ? (
            <span
              aria-hidden="true"
              data-asset-expander={asset.id}
              className="mt-2 inline-flex size-5 shrink-0 cursor-pointer items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground"
              onClick={(event) => {
                event.stopPropagation();
                toggleCollapsed(asset.id);
              }}
            >
              <ChevronRight className={cn("size-3.5 transition-transform", expanded && "rotate-90")} />
            </span>
          ) : <span className="mt-2 inline-block size-5 shrink-0" aria-hidden="true" />}
          <div
            className={cn(
              "min-w-0 flex-1 rounded-lg border px-3 py-2 transition-colors hover:bg-muted/50",
              selectedID === asset.id ? "border-signal/50 bg-signal/10" : "border-border/70 bg-background",
            )}
          >
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className={cn("size-2.5 shrink-0 rounded-full", typeDotClasses[asset.type])} aria-hidden="true" />
              <span className="min-w-0 break-all text-sm font-medium text-foreground">{asset.normalized_value}</span>
              <Badge variant="outline" size="sm">{typeLabel}</Badge>
              <Badge variant={assetScopeVariant(asset.scope_status)} size="sm">{scopeLabel}</Badge>
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
              <span className={cn("inline-flex items-center gap-1", asset.covered ? "text-success" : "text-muted-foreground")}>
                {asset.covered ? <CheckCircle2 className="size-3" aria-hidden="true" /> : <CircleDashed className="size-3" aria-hidden="true" />}
                {coverageLabel}
              </span>
              <span>{anchorSummary}</span>
            </div>
          </div>
        </div>
        {expanded && (
          <div id={childGroupID} role="group" className="ml-5 mt-1 space-y-1 border-l border-border/70 pl-4">
            {visibleChildren.map((child) => renderNode(child, depth + 1, asset.id))}
            {hiddenChildCount > 0 && (
              <div
                role="treeitem"
                aria-label={moreLabel}
                aria-selected={false}
                aria-level={depth + 2}
                id={moreTreeItemID}
                ref={(element) => {
                  if (element) nodeRefs.current.set(moreTreeItemID, element);
                  else nodeRefs.current.delete(moreTreeItemID);
                }}
                tabIndex={moreTreeItemID === focusableID ? 0 : -1}
                className="flex h-7 cursor-pointer items-center rounded-md px-2 text-xs font-medium text-muted-foreground hover:bg-accent hover:text-accent-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                onClick={(event) => {
                  event.stopPropagation();
                  revealMoreChildren();
                }}
                onFocus={(event) => {
                  event.stopPropagation();
                  setFocusedID(moreTreeItemID);
                }}
                onKeyDown={(event) => {
                  event.stopPropagation();
                  if (event.key === "Enter" || event.key === " ") {
                    event.preventDefault();
                    revealMoreChildren();
                  }
                  if (event.key === "ArrowDown") {
                    event.preventDefault();
                    focusOffsetNode(moreTreeItemID, 1);
                  }
                  if (event.key === "ArrowUp") {
                    event.preventDefault();
                    focusOffsetNode(moreTreeItemID, -1);
                  }
                  if (event.key === "ArrowLeft") {
                    event.preventDefault();
                    focusNode(asset.id);
                  }
                }}
              >
                {moreLabel}
              </div>
            )}
          </div>
        )}
      </div>
    );
  };

  return (
    <Card className="mb-6 overflow-hidden" size="compact">
      <div className="border-b border-border pb-3">
        <CardTitle>Asset coverage graph</CardTitle>
        <CardDescription className="mt-1">
          Hierarchical Project inventory. Covered nodes have at least one accepted Fact anchor. Scope status still comes from Project Scope.
        </CardDescription>
      </div>
      {forest.length === 0 ? (
        <p className="py-8 text-center text-sm text-muted-foreground">No asset hierarchy matches the current filters.</p>
      ) : (
        <div role="tree" aria-label="Asset coverage graph" className="space-y-1 pt-3">
          {forest.map((node) => renderNode(node, 0))}
        </div>
      )}
    </Card>
  );
}
