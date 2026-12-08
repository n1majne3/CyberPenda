import { useEffect, useState, type RefObject } from "react";
import { Link, useLocation } from "react-router-dom";
import { ChevronRight, Command as CommandIcon, Menu, X } from "lucide-react";
import { apiGet, type Project } from "@/lib/api";
import { ThemeToggle } from "@/components/ThemeProvider";
import { LanguageSwitcher } from "@/components/LanguageSwitcher";
import { useTranslation } from "react-i18next";

const pageNameKeys: Record<string, string> = {
  tasks: "navigation.tasks", scope: "navigation.scope", blackboard: "navigation.blackboard", facts: "navigation.facts", orchestration: "navigation.needsYou",
  findings: "navigation.findings", evidence: "navigation.evidence", report: "navigation.report", solution: "navigation.solution",
  profiles: "navigation.runtimeProfiles", "model-providers": "navigation.modelProviders",
  credentials: "navigation.credentials", skills: "navigation.skills", sessions: "navigation.sessions",
};

export function WorkspaceTopbar({
  navigationOpen, onToggleNavigation, menuButtonRef, onOpenCommandPalette,
}: {
  navigationOpen: boolean;
  onToggleNavigation: () => void;
  menuButtonRef: RefObject<HTMLButtonElement | null>;
  onOpenCommandPalette?: () => void;
}) {
  const { t } = useTranslation();
  const { pathname, hash } = useLocation();
  const parts = pathname.split("/").filter(Boolean);
  const projectId = parts[0] === "projects" ? parts[1] : undefined;
  const [project, setProject] = useState<Project | null>(null);
  useEffect(() => {
    if (!projectId) return;
    let cancelled = false;
    apiGet<Project>(`/api/projects/${projectId}`).then((value) => {
      if (!cancelled) setProject(value);
    }).catch(() => {});
    return () => { cancelled = true; };
  }, [projectId]);
  const configuration = ["profiles", "model-providers", "credentials", "skills"].includes(parts[0]);
  let title = t(pageNameKeys[projectId ? parts[2] : parts[0]] ?? (projectId ? "topbar.overview" : "navigation.projects"));
  if (projectId && parts[2] === "tasks" && parts[3]) title = parts[3] === "new" ? t("topbar.newTask") : t("topbar.task");
  if (parts.at(-1) === "challenges") title = t("topbar.challengeHistory");
  if (parts[0] === "sessions" && parts[1]) title = parts[1] === "archived" ? t("topbar.archivedSessions") : t("topbar.session");
  if (hash === "#new-session") title = t("topbar.newSession");
  const commandShortcut = typeof navigator !== "undefined" && /mac/i.test(navigator.platform) ? "⌘K" : "Ctrl K";

  return (
    <header className="flex h-[58px] shrink-0 sm:h-[68px] items-center justify-between gap-4 border-b border-border bg-card px-5 sm:px-9 lg:px-10">
      <div className="flex min-w-0 items-center gap-3">
        <button ref={menuButtonRef} type="button" aria-label={navigationOpen ? t("topbar.closeNavigation") : t("topbar.openNavigation")}
          aria-expanded={navigationOpen} aria-controls="workspace-sidebar" onClick={onToggleNavigation}
          className="inline-flex size-8 shrink-0 items-center justify-center rounded-md text-muted-foreground hover:bg-muted focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-signal md:hidden">
          {navigationOpen ? <X className="size-4" /> : <Menu className="size-4" />}
        </button>
        <nav aria-label={t("topbar.breadcrumb")} className="flex min-w-0 items-center gap-3 text-xs text-muted-foreground">
          {projectId ? <Link to="/" className="hidden hover:text-foreground sm:inline">{t("navigation.projects")}</Link> : <span className="hidden sm:inline">{configuration ? t("topbar.configuration") : t("topbar.workspace")}</span>}
          <ChevronRight className="hidden size-3 shrink-0 sm:block" aria-hidden="true" />
          {projectId && <><Link to={`/projects/${projectId}`} className="truncate hover:text-foreground">{project?.id === projectId ? project.name : t("topbar.project")}</Link><ChevronRight className="size-3 shrink-0" aria-hidden="true" /></>}
          <span aria-current="page" className="truncate text-foreground">{title}</span>
        </nav>
      </div>
      <div className="flex shrink-0 items-center gap-2">
        {onOpenCommandPalette && (
          <button
            type="button"
            aria-label={t("commands.open")}
            onClick={onOpenCommandPalette}
            className="inline-flex h-8 items-center gap-1.5 rounded-md border border-border px-2 text-xs text-muted-foreground hover:bg-muted hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-signal"
          >
            <CommandIcon className="size-3.5" aria-hidden="true" />
            <span className="hidden sm:inline">{t("commands.label")}</span>
            <kbd className="hidden rounded border border-border px-1 font-mono text-[10px] sm:inline">{commandShortcut}</kbd>
          </button>
        )}
        <LanguageSwitcher />
        <ThemeToggle />
      </div>
    </header>
  );
}
