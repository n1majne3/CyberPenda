import { useMemo, useState } from "react";
import { CheckCircle2, ChevronRight, CircleDashed } from "lucide-react";
import { Badge, Button, Card, CardDescription, CardTitle } from "@/components/ui";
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

export function AssetCoverageGraph({ assets, selectedID, onSelect }: AssetCoverageGraphProps) {
  const forest = useMemo(() => buildAssetForest(assets), [assets]);
  const [collapsedIDs, setCollapsedIDs] = useState<ReadonlySet<string>>(new Set());
  const [childLimits, setChildLimits] = useState<Record<string, number>>({});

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

  const renderNode = (node: AssetForestNode, depth: number) => {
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

    return (
      <li key={asset.id}>
        <div className="flex min-w-0 items-start gap-1">
          {hasChildren ? (
            <button
              type="button"
              className="mt-2 inline-flex size-5 shrink-0 items-center justify-center rounded text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
              aria-label={`${collapsed ? "Expand" : "Collapse"} ${asset.normalized_value}`}
              onClick={() => toggleCollapsed(asset.id)}
            >
              <ChevronRight className={cn("size-3.5 transition-transform", expanded && "rotate-90")} aria-hidden="true" />
            </button>
          ) : <span className="mt-2 inline-block size-5 shrink-0" aria-hidden="true" />}
          <div
            role="treeitem"
            aria-selected={selectedID === asset.id}
            aria-expanded={hasChildren ? expanded : undefined}
            aria-level={depth + 1}
            tabIndex={0}
            className={cn(
              "min-w-0 flex-1 cursor-pointer rounded-lg border px-3 py-2 transition-colors hover:bg-muted/50 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
              selectedID === asset.id ? "border-signal/50 bg-signal/10" : "border-border/70 bg-background",
            )}
            onClick={() => onSelect(asset.id)}
            onKeyDown={(event) => {
              if (event.key === "Enter" || event.key === " ") {
                event.preventDefault();
                onSelect(asset.id);
              }
              if (hasChildren && event.key === "ArrowRight" && collapsed) {
                event.preventDefault();
                toggleCollapsed(asset.id);
              }
              if (hasChildren && event.key === "ArrowLeft" && !collapsed) {
                event.preventDefault();
                toggleCollapsed(asset.id);
              }
            }}
          >
            <div className="flex min-w-0 flex-wrap items-center gap-2">
              <span className={cn("size-2.5 shrink-0 rounded-full", typeDotClasses[asset.type])} aria-hidden="true" />
              <span className="min-w-0 break-all text-sm font-medium text-foreground">{asset.normalized_value}</span>
              <Badge variant="outline" size="sm">{assetTypeLabels[asset.type] ?? asset.type}</Badge>
              <Badge variant={assetScopeVariant(asset.scope_status)} size="sm">{assetScopeLabels[asset.scope_status] ?? asset.scope_status}</Badge>
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-3 gap-y-1 text-xs text-muted-foreground">
              <span className={cn("inline-flex items-center gap-1", asset.covered ? "text-success" : "text-muted-foreground")}>
                {asset.covered ? <CheckCircle2 className="size-3" aria-hidden="true" /> : <CircleDashed className="size-3" aria-hidden="true" />}
                {asset.covered ? "Covered" : "Uncovered"}
              </span>
              <span>{anchorSummary}</span>
            </div>
          </div>
        </div>
        {expanded && (
          <ul role="group" className="ml-5 mt-1 space-y-1 border-l border-border/70 pl-4">
            {visibleChildren.map((child) => renderNode(child, depth + 1))}
            {hiddenChildCount > 0 && (
              <li>
                <Button type="button" variant="ghost" size="sm" className="h-7 px-2 text-xs" onClick={() => showMoreChildren(asset.id)}>
                  Show {Math.min(childPageSize, hiddenChildCount)} more of {hiddenChildCount} hidden children
                </Button>
              </li>
            )}
          </ul>
        )}
      </li>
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
        <ul role="tree" aria-label="Asset coverage graph" className="space-y-1 pt-3">
          {forest.map((node) => renderNode(node, 0))}
        </ul>
      )}
    </Card>
  );
}
