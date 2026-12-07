import { useState } from "react";
import { Link, useNavigate, useParams } from "react-router-dom";
import { Rocket } from "lucide-react";
import { AttachmentPicker } from "@/components/AttachmentPicker";
import { LaunchSummaryRail } from "@/components/LaunchSummaryRail";
import { RuntimeLaunchControls } from "@/components/RuntimeLaunchControls";
import { useRuntimeLaunchControls } from "@/components/useRuntimeLaunchControls";
import { ProjectPageShell } from "@/components/ProjectPageShell";
import { Label, Select, Textarea } from "@/components/ui";
import { apiPost, apiPostForm } from "@/lib/api";
import { useTranslation } from "react-i18next";

export function TaskLaunchPage() {
  const { t } = useTranslation();
  const { projectId } = useParams<{ projectId: string }>();
  const navigate = useNavigate();
  const launchControls = useRuntimeLaunchControls({ projectId, defaultBlackboardMode: "working_graph" });
  const [taskType, setTaskType] = useState("");
  const [goal, setGoal] = useState("");
  const [launching, setLaunching] = useState(false);
  const [attachments, setAttachments] = useState<File[]>([]);

  async function launchTask() {
    if (!projectId) return;
    setLaunching(true);
    launchControls.setError(null);
    try {
      const checked = await launchControls.runPreflight(`/api/projects/${projectId}/preflight`);
      if (!checked.pass) {
        launchControls.setError(t("launch.preflightFailed"));
        return;
      }
      const launch = launchControls.launchPayload();
      const payload = {
        type: taskType,
        goal,
        ...launch,
      };
      const taskPath = `/api/projects/${projectId}/tasks`;
      let created: { id: string };
      if (attachments.length > 0) {
        const body = new FormData();
        body.append("payload", JSON.stringify(payload));
        for (const file of attachments) body.append("attachments", file);
        created = await apiPostForm<{ id: string }>(taskPath, body);
      } else {
        created = await apiPost<{ id: string }>(taskPath, payload);
      }
      navigate(`/projects/${projectId}/tasks/${created.id}`);
    } catch (cause) {
      launchControls.setError((cause as Error).message);
    } finally {
      setLaunching(false);
    }
  }

  const hostBlocked = launchControls.form.runner === "host" && !launchControls.hostActivated;
  const projectKind = launchControls.project?.kind === "ctf_challenge" ? "ctf_challenge" : "pentest";
  const taskTypeMatchesProject = taskType !== "" && taskType === projectKind;

  return (
    <ProjectPageShell
      title={
        <h1 className="flex items-center gap-2 text-xl font-semibold tracking-tight">
          <Rocket className="h-5 w-5 text-signal" /> {t("taskLaunch.title")}
        </h1>
      }
      description={t("taskLaunch.subtitle")}
      bodyClassName="grid w-full grid-cols-1 gap-[35px] lg:grid-cols-[minmax(0,1fr)_258px]"
    >
      <div className="space-y-5">
        <section className="border-b border-border pb-6">
          <div>
            <Label htmlFor="goal" className="text-sm font-medium">{t("taskLaunch.prompt")}</Label>
            <Textarea
              id="goal"
              name="task_goal"
              rows={4}
              value={goal}
              onChange={(event) => setGoal(event.target.value)}
              placeholder={t("taskLaunch.promptPlaceholder")}
              autoComplete="off"
              className="mt-2 w-full resize-none rounded-lg border border-input bg-background px-3.5 py-3 text-sm leading-relaxed outline-none placeholder:text-muted-foreground focus:border-ring"
            />
            <div className="mt-3">
              <AttachmentPicker
                id="attachments"
                variant="compact"
                files={attachments}
                onFilesChange={setAttachments}
                onError={launchControls.setError}
                ownerLabel={t("topbar.task").toLowerCase()}
              />
            </div>
          </div>
        </section>

          <div>
            <Label htmlFor="task-type">{t("taskLaunch.type")}</Label>
            <Select id="task-type" name="task_type" value={taskType} onChange={(event) => setTaskType(event.target.value)}>
              <option value="" disabled>{t("taskLaunch.selectType")}</option>
              <option value="pentest">{t("projects.pentest")}</option>
              <option value="ctf_challenge">{t("projects.ctfChallenge")}</option>
            </Select>
            <p className="mt-1 text-xs text-muted-foreground">{t("taskLaunch.typeHelp")}</p>
            {taskType !== "" && !taskTypeMatchesProject && (
              <p role="alert" className="mt-2 rounded-md border border-warning/30 bg-warning/10 p-3 text-sm text-warning">
                {t("taskLaunch.typeMismatch")} <Link className="underline underline-offset-2" to={`/projects/${projectId}`}>{t("taskLaunch.convertProject")}</Link>
              </p>
            )}
          </div>

        <RuntimeLaunchControls controller={launchControls} ownerLabel="task" initialInput={goal} />


      </div>

<LaunchSummaryRail
        controller={launchControls}
        disabled={!taskTypeMatchesProject || !launchControls.launchReady(goal) || launching || hostBlocked}
        busy={launching}
        label={t("taskLaunch.launch")}
        onClick={launchTask}
      />
    </ProjectPageShell>
  );
}
