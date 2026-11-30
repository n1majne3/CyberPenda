import { useEffect, useState } from "react";
import { NavLink, useParams } from "react-router-dom";
import { apiGet, type OrchestrationAttentionList, type Project } from "@/lib/api";
import { PROJECT_COUNTS_CHANGED_EVENT } from "@/lib/projectEvents";
import { cn } from "@/lib/utils";

type NavItem = { to: string; label: string; end?: boolean; count?: number };

/**
 * Project navigation order from the operator IA (read contract §19.1):
 * Overview → Tasks → Blackboard → Assets → Findings|Solution → Evidence → Report? → Scope.
 */
export function ProjectNav() {
  const { projectId } = useParams<{ projectId: string }>();
  const [fgs, setFGS] = useState(false);
  const [kind, setKind] = useState<string>("pentest");
  const [counts, setCounts] = useState<Record<string, number>>({});
  const [attentionCount, setAttentionCount] = useState(0);
  const [refresh, setRefresh] = useState(0);

  useEffect(() => {
    const listener = () => setRefresh((value) => value + 1);
    window.addEventListener(PROJECT_COUNTS_CHANGED_EVENT, listener);
    return () => window.removeEventListener(PROJECT_COUNTS_CHANGED_EVENT, listener);
  }, []);

  useEffect(() => {
    if (!projectId) return;
    let cancelled = false;
    (async () => {
      try {
        const [project, dashboard, attention] = await Promise.all([
          apiGet<Project>(`/api/projects/${projectId}`),
          // Counts are advisory chrome; a dashboard failure must not break nav.
          apiGet<{ counts?: { tasks?: number; findings?: number; evidence?: number; assets?: number } }>(
            `/api/projects/${projectId}/dashboard`,
          ).catch(() => ({ counts: {} as { tasks?: number; findings?: number; evidence?: number; assets?: number } })),
          apiGet<OrchestrationAttentionList>(`/api/v2/projects/${projectId}/orchestration/attention`).catch(() => ({ items: [] })),
        ]);
        if (cancelled) return;
        setKind(project.kind || "pentest");
setFGS(project.blackboard_protocol === "fgs");
        setAttentionCount(attention.items?.length ?? 0);
        setCounts({
          tasks: dashboard.counts?.tasks ?? 0,
          findings: dashboard.counts?.findings ?? 0,
          evidence: dashboard.counts?.evidence ?? 0,
          assets: dashboard.counts?.assets ?? 0,
        });
      } catch {
        if (!cancelled) setKind("pentest");
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [projectId, refresh]);

  const base = `/projects/${projectId}`;
  const isCTF = kind === "ctf_challenge";
  const links: NavItem[] = fgs ? [{to:"",label:"Overview",end:true},{to:"/tasks",label:"Tasks",count:counts.tasks},{to:"/blackboard",label:"Blackboard"},{to:"/assets",label:"Assets",count:counts.assets},{to:"/traffic",label:"Traffic"},{to:"/orchestration",label:"Needs you",count:attentionCount},...(isCTF?[]:[{to:"/findings",label:"Findings",count:counts.findings} satisfies NavItem]),{to:"/report",label:"Report"},{to:"/scope",label:"Scope"}] : [
    { to: "", label: "Overview", end: true },
    { to: "/tasks", label: "Tasks", count: counts.tasks },
    { to: "/blackboard", label: "Blackboard" },
    { to: "/assets", label: "Assets", count: counts.assets },
    { to: "/traffic", label: "Traffic" },
    { to: "/orchestration", label: "Needs you", count: attentionCount },
    isCTF
      ? { to: "/solution", label: "Solution" }
      : { to: "/findings", label: "Findings", count: counts.findings },
    { to: "/evidence", label: "Evidence", count: counts.evidence },
    ...(!isCTF ? [{ to: "/report", label: "Report" } satisfies NavItem] : []),
    { to: "/scope", label: "Scope" },
  ];

  return (
    <nav aria-label="Project sections" className="flex w-full gap-[27px] overflow-x-auto text-xs">
      {links.map((link) => (
        <NavLink
          key={link.to}
          to={`${base}${link.to}`}
          end={link.end}
          className={({ isActive }) =>
            cn(
              "shrink-0 whitespace-nowrap border-b-2 border-transparent pb-[13px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background",
              isActive
                ? "border-signal font-medium text-signal"
                : "text-muted-foreground hover:text-foreground",
            )
          }
        >
          {link.label}
          {link.count != null && link.count > 0 && (
            <span className="ml-1.5 text-[10px] tabular-nums text-muted-foreground">{link.count}</span>
          )}
        </NavLink>
      ))}
    </nav>
  );
}
