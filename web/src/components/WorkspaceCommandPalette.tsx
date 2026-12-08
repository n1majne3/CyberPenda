import { useEffect, useMemo, useRef, useState } from "react";
import { useLocation, useNavigate } from "react-router-dom";
import { Command } from "cmdk";
import { useTranslation } from "react-i18next";
import { apiGet, type Project, type Session, type Task } from "@/lib/api";
import { ACTIVE_OWNER_STATUSES } from "@/lib/runtimeOwner/status";
import { dispatchRuntimeOwnerCommand, type RuntimeOwnerCommand } from "@/lib/runtimeOwnerCommands";

type CommandAction = {
  id: string;
  label: string;
  keywords: string[];
  to?: string;
  mutation?: RuntimeOwnerCommand;
};

type OwnerMutationContext = {
  key: string;
  loaded: boolean;
  running: boolean;
  resumableTask: boolean;
  lifecycle?: Session["lifecycle"];
};

function commandItemClass() {
  return "flex cursor-pointer items-center justify-between gap-3 rounded-md px-3 py-2 text-sm text-foreground outline-none aria-selected:bg-accent aria-selected:text-accent-foreground";
}

function CommandItems({ commands, run }: { commands: CommandAction[]; run: (command: CommandAction) => void }) {
  return (
    <>
      {commands.map((command) => (
        <Command.Item
          key={command.id}
          value={command.label}
          keywords={command.keywords}
          onSelect={() => run(command)}
          className={commandItemClass()}
        >
          <span>{command.label}</span>
        </Command.Item>
      ))}
    </>
  );
}

export function WorkspaceCommandPalette({ open, onOpenChange }: { open: boolean; onOpenChange: (open: boolean) => void }) {
  const { t } = useTranslation();
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const restoreFocusRef = useRef<HTMLElement | null>(null);

  useEffect(() => {
    if (open) {
      restoreFocusRef.current = document.activeElement instanceof HTMLElement ? document.activeElement : null;
      return;
    }
    const restoreFocus = restoreFocusRef.current;
    restoreFocusRef.current = null;
    if (restoreFocus?.isConnected) {
      queueMicrotask(() => {
        const activeElement = document.activeElement;
        if (activeElement === document.body || activeElement === document.documentElement) restoreFocus.focus();
      });
    }
  }, [open]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "k") {
        event.preventDefault();
        onOpenChange(!open);
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [open, onOpenChange]);

  const parts = pathname.split("/").filter(Boolean);
  const projectId = parts[0] === "projects" ? parts[1] : undefined;
  const taskId = projectId && parts[2] === "tasks" && parts[3] !== "new" ? parts[3] : undefined;
  const sessionId = parts[0] === "sessions" && parts[1] !== "archived" ? parts[1] : undefined;
  const taskDetailRoute = Boolean(projectId && taskId && parts.length === 4);
  const sessionDetailRoute = Boolean(sessionId && parts.length === 2);
  const contextKey = projectId && taskId ? `task:${projectId}:${taskId}` : sessionId ? `session:${sessionId}` : "";
  const projectContextKey = projectId ? `project:${projectId}` : "";
  const [contextCapabilities, setContextCapabilities] = useState({ key: "", challengeHistory: false, sessionBlackboard: false });
  const [ownerMutationContext, setOwnerMutationContext] = useState<OwnerMutationContext>({ key: "", loaded: false, running: false, resumableTask: false });
  const [projectContext, setProjectContext] = useState({ key: "", kind: "pentest", usesFgs: false, loaded: false });
  const capabilitiesCurrent = contextCapabilities.key === contextKey;
  const projectContextCurrent = projectContext.key === projectContextKey && projectContext.loaded;
  const mutationContextCurrent = ownerMutationContext.key === contextKey && ownerMutationContext.loaded;
  const challengeHistoryAvailable = capabilitiesCurrent && contextCapabilities.challengeHistory;
  const sessionBlackboardAvailable = capabilitiesCurrent && contextCapabilities.sessionBlackboard;

  useEffect(() => {
    if (!open) return;
    let cancelled = false;
    if (projectId) {
      apiGet<Project>(`/api/projects/${projectId}`).then((project) => {
        if (!cancelled) {
          setProjectContext({ key: projectContextKey, kind: project.kind || "pentest", usesFgs: project.blackboard_protocol === "fgs", loaded: true });
        }
      }).catch(() => {});
    }
    if (projectId && taskId) {
      apiGet<Task>(`/api/projects/${projectId}/tasks/${taskId}`).then((task) => {
        if (!cancelled) {
          const running = ACTIVE_OWNER_STATUSES.has(task.status ?? "");
          setContextCapabilities({ key: contextKey, challengeHistory: task.challenge_history_available === true, sessionBlackboard: false });
          setOwnerMutationContext({ key: contextKey, loaded: true, running, resumableTask: typeof task.status === "string" && !running });
        }
      }).catch(() => {});
    } else if (sessionId) {
      apiGet<Session>(`/api/sessions/${sessionId}`).then((session) => {
        if (!cancelled) {
          const continuationStatus = session.active_continuation?.status ?? session.latest_continuation?.status ?? "";
          setContextCapabilities({
            key: contextKey,
            challengeHistory: false,
            sessionBlackboard: session.blackboard_protocol === "fgs" && session.run_controls?.blackboard_mode !== "disabled",
          });
          setOwnerMutationContext({
            key: contextKey,
            loaded: true,
            running: session.lifecycle === "open" && ACTIVE_OWNER_STATUSES.has(continuationStatus),
            resumableTask: false,
            lifecycle: session.lifecycle,
          });
        }
      }).catch(() => {});
    }
    return () => { cancelled = true; };
  }, [open, contextKey, projectContextKey, projectId, taskId, sessionId]);

  const contextualCommands = useMemo<CommandAction[]>(() => {
    if (projectId) {
      const base = `/projects/${projectId}`;
      const commands: CommandAction[] = [
        { id: "project-dashboard", label: t("commands.projectDashboard"), keywords: ["overview", "project"], to: base },
        { id: "new-task", label: t("commands.newTask"), keywords: ["launch", "start", "task"], to: `${base}/tasks/new` },
        { id: "edit-scope", label: t("commands.editScope"), keywords: ["scope", "authorization"], to: `${base}/scope` },
        { id: "tasks", label: t("navigation.tasks"), keywords: ["tasks"], to: `${base}/tasks` },
        { id: "needs-you", label: t("navigation.needsYou"), keywords: ["orchestration", "attention"], to: `${base}/orchestration` },
        { id: "blackboard", label: t("navigation.blackboard"), keywords: ["fgs", "graph"], to: `${base}/blackboard` },
        { id: "assets", label: t("navigation.assets"), keywords: ["asset", "inventory"], to: `${base}/assets` },
        { id: "traffic", label: t("navigation.traffic"), keywords: ["traffic", "network"], to: `${base}/traffic` },
      ];
      if (projectContextCurrent) {
        const isCTF = projectContext.kind === "ctf_challenge";
        if (projectContext.usesFgs) {
          if (!isCTF) commands.push({ id: "findings", label: t("navigation.findings"), keywords: ["results"], to: `${base}/findings` });
          commands.push({ id: "report", label: t("navigation.report"), keywords: ["summary"], to: `${base}/report` });
        } else {
          commands.push(isCTF
            ? { id: "solution", label: t("navigation.solution"), keywords: ["solution", "ctf"], to: `${base}/solution` }
            : { id: "findings", label: t("navigation.findings"), keywords: ["results"], to: `${base}/findings` });
          commands.push({ id: "evidence", label: t("navigation.evidence"), keywords: ["proof", "artifacts"], to: `${base}/evidence` });
          if (!isCTF) commands.push({ id: "report", label: t("navigation.report"), keywords: ["summary"], to: `${base}/report` });
        }
      }
      if (taskId) {
        const mutations: CommandAction[] = [];
        if (taskDetailRoute && mutationContextCurrent && ownerMutationContext.running) {
          mutations.push({ id: "stop-task", label: t("commands.stopTask"), keywords: ["stop", "runtime", "halt"], mutation: { action: "stop", ownerKind: "task", ownerId: taskId } });
        }
        if (taskDetailRoute && mutationContextCurrent && ownerMutationContext.resumableTask) {
          mutations.push({ id: "resume-task", label: t("commands.resumeTask"), keywords: ["resume", "continue", "runtime"], mutation: { action: "resume", ownerKind: "task", ownerId: taskId } });
        }
        commands.unshift(
          { id: "task-conversation", label: t("commands.showConversation"), keywords: ["task", "conversation"], to: `${base}/tasks/${taskId}?view=conversation` },
          { id: "task-timeline", label: t("commands.showTimeline"), keywords: ["task", "events", "timeline"], to: `${base}/tasks/${taskId}?view=timeline` },
        );
        let detailInsertAt = 2;
        if (challengeHistoryAvailable) {
          commands.splice(detailInsertAt, 0, { id: "challenge-history", label: t("commands.challengeHistory"), keywords: ["challenge", "attempt", "history"], to: `${base}/tasks/${taskId}/challenges` });
          detailInsertAt += 1;
        }
        commands.splice(detailInsertAt, 0, ...mutations);
      }
      return commands;
    }
    if (sessionId) {
      const base = `/sessions/${sessionId}`;
      const commands: CommandAction[] = [
        { id: "session-conversation", label: t("commands.showConversation"), keywords: ["session", "conversation"], to: `${base}?view=conversation` },
        { id: "session-timeline", label: t("commands.showTimeline"), keywords: ["session", "events", "timeline"], to: `${base}?view=timeline` },
      ];
      if (sessionDetailRoute && mutationContextCurrent && ownerMutationContext.running) {
        commands.push({ id: "stop-session", label: t("commands.stopSession"), keywords: ["stop", "runtime", "halt"], mutation: { action: "stop", ownerKind: "session", ownerId: sessionId } });
      }
      if (sessionDetailRoute && mutationContextCurrent && ownerMutationContext.lifecycle === "open") {
        commands.push({ id: "archive-session", label: t("commands.archiveSession"), keywords: ["archive", "lifecycle"], mutation: { action: "archive", ownerKind: "session", ownerId: sessionId } });
      }
      if (sessionDetailRoute && mutationContextCurrent && ownerMutationContext.lifecycle === "archived") {
        commands.push({ id: "restore-session", label: t("commands.restoreSession"), keywords: ["restore", "archive", "lifecycle"], mutation: { action: "restore", ownerKind: "session", ownerId: sessionId } });
      }
      if (sessionBlackboardAvailable) {
        commands.push({ id: "session-blackboard", label: t("commands.showBlackboard"), keywords: ["session", "blackboard", "fgs"], to: `${base}?view=blackboard` });
      }
      commands.push({ id: "archived-sessions", label: t("commands.archivedSessions"), keywords: ["archive", "restore"], to: "/sessions/archived" });
      return commands;
    }
    return [];
  }, [projectId, taskId, sessionId, challengeHistoryAvailable, sessionBlackboardAvailable, projectContext, projectContextCurrent, mutationContextCurrent, ownerMutationContext, taskDetailRoute, sessionDetailRoute, t]);

  const workspaceCommands = useMemo<CommandAction[]>(() => [
    { id: "projects", label: t("navigation.projects"), keywords: ["home", "overview"], to: "/" },
    { id: "new-project", label: t("commands.newProject"), keywords: ["create", "project"], to: "/?new=1" },
    { id: "sessions", label: t("navigation.sessions"), keywords: ["conversations"], to: "/sessions" },
    { id: "new-session", label: t("commands.newSession"), keywords: ["create", "session"], to: "/sessions#new-session" },
  ], [t]);

  const configurationCommands = useMemo<CommandAction[]>(() => [
    { id: "runtime-profiles", label: t("navigation.runtimeProfiles"), keywords: ["runtime", "profile", "runner"], to: "/profiles" },
    { id: "model-providers", label: t("navigation.modelProviders"), keywords: ["model", "provider"], to: "/model-providers" },
    { id: "credentials", label: t("navigation.credentials"), keywords: ["credential", "secret", "api key"], to: "/credentials" },
    { id: "skills", label: t("navigation.skills"), keywords: ["skill"], to: "/skills" },
  ], [t]);

  function run(command: CommandAction) {
    if (command.mutation) restoreFocusRef.current = null;
    onOpenChange(false);
    if (command.mutation) {
      dispatchRuntimeOwnerCommand(command.mutation);
      return;
    }
    if (command.to) navigate(command.to);
  }

  return (
    <Command.Dialog
      open={open}
      onOpenChange={onOpenChange}
      label={t("commands.label")}
      overlayClassName="fixed inset-0 z-[70] bg-background/70 backdrop-blur-[1px]"
      contentClassName="fixed left-1/2 top-[16%] z-[70] w-[min(92vw,640px)] -translate-x-1/2 overflow-hidden rounded-lg border border-border bg-popover text-popover-foreground shadow-2xl"
    >
      <div className="border-b border-border px-3 py-2">
        <Command.Input
          autoFocus
          placeholder={t("commands.placeholder")}
          aria-label={t("commands.placeholder")}
          className="h-10 w-full bg-transparent text-sm outline-none placeholder:text-muted-foreground"
        />
      </div>
      <Command.List className="max-h-[55vh] overflow-y-auto p-2" label={t("commands.label")}>
        <Command.Empty className="px-3 py-6 text-center text-sm text-muted-foreground">{t("commands.empty")}</Command.Empty>
        {contextualCommands.length > 0 && (
          <Command.Group heading={<span className="px-3 py-1 text-[11px] font-medium text-muted-foreground">{t("commands.currentContext")}</span>}>
            <CommandItems commands={contextualCommands} run={run} />
          </Command.Group>
        )}
        <Command.Group heading={<span className="px-3 py-1 text-[11px] font-medium text-muted-foreground">{t("commands.workspace")}</span>}>
          <CommandItems commands={workspaceCommands} run={run} />
        </Command.Group>
        <Command.Group heading={<span className="px-3 py-1 text-[11px] font-medium text-muted-foreground">{t("commands.configuration")}</span>}>
          <CommandItems commands={configurationCommands} run={run} />
        </Command.Group>
      </Command.List>
    </Command.Dialog>
  );
}
