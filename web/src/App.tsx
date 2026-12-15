import { Outlet, useRouteError } from "react-router-dom";
import { createBrowserRouter, RouterProvider } from "react-router-dom";
import { lazy, Suspense, useEffect, useMemo, useRef, useState } from "react";
import { ShieldAlert } from "lucide-react";
import { Logo, LogoWordmark } from "@/components/Logo";
import { OperatorCredentialGate } from "@/components/OperatorCredentialGate";
import { WorkspaceSidebar } from "@/components/WorkspaceSidebar";
import { WorkspaceTopbar } from "@/components/WorkspaceTopbar";
import { WorkspaceCommandPalette } from "@/components/WorkspaceCommandPalette";
import { cn } from "@/lib/utils";
import { useTranslation } from "react-i18next";

const ProjectListPage = lazy(() =>
  import("@/pages/ProjectListPage").then(({ ProjectListPage }) => ({ default: ProjectListPage })),
);
const SessionHomePage = lazy(() =>
  import("@/pages/SessionHomePage").then(({ SessionHomePage }) => ({ default: SessionHomePage })),
);
const SessionDetailPage = lazy(() =>
  import("@/pages/SessionDetailPage").then(({ SessionDetailPage }) => ({ default: SessionDetailPage })),
);
const RuntimeProfilesPage = lazy(() =>
  import("@/pages/RuntimeProfilesPage").then(({ RuntimeProfilesPage }) => ({ default: RuntimeProfilesPage })),
);
const ModelProvidersPage = lazy(() =>
  import("@/pages/ModelProvidersPage").then(({ ModelProvidersPage }) => ({ default: ModelProvidersPage })),
);
const CredentialBindingsPage = lazy(() =>
  import("@/pages/CredentialBindingsPage").then(({ CredentialBindingsPage }) => ({ default: CredentialBindingsPage })),
);
const ProjectCredentialBindingsPage = lazy(() =>
  import("@/pages/CredentialBindingsPage").then(({ ProjectCredentialBindingsPage }) => ({ default: ProjectCredentialBindingsPage })),
);
const SkillsPage = lazy(() =>
  import("@/pages/SkillsPage").then(({ SkillsPage }) => ({ default: SkillsPage })),
);
const ProjectDashboardPage = lazy(() =>
  import("@/pages/ProjectDashboardPage").then(({ ProjectDashboardPage }) => ({ default: ProjectDashboardPage })),
);
const OrchestrationPage = lazy(() =>
  import("@/pages/OrchestrationPage").then(({ OrchestrationPage }) => ({ default: OrchestrationPage })),
);
const AssetsPage = lazy(() =>
  import("@/pages/AssetsPage").then(({ AssetsPage }) => ({ default: AssetsPage })),
);
const TrafficPage = lazy(() =>
  import("@/pages/TrafficPage").then(({ TrafficPage }) => ({ default: TrafficPage })),
);
const ScopeEditorPage = lazy(() =>
  import("@/pages/ScopeEditorPage").then(({ ScopeEditorPage }) => ({ default: ScopeEditorPage })),
);
const TasksPage = lazy(() =>
  import("@/pages/TasksPage").then(({ TasksPage }) => ({ default: TasksPage })),
);
const TaskLaunchPage = lazy(() =>
  import("@/pages/TaskLaunchPage").then(({ TaskLaunchPage }) => ({ default: TaskLaunchPage })),
);
const TaskDetailPage = lazy(() =>
  import("@/pages/TaskDetailPage").then(({ TaskDetailPage }) => ({ default: TaskDetailPage })),
);
const ChallengeWorkflowPage = lazy(() =>
  import("@/pages/ChallengeWorkflowPage").then(({ ChallengeWorkflowPage }) => ({ default: ChallengeWorkflowPage })),
);
const FGSSessionPage = lazy(() => import("@/pages/FGSPage").then(({ FGSSessionPage }) => ({ default: FGSSessionPage })));
const BlackboardPage = lazy(() =>
  import("@/pages/BlackboardPage").then(({ BlackboardPage }) => ({ default: BlackboardPage })),
);
const FindingsPage = lazy(() =>
  import("@/pages/FindingsPage").then(({ FindingsPage }) => ({ default: FindingsPage })),
);
const ReportPage = lazy(() =>
  import("@/pages/ReportPage").then(({ ReportPage }) => ({ default: ReportPage })),
);
const FGSReportPage = lazy(() =>
  import("@/pages/FGSReport").then(({ FGSReportPage }) => ({ default: FGSReportPage })),
);

export function ShellErrorBoundary() {
  const err = useRouteError() as Error;
  const { t } = useTranslation();
  return (
    <div className="flex min-h-svh items-start justify-center bg-background p-8 text-foreground">
      <div
        role="alert"
        className="w-full max-w-2xl rounded-lg border border-destructive/25 bg-card p-5 text-card-foreground shadow-sm"
      >
        <div className="mb-2 flex items-center gap-2 text-destructive">
          <ShieldAlert className="h-5 w-5" aria-hidden="true" />
          <h2 className="text-lg font-semibold">{t("app.errorTitle")}</h2>
        </div>
        <p className="text-sm text-muted-foreground">{t("app.errorDescription")}</p>
        <details className="mt-3">
          <summary className="cursor-pointer text-sm font-medium">{t("app.errorDetails")}</summary>
          <pre className="mt-2 whitespace-pre-wrap text-sm text-muted-foreground">{err?.message ?? String(err)}</pre>
        </details>
      </div>
    </div>
  );
}

function useIsDesktopMd() {
  const [isDesktop, setIsDesktop] = useState(() => {
    if (typeof window === "undefined" || !window.matchMedia) return false;
    return window.matchMedia("(min-width: 768px)").matches;
  });

  useEffect(() => {
    if (!window.matchMedia) return;
    const mq = window.matchMedia("(min-width: 768px)");
    const onChange = () => setIsDesktop(mq.matches);
    onChange();
    mq.addEventListener("change", onChange);
    return () => mq.removeEventListener("change", onChange);
  }, []);

  return isDesktop;
}

export function ShellLayout() {
  const { t } = useTranslation();
  const [mobileNavOpen, setMobileNavOpen] = useState(false);
  const [commandPaletteOpen, setCommandPaletteOpen] = useState(false);
  const isDesktop = useIsDesktopMd();
  const menuButtonRef = useRef<HTMLButtonElement>(null);
  const sidebarRef = useRef<HTMLElement>(null);
  const sidebarAvailable = isDesktop || mobileNavOpen;

  const closeMobileNav = (options?: { restoreFocus?: boolean }) => {
    setMobileNavOpen(false);
    if (options?.restoreFocus !== false) {
      queueMicrotask(() => menuButtonRef.current?.focus());
    }
  };

  const openMobileNav = () => {
    setMobileNavOpen(true);
  };

  const toggleMobileNav = () => {
    if (mobileNavOpen) {
      closeMobileNav();
    } else {
      openMobileNav();
    }
  };

  useEffect(() => {
    if (!mobileNavOpen || isDesktop) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        closeMobileNav();
      }
    };
    window.addEventListener("keydown", onKeyDown);
    return () => window.removeEventListener("keydown", onKeyDown);
  }, [mobileNavOpen, isDesktop]);

  useEffect(() => {
    if (!mobileNavOpen || isDesktop) return;
    const firstFocusable = sidebarRef.current?.querySelector<HTMLElement>(
      'a[href], button:not([disabled]), [tabindex]:not([tabindex="-1"])',
    );
    firstFocusable?.focus();
  }, [mobileNavOpen, isDesktop]);

  return (
    <>
      <a
        href="#main-content"
        className="sr-only focus:fixed focus:left-3 focus:top-3 focus:z-50 focus:h-auto focus:w-auto focus:overflow-visible focus:rounded-md focus:border focus:border-border focus:bg-background focus:px-3 focus:py-2 focus:text-sm focus:font-medium focus:text-foreground focus:shadow-sm focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background"
      >
        {t("app.skipToMain")}
      </a>
      <div className="flex h-svh w-screen overflow-hidden bg-background text-foreground">
        {mobileNavOpen && !isDesktop && (
          <button
            type="button"
            aria-label="Dismiss navigation"
            className="fixed inset-0 z-40 bg-background/60 backdrop-blur-[1px] md:hidden"
            onClick={() => closeMobileNav()}
          />
        )}

        <aside
          ref={sidebarRef}
          id="workspace-sidebar"
          aria-label="CyberPenda workspace"
          aria-hidden={sidebarAvailable ? undefined : true}
          inert={sidebarAvailable ? undefined : true}
          className={cn(
            "flex w-[222px] shrink-0 flex-col border-r border-sidebar-border bg-sidebar text-sidebar-foreground",
            "fixed inset-y-0 left-0 z-50 transition-transform duration-200 ease-geist md:static md:z-auto md:translate-x-0",
            mobileNavOpen ? "translate-x-0" : "-translate-x-full md:translate-x-0",
          )}
        >
          <div className="flex h-14 shrink-0 items-center gap-2.5 px-[27px]">
            <Logo className="h-7 w-7" />
            <h2 className="flex items-center text-[17px] font-semibold tracking-[-0.6px]">
              <span className="sr-only">CyberPenda</span>
              <LogoWordmark className="h-[19px] w-auto translate-y-[1.5px]" />
            </h2>
          </div>
          <WorkspaceSidebar onNavigate={() => closeMobileNav({ restoreFocus: false })} />
        </aside>
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        <WorkspaceTopbar navigationOpen={mobileNavOpen} onToggleNavigation={toggleMobileNav} menuButtonRef={menuButtonRef} onOpenCommandPalette={() => setCommandPaletteOpen(true)} />
        <main
          id="main-content"
          tabIndex={-1}
          className="flex min-h-0 min-w-0 flex-1 flex-col overflow-x-hidden overflow-y-auto bg-background"
        >
          <Suspense fallback={<div role="status" className="p-6 text-sm text-muted-foreground">{t("app.loading")}</div>}>
            <Outlet />
          </Suspense>
        </main>
        </div>
      </div>
      <WorkspaceCommandPalette open={commandPaletteOpen} onOpenChange={setCommandPaletteOpen} />
    </>
  );
}

function createAppRouter() {
  return createBrowserRouter([
    {
      element: <ShellLayout />,
      errorElement: <ShellErrorBoundary />,
      children: [
        { path: "/", element: <ProjectListPage /> },
        { path: "/sessions", element: <SessionHomePage /> },
        { path: "/sessions/archived", element: <SessionHomePage view="archived" /> },
        { path: "/sessions/:sessionId/blackboard", element: <FGSSessionPage /> },
        { path: "/sessions/:sessionId", element: <SessionDetailPage /> },
        { path: "/profiles", element: <RuntimeProfilesPage /> },
        { path: "/model-providers", element: <ModelProvidersPage /> },
        { path: "/credentials", element: <CredentialBindingsPage /> },
        { path: "/skills", element: <SkillsPage /> },
        { path: "/projects/:projectId", element: <ProjectDashboardPage /> },
        { path: "/projects/:projectId/orchestration", element: <OrchestrationPage /> },
        { path: "/projects/:projectId/assets", element: <AssetsPage /> },
        { path: "/projects/:projectId/traffic", element: <TrafficPage /> },
        { path: "/projects/:projectId/scope", element: <ScopeEditorPage /> },
        { path: "/projects/:projectId/credentials", element: <ProjectCredentialBindingsPage /> },
        { path: "/projects/:projectId/tasks", element: <TasksPage /> },
        { path: "/projects/:projectId/tasks/new", element: <TaskLaunchPage /> },
        { path: "/projects/:projectId/tasks/:taskId", element: <TaskDetailPage /> },
        { path: "/projects/:projectId/tasks/:taskId/challenges", element: <ChallengeWorkflowPage /> },
        { path: "/projects/:projectId/blackboard/*", element: <BlackboardPage /> },
        { path: "/projects/:projectId/blackboard", element: <BlackboardPage /> },
        { path: "/projects/:projectId/findings", element: <FindingsPage /> },
        { path: "/projects/:projectId/evidence", element: <BlackboardPage /> },
        { path: "/projects/:projectId/report", element: <ReportPage /> },
        { path: "/projects/:projectId/solution", element: <FGSReportPage /> },
      ],
    },
  ]);
}

export default function App() {
  const router = useMemo(() => createAppRouter(), []);
  return (
    <OperatorCredentialGate>
      <RouterProvider router={router} useTransitions={false} />
    </OperatorCredentialGate>
  );
}
