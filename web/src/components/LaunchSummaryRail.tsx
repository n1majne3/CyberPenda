import { useEffect, useState } from "react";
import { Rocket, ShieldCheck } from "lucide-react";
import type { Skill } from "@/lib/api";
import { bindingDestination, effectiveProjectCredentialBindings, loadCredentialBindings, modelCredentialEnvNames } from "@/lib/projectCredentialBindings";
import { Button } from "@/components/ui";
import { displayReasoningEffortForProvider } from "@/pages/runtimeProfileForm";
import type { RuntimeLaunchController } from "./useRuntimeLaunchControls";
import { useTranslation } from "react-i18next";

export function LaunchSummaryRail({
  controller,
  disabled,
  busy,
  label,
  busyLabel,
  onClick,
  submit = false,
  projectId,
}: {
  controller: RuntimeLaunchController;
  disabled: boolean;
  busy: boolean;
  label: string;
  busyLabel?: string;
  onClick?: () => void;
  submit?: boolean;
  projectId?: string;
}) {
  const { t } = useTranslation();
  const {
    form,
    presetId,
    presetMode,
    profiles,
    plugins,
    compatibleProviders,
    modelProviders,
    containerCLI,
    blackboardMode,
    enabledSkillsPreview,
  } = controller;
  const [bindingData, setBindingData] = useState<{
    projectId?: string;
    bindings: Awaited<ReturnType<typeof loadCredentialBindings>>;
  } | null>(null);
  useEffect(() => {
    let cancelled = false;
    loadCredentialBindings(projectId)
      .then((bindings) => {
        if (!cancelled) setBindingData({ projectId, bindings });
      })
      .catch(() => {});
    return () => {
      cancelled = true;
    };
  }, [projectId]);

  const runtimeDisplay = plugins.find((plugin) => plugin.id === form.runtime)?.name ?? (form.runtime || "—");
  const summaryProvider = compatibleProviders.find((provider) => provider.id === form.modelProviderId);
  const summaryPreset = profiles.find((profile) => profile.id === presetId);
  const resolvedModel = form.modelOverride
    || (presetMode ? summaryPreset?.fields.model_override?.trim() ?? "" : "")
    || summaryProvider?.catalog?.default_model?.trim()
    || t("launch.defaultModel");
  const modelDisplay = [summaryProvider?.name, resolvedModel].filter(Boolean).join(" · ") || "—";
  const runnerDisplay = form.runner === "host" ? t("launch.host") : containerCLI === "podman" ? "Podman" : "Docker";
  const blackboardDisplay = blackboardMode === "disabled" ? t("launch.disabled") : "FGS";
  const profileDisplay = presetMode ? t("launch.runtimeProfilePrefix", { name: profiles.find((profile) => profile.id === presetId)?.name ?? presetId }) : t("launch.directConfiguration");
  const apiKeyEnv = summaryProvider?.api_key_env ?? "";
  const bindings = bindingData?.projectId === projectId ? bindingData?.bindings : undefined;
  const globalKeyBinding = bindings?.global.find((binding) => binding.credential_ref === apiKeyEnv && !binding.disabled);
  const projectKeyBinding = bindings?.project.find((binding) => binding.credential_ref === apiKeyEnv && !binding.disabled);
  const configuredBinding = globalKeyBinding ?? projectKeyBinding;
  const projectBindings = projectId && bindings
    ? effectiveProjectCredentialBindings(bindings.global, bindings.project, modelCredentialEnvNames(modelProviders, form.runtime))
    : [];
  if (projectId && configuredBinding?.scope === "project") {
    const index = projectBindings.findIndex((binding) => binding.credential_ref === apiKeyEnv);
    if (index >= 0) projectBindings[index] = configuredBinding;
    else projectBindings.push(configuredBinding);
  }

  return (
    <aside className="h-fit pb-24 lg:sticky lg:top-6 lg:pb-0">
      <div className="rounded-lg border border-border bg-card p-[19px]">
        <div className="mb-4"><span className="text-sm font-medium">{t("launch.summaryTitle")}</span></div>
        <dl className="space-y-3 text-[11px]">
          <div className="flex justify-between gap-3"><dt className="shrink-0 whitespace-nowrap text-muted-foreground">{t("launch.runtime")}</dt><dd className="min-w-0 truncate font-medium">{runtimeDisplay}</dd></div>
          <div className="flex justify-between gap-3"><dt className="shrink-0 whitespace-nowrap text-muted-foreground">{t("launch.model")}</dt><dd className="min-w-0 truncate font-mono">{modelDisplay}</dd></div>
          <div className="flex justify-between gap-3"><dt className="shrink-0 whitespace-nowrap text-muted-foreground">{t("launch.effort")}</dt><dd className="font-medium">{displayReasoningEffortForProvider(form.runtime, form.reasoningEffort) || t("launch.defaultEffort")}</dd></div>
          <div className="flex justify-between gap-3"><dt className="shrink-0 whitespace-nowrap text-muted-foreground">{t("launch.runner")}</dt><dd className="font-medium">{runnerDisplay}</dd></div>
          <div className="flex justify-between gap-3"><dt className="shrink-0 whitespace-nowrap text-muted-foreground">{t("launch.blackboard")}</dt><dd className="font-medium">{blackboardDisplay}</dd></div>
          <div className="flex justify-between gap-3"><dt className="shrink-0 whitespace-nowrap text-muted-foreground">{t("launch.skills")}</dt><dd className="font-medium">{t("launch.enabledCount", { count: enabledSkillsPreview.length })}</dd></div>
        </dl>
        <div className="fixed inset-x-0 bottom-0 z-30 border-t border-border bg-background/95 px-4 pt-3 pb-[calc(0.75rem+env(safe-area-inset-bottom))] backdrop-blur lg:static lg:z-auto lg:mt-5 lg:bg-transparent lg:px-0 lg:pt-4 lg:pb-0 lg:backdrop-blur-none">
          <Button type={submit ? "submit" : "button"} onClick={onClick} disabled={disabled} className="w-full">
            <Rocket className="h-4 w-4" /> {busy ? (busyLabel ?? t("launch.launching")) : label}
          </Button>
          <p className="mt-2 text-center text-xs text-muted-foreground">{t("launch.preflightAutomatic")}</p>
        </div>
      </div>
      <div className="mt-5 text-[11px] leading-5 text-muted-foreground">
        <div className="flex items-center gap-2 font-medium text-foreground"><ShieldCheck className="h-4 w-4 text-success" />{t("launch.preflightPreview")}</div>
        <p className="mt-1">
          {profileDisplay}
          {apiKeyEnv && (
            <>
              {" · "}
              <span className="font-mono">{apiKeyEnv}</span>
              {bindings && (configuredBinding
                ? <span className="text-success"> {t("launch.configured")}</span>
                : <span className="text-warning"> {t("launch.notConfigured")}</span>)}
            </>
          )}
        </p>
        {projectBindings.length > 0 && (
          <ul aria-label={t("launch.projectCredentialBindings")} className="mt-2 space-y-0.5">
            {projectBindings.map((binding) => (
              <li key={binding.id} className="flex justify-between gap-2">
                <span className="truncate font-mono" title={binding.credential_ref}>
                  {binding.disabled ? binding.credential_ref : bindingDestination(binding) || binding.credential_ref}
                </span>
                <span>{binding.disabled ? t("launch.disabled") : binding.scope === "project" ? t("launch.projectBinding") : t("launch.inheritedBinding")}</span>
              </li>
            ))}
          </ul>
        )}
      </div>
    </aside>
  );
}

export function LaunchSkillsPreviewCard({ presetMode, profileId, loading, error, skills, ready }: { presetMode: boolean; profileId: string; loading: boolean; error: string | null; skills: Skill[]; ready: boolean }) {
  const { t } = useTranslation();
  return (
    <div>
      <p className="mb-3 text-xs text-muted-foreground">{presetMode ? t("launch.skillsDetailProfile") : t("launch.skillsDetailDirect")}</p>
      {profileId && <p className="mb-3 font-mono text-[11px] text-muted-foreground truncate">{t("launch.profileId", { id: profileId })}</p>}
      {loading && <p className="text-sm text-muted-foreground">{t("launch.loadingEnabledSkills")}</p>}
      {error && <p className="text-sm text-destructive">{error}</p>}
      {!loading && !error && ready && skills.length === 0 && <p className="text-sm text-muted-foreground">{profileId ? t("launch.noSkillsForProfile") : t("launch.noMatchingSkillsProfile")}</p>}
      {!loading && !error && skills.length > 0 && <div className="max-h-60 space-y-2 overflow-y-auto overscroll-y-contain pr-1" aria-label={t("launch.enabledSkillsAria", { count: skills.length })}>{skills.map((skill) => <div key={skill.id} className="rounded-lg border border-border/60 bg-background/50 p-2 text-sm"><div className="font-medium">{skill.name || skill.id}</div><div className="font-mono text-xs text-muted-foreground">{skill.id}</div></div>)}</div>}
    </div>
  );
}
