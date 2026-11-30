import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import { useParams } from "react-router-dom";
import { ArrowUpDown, Eye, Globe2, Search, ShieldAlert, Trash2 } from "lucide-react";
import { apiDelete, apiGet, apiPut, type Project, type TrafficExchange, type TrafficExchangeList, type TrafficPolicy } from "@/lib/api";
import { ProjectPageShell } from "@/components/ProjectPageShell";
import { Badge, Button, Card, CardDescription, CardTitle, Input, Select } from "@/components/ui";
import { RichEmptyState, SettingsAlert } from "@/components/shared";
import { formatDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";

function statusVariant(status: number): "success" | "warning" | "destructive" | "outline" {
  if (status >= 200 && status < 300) return "success";
  if (status >= 400) return "destructive";
  if (status > 0) return "warning";
  return "outline";
}

function ownerLabel(exchange: TrafficExchange): string {
  if (exchange.owner_kind === "task") return `Task ${exchange.task_id.slice(0, 8)}`;
  if (exchange.owner_kind === "session") return `Session ${exchange.session_id.slice(0, 8)}`;
  return "Operator";
}

function targetLabel(exchange: TrafficExchange): string {
  return `${exchange.host}${exchange.path || "/"}${exchange.query ? `?${exchange.query}` : ""}`;
}

function trafficFilters(query: string, method: string, statusClass: string): URLSearchParams {
  const filters = new URLSearchParams();
  if (query.trim()) filters.set("q", query.trim());
  if (method !== "all") filters.set("method", method);
  if (statusClass !== "all") filters.set("status_class", statusClass);
  filters.set("limit", "200");
  return filters;
}

async function fetchTraffic(projectId: string, filters: URLSearchParams): Promise<[Project, TrafficExchange[], TrafficPolicy]> {
  const suffix = filters.size ? `?${filters.toString()}` : "";
  const [project, list, policy] = await Promise.all([
    apiGet<Project>(`/api/projects/${projectId}`),
    apiGet<TrafficExchangeList>(`/api/projects/${projectId}/traffic/exchanges${suffix}`),
    apiGet<TrafficPolicy>(`/api/projects/${projectId}/traffic/policy`),
  ]);
  return [project, list.exchanges ?? [], policy];
}

function HeaderList({ title, headers }: { title: string; headers: Record<string, string[]> }) {
  const entries = Object.entries(headers ?? {});
  return (
    <div>
      <div className="mb-1 text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground">{title}</div>
      {entries.length === 0 ? (
        <div className="text-sm text-muted-foreground">No headers recorded.</div>
      ) : (
        <dl className="space-y-1 text-sm">
          {entries.map(([name, values]) => (
            <div key={name} className="grid gap-1 sm:grid-cols-[180px_1fr]">
              <dt className="font-medium">{name}</dt>
              <dd className="break-all font-mono text-xs text-muted-foreground">{values.join(", ")}</dd>
            </div>
          ))}
        </dl>
      )}
    </div>
  );
}

function BodyBlock({ title, body, bytes, truncated }: { title: string; body: string; bytes: number; truncated: boolean }) {
  return (
    <div>
      <div className="mb-1 flex items-center gap-2 text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground">
        {title}
        <span className="normal-case tracking-normal">{bytes} bytes{truncated ? " · truncated" : ""}</span>
      </div>
      {body ? (
        <pre className="max-h-72 overflow-auto rounded-md border bg-muted/40 p-3 text-xs whitespace-pre-wrap break-all">{body}</pre>
      ) : (
        <div className="text-sm text-muted-foreground">No body recorded.</div>
      )}
    </div>
  );
}

export function TrafficPage() {
  const { projectId = "" } = useParams<{ projectId: string }>();
  return <TrafficProjectPage key={projectId} projectId={projectId} />;
}

function TrafficProjectPage({ projectId }: { projectId: string }) {
  const [project, setProject] = useState<Project>();
  const [exchanges, setExchanges] = useState<TrafficExchange[]>([]);
  const [policy, setPolicy] = useState<TrafficPolicy>();
  const [selectedID, setSelectedID] = useState("");
  const [query, setQuery] = useState("");
  const [method, setMethod] = useState("all");
  const [statusClass, setStatusClass] = useState("all");
  const [loading, setLoading] = useState(true);
  const [hasMore, setHasMore] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const viewVersion = useRef(0);

  const load = useCallback(async (shouldApply: () => boolean = () => true) => {
    if (!projectId) return false;
    const [nextProject, nextExchanges, nextPolicy] = await fetchTraffic(projectId, trafficFilters(query, method, statusClass));
    if (!shouldApply()) return false;
    setProject(nextProject);
    setExchanges(nextExchanges);
    setHasMore(nextExchanges.length === 200);
    setPolicy(nextPolicy);
    setSelectedID((current) => current && nextExchanges.some((item) => item.id === current) ? current : nextExchanges[0]?.id ?? "");
    return true;
  }, [method, projectId, query, statusClass]);

  useEffect(() => {
    let cancelled = false;
    const version = viewVersion.current;
    (async () => {
      setLoading(true);
      try {
        const applied = await load(() => !cancelled && viewVersion.current === version);
        if (!cancelled && applied && viewVersion.current === version) setError("");
      } catch (err) {
        if (!cancelled && viewVersion.current === version) setError(err instanceof Error ? err.message : "Cannot load HTTP traffic");
      } finally {
        if (!cancelled && viewVersion.current === version) setLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [load]);

  const selected = useMemo(() => exchanges.find((item) => item.id === selectedID), [exchanges, selectedID]);

  const loadMore = async () => {
    const oldest = exchanges[exchanges.length - 1];
    if (!oldest) return;
    const version = viewVersion.current;
    setBusy(true);
    try {
      const filters = trafficFilters(query, method, statusClass);
      filters.set("before_created_at", oldest.created_at);
      filters.set("before_id", oldest.id);
      const result = await apiGet<TrafficExchangeList>(`/api/projects/${projectId}/traffic/exchanges?${filters.toString()}`);
      if (viewVersion.current !== version) return;
      const next = result.exchanges ?? [];
      setExchanges((current) => [...current, ...next.filter((item) => !current.some((existing) => existing.id === item.id))]);
      setHasMore(next.length === 200);
    } catch (err) {
      if (viewVersion.current === version) setError(err instanceof Error ? err.message : "Cannot load older HTTP traffic");
    } finally {
      setBusy(false);
    }
  };

  const toggleRecording = async () => {
    if (!policy) return;
    setBusy(true);
    setError("");
    try {
      const next = await apiPut<TrafficPolicy>(`/api/projects/${projectId}/traffic/policy`, { enabled: !policy.enabled });
      setPolicy(next);
      setNotice(next.enabled ? "HTTP traffic recording is enabled." : "HTTP traffic recording is disabled.");
    } catch (err) {
      setError(err instanceof Error ? err.message : "Cannot update recording policy");
    } finally {
      setBusy(false);
    }
  };

  const deleteSelected = async () => {
    if (!selected) return;
    setBusy(true);
    setError("");
    try {
      const version = viewVersion.current;
      await apiDelete(`/api/projects/${projectId}/traffic/exchanges/${encodeURIComponent(selected.id)}`);
      setNotice("HTTP traffic exchange deleted.");
      if (viewVersion.current === version) {
        await load(() => viewVersion.current === version);
      }
    } catch (err) {
      setError(err instanceof Error ? err.message : "Cannot delete HTTP traffic exchange");
    } finally {
      setBusy(false);
    }
  };

  return (
    <ProjectPageShell
      title={project?.name ?? "Traffic"}
      description="Project HTTP traffic evidence. Recording is local, masked before storage, and never includes model provider or web search traffic."
      actions={(
        <Button type="button" variant={policy?.enabled ? "destructive" : "default"} size="sm" onClick={toggleRecording} disabled={busy || !policy}>
          {policy?.enabled ? "Disable recording" : "Enable recording"}
        </Button>
      )}
    >
      {error && <SettingsAlert>{error}</SettingsAlert>}
      {notice && <div role="status" className="mb-4 rounded-lg border border-success/20 bg-success/5 px-3 py-2 text-sm text-success">{notice}</div>}
      <div className="mb-4 grid gap-3 lg:grid-cols-[1fr_150px_150px]">
        <label className="relative block">
          <Search className="pointer-events-none absolute left-3 top-2.5 h-4 w-4 text-muted-foreground" />
          <Input value={query} onChange={(event) => { viewVersion.current += 1; setQuery(event.target.value); }} placeholder="Search URL, host, method, task, or continuation" className="pl-9" />
        </label>
        <Select value={method} onChange={(event) => { viewVersion.current += 1; setMethod(event.target.value); }} aria-label="HTTP method filter">
          <option value="all">All methods</option>
          {['GET','POST','PUT','PATCH','DELETE','HEAD','OPTIONS'].map((value) => <option key={value} value={value}>{value}</option>)}
        </Select>
        <Select value={statusClass} onChange={(event) => { viewVersion.current += 1; setStatusClass(event.target.value); }} aria-label="Response status filter">
          <option value="all">All responses</option>
          {[2,3,4,5].map((value) => <option key={value} value={String(value)}>{value}xx</option>)}
        </Select>
      </div>

      <div className="mb-4 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
        <Badge variant={policy?.enabled ? "success" : "warning"}>{policy?.enabled ? "Recording enabled" : "Recording disabled"}</Badge>
        {policy?.defaulted && <Badge variant="outline">Default policy</Badge>}
        <Badge variant="info">{exchanges.length} exchanges</Badge>
        <span>Save-all default · manual delete · local masking</span>
      </div>

      <div className="grid gap-4 xl:grid-cols-[minmax(0,1.25fr)_minmax(380px,0.75fr)]">
        <Card>
          <div className="flex items-center justify-between gap-3">
            <div>
              <CardTitle>Recorded exchanges</CardTitle>
              <CardDescription>Newest first. Provider and web search traffic is excluded before storage.</CardDescription>
            </div>
            <ArrowUpDown className="h-4 w-4 text-muted-foreground" />
          </div>
          {loading ? (
            <div className="py-10 text-center text-sm text-muted-foreground">Loading traffic…</div>
          ) : exchanges.length === 0 ? (
            <RichEmptyState icon={<Globe2 className="h-5 w-5" />} title="No HTTP traffic recorded" description="When a Runtime records an HTTP exchange, the masked evidence appears here." />
          ) : (
            <div className="overflow-x-auto">
              <table className="w-full min-w-[760px] text-left text-sm">
                <thead className="border-b text-xs text-muted-foreground">
                  <tr>
                    <th className="py-2 pr-3 font-medium">Method</th>
                    <th className="py-2 pr-3 font-medium">Target</th>
                    <th className="py-2 pr-3 font-medium">Status</th>
                    <th className="py-2 pr-3 font-medium">Owner</th>
                    <th className="py-2 pr-3 font-medium">Started</th>
                  </tr>
                </thead>
                <tbody>
                  {exchanges.map((exchange) => (
                    <tr
                      key={exchange.id}
                      className={cn("cursor-pointer border-b last:border-0 hover:bg-muted/40", selectedID === exchange.id && "bg-muted/60")}
                      onClick={() => setSelectedID(exchange.id)}
                    >
                      <td className="py-3 pr-3 font-mono text-xs font-semibold">{exchange.method}</td>
                      <td className="max-w-[360px] truncate py-3 pr-3" title={exchange.url}>
                        <button type="button" className="max-w-full truncate text-left focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring" onClick={() => setSelectedID(exchange.id)}>
                          {targetLabel(exchange)}
                        </button>
                      </td>
                      <td className="py-3 pr-3"><Badge variant={statusVariant(exchange.response_status)}>{exchange.response_status || "error"}</Badge></td>
                      <td className="py-3 pr-3 text-muted-foreground">{ownerLabel(exchange)}</td>
                      <td className="py-3 pr-3 text-xs text-muted-foreground">{formatDateTime(exchange.started_at)}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
          {hasMore && (
            <div className="mt-3 flex justify-center">
              <Button type="button" variant="outline" size="sm" onClick={loadMore} disabled={busy}>Load older exchanges</Button>
            </div>
          )}
        </Card>

        <Card>
          <div className="flex items-start justify-between gap-3">
            <div>
              <CardTitle>Exchange detail</CardTitle>
              <CardDescription>Masked request and response evidence.</CardDescription>
            </div>
            {selected && (
              <Button type="button" variant="destructive" size="sm" onClick={deleteSelected} disabled={busy}>
                <Trash2 className="mr-1 h-3.5 w-3.5" /> Delete
              </Button>
            )}
          </div>
          {!selected ? (
            <div className="flex flex-col items-center gap-2 py-10 text-center text-sm text-muted-foreground">
              <Eye className="h-5 w-5" />
              Select an exchange to inspect its evidence.
            </div>
          ) : (
            <div className="space-y-5">
              <div>
                <div className="mb-1 text-[11px] font-medium uppercase tracking-[0.12em] text-muted-foreground">Request</div>
                <div className="break-all rounded-md border bg-muted/40 p-3 font-mono text-xs">
                  <span className="font-semibold">{selected.method}</span> {selected.url}
                </div>
                <div className="mt-2 grid gap-2 text-xs text-muted-foreground sm:grid-cols-2">
                  <span>Status <strong className="text-foreground">{selected.response_status || "—"}</strong></span>
                  <span>Duration <strong className="text-foreground">{selected.duration_ms} ms</strong></span>
                  <span>Owner <strong className="text-foreground">{ownerLabel(selected)}</strong></span>
                  <span>Masker <strong className="text-foreground">{selected.masker}</strong></span>
                </div>
                {selected.error && <div className="mt-2 flex items-center gap-1 text-xs text-destructive"><ShieldAlert className="h-3.5 w-3.5" /> {selected.error}</div>}
              </div>
              {selected.masked_fields.length > 0 && (
                <div className="rounded-md border border-warning/25 bg-warning/10 p-3 text-xs text-warning">
                  Masked before storage: {selected.masked_fields.join(", ")}
                </div>
              )}
              <HeaderList title="Request headers" headers={selected.request_headers} />
              <BodyBlock title="Request body" body={selected.request_body} bytes={selected.request_body_bytes} truncated={selected.request_body_truncated} />
              <HeaderList title="Response headers" headers={selected.response_headers} />
              <BodyBlock title="Response body" body={selected.response_body} bytes={selected.response_body_bytes} truncated={selected.response_body_truncated} />
              <div className="grid gap-1 text-xs text-muted-foreground">
                <span>Exchange ID: <span className="font-mono">{selected.id}</span></span>
                {selected.task_id && <span>Task: <span className="font-mono">{selected.task_id}</span></span>}
                {selected.continuation_id && <span>Continuation: <span className="font-mono">{selected.continuation_id}</span></span>}
                {selected.asset_id && <span>Linked Asset: <span className="font-mono">{selected.asset_id}</span></span>}
                <span>Recorded: {formatDateTime(selected.created_at)}</span>
              </div>
            </div>
          )}
        </Card>
      </div>
    </ProjectPageShell>
  );
}
