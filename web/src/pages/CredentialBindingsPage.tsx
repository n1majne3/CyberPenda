import { useCallback, useEffect, useMemo, useState } from "react";
import { KeyRound, LoaderCircle, Plus, RefreshCw, Search } from "lucide-react";
import { useParams } from "react-router-dom";
import { apiGet, apiPut, apiDelete, type CredentialBinding, type ModelProvider, type RuntimeProfile } from "@/lib/api";
import { Button } from "@/components/ui";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { ProjectPageShell } from "@/components/ProjectPageShell";
import { SettingsAlert, SettingsPageHeader, SettingsPanel, SettingsSplitLayout, SettingsPageShell } from "@/components/shared";
import { SettingsListColumn } from "@/components/settingsLibrary";
import { credentialBindingsPath, isModelKeyBinding, loadCredentialBindings, modelCredentialEnvNames, projectCredentialBindingsForManagement } from "@/lib/projectCredentialBindings";
import { cn } from "@/lib/utils";
import { CredentialBindingDetails } from "./CredentialBindingDetails";
import { CredentialBindingsTable } from "./CredentialBindingsTable";
import { CredentialBindingCreatePane, CredentialBindingEditPane } from "./CredentialBindingForms";

type StatusFilter = "all" | "active" | "disabled";
type SourceFilter = "all" | "env" | "literal";

const emptyForm = { credential_ref: "", kind: "literal", value: "", destination_env: "" };

export function ProjectCredentialBindingsPage() {
  const { projectId } = useParams<{ projectId: string }>();
  return projectId ? <CredentialBindingsPage key={projectId} projectId={projectId} /> : null;
}

export function CredentialBindingsPage({ projectId }: { projectId?: string }) {
  const path = credentialBindingsPath(projectId);
  const [bindings, setBindings] = useState<CredentialBinding[]>([]);
  const [profiles, setProfiles] = useState<RuntimeProfile[]>([]);
  const [modelProviders, setModelProviders] = useState<ModelProvider[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [saving, setSaving] = useState(false);
  const [form, setForm] = useState(emptyForm);
  const [query, setQuery] = useState("");
  const [statusFilter, setStatusFilter] = useState<StatusFilter>("all");
  const [sourceFilter, setSourceFilter] = useState<SourceFilter>("all");
  const [confirmDelete, setConfirmDelete] = useState<{ id: string; credentialRef: string } | null>(null);
  const [editing, setEditing] = useState<CredentialBinding | null>(null);
  const [loading, setLoading] = useState(true);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const modelKeys = modelCredentialEnvNames(modelProviders);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const [d, p, providers] = await Promise.all([
        loadCredentialBindings(projectId),
        apiGet<{ profiles: RuntimeProfile[] }>("/api/runtime-profiles"),
        apiGet<{ providers: ModelProvider[] }>("/api/model-providers"),
      ]);
      setBindings(projectId ? projectCredentialBindingsForManagement(d.global, d.project, modelCredentialEnvNames(providers.providers ?? [])) : d.global);
      setProfiles(p.profiles ?? []);
      setModelProviders(providers.providers ?? []);
      setError(null);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [projectId]);

  /* eslint-disable react-hooks/set-state-in-effect */
  useEffect(() => {
    load();
  }, [load]);
  /* eslint-enable react-hooks/set-state-in-effect */

  function startCreate(binding?: CredentialBinding) {
    setForm(binding ? {
      ...emptyForm,
      credential_ref: binding.credential_ref,
      kind: binding.source.kind || emptyForm.kind,
      destination_env: binding.source.destination_env ?? "",
    } : emptyForm);
    setEditing(null);
    setCreating(true);
  }

  function cancelCreate() {
    setForm(emptyForm);
    setCreating(false);
  }

  function startEdit(binding: CredentialBinding) {
    if (isProtectedProjectBinding(binding)) return;
    if (projectId && binding.scope === "global") {
      startCreate(binding);
      return;
    }
    setSelectedId(binding.id);
    setCreating(false);
    setEditing(binding);
    setForm({
      credential_ref: binding.credential_ref,
      kind: binding.source.kind || emptyForm.kind,
      value: binding.source.kind === "env" ? (binding.source.value ?? "") : "",
      destination_env: binding.source.destination_env ?? "",
    });
  }

  function cancelEdit() {
    setEditing(null);
    setForm(emptyForm);
  }

  function hasProtectedGlobalBinding(ref: string) {
    const inherited = bindings.find((binding) => binding.scope === "global" && binding.credential_ref === ref);
    return !!inherited && isModelKeyBinding(inherited, modelKeys);
  }

  function isProtectedProjectBinding(binding: CredentialBinding) {
    return !!projectId && (isModelKeyBinding(binding, modelKeys) || hasProtectedGlobalBinding(binding.credential_ref));
  }

  function canSaveProjectBinding(ref: string, destinationEnv: string) {
    if (!projectId) return true;
    if (modelKeys.has(ref) || modelKeys.has(destinationEnv) || hasProtectedGlobalBinding(ref)) {
      setError("Model Provider and runtime authentication credentials are managed globally.");
      return false;
    }
    return true;
  }

  async function saveEdit() {
    if (!editing) return;
    const destinationEnv =
      form.kind === "env"
        ? (form.destination_env.trim() || form.value.trim())
        : form.destination_env.trim();
    const trimmedValue = form.value.trim();
    const value = form.kind === "literal" && !trimmedValue ? "[configured]" : trimmedValue;
    if (!canSaveProjectBinding(editing.credential_ref, destinationEnv)) return;
    setSaving(true);
    setError(null);
    try {
      await apiPut(path, {
        credential_ref: editing.credential_ref,
        disabled: projectId ? false : editing.disabled ?? false,
        source: { kind: form.kind, value, destination_env: destinationEnv },
      });
      setEditing(null);
      setForm(emptyForm);
      await load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  async function create() {
    const destinationEnv =
      form.kind === "env"
        ? (form.destination_env.trim() || form.value.trim())
        : form.destination_env.trim();
    const ref = form.credential_ref.trim();
    if (!ref || !form.value.trim() || !destinationEnv || !canSaveProjectBinding(ref, destinationEnv)) return;
    setSaving(true);
    setError(null);
    try {
      await apiPut(path, {
        credential_ref: ref,
        source: { kind: form.kind, value: form.value.trim(), destination_env: destinationEnv },
      });
      setForm(emptyForm);
      setCreating(false);
      await load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  async function remove(id: string) {
    setError(null);
    try {
      await apiDelete(`${path}/${encodeURIComponent(id)}`);
      await load();
    } catch (e) {
      setError((e as Error).message);
    }
  }

  async function disableForProject(binding: CredentialBinding) {
    if (!projectId || isProtectedProjectBinding(binding)) return;
    setSaving(true);
    setError(null);
    try {
      await apiPut(path, {
        credential_ref: binding.credential_ref,
        disabled: true,
        source: binding.scope === "project" ? binding.source : {},
      });
      await load();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setSaving(false);
    }
  }

  function profilesUsingRef(ref: string): string[] {
    return profiles
      .filter((p) => (p.fields.credential_refs ?? []).includes(ref))
      .map((p) => p.name);
  }

  function modelProviderForRef(ref: string): ModelProvider | undefined {
    return modelProviders.find((provider) => provider.api_key_env === ref);
  }

  const activeCount = useMemo(() => bindings.filter((b) => !b.disabled).length, [bindings]);
  const disabledCount = bindings.length - activeCount;

  const filteredBindings = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return bindings.filter((binding) => {
      if (statusFilter === "active" && binding.disabled) return false;
      if (statusFilter === "disabled" && !binding.disabled) return false;
      if (sourceFilter !== "all" && binding.source.kind !== sourceFilter) return false;
      if (!needle) return true;
      const provider = modelProviders.find((item) => item.api_key_env === binding.credential_ref);
      const usedBy = profiles
        .filter((profile) => (profile.fields.credential_refs ?? []).includes(binding.credential_ref))
        .map((profile) => profile.name);
      const haystack = [
        binding.credential_ref,
        binding.scope,
        binding.source.kind,
        binding.source.value ?? "",
        provider?.name ?? "",
        usedBy.join(" "),
      ]
        .join(" ")
        .toLowerCase();
      return haystack.includes(needle);
    });
  }, [bindings, query, statusFilter, sourceFilter, modelProviders, profiles]);

  const selectedBinding = filteredBindings.find((binding) => binding.id === selectedId) ?? filteredBindings[0];

  const sourceValueLabel =
    form.kind === "env" ? "Host environment variable name" : "Secret value";

  const destinationEnvRequired = form.kind !== "env";

  const editingLiteralKeep =
    editing !== null && form.kind === "literal" && editing.source.kind === "literal";
  const editValueMissing = !form.value.trim() && !editingLiteralKeep;
  const editSaveDisabled =
    !editing || editValueMissing || (destinationEnvRequired && !form.destination_env.trim());

  const PageShell = projectId ? ProjectPageShell : SettingsPageShell;
  return (
    <PageShell>
      <SettingsPageHeader
        className="mb-4 shrink-0"
        title={projectId ? "Project credentials" : "Credentials"}
        description={projectId
          ? "Manage credentials for this project's Tasks. A project binding replaces the global binding with the same reference."
          : "References and sources only. Secret values are never shown."}
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <Button variant="outline" onClick={() => load()} aria-label="Refresh credentials">
              <RefreshCw className="h-4 w-4" /> Refresh
            </Button>
            <Button onClick={() => startCreate()} aria-label="New binding">
              <Plus className="h-4 w-4" /> New binding
            </Button>
          </div>
        }
      />

      {error && <SettingsAlert className="mb-3 shrink-0">{error}</SettingsAlert>}

      <div className="mb-7 flex flex-wrap items-center gap-2">
            <div className="flex rounded-lg border border-input p-0.5" role="group" aria-label="Filter by status">
              {(
                [
                  ["all", "All", bindings.length],
                  ["active", "Active", activeCount],
                  ["disabled", "Disabled", disabledCount],
                ] as const
              ).map(([id, label, count]) => (
                <button
                  key={id}
                  type="button"
                  onClick={() => setStatusFilter(id)}
                  aria-pressed={statusFilter === id}
                  className={cn(
                    "rounded-md px-2.5 py-1 text-xs",
                    statusFilter === id
                      ? "bg-card font-medium text-foreground shadow-sm"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {label} {count}
                </button>
              ))}
            </div>
            <div className="flex rounded-lg border border-input p-0.5" role="group" aria-label="Filter by source kind">
              {(
                [
                  ["all", "Any source"],
                  ["env", "env"],
                  ["literal", "literal"],
                ] as const
              ).map(([id, label]) => (
                <button
                  key={id}
                  type="button"
                  onClick={() => setSourceFilter(id)}
                  aria-pressed={sourceFilter === id}
                  className={cn(
                    "rounded-md px-2.5 py-1 text-xs",
                    sourceFilter === id
                      ? "bg-secondary font-medium"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {label}
                </button>
              ))}
            </div>
            <div className="order-first mr-auto flex h-8 w-[220px] items-center gap-2 rounded-md border border-input bg-background px-2">
              <Search className="h-3.5 w-3.5 text-muted-foreground" />
              <input
                id="credentials-search"
                name="credentials_search"
                value={query}
                onChange={(event) => setQuery(event.target.value)}
                placeholder="Search ref, source, provider, or profile…"
                aria-label="Search credentials"
                autoComplete="off"
                spellCheck={false}
                className="w-full bg-transparent text-xs outline-none placeholder:text-muted-foreground"
              />
            </div>
          </div>
      <SettingsSplitLayout data-testid="credential-bindings-settings-layout" className="lg:grid-cols-[240px_minmax(0,1fr)]">
        <SettingsListColumn data-testid="credential-bindings-settings-list">
          {loading ? (
            <SettingsPanel className="items-center justify-center py-12 text-center lg:min-h-0 lg:flex-1 lg:overflow-y-auto" role="status" aria-label="Loading credential bindings">
              <LoaderCircle className="h-5 w-5 animate-spin text-muted-foreground motion-reduce:animate-none" />
              <p className="mt-2 text-sm text-muted-foreground">Loading credential bindings…</p>
            </SettingsPanel>
          ) : bindings.length === 0 ? (
            <SettingsPanel className="items-center justify-center py-12 text-center lg:min-h-0 lg:flex-1 lg:overflow-y-auto">
              <div className="flex h-12 w-12 items-center justify-center rounded-full bg-muted">
                <KeyRound className="h-5 w-5 text-muted-foreground" />
              </div>
              <div>
                <p className="font-medium">{projectId ? "No credential bindings yet" : "No global bindings yet"}</p>
                <p className="mt-1 text-sm text-muted-foreground">
                  Create a binding when a runtime needs a credential ref outside model provider setup.
                </p>
              </div>
              <Button size="sm" onClick={() => startCreate()}>
                <Plus className="h-3.5 w-3.5" /> New binding
              </Button>
            </SettingsPanel>
          ) : filteredBindings.length === 0 ? (
            <SettingsPanel className="items-center justify-center py-10 text-center lg:min-h-0 lg:flex-1 lg:overflow-y-auto">
              <p className="font-medium">No matching bindings</p>
              <p className="mt-1 text-sm text-muted-foreground">
                Try a different search or clear the filters.
              </p>
              <Button
                size="sm"
                variant="outline"
                onClick={() => {
                  setQuery("");
                  setStatusFilter("all");
                  setSourceFilter("all");
                }}
              >
                Clear filters
              </Button>
            </SettingsPanel>
          ) : (
            <CredentialBindingsTable
              selectedId={selectedBinding?.id}
              onSelect={(binding) => { setSelectedId(binding.id); cancelEdit(); setCreating(false); }}
              filteredBindings={filteredBindings}
              modelProviderForRef={modelProviderForRef}
              profilesUsingRef={profilesUsingRef}
              startEdit={startEdit}
              isProtectedBinding={isProtectedProjectBinding}
              setConfirmDelete={setConfirmDelete}
              bindings={bindings}
              projectScoped={!!projectId}
            />
          )}
        </SettingsListColumn>

        <SettingsListColumn id="credential-binding-details">
          {editing ? (
            <CredentialBindingEditPane
              editing={editing}
              cancelEdit={cancelEdit}
              saveEdit={saveEdit}
              saving={saving}
              editSaveDisabled={editSaveDisabled}
              form={form}
              setForm={setForm}
              sourceValueLabel={sourceValueLabel}
              editingLiteralKeep={editingLiteralKeep}
              destinationEnvRequired={destinationEnvRequired}
              projectScoped={!!projectId}
            />
          ) : !creating ? (
            selectedBinding ? <CredentialBindingDetails binding={selectedBinding}
              provider={modelProviderForRef(selectedBinding.credential_ref)} profileNames={profilesUsingRef(selectedBinding.credential_ref)}
              onEdit={() => startEdit(selectedBinding)}
              projectScoped={!!projectId}
              saving={saving}
              protectedBinding={isProtectedProjectBinding(selectedBinding)}
              onDisable={() => void disableForProject(selectedBinding)}
              onDelete={() => setConfirmDelete({ id: selectedBinding.id, credentialRef: selectedBinding.credential_ref })} /> :
              <p data-testid="credential-binding-create-panel" className="py-8 text-xs text-muted-foreground">Select a credential or create a binding.</p>
          ) : (
            <CredentialBindingCreatePane
              cancelCreate={cancelCreate}
              create={create}
              saving={saving}
              form={form}
              destinationEnvRequired={destinationEnvRequired}
              setForm={setForm}
              sourceValueLabel={sourceValueLabel}
              projectScoped={!!projectId}
            />
          )}
        </SettingsListColumn>
      </SettingsSplitLayout>
      <ConfirmDialog
        open={confirmDelete !== null}
        title={confirmDelete ? `Delete credential binding ${confirmDelete.credentialRef}?` : "Delete credential binding?"}
        description={projectId ? "Tasks will inherit the global binding if one exists for this reference." : "Bindings resolve at preflight for runtime profiles and model providers."}
        confirmLabel="Delete"
        destructive
        onConfirm={() => {
          const target = confirmDelete;
          setConfirmDelete(null);
          if (target) void remove(target.id);
        }}
        onCancel={() => setConfirmDelete(null)}
      />
    </PageShell>
  );
}
