import { useMemo, useRef, useState } from "react";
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
    const rows: { assetID: string; parentID?: string }[] = [];
    const visit = (node: AssetForestNode, parentID?: string) => {
      rows.push({ assetID: node.asset.id, parentID });
      if (node.children.length === 0 || collapsedIDs.has(node.asset.id)) return;
      const childLimit = childLimits[node.asset.id] ?? childPageSize;
      node.children.slice(0, childLimit).forEach((child) => visit(child, node.asset.id));
    };
    forest.forEach((node) => visit(node));
    return rows;
  }, [forest, collapsedIDs, childLimits]);

  const focusableID = visibleNodes.some((row) => row.assetID === focusedID)
    ? focusedID
    : visibleNodes[0]?.assetID;

  const focusNode = (assetID: string) => {
    setFocusedID(assetID);
    nodeRefs.current.get(assetID)?.focus();
  };

  const focusOffsetNode = (assetID: string, offset: number) => {
    const index = visibleNodes.findIndex((row) => row.assetID === assetID);
    const target = visibleNodes[index + offset];
    if (target) focusNode(target.assetID);
  };

  const focusFirstChild = (assetID: string) => {
    const index = visibleNodes.findIndex((row) => row.assetID === assetID);
    const target = visibleNodes[index + 1];
    if (target?.parentID === assetID) focusNode(target.assetID);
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
              <div>
                <Button
                  type="button"
                  variant="ghost"
                  size="sm"
                  className="h-7 px-2 text-xs"
                  onClick={(event) => {
                    event.stopPropagation();
                    showMoreChildren(asset.id);
                  }}
                >
                  Show {Math.min(childPageSize, hiddenChildCount)} more of {hiddenChildCount} hidden children
                </Button>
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
