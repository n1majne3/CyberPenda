import { Link } from "react-router-dom";
import { Archive, ArchiveRestore, MessageSquareText, Pencil, Trash2 } from "lucide-react";
import type { Session } from "@/lib/api";
import { formatCompactDateTime } from "@/lib/format";
import { LoadingState, RichEmptyState } from "@/components/shared";
import { Badge, Button, Card, Input, Label } from "@/components/ui";
import { useTranslation } from "react-i18next";
import type { SessionLifecycleAction, SessionLifecycleTransition } from "./useUndoableSessionLifecycle";

export function SessionSection({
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
  lifecycleTransitions,
  onLifecycleUndo,
  onLifecycleDismiss,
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
  lifecycleTransitions: Record<string, SessionLifecycleTransition>;
  onLifecycleUndo: (session: Session) => void;
  onLifecycleDismiss: (session: Session) => void;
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
        <Badge variant={lifecycle === "open" ? "success" : "outline"}>{sessions.filter((session) => session.lifecycle === lifecycle).length}</Badge>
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
              transition={lifecycleTransitions[session.id]}
              onLifecycleUndo={onLifecycleUndo}
              onLifecycleDismiss={onLifecycleDismiss}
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
  transition,
  onLifecycleUndo,
  onLifecycleDismiss,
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
  transition?: SessionLifecycleTransition;
  onLifecycleUndo: (session: Session) => void;
  onLifecycleDismiss: (session: Session) => void;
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
          {(onArchive || onRestore) && (
            <SessionLifecycleActionControl
              session={session}
              transition={transition}
              onArchive={onArchive}
              onRestore={onRestore}
              onUndo={onLifecycleUndo}
              onDismiss={onLifecycleDismiss}
            />
          )}
          <Button size="sm" variant="ghost" onClick={() => onBeginRename(session)} disabled={busy || Boolean(transition)} aria-label={t("sessions.renameSession", { title: session.title })}>
            <Pencil className="size-3.5" aria-hidden="true" />
            <span className="sr-only">{t("sessions.renameSession", { title: session.title })}</span>
          </Button>
          {session.lifecycle === "archived" && onDelete && (
            <Button
              size="sm"
              variant="destructive"
              onClick={() => onDelete(session)}
              disabled={busy || Boolean(transition)}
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

export function SessionLifecycleActionControl<T extends Pick<Session, "id" | "title" | "lifecycle">>({
  session,
  transition,
  onArchive,
  onRestore,
  onUndo,
  onDismiss,
  autoFocus = false,
}: {
  session: T;
  transition?: SessionLifecycleTransition;
  onArchive?: (session: T) => void;
  onRestore?: (session: T) => void;
  onUndo: (session: T) => void;
  onDismiss: (session: T) => void;
  autoFocus?: boolean;
}) {
  const { t } = useTranslation();
  const baseAction: SessionLifecycleAction = transition?.action ?? (session.lifecycle === "open" ? "archive" : "restore");
  const reverseAction: SessionLifecycleAction = baseAction === "archive" ? "restore" : "archive";
  const startBase = () => (baseAction === "archive" ? onArchive?.(session) : onRestore?.(session));
  const undoLabel = t(baseAction === "archive" ? "sessions.undoArchive" : "sessions.undoRestore");
  const targetLabel = t(baseAction === "archive" ? "sessions.archivedInline" : "sessions.restoredInline");

  let label = t(baseAction === "archive" ? "sessions.archiveSession" : "sessions.restoreSession", { title: session.title });
  let status: string | null = null;
  let failed = false;
  let undoQueued = false;
  let ariaDisabled = false;
  let onPress: (() => void) | undefined = startBase;
  let showDismiss = false;

  if (transition?.phase === "forward-pending") {
    undoQueued = transition.undoRequested;
    status = transition.undoRequested ? `${targetLabel} · ${t("sessions.undoQueued")}` : `${targetLabel} · ${t("sessions.savingChange")}`;
    label = transition.undoRequested ? t("sessions.undoQueued") : undoLabel;
    ariaDisabled = transition.undoRequested;
    onPress = () => onUndo(session);
  } else if (transition?.phase === "target-undoable") {
    status = transition.alreadyInTarget ? t(baseAction === "archive" ? "sessions.alreadyArchived" : "sessions.alreadyOpen") : targetLabel;
    label = undoLabel;
    onPress = () => onUndo(session);
    showDismiss = true;
  } else if (transition?.phase === "undo-pending") {
    status = t("sessions.savingChange");
    label = t("sessions.savingChange");
    ariaDisabled = true;
    onPress = undefined;
  } else if (transition?.phase === "forward-failed") {
    failed = true;
    status = `${t(baseAction === "archive" ? "sessions.archiveFailed" : "sessions.restoreFailed")}${transition.error ? ` ${transition.error}` : ""}`;
    label = t(baseAction === "archive" ? "sessions.retryArchive" : "sessions.retryRestore");
    onPress = startBase;
  } else if (transition?.phase === "undo-failed") {
    failed = true;
    status = `${t(baseAction === "archive" ? "sessions.undoArchiveFailed" : "sessions.undoRestoreFailed")}${transition.error ? ` ${transition.error}` : ""}`;
    label = t("sessions.retryUndo");
    onPress = () => onUndo(session);
  }

  const Icon = reverseAction === "restore" && transition ? ArchiveRestore : baseAction === "archive" ? Archive : ArchiveRestore;
  return (
    <span className="inline-flex flex-wrap items-center gap-1.5">
      <Button
        key={`${session.id}-lifecycle-primary`}
        type="button"
        size="sm"
        variant="outline"
        aria-label={label}
        aria-disabled={ariaDisabled || undefined}
        autoFocus={autoFocus}
        onClick={() => { if (!ariaDisabled) onPress?.(); }}
      >
        <Icon className="size-3.5" aria-hidden="true" />
        <span className={transition ? undefined : "sr-only"}>{label}</span>
      </Button>
      {status && (
        <span role={failed ? "alert" : "status"} className={`max-w-56 text-xs ${failed ? "text-destructive" : "text-muted-foreground"}`}>
          {status}
        </span>
      )}
      {showDismiss && (
        <Button type="button" size="sm" variant="ghost" onClick={() => onDismiss(session)}>
          {t("sessions.dismissChange")}
        </Button>
      )}
      {undoQueued && <span className="sr-only">{t("sessions.undoQueued")}</span>}
    </span>
  );
}
