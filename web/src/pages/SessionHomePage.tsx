import { useCallback, useEffect, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { Archive, Plus, Search } from "lucide-react";
import { LaunchSummaryRail } from "@/components/LaunchSummaryRail";
import { RuntimeLaunchControls } from "@/components/RuntimeLaunchControls";
import { useRuntimeLaunchControls } from "@/components/useRuntimeLaunchControls";
import { mutationFocusState } from "@/lib/mutationFocus";
import { AttachmentPicker } from "@/components/AttachmentPicker";
import { createSession, deleteSession, listSessions, renameSession, type Session } from "@/lib/api";
import { PageContainer, SettingsAlert } from "@/components/shared";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Button, Label, Textarea } from "@/components/ui";
import { useTranslation } from "react-i18next";
import { useUndoableSessionLifecycle } from "./useUndoableSessionLifecycle";
import { SessionSection } from "./SessionLifecycleList";

export function SessionHomePage({ view = "open" }: { view?: "open" | "archived" }) {
  const { t } = useTranslation();
  const archivedView = view === "archived";
  const { hash } = useLocation();
  const showLaunch = !archivedView && hash === "#new-session";
  const navigate = useNavigate();
  const [openSessions, setOpenSessions] = useState<Session[]>([]);
  const [archivedSessions, setArchivedSessions] = useState<Session[]>([]);
  const [draft, setDraft] = useState("");
  const [query, setQuery] = useState("");
  const [attachments, setAttachments] = useState<File[]>([]);
  const launchControls = useRuntimeLaunchControls({ defaultBlackboardMode: "disabled" });
  const [loading, setLoading] = useState(true);
  const [creating, setCreating] = useState(false);
  const [busyId, setBusyId] = useState<string | null>(null);
  const [renamingId, setRenamingId] = useState<string | null>(null);
  const [renameValue, setRenameValue] = useState("");
  const [confirmDeleteSession, setConfirmDeleteSession] = useState<Session | null>(null);
  const [error, setError] = useState<string | null>(null);

  const applySessionLifecycle = useCallback((sessionId: string, lifecycle: Session["lifecycle"]) => {
    const update = (current: Session[]) => current.map((session) => session.id === sessionId ? { ...session, lifecycle } : session);
    setOpenSessions(update);
    setArchivedSessions(update);
  }, []);
  const lifecycleTransitions = useUndoableSessionLifecycle(applySessionLifecycle);

  function dismissLifecycleTransition(session: Session) {
    lifecycleTransitions.dismiss(session.id);
    queueMicrotask(() => document.getElementById("sessions-lifecycle-exit")?.focus());
    if (!archivedView && session.lifecycle === "archived") {
      setOpenSessions((current) => current.filter((item) => item.id !== session.id));
    }
    if (archivedView && session.lifecycle === "open") {
      setArchivedSessions((current) => current.filter((item) => item.id !== session.id));
    }
  }

  const loadSessions = useCallback(async () => {
    setLoading(true);
    try {
      if (archivedView) {
        const archived = await listSessions("archived");
        setArchivedSessions(archived.sessions ?? []);
      } else {
        const open = await listSessions();
        setOpenSessions(open.sessions ?? []);
      }
      setError(null);
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setLoading(false);
    }
  }, [archivedView]);

  /* eslint-disable react-hooks/set-state-in-effect */
  useEffect(() => {
    loadSessions();
  }, [loadSessions]);
  /* eslint-enable react-hooks/set-state-in-effect */

  useEffect(() => {
    if (hash !== "#new-session") return;
    const creationSurface = document.getElementById("new-session");
    creationSurface?.scrollIntoView?.({ block: "start" });
    document.getElementById("session-initial-input")?.focus();
  }, [hash]);

  async function submit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!draft.trim()) return;
    setCreating(true);
    launchControls.setError(null);
    try {
      const checked = await launchControls.runPreflight("/api/sessions/preflight");
      if (!checked.pass) {
        launchControls.setError(t("launch.preflightFailed"));
        return;
      }
      const created = await createSession(draft, attachments, launchControls.launchPayload());
      setDraft("");
      setAttachments([]);
      navigate(`/sessions/${encodeURIComponent(created.id)}`, { state: mutationFocusState("runtime-composer") });
    } catch (cause) {
      launchControls.setError((cause as Error).message);
    } finally {
      setCreating(false);
    }
  }

  async function remove(session: Session) {
    setBusyId(session.id);
    try {
      await deleteSession(session.id);
      await loadSessions();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusyId(null);
    }
  }

  function beginRename(session: Session) {
    setRenamingId(session.id);
    setRenameValue(session.title);
  }

  async function saveRename(session: Session) {
    if (!renameValue.trim()) return;
    setBusyId(session.id);
    try {
      await renameSession(session.id, renameValue);
      setRenamingId(null);
      await loadSessions();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusyId(null);
    }
  }

  return (
    <PageContainer className="space-y-7">
      <header className="flex items-end justify-between gap-3">
        <div>
                    <h1 id="sessions-heading" className="text-[29px] font-semibold leading-[1.3] tracking-[-1px]">
            {showLaunch ? t("sessions.newTitle") : archivedView ? t("sessions.archivedTitle") : t("sessions.title")}
          </h1>
          <p className="mt-2 text-xs leading-6 text-muted-foreground">{showLaunch ? t("sessions.launchSubtitle") : t("sessions.subtitle")}</p>
        </div>
        <div className="flex flex-wrap items-center justify-end gap-3">
          {showLaunch && <Link to="/sessions" className="text-xs text-muted-foreground hover:text-foreground">{t("common.cancel")}</Link>}
          {!archivedView && !showLaunch && <Link to="/sessions#new-session"><Button size="sm"><Plus className="size-3.5" aria-hidden="true" /> {t("sessions.new")}</Button></Link>}
        <Link
          id="sessions-lifecycle-exit"
          to={archivedView ? "/sessions" : "/sessions/archived"}
          className="inline-flex w-fit shrink-0 items-center gap-2 text-sm text-muted-foreground hover:text-foreground"
        >
          <Archive className="size-4" aria-hidden="true" />
          {archivedView ? t("sessions.backToOpen") : t("sessions.archived")}
        </Link>
        </div>
      </header>

      {showLaunch && (
        <form
          id="new-session"
          aria-labelledby="sessions-heading"
          onSubmit={submit}
          className="grid w-full grid-cols-1 gap-[35px] lg:grid-cols-[minmax(0,1fr)_258px]"
        >
          <div className="space-y-5">
            <section className="border-b border-border pb-6">
              <div>
                <Label htmlFor="session-initial-input" className="text-sm font-medium">{t("sessions.prompt")}</Label>
                <Textarea
                  id="session-initial-input"
                  name="input"
                  value={draft}
                  onChange={(event) => setDraft(event.target.value)}
                  placeholder={t("sessions.promptPlaceholder")}
                  rows={4}
                  className="mt-2 w-full resize-none rounded-lg border border-input bg-background px-3.5 py-3 text-sm leading-relaxed outline-none placeholder:text-muted-foreground focus:border-ring"
                />
                <div className="mt-3">
                  <AttachmentPicker
                    id="session-attachments"
                    variant="compact"
                    files={attachments}
                    onFilesChange={setAttachments}
                    onError={launchControls.setError}
                    ownerLabel={t("topbar.session")}
                  />
                </div>
              </div>
            </section>
            <RuntimeLaunchControls controller={launchControls} ownerLabel="session" initialInput={draft} />
          </div>
          <LaunchSummaryRail
            controller={launchControls}
            disabled={creating || !launchControls.launchReady(draft) || (launchControls.form.runner === "host" && !launchControls.hostActivated)}
            busy={creating}
            label={t("sessions.launch")}
            submit
          />
        </form>
      )}

      {error && <SettingsAlert>{error}</SettingsAlert>}

      {!showLaunch && <label className="flex max-w-80 items-center gap-2"><Search className="size-3.5 text-muted-foreground" /><input type="search" aria-label={t("sessions.searchLabel")} placeholder={t("sessions.searchPlaceholder")} value={query} onChange={(event) => setQuery(event.target.value)} className="min-w-0 flex-1 bg-transparent py-1.5 text-xs placeholder:text-muted-foreground" /></label>}
      {!archivedView && !showLaunch && <SessionSection
        id="open-sessions"
        title={t("sessions.openTitle")}
        sessions={openSessions.filter((session) => session.title.toLowerCase().includes(query.trim().toLowerCase()))}
        lifecycle="open"
        emptyTitle={t("sessions.emptyOpenTitle")}
        emptyDescription={t("sessions.emptyOpenDescription")}
        loading={loading}
        busyId={busyId}
        renamingId={renamingId}
        renameValue={renameValue}
        onRenameValueChange={setRenameValue}
        onBeginRename={beginRename}
        onCancelRename={() => setRenamingId(null)}
        onSaveRename={saveRename}
        lifecycleTransitions={lifecycleTransitions.transitions}
        onLifecycleUndo={lifecycleTransitions.undo}
        onLifecycleDismiss={dismissLifecycleTransition}
        onArchive={(session) => lifecycleTransitions.start(session, "archive")}
      />}
      {archivedView && <SessionSection
        id="archived-sessions"
        title={t("sessions.archivedSectionTitle")}
        sessions={archivedSessions.filter((session) => session.title.toLowerCase().includes(query.trim().toLowerCase()))}
        lifecycle="archived"
        emptyTitle={t("sessions.emptyArchivedTitle")}
        emptyDescription={t("sessions.emptyArchivedDescription")}
        loading={loading}
        busyId={busyId}
        renamingId={renamingId}
        renameValue={renameValue}
        onRenameValueChange={setRenameValue}
        onBeginRename={beginRename}
        onCancelRename={() => setRenamingId(null)}
        onSaveRename={saveRename}
        lifecycleTransitions={lifecycleTransitions.transitions}
        onLifecycleUndo={lifecycleTransitions.undo}
        onLifecycleDismiss={dismissLifecycleTransition}
        onRestore={(session) => lifecycleTransitions.start(session, "restore")}
        onDelete={(session) => setConfirmDeleteSession(session)}
      />}
      <ConfirmDialog
        open={confirmDeleteSession !== null}
        title={confirmDeleteSession ? t("sessions.deleteTitle", { title: confirmDeleteSession.title }) : t("sessions.deleteFallbackTitle")}
        description={t("sessions.deleteDescription")}
        confirmLabel={t("common.delete")}
        destructive
        onConfirm={() => {
          const session = confirmDeleteSession;
          setConfirmDeleteSession(null);
          if (session) void remove(session);
        }}
        onCancel={() => setConfirmDeleteSession(null)}
      />
    </PageContainer>
  );
}
