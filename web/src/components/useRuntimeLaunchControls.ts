import { useEffect, useMemo, useState } from "react";
import { apiGet, apiPost, type BlackboardMode, type Health, type ModelProvider, type PreflightResult, type Project, type RuntimePlugin, type RuntimeProfile, type Skill } from "@/lib/api";
import { modelReasoning, selectableModelProviders } from "@/pages/runtimeProfileForm";
import { automaticLaunchModel, canLaunch, formFromPreset, initialLaunchState, launchSelectionPayload, launchRuntimes, launchableProfiles, modelsForProvider, launchReadyModelProviders, preferredLaunchProvider, presetMatchesRuntime, simpleLaunchFormForRuntime, type LaunchForm } from "@/pages/taskLaunchForm";
import { canPreviewLaunchSkills, enabledLaunchSkills, launchProfileIdForSkillsPreview } from "@/pages/taskLaunchSkills";

export type RuntimeLaunchControlsOptions = {
  projectId?: string;
  defaultBlackboardMode?: BlackboardMode;
};

export function useRuntimeLaunchControls({ projectId, defaultBlackboardMode = "disabled" }: RuntimeLaunchControlsOptions = {}) {
  const [plugins, setPlugins] = useState<RuntimePlugin[]>([]);
  const [modelProviders, setModelProviders] = useState<ModelProvider[]>([]);
  const [profiles, setProfiles] = useState<RuntimeProfile[]>([]);
  const [project, setProject] = useState<Project | null>(null);
  const [defaultRunner, setDefaultRunner] = useState("sandbox");
  const [form, setForm] = useState<LaunchForm>({
    runtime: "",
    modelProviderId: "",
    modelOverride: "",
    reasoningEffort: "",
    runner: "sandbox",
  });
  const [presetId, setPresetId] = useState("");
  const [presetOpen, setPresetOpen] = useState(false);
  const [hostActivated, setHostActivated] = useState(false);
  const [hostBrowserChoice, setHostBrowserChoice] = useState({ projectId, enabled: false });
  if (hostBrowserChoice.projectId !== projectId) {
    setHostBrowserChoice({ projectId, enabled: false });
  }
  const hostBrowserEnabled = hostBrowserChoice.projectId === projectId && hostBrowserChoice.enabled;
  const setHostBrowserEnabled = (enabled: boolean) => setHostBrowserChoice({ projectId, enabled });
  const [containerCLI, setContainerCLI] = useState<"docker" | "podman">("docker");
  const [sandboxNetwork, setSandboxNetwork] = useState("");
  const [sandboxNetworkCustom, setSandboxNetworkCustom] = useState(false);
  const [sandboxVPNTun, setSandboxVPNTun] = useState(false);
  const [blackboardMode, setBlackboardMode] = useState<BlackboardMode>(defaultBlackboardMode);
  const [preflight, setPreflight] = useState<PreflightResult | null>(null);
  const [skillsPreview, setSkillsPreview] = useState<Skill[] | null>(null);
  const [skillsPreviewLoading, setSkillsPreviewLoading] = useState(false);
  const [skillsPreviewError, setSkillsPreviewError] = useState<string | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    void (async () => {
      try {
        const [pluginData, providerData, profileData, project, health] = await Promise.all([
          apiGet<{ plugins: RuntimePlugin[] }>("/api/runtime-plugins"),
          apiGet<{ providers: ModelProvider[] }>("/api/model-providers"),
          apiGet<{ profiles: RuntimeProfile[] }>("/api/runtime-profiles"),
          projectId ? apiGet<Project>(`/api/projects/${projectId}`) : Promise.resolve(null),
          apiGet<Health>("/health").catch(() => null),
        ]);
        if (cancelled) return;
        const loadedPlugins = pluginData.plugins ?? [];
        const loadedProviders = providerData.providers ?? [];
        const loadedProfiles = profileData.profiles ?? [];
        const runner = project?.defaults.runner || "sandbox";
        const state = initialLaunchState({
          plugins: loadedPlugins,
          modelProviders: loadedProviders,
          profiles: loadedProfiles,
          projectRunner: runner,
        });
        setPlugins(loadedPlugins);
        setModelProviders(loadedProviders);
        setProfiles(loadedProfiles);
        setProject(project);
        setDefaultRunner(runner);
        setForm(state.form);
        setPresetId(state.presetId);
        setPresetOpen(state.presetOpen);
        const cli = health?.runner?.container_cli?.toLowerCase();
        const kind = health?.runner?.engine_kind?.toLowerCase();
        if (cli === "podman" || kind === "podman") {
          setContainerCLI("podman");
        } else {
          setContainerCLI("docker");
        }
        setError(null);
      } catch (cause) {
        if (!cancelled) setError((cause as Error).message);
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [projectId]);

  useEffect(() => {
    let cancelled = false;
    async function refreshModelProviders() {
      try {
        const providerData = await apiGet<{ providers: ModelProvider[] }>("/api/model-providers");
        if (cancelled) return;
        const loadedProviders = providerData.providers ?? [];
        setModelProviders(loadedProviders);
        setForm((current) => {
          if (!current.runtime || current.modelProviderId || presetId) return current;
          const selectedPlugin = plugins.find((plugin) => plugin.id === current.runtime);
          const nextCompatibleProviders = selectableModelProviders(loadedProviders, selectedPlugin, current.modelProviderId);
          const provider = preferredLaunchProvider(nextCompatibleProviders);
          if (!provider) return current;
          return {
            ...current,
            modelProviderId: provider.id,
            modelOverride: current.modelOverride,
          };
        });
      } catch {
        return;
      }
    }
    window.addEventListener("focus", refreshModelProviders);
    return () => {
      cancelled = true;
      window.removeEventListener("focus", refreshModelProviders);
    };
  }, [plugins, presetId]);

  const presetMode = presetId.trim() !== "";
  const skillsProfileId = launchProfileIdForSkillsPreview(presetId, "");
  const enabledSkillsPreview = useMemo(
    () => (skillsPreview ? enabledLaunchSkills(skillsPreview) : []),
    [skillsPreview],
  );
  const launchRuntimePlugins = useMemo(() => launchRuntimes(plugins), [plugins]);
  const launchProfiles = useMemo(() => launchableProfiles(profiles), [profiles]);
  const selectedPlugin = useMemo(
    () => plugins.find((plugin) => plugin.id === form.runtime),
    [plugins, form.runtime],
  );
  const compatibleProviders = useMemo(
    () => launchReadyModelProviders(selectableModelProviders(modelProviders, selectedPlugin, form.modelProviderId)),
    [modelProviders, selectedPlugin, form.modelProviderId],
  );
  const selectedProvider = useMemo(
    () => compatibleProviders.find((provider) => provider.id === form.modelProviderId),
    [compatibleProviders, form.modelProviderId],
  );
  const modelOptions = useMemo(() => modelsForProvider(selectedProvider), [selectedProvider]);
  const selectedPreset = profiles.find((profile) => profile.id === presetId);
  const automaticModel = automaticLaunchModel(selectedProvider, selectedPreset, presetMode);
  const reasoning = modelReasoning(form.runtime, selectedProvider, form.modelOverride || automaticModel, form.reasoningEffort);

  useEffect(() => {
    if (!canPreviewLaunchSkills(form, presetId)) {
      const clearTimer = window.setTimeout(() => {
        setSkillsPreview(null);
        setSkillsPreviewError(null);
        setSkillsPreviewLoading(false);
      }, 0);
      return () => window.clearTimeout(clearTimer);
    }
    let cancelled = false;
    const timer = window.setTimeout(() => {
      void (async () => {
        setSkillsPreviewLoading(true);
        setSkillsPreviewError(null);
        try {
          const data = await apiGet<{ skills: Skill[] }>(
            skillsProfileId
              ? `/api/skills?runtime_profile_id=${encodeURIComponent(skillsProfileId)}`
              : "/api/skills",
          );
          if (!cancelled) setSkillsPreview(data.skills ?? []);
        } catch (cause) {
          if (!cancelled) {
            setSkillsPreview(null);
            setSkillsPreviewError((cause as Error).message);
          }
        } finally {
          if (!cancelled) setSkillsPreviewLoading(false);
        }
      })();
    }, 250);
    return () => {
      cancelled = true;
      window.clearTimeout(timer);
    };
  }, [form, presetId, skillsProfileId]);

  function clearPreflight() {
    setPreflight(null);
  }

  function updateRuntime(runtime: string) {
    const nextPresetId = presetMatchesRuntime(presetId, profiles, runtime) ? presetId : "";
    if (nextPresetId) {
      const preset = profiles.find((profile) => profile.id === nextPresetId);
      if (preset) setForm(formFromPreset(preset, defaultRunner));
    } else {
      setPresetId("");
      setForm(simpleLaunchFormForRuntime(runtime, plugins, modelProviders, defaultRunner));
    }
    clearPreflight();
  }

  function updateModelProvider(modelProviderId: string) {
    setForm((current) => ({ ...current, modelProviderId, modelOverride: "" }));
    clearPreflight();
  }

  function updatePreset(nextPresetId: string) {
    if (!nextPresetId.trim()) {
      setPresetId("");
      setForm(simpleLaunchFormForRuntime(form.runtime, plugins, modelProviders, defaultRunner));
      clearPreflight();
      return;
    }
    const preset = profiles.find((profile) => profile.id === nextPresetId);
    if (!preset) return;
    setPresetId(nextPresetId);
    setForm(formFromPreset(preset, defaultRunner));
    clearPreflight();
  }

  function launchPayload() {
    const selection = launchSelectionPayload(presetId, form, reasoning.value);
    return {
      ...selection,
      runner: form.runner,
      host_browser_enabled: hostBrowserEnabled,
      ...(form.runner === "host" ? { host_activated: hostActivated } : {}),
      run_controls: launchRunControls(hostActivated, form.runner, containerCLI, sandboxNetwork, sandboxVPNTun, blackboardMode),
    };
  }

  async function runPreflight(endpoint: string) {
    const checked = await apiPost<PreflightResult>(endpoint, launchPayload());
    setPreflight(checked);
    return checked;
  }

  function launchReady(input: string) {
    const usesModelProvider = presetMode ? Boolean(selectedPreset?.fields.model_provider_id?.trim()) : Boolean(form.modelProviderId.trim());
    const explicitModelRequired = usesModelProvider && automaticModel === "";
    return canLaunch(input, form, { presetId })
      && (presetMode || compatibleProviders.length > 0)
      && (!explicitModelRequired || form.modelOverride.trim() !== "")
      && (form.runner !== "sandbox" || !sandboxNetworkCustom || sandboxNetwork.trim() !== "");
  }

  return {
    plugins,
    modelProviders,
    profiles,
    project,
    form,
    setForm,
    presetId,
    presetMode,
    presetOpen,
    setPresetOpen,
    hostActivated,
    setHostActivated,
    hostBrowserEnabled,
    setHostBrowserEnabled,
    containerCLI,
    setContainerCLI,
    sandboxNetwork,
    setSandboxNetwork,
    sandboxNetworkCustom,
    setSandboxNetworkCustom,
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
    automaticModel,
    reasoning,
    error,
    setError,
    updateRuntime,
    updateModelProvider,
    updatePreset,
    launchPayload,
    runPreflight,
    launchReady,
  };
}

export type RuntimeLaunchController = ReturnType<typeof useRuntimeLaunchControls>;

export type LaunchUnavailableReason =
  | { key: "launch.unavailableHost" }
  | { key: "launch.unavailableRuntime" }
  | { key: "launch.unavailableCompatibleProvider" }
  | { key: "launch.unavailableProvider" }
  | { key: "launch.unavailableInput"; values: { inputLabel: string } };

export function launchUnavailableReason({
  input,
  inputLabel,
  form,
  presetMode,
  compatibleProviderCount,
  hostBlocked,
}: {
  input: string;
  inputLabel: string;
  form: Pick<LaunchForm, "runtime" | "modelProviderId">;
  presetMode: boolean;
  compatibleProviderCount: number;
  hostBlocked: boolean;
}) {
  if (hostBlocked) return { key: "launch.unavailableHost" };
  if (!form.runtime.trim()) return { key: "launch.unavailableRuntime" };
  if (!presetMode && compatibleProviderCount === 0) return { key: "launch.unavailableCompatibleProvider" };
  if (!presetMode && !form.modelProviderId.trim()) return { key: "launch.unavailableProvider" };
  if (!input.trim()) return { key: "launch.unavailableInput", values: { inputLabel } };
  return null;
}

export function launchRunControls(
  hostActivated: boolean,
  runner: string,
  containerCLI: "docker" | "podman",
  sandboxNetwork: string,
  sandboxVPNTun: boolean,
  blackboardMode: BlackboardMode,
) {
  return {
    ...(runner === "host" ? { host_activated: hostActivated } : {}),
    ...(runner === "sandbox" ? { container_cli: containerCLI } : {}),
    ...(runner === "sandbox" && sandboxNetwork ? { sandbox_network: sandboxNetwork } : {}),
    ...(runner === "sandbox" && sandboxVPNTun && sandboxNetwork !== "host_proxy_only"
      ? { sandbox_vpn_tun: true }
      : {}),
    blackboard_mode: blackboardMode,
  };
}
