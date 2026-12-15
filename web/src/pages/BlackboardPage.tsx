import { useEffect, useState } from "react";
import { useParams } from "react-router-dom";
import { apiGet, type Project } from "@/lib/api";
import { ProjectPageShell } from "@/components/ProjectPageShell";
import { FGSBoard } from "./FGSPage";

export function BlackboardPage() {
  const { projectId = "" } = useParams<{ projectId: string }>();
  const [project, setProject] = useState<Project>();
  const [error, setError] = useState<{ projectId: string; message: string } | null>(null);
  useEffect(() => {
    let active = true;
    apiGet<Project>(`/api/projects/${projectId}`)
      .then((value) => { if (active) setProject(value); })
      .catch((err: unknown) => {
        if (active) setError({ projectId, message: err instanceof Error ? err.message : "Cannot read Project" });
      });
    return () => { active = false; };
  }, [projectId]);
  if (error?.projectId === projectId) return <p role="alert">{error.message}</p>;
  if (!project || project.id !== projectId) return <p className="p-6">Loading Blackboard…</p>;
  return (
    <ProjectPageShell title="Blackboard">
      <FGSBoard key={projectId} scope="projects" id={projectId} />
    </ProjectPageShell>
  );
}
