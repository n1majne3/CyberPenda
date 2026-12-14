import { useEffect, useMemo, useRef, useState } from "react";
import { useParams } from "react-router-dom";
import { Download, Plus, Search, ShieldAlert, X } from "lucide-react";
import { apiGet, apiPost, type Finding, type FindingInput, type FindingProofBasis, type FindingSeverity, type FindingStatus, type Project } from "@/lib/api";
import type { ProjectAsset } from "@/lib/assetTypes";
import { factOutcomeVariant, factSourceLabel, type FGSNode } from "@/lib/fgsTypes";
import { findingProofBases, findingProofBasisLabel, findingProofBasisVariant, isConfirmedStatusWithStaticProof } from "@/lib/findingTypes";
import { notifyProjectCountsChanged } from "@/lib/projectEvents";
import { ProjectPageShell } from "@/components/ProjectPageShell";
import { Badge, Button, Card, CardDescription, CardTitle, Input, Select, Textarea } from "@/components/ui";
import { ErrorState, LoadingState, RichEmptyState, SectionLabel, SettingsAlert } from "@/components/shared";
import { FindingDetailPanel } from "./FindingDetailPanel";

const statuses: FindingStatus[] = ["draft", "open", "confirmed", "fixed", "retested", "dismissed"];
const severities: FindingSeverity[] = ["critical", "high", "medium", "low", "info"];
const severityVariant = (severity: string): "destructive" | "warning" | "info" | "outline" =>
  severity === "critical" || severity === "high" ? "destructive" : severity === "medium" ? "warning" : severity === "low" || severity === "info" ? "info" : "outline";

interface FGSGraphPage {
  revision: number;
  nodes: FGSNode[];
  next_cursor?: string;
}

interface FindingsPageData {
  project: Project;
  findings: Finding[];
  fgsFacts: FGSNode[];
  assets: ProjectAsset[];
}

const emptyFindingForm = {
  title: "", severity: "medium" as FindingSeverity, status: "draft" as FindingStatus,
  proofBasis: "" as FindingProofBasis, category: "", summary: "", proof: "", counterevidence: "",
  impact: "", recommendation: "", reproductionSteps: "", references: "", factKeys: "", assetIDs: "",
};

function truncateUTF8Bytes(value: string, maxBytes: number): string {
  const encoder = new TextEncoder();
  let bytes = 0;
  let result = "";
  for (const char of value) {
    const size = encoder.encode(char).length;
    if (bytes + size > maxBytes) break;
    bytes += size;
    result += char;
  }
  return result;
}

function findingTitleFromFact(fact: FGSNode): string {
  const source = fact.summary || fact.title || fact.key;
  return truncateUTF8Bytes(source.replace(/\s+/g, " ").trim(), 240);
}

function csv(value: string): string[] {
  return value.split(",").map((item) => item.trim()).filter(Boolean);
}

async function fetchFindingsPageData(projectId: string): Promise<FindingsPageData> {
  const id = encodeURIComponent(projectId);
  const [project, result] = await Promise.all([
    apiGet<Project>(`/api/projects/${id}`),
    apiGet<{ findings: Finding[] }>(`/api/projects/${id}/findings`),
  ]);
  const data: FindingsPageData = { project, findings: result.findings ?? [], fgsFacts: [], assets: [] };
  if (project.blackboard_protocol !== "fgs") return data;

  const nodes: FGSNode[] = [];
  let cursor = "";
  for (let page = 0; page < 10; page += 1) {
    const suffix = cursor ? `?limit=200&cursor=${encodeURIComponent(cursor)}` : "?limit=200";
    const graph = await apiGet<FGSGraphPage>(`/api/v2/projects/${id}/fgs${suffix}`);
    nodes.push(...(graph.nodes ?? []));
    if (!graph.next_cursor) break;
    cursor = graph.next_cursor;
  }
  const assets = await apiGet<{ assets: ProjectAsset[] }>(`/api/v2/projects/${id}/assets`);
  data.fgsFacts = nodes.filter((node) => node.type === "fact" && node.state !== "withdrawn");
  data.assets = assets.assets ?? [];
  return data;
}

export function FindingsPage() {
  const { projectId = "" } = useParams<{ projectId: string }>();
  const [project, setProject] = useState<Project>();
  const [findings, setFindings] = useState<Finding[]>([]);
  const [fgsFacts, setFgsFacts] = useState<FGSNode[]>([]);
  const [assets, setAssets] = useState<ProjectAsset[]>([]);
  const [selectedID, setSelectedID] = useState("");
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState("all");
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState("");
  const [createError, setCreateError] = useState("");
  const [createErrorTick, setCreateErrorTick] = useState(0);
  const createAlertRef = useRef<HTMLDivElement>(null);
  const [formOpen, setFormOpen] = useState(false);
  const [busy, setBusy] = useState(false);
  const [form, setForm] = useState(emptyFindingForm);

  useEffect(() => {
    if (!createError) return;
    if (typeof createAlertRef.current?.scrollIntoView === "function") {
      createAlertRef.current.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  }, [createError, createErrorTick]);

  const load = async () => {
    const data = await fetchFindingsPageData(projectId);
    setProject(data.project);
    setFindings(data.findings);
    setFgsFacts(data.fgsFacts);
    setAssets(data.assets);
  };

  useEffect(() => {
    if (!projectId) return;
    let cancelled = false;
    void (async () => {
      setLoading(true);
      try {
        const data = await fetchFindingsPageData(projectId);
        if (cancelled) return;
        setProject(data.project);
        setFindings(data.findings);
        setFgsFacts(data.fgsFacts);
        setAssets(data.assets);
        setError("");
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : "Cannot load Findings");
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [projectId]);

  const filtered = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return findings.filter((item) => {
      if (statusFilter !== "all" && item.status !== statusFilter) return false;
      if (!needle) return true;
      return [item.title, item.summary, item.category, item.proof, item.proof_basis, findingProofBasisLabel(item.proof_basis), item.counterevidence, item.impact, item.recommendation, item.reproduction_steps, ...(item.references ?? [])].filter(Boolean).join(" ").toLowerCase().includes(needle);
    });
  }, [findings, query, statusFilter]);
  const selected = findings.find((item) => item.id === selectedID);
  const counts = statuses.map((status) => ({ status, count: findings.filter((item) => item.status === status).length }));
  const base = `/api/projects/${encodeURIComponent(projectId)}`;
  const assetsByFactKey = new Map<string, ProjectAsset[]>();
  for (const asset of assets) {
    for (const anchor of asset.anchors ?? []) {
      if (anchor.node_type !== "fact") continue;
      assetsByFactKey.set(anchor.node_key, [...(assetsByFactKey.get(anchor.node_key) ?? []), asset]);
    }
  }

  const promoteFactToFinding = (fact: FGSNode) => {
    const linkedAssets = assetsByFactKey.get(fact.key) ?? [];
    setForm({
      ...emptyFindingForm,
      title: findingTitleFromFact(fact),
      summary: fact.body || fact.summary || "",
      proof: fact.body || fact.summary || "",
      factKeys: fact.key,
      assetIDs: linkedAssets.map((asset) => asset.id).join(","),
    });
    setFormOpen(true);
  };

  const field = (name: keyof typeof form) => ({
    value: form[name],
    onChange: (event: React.ChangeEvent<HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement>) =>
      setForm((current) => ({ ...current, [name]: event.target.value })),
  });

  const createFinding = async () => {
    setBusy(true);
    setCreateError("");
    const input: FindingInput = {
      title: form.title, severity: form.severity, status: form.status, category: form.category,
      summary: form.summary, proof: form.proof, proof_basis: form.proofBasis, counterevidence: form.counterevidence,
      impact: form.impact, recommendation: form.recommendation,
      reproduction_steps: form.reproductionSteps, references: form.references.split("\n").map((item) => item.trim()).filter(Boolean),
      fact_keys: csv(form.factKeys), asset_ids: csv(form.assetIDs),
    };
    try {
      const created = await apiPost<Finding>(`${base}/findings`, input);
      await load();
      setSelectedID(created.id);
      setFormOpen(false);
      setForm(emptyFindingForm);
      notifyProjectCountsChanged();
    } catch (err) {
      setCreateError(err instanceof Error ? err.message : "Could not create the Finding");
      setCreateErrorTick((n) => n + 1);
    } finally {
      setBusy(false);
    }
  };

  return (
    <ProjectPageShell
      title={project?.name ?? "Findings"}
      description="Standalone Project Findings for the report layer. FGS keeps Goal, Step, and Fact exploration state; these records carry lifecycle, severity, evidence, assets, and Fact anchors."
      actions={<div className="flex flex-wrap gap-2">
        <Button type="button" variant="outline" onClick={() => { window.location.href = `${base}/findings/export?format=markdown`; }}><Download className="size-3.5" />Export Markdown</Button>
        <Button type="button" variant="outline" onClick={() => { window.location.href = `${base}/findings/export?format=json`; }}><Download className="size-3.5" />Export JSON</Button>
        <Button type="button" onClick={() => setFormOpen((open) => !open)}><Plus className="size-3.5" />New Finding</Button>
      </div>}
    >
      {error && <SettingsAlert>{error}</SettingsAlert>}
      <div className="mb-5 grid gap-3 sm:grid-cols-3 lg:grid-cols-6">
        {counts.map((item) => <Card key={item.status} size="compact"><SectionLabel>{item.status}</SectionLabel><p className="mt-1 text-2xl font-semibold">{item.count}</p></Card>)}
      </div>

      {formOpen && (
        <Card className="mb-6 border-signal/25 bg-signal/5" size="default">
          <div className="flex items-start justify-between gap-3">
            <div><CardTitle>New Finding</CardTitle><CardDescription className="mt-1">Evidence snapshots can be attached through the API or pentestctl. Fact keys and Asset IDs are comma-separated.</CardDescription></div>
            <Button type="button" variant="ghost" onClick={() => setFormOpen(false)}><X className="size-3.5" />Close</Button>
          </div>
          {createError && (
            <div ref={createAlertRef} className="sticky top-2 z-10">
              <SettingsAlert className="mb-0 bg-card shadow-sm">{createError}</SettingsAlert>
            </div>
          )}
          <div className="grid gap-3 md:grid-cols-2">
            <label className="text-xs font-medium text-muted-foreground md:col-span-2">Title<Input className="mt-1" required {...field("title")} /></label>
            <label className="text-xs font-medium text-muted-foreground">Status<Select className="mt-1" {...field("status")}>{statuses.map((value) => <option key={value} value={value}>{value}</option>)}</Select></label>
            <label className="text-xs font-medium text-muted-foreground">Severity<Select className="mt-1" {...field("severity")}>{severities.map((value) => <option key={value} value={value}>{value}</option>)}</Select></label>
            <label className="text-xs font-medium text-muted-foreground">Proof basis<Select className="mt-1" {...field("proofBasis")}>{findingProofBases.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}</Select></label>
            <label className="text-xs font-medium text-muted-foreground">Category<Input className="mt-1" placeholder="xss, tls, access-control" {...field("category")} /></label>
            {isConfirmedStatusWithStaticProof(form.status, form.proofBasis) && (
              <p className="text-xs text-warning md:col-span-2">Confirmed, fixed, and retested Findings cannot use static, not executed proof basis.</p>
            )}
            <label className="text-xs font-medium text-muted-foreground">FGS Fact keys<Input className="mt-1" placeholder="fact:login,fact:admin" {...field("factKeys")} /></label>
            <label className="text-xs font-medium text-muted-foreground">Project Asset IDs<Input className="mt-1" placeholder="asset-id-1,asset-id-2" {...field("assetIDs")} /></label>
            <label className="text-xs font-medium text-muted-foreground md:col-span-2">Summary<Textarea className="mt-1" {...field("summary")} /></label>
            <label className="text-xs font-medium text-muted-foreground">Proof<Textarea className="mt-1" {...field("proof")} /></label>
            <label className="text-xs font-medium text-muted-foreground">Counterevidence<Textarea className="mt-1" {...field("counterevidence")} /></label>
            <label className="text-xs font-medium text-muted-foreground">Impact<Textarea className="mt-1" {...field("impact")} /></label>
            <label className="text-xs font-medium text-muted-foreground">Recommendation<Textarea className="mt-1" {...field("recommendation")} /></label>
            <label className="text-xs font-medium text-muted-foreground">Reproduction steps<Textarea className="mt-1" {...field("reproductionSteps")} /></label>
            <label className="text-xs font-medium text-muted-foreground">References, one per line<Textarea className="mt-1" {...field("references")} /></label>
          </div>
          <div className="mt-4 flex justify-end"><Button type="button" disabled={busy || !form.title.trim()} onClick={createFinding}>{busy ? "Creating…" : "Create Finding"}</Button></div>
        </Card>
      )}

      {project?.blackboard_protocol === "fgs" && fgsFacts.length > 0 && (
        <Card className="mb-6" size="compact">
          <div className="border-b border-border pb-4">
            <CardTitle>Accepted FGS Facts</CardTitle>
            <CardDescription className="mt-1">Accepted Facts remain exploration state. Review them here and explicitly promote the relevant ones into standalone Findings.</CardDescription>
          </div>
          <ul className="divide-y divide-border" role="list">
            {fgsFacts.map((fact) => {
              const linkedAssets = assetsByFactKey.get(fact.key) ?? [];
              return (
                <li key={fact.key} className="flex flex-col gap-3 p-4 lg:flex-row lg:items-start lg:justify-between">
                  <div className="min-w-0">
                    <div className="flex flex-wrap items-center gap-2">
                      <span className="text-sm font-medium">{fact.summary || fact.title || fact.key}</span>
                      <Badge variant="outline">{fact.key}</Badge>
                      {fact.outcome && <Badge variant={factOutcomeVariant(fact.outcome)}>{fact.outcome}</Badge>}
                      {fact.source && <Badge variant="outline">{factSourceLabel(fact.source)}</Badge>}
                    </div>
                    {fact.body && <p className="mt-1 line-clamp-2 text-xs text-muted-foreground">{fact.body}</p>}
                    {linkedAssets.length > 0 && <div className="mt-2 flex flex-wrap gap-1">{linkedAssets.map((asset) => <Badge key={asset.id} variant="info">{asset.value}</Badge>)}</div>}
                  </div>
                  <Button type="button" variant="outline" className="shrink-0" onClick={() => promoteFactToFinding(fact)}>Use in New Finding</Button>
                </li>
              );
            })}
          </ul>
        </Card>
      )}

      <Card className="overflow-hidden" size="compact">
        <div className="flex flex-col gap-3 border-b border-border pb-4 lg:flex-row lg:items-end lg:justify-between">
          <div><CardTitle>Findings</CardTitle><CardDescription className="mt-1">Select a row for detail, evidence, links, lifecycle, and export.</CardDescription></div>
          <div className="flex flex-wrap items-end gap-2">
            <label className="text-xs font-medium text-muted-foreground">Search<span className="relative mt-1 block"><Search className="pointer-events-none absolute left-2.5 top-2.5 size-3.5 text-muted-foreground" /><Input className="w-56 pl-8" value={query} onChange={(event) => setQuery(event.target.value)} placeholder="Title or report text" /></span></label>
            <label className="text-xs font-medium text-muted-foreground">Status<Select className="mt-1 w-40" value={statusFilter} onChange={(event) => setStatusFilter(event.target.value)}><option value="all">All statuses</option>{statuses.map((value) => <option key={value} value={value}>{value}</option>)}</Select></label>
          </div>
        </div>
        {loading ? <LoadingState label="Loading findings" /> : error ? <ErrorState error={error} title="Couldn't load findings" /> : filtered.length === 0 ? (
          <RichEmptyState icon={<ShieldAlert className="size-5" />} title={findings.length === 0 ? "No Findings recorded yet" : "No Findings match the filters"} description={findings.length === 0 ? "Runtime or operator-created Findings will appear here." : "Adjust the search or lifecycle filter."} />
        ) : (
          <ul className="divide-y divide-border" role="list">
            {filtered.map((item) => (
              <li key={item.id}>
                <button type="button" className="flex w-full flex-col gap-2 p-4 text-left transition-colors hover:bg-muted/45 sm:flex-row sm:items-center sm:justify-between" onClick={() => setSelectedID(item.id)}>
                  <span className="min-w-0"><span className="block truncate text-sm font-medium">{item.title}</span><span className="mt-1 block truncate text-xs text-muted-foreground">{item.summary || item.category || item.id}</span></span>
                  <span className="flex flex-wrap gap-1">
                    <Badge variant={severityVariant(item.severity)}>{item.severity}</Badge>
                    <Badge variant="outline">{item.status}</Badge>
                    {item.proof_basis && <Badge variant={findingProofBasisVariant(item.proof_basis)}>{findingProofBasisLabel(item.proof_basis)}</Badge>}
                    {item.evidence.length > 0 && <Badge variant="outline">{item.evidence.length} evidence</Badge>}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        )}
      </Card>

      {selected && <FindingDetailPanel key={selected.id} projectId={projectId} finding={selected} onClose={() => setSelectedID("")} onChanged={(next) => {
        setFindings((current) => current.map((item) => item.id === next.id ? next : item));
        notifyProjectCountsChanged();
      }} onDeleted={(id) => {
        setFindings((current) => current.filter((item) => item.id !== id));
        setSelectedID("");
        notifyProjectCountsChanged();
      }} />}
    </ProjectPageShell>
  );
}
