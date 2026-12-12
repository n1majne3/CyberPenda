import { useCallback, useEffect, useState } from "react";
import { Link, useParams } from "react-router-dom";
import { Download, FileText, RefreshCw, Save, Upload } from "lucide-react";
import { apiGet, apiPost, apiPut } from "@/lib/api";
import type { ReportDocumentInput, ReportSnapshot } from "@/lib/reportTypes";
import { ProjectPageShell } from "@/components/ProjectPageShell";
import { Badge, Button, Card, CardDescription, CardTitle, Input, Textarea } from "@/components/ui";
import { ErrorState, LoadingState } from "@/components/shared";

function statusVariant(status: ReportSnapshot["status"]): "success" | "warning" | "destructive" | "outline" {
  if (status === "pdf_rendered") return "success";
  if (status === "pdf_unavailable") return "warning";
  if (status === "pdf_failed") return "destructive";
  return "outline";
}

export function ReportStudioPage() {
  const { projectId = "" } = useParams<{ projectId: string }>();
  const [reportDocument, setReportDocument] = useState<ReportDocumentInput>();
  const [snapshots, setSnapshots] = useState<ReportSnapshot[]>([]);
  const [loading, setLoading] = useState(true);
  const [busy, setBusy] = useState<"save" | "render" | "import" | "">("");
  const [error, setError] = useState("");
  const [notice, setNotice] = useState("");
  const [previewVersion, setPreviewVersion] = useState(0);
  const base = `/api/projects/${encodeURIComponent(projectId)}`;

  const load = useCallback(async () => {
    const [documentResult, snapshotResult] = await Promise.all([
      apiGet<ReportDocumentInput>(`${base}/report/document`),
      apiGet<{ snapshots?: ReportSnapshot[] }>(`${base}/report/snapshots`),
    ]);
    setReportDocument(documentResult);
    setSnapshots(snapshotResult.snapshots ?? []);
  }, [base]);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      setLoading(true);
      try {
        await load();
        if (!cancelled) setError("");
      } catch (cause) {
        if (!cancelled) setError(cause instanceof Error ? cause.message : "Couldn't load report");
      } finally {
        if (!cancelled) setLoading(false);
      }
    })();
    return () => { cancelled = true; };
  }, [load]);

  function updateSection(id: string, markdown: string) {
    setReportDocument((current) => current ? {
      ...current,
      sections: (current.sections ?? []).map((section) => section.id === id ? { ...section, markdown } : section),
    } : current);
  }

  async function save() {
    if (!reportDocument) return;
    setBusy("save");
    setNotice("");
    try {
      const saved = await apiPut<ReportDocumentInput>(`${base}/report/document`, reportDocument);
      setReportDocument(saved);
      setPreviewVersion((value) => value + 1);
      setNotice("Report document saved.");
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Couldn't save report");
    } finally {
      setBusy("");
    }
  }


  async function importNessus(file: File | undefined) {
    if (!file) return;
    setBusy("import");
    setNotice("");
    try {
      const response = await fetch(`${base}/report/import/nessus`, { method: "POST", body: file });
      const body = await response.json().catch(() => ({})) as { created?: number; updated?: number; error?: string };
      if (!response.ok) throw new Error(body.error || "Couldn't import Nessus report");
      setNotice(`Nessus import complete: ${body.created ?? 0} created, ${body.updated ?? 0} updated. Render a snapshot to include the imported Findings.`);
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Couldn't import Nessus report");
    } finally {
      setBusy("");
    }
  }

  async function renderSnapshot() {
    if (!reportDocument) return;
    setBusy("render");
    setNotice("");
    try {
      await apiPut<ReportDocumentInput>(`${base}/report/document`, reportDocument);
      const snapshot = await apiPost<ReportSnapshot>(`${base}/report/render`, { pdf: true });
      setSnapshots((current) => [snapshot, ...current.filter((item) => item.id !== snapshot.id)]);
      setPreviewVersion((value) => value + 1);
      setNotice(snapshot.status === "pdf_rendered" ? `Snapshot ${snapshot.revision} rendered with PDF.` : `Snapshot ${snapshot.revision} rendered. PDF: ${snapshot.error || snapshot.status}.`);
      setError("");
    } catch (cause) {
      setError(cause instanceof Error ? cause.message : "Couldn't render report");
    } finally {
      setBusy("");
    }
  }

  return (
    <ProjectPageShell
      title="Report"
      description="Structured Findings, editable report sections, deterministic HTML, and immutable PDF snapshots."
      actions={<div className="flex gap-2">
        <Button size="sm" variant="outline" disabled={busy !== ""} onClick={save}><Save className="size-3.5" />{busy === "save" ? "Saving…" : "Save"}</Button>
        <Button size="sm" disabled={busy !== ""} onClick={renderSnapshot}><RefreshCw className="size-3.5" />{busy === "render" ? "Rendering…" : "Render snapshot"}</Button>
      </div>}
      bodyClassName="grid gap-5 xl:grid-cols-[420px_minmax(0,1fr)]"
    >
      <div className="space-y-5">
        {loading && <LoadingState label="Loading report document" />}
        {error && <ErrorState error={error} title="Report operation failed" />}
        {notice && <p className="rounded-lg border border-success/25 bg-success/10 px-3 py-2 text-sm text-success">{notice}</p>}
        {reportDocument && (
          <Card>
            <CardTitle>Report document</CardTitle>
            <CardDescription>Markdown sections remain editable. Findings stay structured and are inserted during rendering.</CardDescription>
            <label className="grid gap-1 text-sm font-medium">Title
              <Input value={reportDocument.title} onChange={(event) => setReportDocument({ ...reportDocument, title: event.target.value })} />
            </label>
            {(reportDocument.sections ?? []).map((section) => (
              <label key={section.id} className="grid gap-1 text-sm font-medium">{section.title}
                <Textarea value={section.markdown} onChange={(event) => updateSection(section.id, event.target.value)} rows={section.id === "appendix" ? 5 : 8} className="font-mono text-xs" placeholder={`Write ${section.title} in Markdown`} />
              </label>
            ))}
            <div className="border-t border-border pt-3">
              <label className="inline-flex cursor-pointer items-center gap-2 rounded-md border border-border px-3 py-2 text-sm font-medium hover:bg-muted">
                <Upload className="size-3.5" />{busy === "import" ? "Importing…" : "Import Nessus XML"}
                <input type="file" accept=".xml,application/xml,text/xml" className="sr-only" disabled={busy !== ""} onChange={(event) => { void importNessus(event.target.files?.[0]); event.target.value = ""; }} />
              </label>
              <p className="mt-2 text-xs text-muted-foreground">Creates or updates traceable draft Findings from Nessus ReportItems and retains the raw XML artifact.</p>
            </div>
            <p className="text-xs text-muted-foreground">Edit Finding content in <Link className="underline" to={`/projects/${projectId}/findings`}>Findings</Link>. Rendering validates and orders the current structured records.</p>
          </Card>
        )}
        <Card>
          <CardTitle>Immutable snapshots</CardTitle>
          {snapshots.length === 0 ? <CardDescription>No snapshots rendered yet.</CardDescription> : (
            <ul className="divide-y divide-border border-y border-border">
              {snapshots.map((snapshot) => {
                const downloadBase = `${base}/report/snapshots/${snapshot.id}/download`;
                return <li key={snapshot.id} className="space-y-2 py-3">
                  <div className="flex flex-wrap items-center gap-2">
                    <span className="text-sm font-medium">Revision {snapshot.revision}</span>
                    <Badge variant={statusVariant(snapshot.status)}>{snapshot.status}</Badge>
                    {snapshot.renderer && <Badge variant="outline">{snapshot.renderer}</Badge>}
                  </div>
                  <p className="font-mono text-xs text-muted-foreground">{new Date(snapshot.created_at).toLocaleString()} · {snapshot.document_sha256.slice(0, 16)}</p>
                  {snapshot.error && <p className="text-xs text-warning">{snapshot.error}</p>}
                  <div className="flex flex-wrap gap-2">
                    <Button size="sm" variant="outline" onClick={() => { window.location.href = `${downloadBase}?format=html`; }}><Download className="size-3.5" />HTML</Button>
                    <Button size="sm" variant="outline" disabled={snapshot.status !== "pdf_rendered"} onClick={() => { window.location.href = `${downloadBase}?format=pdf`; }}><FileText className="size-3.5" />PDF</Button>
                    <Button size="sm" variant="outline" onClick={() => { window.location.href = `${downloadBase}?format=json`; }}><Download className="size-3.5" />JSON</Button>
                  </div>
                </li>;
              })}
            </ul>
          )}
        </Card>
      </div>
      <Card className="min-h-[70vh] overflow-hidden p-0">
        <div className="border-b border-border px-4 py-3">
          <CardTitle>Print preview</CardTitle>
          <CardDescription>Server-rendered report HTML. Raw Markdown HTML is omitted.</CardDescription>
        </div>
        <iframe key={previewVersion} title="Report print preview" src={`${base}/report/preview?v=${previewVersion}`} className="h-[78vh] w-full bg-white" sandbox="allow-same-origin" />
      </Card>
    </ProjectPageShell>
  );
}
