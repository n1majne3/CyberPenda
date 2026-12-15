import { useEffect, useState } from "react";
import { NavLink, useParams } from "react-router-dom";
import { apiGet, type OrchestrationAttentionList, type Project } from "@/lib/api";
import { PROJECT_COUNTS_CHANGED_EVENT } from "@/lib/projectEvents";
import { cn } from "@/lib/utils";
import { useTranslation } from "react-i18next";

type NavItem = { to: string; label: string; end?: boolean; count?: number };

export function ProjectNav({ compact = false }: { compact?: boolean }) {
  const { t } = useTranslation();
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
  const links: NavItem[] = fgs ? [{to:"",label:t("navigation.overview"),end:true},{to:"/tasks",label:t("navigation.tasks"),count:counts.tasks},{to:"/blackboard",label:t("navigation.blackboard")},{to:"/assets",label:t("navigation.assets"),count:counts.assets},{to:"/traffic",label:t("navigation.traffic")},{to:"/orchestration",label:t("navigation.needsYou"),count:attentionCount},...(isCTF?[]:[{to:"/findings",label:t("navigation.findings"),count:counts.findings} satisfies NavItem]),{to:"/report",label:t("navigation.report")},{to:"/scope",label:t("navigation.scope")}] : [
    { to: "", label: t("navigation.overview"), end: true },
    { to: "/tasks", label: t("navigation.tasks"), count: counts.tasks },
    { to: "/blackboard", label: t("navigation.blackboard") },
    { to: "/assets", label: t("navigation.assets"), count: counts.assets },
    { to: "/traffic", label: t("navigation.traffic") },
    { to: "/orchestration", label: t("navigation.needsYou"), count: attentionCount },
    isCTF
      ? { to: "/solution", label: t("navigation.solution") }
      : { to: "/findings", label: t("navigation.findings"), count: counts.findings },
    { to: "/evidence", label: t("navigation.evidence"), count: counts.evidence },
    ...(!isCTF ? [{ to: "/report", label: t("navigation.report") } satisfies NavItem] : []),
    { to: "/scope", label: t("navigation.scope") },
  ];
  links.push({ to: "/credentials", label: t("navigation.credentials") });

  return (
    <nav aria-label={t("navigation.projectSections")} className="flex w-full gap-[27px] overflow-x-auto text-xs">
      {links.map((link) => (
        <NavLink
          key={link.to}
          to={`${base}${link.to}`}
          end={link.end}
          className={({ isActive }) =>
            cn(
              "shrink-0 whitespace-nowrap border-b-2 border-transparent transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring focus-visible:ring-offset-2 focus-visible:ring-offset-background",
              compact ? "pb-1.5" : "pb-[13px]",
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
