import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { apiGet } from "@/lib/api";
import { FGSReportPage } from "./FGSReport";
import { ReportStudioPage } from "./ReportStudioPage";

export function ReportPage() {
  const { projectId = "" } = useParams<{ projectId: string }>();
  const [state, setState] = useState<{ projectId: string; kind?: string; error?: string }>({ projectId });
  useEffect(() => {
    let cancelled = false;
    apiGet<{ kind?: string }>(`/api/projects/${encodeURIComponent(projectId)}`).then((project) => {
      if (!cancelled) setState({ projectId, kind: project.kind || "pentest" });
    }).catch((cause) => {
      if (!cancelled) setState({ projectId, error: cause instanceof Error ? cause.message : "Cannot load Project" });
    });
    return () => { cancelled = true; };
  }, [projectId]);
  const current = state.projectId === projectId ? state : undefined;
  if (current?.error) return <p role="alert" className="p-6">{current.error}</p>;
  if (!current?.kind) return <p className="p-6">Loading report…</p>;
  return current.kind === "ctf_challenge" || import.meta.env.VITE_DEMO_MODE === "true" ? <FGSReportPage /> : <ReportStudioPage />;
}
