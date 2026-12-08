import { useEffect, useState, type ReactNode } from "react";
import { AlertTriangle, Ban, BookOpen, Bookmark, ChevronRight, ChevronsUpDown, Container, GitBranch, Globe, Sparkles, Terminal, type LucideIcon } from "lucide-react";
import type { BlackboardMode } from "@/lib/api";
import { Card, Label, Select, type SelectProps } from "@/components/ui";
import { SectionLabel } from "@/components/shared";
import { cn } from "@/lib/utils";
import { displayReasoningEffortForProvider, REASONING_EFFORT_VALUES } from "@/pages/runtimeProfileForm";
import { canPreviewLaunchSkills } from "@/pages/taskLaunchSkills";
import { type RuntimeLaunchController, launchUnavailableReason } from "./useRuntimeLaunchControls";
import { PreflightCard } from "./LaunchPreflightCard";
import { useTranslation } from "react-i18next";
import { LaunchSkillsPreviewCard } from "./LaunchSummaryRail";

export function RuntimeLaunchControls({
  controller,
  ownerLabel,
  initialInput,
  allowDisabledBlackboardMode = true,
}: {
  controller: RuntimeLaunchController;
  ownerLabel: "task" | "session";
  initialInput: string;
  allowDisabledBlackboardMode?: boolean;
}) {
  const { t } = useTranslation();
  const {
    form,
    setForm,
    presetId,
    presetMode,
    presetOpen,
    setPresetOpen,
    hostActivated,
    setHostActivated,
    containerCLI,
    setContainerCLI,
    sandboxNetwork,
    setSandboxNetwork,
    sandboxVPNTun,
    setSandboxVPNTun,
    blackboardMode,
    setBlackboardMode,
    preflight,
    setPreflight,
    skillsProfileId,
    skillsPreview,
    skillsPreviewLoading,
    skillsPreviewError,
    enabledSkillsPreview,
    launchRuntimePlugins,
    launchProfiles,
    compatibleProviders,
    modelOptions,
    error,
    updateRuntime,
    updateModelProvider,
    updatePreset,
  } = controller;
  useEffect(() => {
    if (!allowDisabledBlackboardMode && blackboardMode === "disabled") {
      setBlackboardMode("working_graph");
      setPreflight(null);
    }
  }, [allowDisabledBlackboardMode, blackboardMode, setBlackboardMode, setPreflight]);
  const hostRunner = form.runner === "host";
  const hostBlocked = hostRunner && !hostActivated;
  const unavailableReason = launchUnavailableReason({
    input: initialInput,
    inputLabel: ownerLabel === "task" ? t("launch.taskGoal") : t("launch.sessionGoal"),
    form,
    presetMode,
    compatibleProviderCount: compatibleProviders.length,
    hostBlocked,
  });
  const unavailableReasonMessage = unavailableReason ? t(unavailableReason.key, "values" in unavailableReason ? unavailableReason.values : undefined) : null;
  const runnerSelectValue = form.runner === "host" ? "host" : containerCLI;
  const engineLabel = form.runner === "host" ? "host" : containerCLI;
  const ownerDisplay = ownerLabel === "task" ? t("topbar.task").toLowerCase() : t("topbar.session").toLowerCase();
  const runnerSummary = form.runner === "host"
    ? t("launch.host")
    : `${engineLabel === "podman" ? "Podman" : "Docker"} · ${sandboxNetwork === "host_proxy_only" ? t("launch.hostProxyOnly") : t("launch.defaultBridge")} · VPN TUN ${sandboxVPNTun ? t("launch.on") : t("launch.off")}`;
  const skillsSummary = skillsPreviewLoading
    ? t("launch.loading")
    : skillsPreviewError
      ? t("launch.error")
      : t("launch.enabledCount", { count: enabledSkillsPreview.length });
  const blackboardModeCards: { mode: BlackboardMode; icon: LucideIcon; title: string; description: string; disabled: boolean }[] = [
    { mode: "working_graph", icon: Sparkles, title: "FGS", description: t("launch.fgsDescription"), disabled: false },
    ...(allowDisabledBlackboardMode
      ? [{ mode: "disabled" as const, icon: Ban, title: t("launch.disabled"), description: ownerLabel === "task" ? t("launch.blackboardDisabledTask") : t("launch.blackboardDisabledSession"), disabled: false }]
      : []),
  ];

  return (
    <>
      <section className="rounded-lg border border-border bg-card shadow-sm">
        <div className="border-b border-border px-4 py-3">
          <span className="text-sm font-medium">{t("launch.runtimeAndModel")}</span>
        </div>
        <div className="grid grid-cols-2 gap-x-4 gap-y-4 p-4">
          <div>
            <Label htmlFor="launch-runtime">{t("launch.runtime")}</Label>
            <ControlSelect leadingIcon={Terminal} id="launch-runtime" name="runtime" value={form.runtime} disabled={presetMode} onChange={(event) => updateRuntime(event.target.value)}>
              {launchRuntimePlugins.map((plugin) => <option key={plugin.id} value={plugin.id}>{plugin.name}</option>)}
            </ControlSelect>
          </div>
          <div>
            <Label htmlFor="launch-model-provider">{t("launch.modelProvider")}</Label>
            <ControlSelect id="launch-model-provider" name="model_provider" value={form.modelProviderId} disabled={presetMode} onChange={(event) => updateModelProvider(event.target.value)}>
              {compatibleProviders.length === 0
                ? <option value="">{t("launch.noCompatibleProviders")}</option>
                : compatibleProviders.map((provider) => <option key={provider.id} value={provider.id}>{provider.name}</option>)}
            </ControlSelect>
          </div>
          <div>
            <Label htmlFor="launch-model">{t("launch.model")}</Label>
            <ControlSelect
              id="launch-model"
              name="model"
              value={form.modelOverride}
              onChange={(event) => { setForm((current) => ({ ...current, modelOverride: event.target.value })); setPreflight(null); }}
              disabled={!presetMode && modelOptions.length === 0}
            >
              {modelOptions.length === 0 ? (
                <option value="">{form.modelOverride || t("launch.defaultModel")}</option>
              ) : (
                <>
                  {form.modelOverride && !modelOptions.includes(form.modelOverride) && <option value={form.modelOverride}>{form.modelOverride}</option>}
                  {modelOptions.map((model) => <option key={model} value={model}>{model}</option>)}
                </>
              )}
            </ControlSelect>
          </div>
          <div>
            <Label id="launch-reasoning-effort-label">{t("launch.reasoningEffort")}</Label>
            <div role="group" aria-labelledby="launch-reasoning-effort-label" className="mt-1.5 flex rounded-lg border border-input p-0.5">
              {REASONING_EFFORT_VALUES.map((effort) => (
                <button
                  key={effort}
                  type="button"
                  aria-pressed={displayReasoningEffortForProvider(form.runtime, form.reasoningEffort) === effort}
                  onClick={() => { setForm((current) => ({ ...current, reasoningEffort: effort })); setPreflight(null); }}
                  className={cn(
                    "flex-1 rounded-md px-2 py-1 text-xs transition-colors",
                    displayReasoningEffortForProvider(form.runtime, form.reasoningEffort) === effort
                      ? "bg-primary font-medium text-primary-foreground"
                      : "text-muted-foreground hover:text-foreground",
                  )}
                >
                  {effort}
                </button>
              ))}
            </div>
          </div>
        </div>
        {!presetMode && form.runtime && compatibleProviders.length === 0 && (
          <div className="border-t border-border px-4 py-3">
            <p className="text-sm font-medium text-warning">{t("launch.noCompatibleProvidersTitle")}</p>
            <p className="mt-1 text-xs text-muted-foreground">{t("launch.noCompatibleProvidersHelp")}</p>
            <a href="/model-providers" target="_blank" rel="noreferrer" className="mt-2 inline-flex text-xs font-medium text-signal hover:underline">
              {t("launch.addModelProvider")}
            </a>
          </div>
        )}
      </section>

      <div>
        <SectionLabel className="mb-2 px-0.5">{t("launch.advancedConfiguration")}</SectionLabel>
        <div className="space-y-2">
          <ConfigAccordion icon={Container} title={t("launch.runnerAndNetwork")} summary={runnerSummary}>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <Label htmlFor="launch-runner">{t("launch.runner")}</Label>
                <ControlSelect
                  id="launch-runner"
                  name="runner"
                  value={runnerSelectValue}
                  onChange={(event) => {
                    const value = event.target.value;
                    if (value === "host") {
                      setForm((current) => ({ ...current, runner: "host" }));
                    } else {
                      setForm((current) => ({ ...current, runner: "sandbox" }));
                      setContainerCLI(value === "podman" ? "podman" : "docker");
                      setHostActivated(false);
                    }
                    setPreflight(null);
                  }}
                >
                  <option value="docker">Docker</option>
                  <option value="podman">Podman</option>
                  <option value="host">{t("launch.host")}</option>
                </ControlSelect>
                {form.runner === "sandbox" && (
                  <p className="mt-1 text-xs text-muted-foreground">
                    {t("launch.containerEngineHelp", { engine: engineLabel })}
                  </p>
                )}
              </div>
              {form.runner === "sandbox" && (
                <div>
                  <Label htmlFor="launch-sandbox-network">{engineLabel === "podman" ? t("launch.podmanNetwork") : t("launch.dockerNetwork")}</Label>
                  <ControlSelect
                    id="launch-sandbox-network"
                    name="sandbox_network"
                    value={sandboxNetwork}
                    onChange={(event) => {
                      const next = event.target.value;
                      setSandboxNetwork(next);
                      if (next === "host_proxy_only") setSandboxVPNTun(false);
                      setPreflight(null);
                    }}
                  >
                    <option value="">{t("launch.defaultBridge")}</option>
                    <option value="host_proxy_only">{t("launch.hostProxyOnly")}</option>
                  </ControlSelect>
                </div>
              )}
            </div>
            {form.runner === "sandbox" && (
              <label className="mt-3 flex items-start gap-2 text-sm">
                <input
                  type="checkbox"
                  id="launch-sandbox-vpn-tun"
                  name="sandbox_vpn_tun"
                  checked={sandboxVPNTun}
                  disabled={sandboxNetwork === "host_proxy_only"}
                  onChange={(event) => {
                    setSandboxVPNTun(event.target.checked);
                    setPreflight(null);
                  }}
                  className="mt-0.5 h-4 w-4 accent-primary"
                />
                <span>
                  <span className="font-medium">VPN TUN</span>
                  <span className="mt-0.5 block text-xs text-muted-foreground">
                    {t("launch.vpnTunDescription", { engine: engineLabel })}
                  </span>
                </span>
              </label>
            )}
          </ConfigAccordion>

          <ConfigAccordion icon={Globe} title={t("launch.browserAccess")} summary={controller.hostBrowserEnabled ? t("launch.on") : t("launch.off")}>
            <div className="flex items-center gap-2">
              <input
                type="checkbox"
                id="launch-host-browser"
                checked={controller.hostBrowserEnabled}
                aria-describedby="launch-host-browser-boundary"
                onChange={(event) => { controller.setHostBrowserEnabled(event.target.checked); setPreflight(null); }}
                className="h-4 w-4 accent-primary"
              />
              <label htmlFor="launch-host-browser" className="text-sm font-medium">{t("launch.enableHostBrowser")}</label>
            </div>
            <p id="launch-host-browser-boundary" className="mt-2 text-xs text-muted-foreground">
              {t("launch.hostBrowserHelp")}
            </p>
          </ConfigAccordion>

          <ConfigAccordion icon={GitBranch} title={t("launch.blackboardMode")} summary={blackboardMode === "disabled" ? t("launch.disabled") : "FGS"}>
            <div role="radiogroup" aria-label={t("launch.blackboardConclusions")} className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              {blackboardModeCards.map((card) => {
                const CardIcon = card.icon;
                const selected = blackboardMode === card.mode;
                return (
                  <button
                    key={card.mode}
                    type="button"
                    role="radio"
                    aria-checked={selected}
                    disabled={card.disabled}
                    onClick={() => { setBlackboardMode(card.mode); setPreflight(null); }}
                    className={cn(
                      "rounded-lg border-2 p-3 text-left transition-colors",
                      selected ? "border-primary bg-primary/[0.03]" : "border-border hover:border-ring",
                      card.disabled && "cursor-not-allowed opacity-50",
                    )}
                  >
                    <div className="flex items-center gap-2 text-sm font-medium"><CardIcon className="h-4 w-4" />{card.title}</div>
                    <p className="mt-1 text-xs text-muted-foreground">{card.description}</p>
                  </button>
                );
              })}
            </div>
            <p className="mt-2 text-xs text-muted-foreground">
              {blackboardMode === "disabled"
                ? t("launch.blackboardDisabledHelp")
                : t("launch.blackboardFgsHelp")}
            </p>
          </ConfigAccordion>

          {launchProfiles.length > 0 && (
            <ConfigAccordion
              icon={Bookmark}
              title={t("launch.useSavedProfile")}
              summary={presetMode ? (controller.profiles.find((profile) => profile.id === presetId)?.name ?? presetId) : t("launch.notSelected")}
              open={presetOpen}
              onOpenChange={setPresetOpen}
            >
              <div className="space-y-2">
                <Label htmlFor="launch-preset">{t("launch.runtimeProfile")}</Label>
                <ControlSelect id="launch-preset" name="runtime_profile" value={presetId} onChange={(event) => updatePreset(event.target.value)}>
                  <option value="">{t("launch.directConfiguration")}</option>
                  {launchRuntimePlugins.map((plugin) => {
                    const group = launchProfiles.filter((profile) => profile.provider === plugin.id);
                    if (group.length === 0) return null;
                    return (
                      <optgroup key={plugin.id} label={plugin.name}>
                        {group.map((profile) => <option key={profile.id} value={profile.id}>{profile.name}</option>)}
                      </optgroup>
                    );
                  })}
                </ControlSelect>
                <p className="text-xs text-muted-foreground">{t("launch.profileHelp", { owner: ownerDisplay })}</p>
              </div>
            </ConfigAccordion>
          )}

          {canPreviewLaunchSkills(form, presetId) && (
            <ConfigAccordion icon={BookOpen} title={t("launch.skills")} summary={skillsSummary}>
              <LaunchSkillsPreviewCard presetMode={presetMode} profileId={skillsProfileId} loading={skillsPreviewLoading} error={skillsPreviewError} skills={enabledSkillsPreview} ready={skillsPreview !== null} />
            </ConfigAccordion>
          )}
        </div>
      </div>
      {hostRunner && (
        <Card className="border-warning bg-warning/10 p-3 space-y-2">
          <div className="flex items-center gap-2 text-warning"><AlertTriangle className="h-4 w-4" /><span className="text-sm font-medium">{t("launch.hostWarning")}</span></div>
          <label className="flex items-start gap-2 text-sm">
            <input type="checkbox" name="host_runner_acknowledged" checked={hostActivated} onChange={(event) => { setHostActivated(event.target.checked); setPreflight(null); }} className="mt-0.5 h-4 w-4 accent-warning" />
            <span>{t("launch.hostAcknowledge", { owner: ownerDisplay })}</span>
          </label>
        </Card>
      )}

      {preflight && <PreflightCard preflight={preflight} />}
      {error && <p className="text-sm text-destructive">{error}</p>}
      {unavailableReasonMessage && (
        <p className="flex items-start gap-2 rounded-md border border-warning/30 bg-warning/10 p-3 text-sm text-warning">
          <AlertTriangle className="mt-0.5 h-4 w-4 shrink-0" /><span>{unavailableReasonMessage}</span>
        </p>
      )}
    </>
  );
}

function ControlSelect({ leadingIcon: LeadingIcon, className, children, ...props }: SelectProps & { leadingIcon?: LucideIcon }) {
  return (
    <div className="relative mt-1.5">
      {LeadingIcon && <LeadingIcon className="pointer-events-none absolute left-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />}
      <Select
        {...props}
        className={cn("h-[34px] appearance-none rounded-lg bg-card px-2.5 pr-8 text-[13px] shadow-none", LeadingIcon && "pl-8", className)}
      >
        {children}
      </Select>
      <ChevronsUpDown className="pointer-events-none absolute right-2.5 top-1/2 h-3.5 w-3.5 -translate-y-1/2 text-muted-foreground" aria-hidden="true" />
    </div>
  );
}

function ConfigAccordion({
  icon: Icon,
  title,
  summary,
  children,
  defaultOpen,
  open,
  onOpenChange,
}: {
  icon: LucideIcon;
  title: string;
  summary: string;
  children: ReactNode;
  defaultOpen?: boolean;
  open?: boolean;
  onOpenChange?: (open: boolean) => void;
}) {
  const [internalOpen, setInternalOpen] = useState(defaultOpen ?? false);
  const isOpen = open ?? internalOpen;
  return (
    <div className="border-b border-border pb-5">
      <button
        type="button"
        aria-expanded={isOpen}
        onClick={() => {
          const next = !isOpen;
          if (open === undefined) setInternalOpen(next);
          onOpenChange?.(next);
        }}
        className="flex w-full items-center gap-2 px-3 py-2.5 text-left"
      >
        <ChevronRight className={cn("h-4 w-4 text-muted-foreground transition-transform", isOpen && "rotate-90")} />
        <Icon className="h-4 w-4 text-muted-foreground" />
        <span className="text-sm font-medium">{title}</span>
        <span className="ml-auto text-xs text-muted-foreground">{summary}</span>
      </button>
      {isOpen && <div className="border-t border-border px-4 py-3">{children}</div>}
    </div>
  );
}
