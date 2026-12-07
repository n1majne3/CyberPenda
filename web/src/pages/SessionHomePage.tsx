import { useCallback, useEffect, useState } from "react";
import { Link, useLocation, useNavigate } from "react-router-dom";
import { Archive, ArchiveRestore, MessageSquareText, Pencil, Plus, Search, Trash2 } from "lucide-react";
import { LaunchSummaryRail } from "@/components/LaunchSummaryRail";
import { RuntimeLaunchControls } from "@/components/RuntimeLaunchControls";
import { useRuntimeLaunchControls } from "@/components/useRuntimeLaunchControls";
import { AttachmentPicker } from "@/components/AttachmentPicker";
import { archiveSession, createSession, deleteSession, listSessions, renameSession, restoreSession, type Session } from "@/lib/api";
import { formatCompactDateTime } from "@/lib/format";
import { LoadingState, PageContainer, RichEmptyState, SettingsAlert } from "@/components/shared";
import { ConfirmDialog } from "@/components/ConfirmDialog";
import { Badge, Button, Card, Input, Label, Textarea } from "@/components/ui";
import { useTranslation } from "react-i18next";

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
      navigate(`/sessions/${encodeURIComponent(created.id)}`);
    } catch (cause) {
      launchControls.setError((cause as Error).message);
    } finally {
      setCreating(false);
    }
  }

  async function changeLifecycle(session: Session, action: "archive" | "restore") {
    setBusyId(session.id);
    try {
      if (action === "archive") await archiveSession(session.id);
      else await restoreSession(session.id);
      await loadSessions();
    } catch (e) {
      setError((e as Error).message);
    } finally {
      setBusyId(null);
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
        onArchive={(session) => changeLifecycle(session, "archive")}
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
        onRestore={(session) => changeLifecycle(session, "restore")}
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

function SessionSection({
  id,
  title,
  sessions,
  lifecycle,
  emptyTitle,
  emptyDescription,
  loading,
  busyId,
  renamingId,
  renameValue,
  onRenameValueChange,
  onBeginRename,
  onCancelRename,
  onSaveRename,
  onArchive,
  onRestore,
  onDelete,
}: {
  id: string;
  title: string;
  sessions: Session[];
  lifecycle: "open" | "archived";
  emptyTitle: string;
  emptyDescription: string;
  loading: boolean;
  busyId: string | null;
  renamingId: string | null;
  renameValue: string;
  onRenameValueChange: (value: string) => void;
  onBeginRename: (session: Session) => void;
  onCancelRename: () => void;
  onSaveRename: (session: Session) => void;
  onArchive?: (session: Session) => void;
  onRestore?: (session: Session) => void;
  onDelete?: (session: Session) => void;
}) {
  const { t } = useTranslation();
  return (
    <section aria-labelledby={id} className="space-y-3">
      <div className="flex items-center justify-between gap-3">
        <h2 id={id} className="text-lg font-semibold tracking-tight">
          {title}
        </h2>
        <Badge variant={lifecycle === "open" ? "success" : "outline"}>{sessions.length}</Badge>
      </div>
      {loading ? (
        <LoadingState label={t("sessions.loadingSection", { title: title.toLowerCase() })} minHeight="min-h-24" />
      ) : sessions.length === 0 ? (
        <RichEmptyState
          icon={<MessageSquareText className="h-6 w-6" aria-hidden="true" />}
          title={emptyTitle}
          description={emptyDescription}
        />
      ) : (
        <div className="grid gap-3">
          {sessions.map((session) => (
            <SessionRow
              key={session.id}
              session={session}
              busy={busyId === session.id}
              renaming={renamingId === session.id}
              renameValue={renameValue}
              onRenameValueChange={onRenameValueChange}
              onBeginRename={onBeginRename}
              onCancelRename={onCancelRename}
              onSaveRename={onSaveRename}
              onArchive={onArchive}
              onRestore={onRestore}
              onDelete={onDelete}
            />
          ))}
        </div>
      )}
    </section>
  );
}

function SessionRow({
  session,
  busy,
  renaming,
  renameValue,
  onRenameValueChange,
  onBeginRename,
  onCancelRename,
  onSaveRename,
  onArchive,
  onRestore,
  onDelete,
}: {
  session: Session;
  busy: boolean;
  renaming: boolean;
  renameValue: string;
  onRenameValueChange: (value: string) => void;
  onBeginRename: (session: Session) => void;
  onCancelRename: () => void;
  onSaveRename: (session: Session) => void;
  onArchive?: (session: Session) => void;
  onRestore?: (session: Session) => void;
  onDelete?: (session: Session) => void;
}) {
  const { t } = useTranslation();
  return (
    <Card
      as="article"
      className="gap-3 rounded-none border-0 border-b border-border bg-transparent px-0 py-[17px] shadow-none sm:flex-row sm:items-center sm:justify-between"
    >
      <div className="min-w-0">
        {renaming ? (
          <div className="flex flex-wrap items-center gap-2">
            <Label htmlFor={`rename-session-${session.id}`} className="sr-only">
              {t("sessions.renameSession", { title: session.title })}
            </Label>
            <Input
              id={`rename-session-${session.id}`}
              value={renameValue}
              onChange={(event) => onRenameValueChange(event.target.value)}
              className="min-w-52 sm:w-80"
              autoFocus
            />
            <Button size="sm" onClick={() => onSaveRename(session)} disabled={busy || !renameValue.trim()}>
              {t("sessions.saveName")}
            </Button>
            <Button size="sm" variant="ghost" onClick={onCancelRename} disabled={busy}>
              {t("common.cancel")}
            </Button>
          </div>
        ) : (
          <Link
            to={`/sessions/${session.id}`}
            aria-label={t("sessions.openSession", { title: session.title })}
            className="group inline-flex max-w-full items-start gap-3 rounded-md focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
          >
            <span className="mt-0.5 flex h-8 w-8 shrink-0 items-center justify-center rounded-md border bg-muted text-muted-foreground transition-colors group-hover:border-signal/40 group-hover:text-signal">
              <MessageSquareText className="h-4 w-4" aria-hidden="true" />
            </span>
            <span className="min-w-0 flex-col">
              <span className="block truncate text-xs font-medium group-hover:text-signal">{session.title}</span>
              <span className="mt-1 flex flex-wrap items-center gap-2 text-xs text-muted-foreground">
                <span className="text-[10px] capitalize">{t(`sessions.lifecycle.${session.lifecycle}`, { defaultValue: session.lifecycle })}</span>
                <span>{t("sessions.activityAt", { time: formatCompactDateTime(session.last_activity_at) })}</span>
              </span>
            </span>
          </Link>
        )}
      </div>
      {!renaming && (
        <div className="flex shrink-0 flex-wrap items-center gap-1.5 sm:justify-end">
          {session.lifecycle === "open" && onArchive && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => onArchive(session)}
              disabled={busy}
              aria-label={t("sessions.archiveSession", { title: session.title })}
            >
              <Archive className="size-3.5" aria-hidden="true" />
              <span className="sr-only">{t("sessions.archiveSession", { title: session.title })}</span>
            </Button>
          )}
          <Button size="sm" variant="ghost" onClick={() => onBeginRename(session)} disabled={busy} aria-label={t("sessions.renameSession", { title: session.title })}>
            <Pencil className="size-3.5" aria-hidden="true" />
            <span className="sr-only">{t("sessions.renameSession", { title: session.title })}</span>
          </Button>
          {session.lifecycle === "archived" && onRestore && (
            <Button
              size="sm"
              variant="outline"
              onClick={() => onRestore(session)}
              disabled={busy}
              aria-label={t("sessions.restoreSession", { title: session.title })}
            >
              <ArchiveRestore className="size-3.5" aria-hidden="true" />
              <span className="sr-only">{t("sessions.restoreSession", { title: session.title })}</span>
            </Button>
          )}
          {session.lifecycle === "archived" && onDelete && (
            <Button
              size="sm"
              variant="destructive"
              onClick={() => onDelete(session)}
              disabled={busy}
              aria-label={t("sessions.deleteSession", { title: session.title })}
            >
              <Trash2 className="size-3.5" aria-hidden="true" />
              <span className="sr-only">{t("sessions.deleteSession", { title: session.title })}</span>
            </Button>
          )}
        </div>
      )}
    </Card>
  );
}
