import { useEffect, useState } from "react";
import { useNavigate, useParams } from "react-router-dom";
import { useTranslation } from "react-i18next";
import { AlertTriangle, Plus, Save } from "lucide-react";
import { apiGet, apiPatch, apiPost, type Project, type Scope, type ScopeExpansion } from "@/lib/api";
import { ProjectPageShell } from "@/components/ProjectPageShell";
import { Button, Card, CardTitle, CardHeader, Input, Label, Textarea, Badge, Select } from "@/components/ui";
import { ErrorState, LoadingState } from "@/components/shared";
import { mutationFocusState } from "@/lib/mutationFocus";

type ScopeDraft = {
  capabilities: string;
  domains: string;
  ips: string;
  cidrs: string;
  urls: string;
  ports: string;
  excluded: string;
  testing_limits: string;
  notes: string;
};

function toDraft(scope: Scope): ScopeDraft {
  const j = (a?: string[]) => (a ?? []).join("\n");
  return {
	capabilities: j(scope.capabilities),
    domains: j(scope.domains),
    ips: j(scope.ips),
    cidrs: j(scope.cidrs),
    urls: j(scope.urls),
    ports: j(scope.ports),
    excluded: j(scope.excluded),
    testing_limits: j(scope.testing_limits),
    notes: scope.notes ?? "",
  };
}

function fromDraft(d: ScopeDraft): Scope {
  const split = (s: string) =>
    s
      .split("\n")
      .map((x) => x.trim())
      .filter(Boolean);
  return {
    capabilities: split(d.capabilities),
    domains: split(d.domains),
    ips: split(d.ips),
    cidrs: split(d.cidrs),
    urls: split(d.urls),
    ports: split(d.ports),
    excluded: split(d.excluded),
    testing_limits: split(d.testing_limits),
    notes: d.notes.trim(),
  };
}

export function ScopeEditorPage() {
  const { t } = useTranslation();
  const { projectId } = useParams<{ projectId: string }>();
  const navigate = useNavigate();
  const [project, setProject] = useState<Project | null>(null);
  const [draft, setDraft] = useState<ScopeDraft | null>(null);
  const [defaultRunner, setDefaultRunner] = useState("sandbox");
  const [error, setError] = useState<string | null>(null);
  const [saving, setSaving] = useState(false);
  const [expansions, setExpansions] = useState<ScopeExpansion[]>([]);
  const [expansionField, setExpansionField] = useState<Exclude<keyof Scope, "notes">>("domains");
  const [expansionValue, setExpansionValue] = useState("");
  const [discoverySource, setDiscoverySource] = useState("");
  const [expansionReason, setExpansionReason] = useState("");
  const [expansionRisk, setExpansionRisk] = useState("");
  const [proposing, setProposing] = useState(false);
  const [deciding, setDeciding] = useState<string | null>(null);

  useEffect(() => {
    if (!projectId) return;
    let cancelled = false;
    (async () => {
      try {
        const [p, expansionData] = await Promise.all([
          apiGet<Project>(`/api/projects/${projectId}`),
          apiGet<{ expansions?: ScopeExpansion[] }>(`/api/projects/${projectId}/scope-expansions`),
        ]);
        if (cancelled) return;
        setProject(p);
        setDraft(toDraft(p.scope));
        setDefaultRunner(p.defaults.runner || "sandbox");
        setExpansions(expansionData.expansions ?? []);
        setError(null);
      } catch (e) {
        if (!cancelled) setError((e as Error).message);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [projectId]);

  async function save() {
    if (!draft || !projectId) return;
    setSaving(true);
    try {
      await apiPatch(`/api/projects/${projectId}`, {
        scope: fromDraft(draft),
        defaults: {
          runner: defaultRunner || undefined,
        },
      });
      setError(null);
      navigate(`/projects/${projectId}`, { state: mutationFocusState("project-next-action") });
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  async function proposeExpansion() {
    if (!projectId || !expansionValue.trim() || !discoverySource.trim() || !expansionReason.trim() || !expansionRisk.trim()) return;
    setProposing(true);
    try {
      const proposal = await apiPost<ScopeExpansion>(`/api/projects/${projectId}/scope-expansions`, {
        addition: { [expansionField]: [expansionValue.trim()] },
        discovery_source: discoverySource.trim(),
        reason: expansionReason.trim(),
        risk: expansionRisk.trim(),
      });
      setExpansions((current) => [...current, proposal]);
      setExpansionValue("");
      setDiscoverySource("");
      setExpansionReason("");
      setExpansionRisk("");
      setError(null);
    } catch (cause) {
      setError((cause as Error).message);
    } finally {
      setProposing(false);
    }
  }

  async function decideExpansion(expansionId: string, decision: "approve" | "reject") {
    if (!projectId) return;
    setDeciding(expansionId);
    try {
      const result = await apiPost<{ expansion: ScopeExpansion; project: Project }>(
        `/api/projects/${projectId}/scope-expansions/${expansionId}/${decision}`,
      );
      setExpansions((current) => current.map((item) => item.id === expansionId ? result.expansion : item));
      setProject(result.project);
      setDraft(toDraft(result.project.scope));
      setError(null);
    } catch (cause) {
      setError((cause as Error).message);
    } finally {
      setDeciding(null);
    }
  }

  if (error) {
    return (
      <ProjectPageShell>
        <ErrorState error={error} title={t("scope.loadErrorTitle")} className="max-w-2xl" />
      </ProjectPageShell>
    );
  }
  if (!project || !draft) {
    return (
      <ProjectPageShell>
        <LoadingState label={t("scope.loading")} className="max-w-2xl" />
      </ProjectPageShell>
    );
  }

  const hasDomainUrlEntry = draft.domains
    .split("\n")
    .some((line) => line.trim().includes("://"));

  const field = (key: keyof ScopeDraft, label: string, placeholder: string, warning = false, hint?: string) => (
    <div className="space-y-2">
      <Label htmlFor={`scope-${key}`} className={warning ? "flex items-center gap-2 text-warning" : undefined}>
        {warning && <AlertTriangle className="h-3.5 w-3.5" />}
        {label}
        {warning && <Badge variant="warning">{t("scope.safetyLimit")}</Badge>}
      </Label>
      <Textarea
        id={`scope-${key}`}
        name={key}
        value={draft[key]}
        onChange={(e) => setDraft({ ...draft, [key]: e.target.value })}
        placeholder={`${placeholder}…`}
        autoComplete="off"
        spellCheck={false}
      />
      {hint && <p className="text-xs text-muted-foreground">{hint}</p>}
    </div>
  );

  return (
    <ProjectPageShell
      title={t("scope.title")}
      description={t("scope.description")}
      actions={
        <Button size="sm" onClick={save} disabled={saving}>
          <Save className="h-4 w-4 mr-1" /> {saving ? t("common.saving") : t("common.save")}
        </Button>
      }
      bodyClassName="space-y-6"
    >

      <section className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        {field("capabilities", t("scope.capabilities"), "challenge_platform\nnetwork_access")}
        {field("domains", t("scope.domains"), "example.com\n*.example.com", false, hasDomainUrlEntry ? t("scope.domainsUrlHint") : undefined)}
        {field("ips", t("scope.ips"), "203.0.113.5")}
        {field("cidrs", t("scope.cidrs"), "203.0.113.0/24")}
        {field("urls", t("scope.urls"), "https://example.com/*\nhttps://example.com/admin")}
        {field("ports", t("scope.ports"), "443\n8443")}
      </section>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card as="section" className="rounded-none border-0 border-t border-border bg-transparent px-0 pt-6">
          <CardHeader>
            <CardTitle as="h2" className="flex items-center gap-2 text-warning">
              <AlertTriangle className="h-4 w-4" /> {t("scope.exclusions")}
              <Badge variant="warning">{t("scope.nonActionable")}</Badge>
            </CardTitle>
          </CardHeader>
          <div>{field("excluded", t("scope.excluded"), "admin.example.com\nmail.example.com")}</div>
        </Card>
        <Card as="section" className="rounded-none border-0 border-t border-border bg-transparent px-0 pt-6">
          <CardHeader>
            <CardTitle as="h2" className="flex items-center gap-2 text-warning">
              <AlertTriangle className="h-4 w-4" /> {t("scope.testingLimitsTitle")}
            </CardTitle>
          </CardHeader>
          <div>{field("testing_limits", t("scope.testingLimits"), "No destructive payloads\nBusiness hours only", true)}</div>
        </Card>
      </div>

      <section className="space-y-2">
          <Label htmlFor="scope-notes">{t("scope.notes")}</Label>
          <Textarea
            id="scope-notes"
            name="notes"
            value={draft.notes}
            onChange={(e) => setDraft({ ...draft, notes: e.target.value })}
            placeholder={`${t("scope.notesPlaceholder")}…`}
            autoComplete="off"
          />
      </section>

      <Card as="section" aria-label={t("scope.expansionTitle")} className="rounded-none border-0 border-t border-border bg-transparent px-0 pt-6">
        <CardHeader>
          <CardTitle as="h2">{t("scope.expansionTitle")}</CardTitle>
        </CardHeader>
        <details>
          <summary className="cursor-pointer text-sm text-muted-foreground hover:text-foreground">{t("scope.newExpansion")}</summary>
          <div className="mt-4">
        <p className="mb-4 text-sm text-muted-foreground">
          {t("scope.expansionHelp")}
        </p>
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <Label htmlFor="expansion-field">{t("scope.expansionField")}</Label>
            <Select id="expansion-field" value={expansionField} onChange={(event) => setExpansionField(event.target.value as Exclude<keyof Scope, "notes">)}>
              <option value="capabilities">{t("scope.capabilities")}</option>
              <option value="domains">{t("scope.domains")}</option>
              <option value="ips">{t("scope.ips")}</option>
              <option value="cidrs">{t("scope.cidrs")}</option>
              <option value="urls">{t("scope.urls")}</option>
              <option value="ports">{t("scope.ports")}</option>
              <option value="excluded">{t("scope.exclusions")}</option>
              <option value="testing_limits">{t("scope.testingLimitsTitle")}</option>
            </Select>
          </div>
          <div>
            <Label htmlFor="expansion-value">{t("scope.proposedAddition")}</Label>
            <Input id="expansion-value" value={expansionValue} onChange={(event) => setExpansionValue(event.target.value)} autoComplete="off" />
          </div>
          <div>
            <Label htmlFor="expansion-source">{t("scope.discoverySource")}</Label>
            <Input id="expansion-source" value={discoverySource} onChange={(event) => setDiscoverySource(event.target.value)} autoComplete="off" />
          </div>
          <div>
            <Label htmlFor="expansion-risk">{t("scope.expansionRisk")}</Label>
            <Input id="expansion-risk" value={expansionRisk} onChange={(event) => setExpansionRisk(event.target.value)} autoComplete="off" />
          </div>
          <div className="sm:col-span-2">
            <Label htmlFor="expansion-reason">{t("scope.expansionReason")}</Label>
            <Textarea id="expansion-reason" value={expansionReason} onChange={(event) => setExpansionReason(event.target.value)} autoComplete="off" />
          </div>
        </div>
        <div className="mt-3 flex justify-end">
          <Button onClick={proposeExpansion} disabled={proposing || !expansionValue.trim() || !discoverySource.trim() || !expansionReason.trim() || !expansionRisk.trim()}>
            <Plus className="mr-1 h-4 w-4" /> {proposing ? t("scope.proposing") : t("scope.proposeExpansion")}
          </Button>
        </div>
          </div>
        </details>
        {expansions.length > 0 && (
          <ul className="mt-4 divide-y divide-border border-y border-border">
            {expansions.map((expansion) => (
              <li key={expansion.id} className="space-y-2 py-3">
                <div className="flex flex-wrap items-start justify-between gap-2">
                  <div>
                    <p className="text-sm font-medium">{scopeAdditionLabel(expansion.addition)}</p>
                    <p className="text-xs text-muted-foreground">{expansion.discovery_source} · {expansion.reason} · {t("scope.riskPrefix")}: {expansion.risk}</p>
                  </div>
                  <Badge variant="outline">{expansion.status}</Badge>
                </div>
                {expansion.status === "proposed" && (
                  <div className="flex gap-2">
                    <Button size="sm" onClick={() => decideExpansion(expansion.id, "approve")} disabled={deciding === expansion.id}>{t("scope.approve")}</Button>
                    <Button size="sm" variant="outline" onClick={() => decideExpansion(expansion.id, "reject")} disabled={deciding === expansion.id}>{t("scope.reject")}</Button>
                  </div>
                )}
              </li>
            ))}
          </ul>
        )}
      </Card>


      <details className="rounded-lg border border-border p-4">
        <summary className="cursor-pointer text-sm font-medium">{t("scope.projectDefaults")}</summary>
        <div className="mt-4">
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <div>
            <Label htmlFor="scope-default-runner">{t("scope.defaultRunner")}</Label>
            <Select
              id="scope-default-runner"
              name="default_runner"
              value={defaultRunner}
              onChange={(e) => setDefaultRunner(e.target.value)}
            >
              <option value="sandbox">sandbox</option>
              <option value="host">host</option>
            </Select>
          </div>
        </div>
        </div>
      </details>
    </ProjectPageShell>
  );
}

function scopeAdditionLabel(addition: Scope): string {
  const values = Object.entries(addition)
    .filter(([, value]) => Array.isArray(value))
    .flatMap(([field, value]) => (value as string[]).map((item) => `${field}: ${item}`));
  return values.join(", ");
}
