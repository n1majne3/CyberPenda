import { useEffect, useRef, useState } from "react";
import { Download, Trash2, X } from "lucide-react";
import { apiDelete, apiPatch, type Finding, type FindingEvidence, type FindingProofBasis, type FindingStatus } from "@/lib/api";
import { findingProofBases, isConfirmedStatusWithStaticProof } from "@/lib/findingTypes";
import { formatDateTime } from "@/lib/format";
import { Badge, Button, Card, CardDescription, CardTitle, Select, Textarea } from "@/components/ui";
import { SectionLabel, SettingsAlert } from "@/components/shared";

const statuses: FindingStatus[] = ["draft", "open", "confirmed", "fixed", "retested", "dismissed"];

function severityVariant(severity: string): "destructive" | "warning" | "info" | "outline" {
  if (severity === "critical" || severity === "high") return "destructive";
  if (severity === "medium") return "warning";
  if (severity === "low" || severity === "info") return "info";
  return "outline";
}

function TextBlock({ label, value }: { label: string; value?: string }) {
  if (!value) return null;
  return <div><SectionLabel>{label}</SectionLabel><p className="mt-1 whitespace-pre-wrap text-sm leading-6">{value}</p></div>;
}

function EditBlock({ label, value, onChange }: { label: string; value: string; onChange: (value: string) => void }) {
  return <label className="block text-xs font-medium text-muted-foreground"><SectionLabel>{label}</SectionLabel><Textarea className="mt-1 min-h-20 text-sm" value={value} onChange={(event) => onChange(event.target.value)} /></label>;
}

function findingEvidenceArtifactURL(projectId: string, findingId: string, evidenceId: string): string {
  return `/api/projects/${encodeURIComponent(projectId)}/findings/${encodeURIComponent(findingId)}/evidence/${encodeURIComponent(evidenceId)}/artifact`;
}

function isImageEvidence(item: FindingEvidence): boolean {
  return Boolean(item.artifact_ref && item.media_type?.startsWith("image/"));
}

function EvidenceCard({ projectId, findingId, item }: { projectId: string; findingId: string; item: FindingEvidence }) {
  const artifactURL = findingEvidenceArtifactURL(projectId, findingId, item.id);
  return (
    <li className="rounded-md border p-2 text-sm">
      <p className="font-medium">{item.summary}</p>
      <p className="text-xs text-muted-foreground">{item.artifact_type} · {item.artifact_ref || "inline snapshot"}</p>
      {isImageEvidence(item) && (
        <a className="mt-2 block" href={artifactURL} target="_blank" rel="noreferrer">
          <img className="evidence-image max-h-80 w-auto rounded border bg-muted object-contain" src={artifactURL} alt={item.summary} />
        </a>
      )}
      {item.sha256 && <p className="mt-1 break-all font-mono text-xs">sha256 {item.sha256}</p>}
      {item.snapshot && <pre className="mt-2 max-h-48 overflow-auto whitespace-pre-wrap rounded bg-muted p-2 text-xs">{item.snapshot}</pre>}
    </li>
  );
}

export function FindingDetailPanel({
  projectId,
  finding,
  onClose,
  onChanged,
  onDeleted,
}: {
  projectId: string;
  finding: Finding;
  onClose: () => void;
  onChanged: (next: Finding) => void;
  onDeleted: (id: string) => void;
}) {
  const [status, setStatus] = useState<FindingStatus>(finding.status);
  const [proof, setProof] = useState(finding.proof ?? "");
  const [proofBasis, setProofBasis] = useState<FindingProofBasis>(finding.proof_basis ?? "");
  const [counterevidence, setCounterevidence] = useState(finding.counterevidence ?? "");
  const [impact, setImpact] = useState(finding.impact ?? "");
  const [recommendation, setRecommendation] = useState(finding.recommendation ?? "");
  const [reproductionSteps, setReproductionSteps] = useState(finding.reproduction_steps ?? "");
  const [references, setReferences] = useState((finding.references ?? []).join("\n"));
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [errorTick, setErrorTick] = useState(0);
  const alertRef = useRef<HTMLDivElement>(null);
  const base = `/api/projects/${encodeURIComponent(projectId)}/findings/${encodeURIComponent(finding.id)}`;

  useEffect(() => {
    if (!error) return;
    if (typeof alertRef.current?.scrollIntoView === "function") {
      alertRef.current.scrollIntoView({ behavior: "smooth", block: "nearest" });
    }
  }, [error, errorTick]);

  const reportError = (message: string) => {
    setError(message);
    setErrorTick((n) => n + 1);
  };

  const saveStatus = async () => {
    setBusy(true);
    setError("");
    try {
      onChanged(await apiPatch<Finding>(base, { status, proof, proof_basis: proofBasis, counterevidence, impact, recommendation, reproduction_steps: reproductionSteps, references: references.split("\n").map((item) => item.trim()).filter(Boolean) }));
    } catch (err) {
      reportError(err instanceof Error ? err.message : "Could not update the Finding");
    } finally {
      setBusy(false);
    }
  };

  const remove = async () => {
    if (!window.confirm(`Delete Finding "${finding.title}"?`)) return;
    setBusy(true);
    setError("");
    try {
      await apiDelete(base);
      onDeleted(finding.id);
    } catch (err) {
      reportError(err instanceof Error ? err.message : "Could not delete the Finding");
    } finally {
      setBusy(false);
    }
  };

  const dirty =
    status !== finding.status ||
    proof !== (finding.proof ?? "") ||
    proofBasis !== (finding.proof_basis ?? "") ||
    counterevidence !== (finding.counterevidence ?? "") ||
    impact !== (finding.impact ?? "") ||
    recommendation !== (finding.recommendation ?? "") ||
    reproductionSteps !== (finding.reproduction_steps ?? "") ||
    references !== (finding.references ?? []).join("\n");

  const staticProofRuleConflict = isConfirmedStatusWithStaticProof(status, proofBasis);

  return (
    <Card className="mt-6" size="default">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1">
          <SectionLabel>Finding detail</SectionLabel>
          <CardTitle className="mt-2 break-words text-xl">{finding.title}</CardTitle>
          <CardDescription className="mt-1">
            Updated {formatDateTime(finding.updated_at)} · ID <span className="font-mono">{finding.id}</span>
          </CardDescription>
        </div>
        <div className="flex flex-wrap gap-2">
          <Button type="button" variant="outline" onClick={() => { window.location.href = `${base}/export?format=markdown`; }}>
            <Download className="size-3.5" />Markdown
          </Button>
          <Button type="button" variant="outline" onClick={() => { window.location.href = `${base}/export?format=json`; }}>
            <Download className="size-3.5" />JSON
          </Button>
          <Button type="button" variant="ghost" onClick={remove} disabled={busy}><Trash2 className="size-3.5" />Delete</Button>
          <Button type="button" variant="ghost" onClick={onClose}><X className="size-3.5" />Close</Button>
        </div>
      </div>
      {error && (
        <div ref={alertRef} className="sticky top-2 z-10">
          <SettingsAlert className="mb-0 bg-card shadow-sm">{error}</SettingsAlert>
        </div>
      )}
      <div className="flex flex-wrap items-end gap-3 border-y border-border py-3">
        <label className="text-xs font-medium text-muted-foreground">Lifecycle status
          <Select className="mt-1 w-44" value={status} onChange={(event) => setStatus(event.target.value as FindingStatus)}>
            {statuses.map((value) => <option key={value} value={value}>{value}</option>)}
          </Select>
        </label>
        <label className="text-xs font-medium text-muted-foreground">Proof basis
          <Select className="mt-1 w-48" value={proofBasis} onChange={(event) => setProofBasis(event.target.value as FindingProofBasis)}>
            {findingProofBases.map((item) => <option key={item.value} value={item.value}>{item.label}</option>)}
          </Select>
        </label>
        <Button type="button" disabled={busy || !dirty} onClick={saveStatus}>{busy ? "Saving…" : "Save Finding"}</Button>
        <Badge variant={severityVariant(finding.severity)}>{finding.severity}</Badge>
        {finding.category && <Badge variant="outline">{finding.category}</Badge>}
        {finding.cvss_version && <Badge variant="outline">CVSS {finding.cvss_version}</Badge>}
        {staticProofRuleConflict && (
          <p className="w-full text-xs text-warning">Confirmed, fixed, and retested Findings cannot use static, not executed proof basis.</p>
        )}
      </div>
      <div className="grid gap-5 lg:grid-cols-2">
        <div className="space-y-4">
          <TextBlock label="Summary" value={finding.summary} />
          <TextBlock label="Description" value={finding.description} />
          <EditBlock label="Proof" value={proof} onChange={setProof} />
          <EditBlock label="Counterevidence" value={counterevidence} onChange={setCounterevidence} />
          <EditBlock label="Impact" value={impact} onChange={setImpact} />
          <EditBlock label="Recommendation" value={recommendation} onChange={setRecommendation} />
          <EditBlock label="Reproduction steps" value={reproductionSteps} onChange={setReproductionSteps} />
          <EditBlock label="References, one per line" value={references} onChange={setReferences} />
          {finding.cvss_vector && <TextBlock label="CVSS vector" value={finding.cvss_vector} />}
        </div>
        <div className="space-y-5">
          <section>
            <SectionLabel>Linked Project Assets</SectionLabel>
            {finding.assets.length === 0 ? <p className="mt-1 text-sm text-muted-foreground">No linked assets.</p> : (
              <ul className="mt-2 space-y-2">{finding.assets.map((asset) => <li key={asset.asset_id} className="rounded-md border p-2 text-sm"><span className="font-medium">{asset.asset_value}</span><span className="ml-2 text-xs text-muted-foreground">{asset.asset_type}</span></li>)}</ul>
            )}
          </section>
          <section>
            <SectionLabel>FGS Fact anchors</SectionLabel>
            {finding.fact_anchors.length === 0 ? <p className="mt-1 text-sm text-muted-foreground">No linked Facts.</p> : (
              <ul className="mt-2 space-y-2">{finding.fact_anchors.map((fact) => <li key={fact.fact_key} className="rounded-md border p-2 text-sm"><p className="font-medium">{fact.fact_summary || fact.fact_key}</p><p className="font-mono text-xs text-muted-foreground">{fact.fact_key} · version {fact.fact_version}</p>{fact.fact_body && <p className="mt-1 whitespace-pre-wrap text-xs">{fact.fact_body}</p>}</li>)}</ul>
            )}
          </section>
          <section>
            <SectionLabel>Evidence</SectionLabel>
            {finding.evidence.length === 0 ? <p className="mt-1 text-sm text-muted-foreground">No evidence attached.</p> : (
              <ul className="mt-2 space-y-2">{finding.evidence.map((item) => <EvidenceCard key={item.id} projectId={projectId} findingId={finding.id} item={item} />)}</ul>
            )}
          </section>
        </div>
      </div>
    </Card>
  );
}
