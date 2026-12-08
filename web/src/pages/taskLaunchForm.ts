import type { ModelProvider, RuntimePlugin, RuntimeProfile } from "@/lib/api";
import { displayReasoningEffortForProvider, selectableModelProviders } from "@/pages/runtimeProfileForm";

export const LAUNCH_RUNTIME_IDS = ["codex", "claude_code", "pi", "dsh"] as const;

export const DEFAULT_LAUNCH_RUNTIME_ID = "pi";

export type LaunchForm = {
  runtime: string;
  modelProviderId: string;
  modelOverride: string;
  reasoningEffort: string;
  runner: string;
};

export function launchRuntimes(plugins: RuntimePlugin[]): RuntimePlugin[] {
  const allowed = new Set<string>(LAUNCH_RUNTIME_IDS);
  return plugins.filter((plugin) => allowed.has(plugin.id));
}

export function canLaunch(
  goal: string,
  form: Pick<LaunchForm, "runtime" | "modelProviderId">,
  options: { presetId?: string } = {},
): boolean {
  const presetLaunch = Boolean(options.presetId?.trim());
  return (
    goal.trim() !== "" &&
    form.runtime.trim() !== "" &&
    (presetLaunch || form.modelProviderId.trim() !== "")
  );
}

export function modelsForProvider(provider: ModelProvider | undefined): string[] {
  if (!provider) return [];
  const manual = provider.catalog?.manual ?? [];
  const refreshed = provider.catalog?.refreshed ?? [];
  const defaultModel = provider.catalog?.default_model?.trim();
  const models = [...new Set([...manual, ...refreshed].map((model) => model.trim()).filter(Boolean))];
  if (defaultModel && !models.includes(defaultModel)) {
    models.unshift(defaultModel);
  }
  if (models.length === 0 && defaultModel) {
    return [defaultModel];
  }
  return models;
}

export function launchReadyModelProviders(providers: ModelProvider[]): ModelProvider[] {
  return providers.filter((provider) => modelsForProvider(provider).length > 0);
}

export function preferredLaunchProvider(providers: ModelProvider[]): ModelProvider | undefined {
  return launchReadyModelProviders(providers)[0];
}

export function launchSelectionFromProfile(profile: RuntimeProfile): Partial<LaunchForm> {
  return {
    runtime: profile.provider,
    modelProviderId: profile.fields.model_provider_id?.trim() ?? "",
    modelOverride: profile.fields.model_override?.trim() ?? "",
    reasoningEffort: displayReasoningEffortForProvider(profile.provider, profile.fields.reasoning_effort),
    runner: profile.fields.default_runner?.trim() || "sandbox",
  };
}

type DefaultLaunchFormInput = {
  plugins: RuntimePlugin[];
  modelProviders: ModelProvider[];
  projectRunner?: string;
};

export function launchableProfiles(profiles: RuntimeProfile[]): RuntimeProfile[] {
  const allowed = new Set<string>(LAUNCH_RUNTIME_IDS);
  return profiles.filter((profile) => allowed.has(profile.provider));
}

export function presetMatchesRuntime(
  presetId: string,
  profiles: RuntimeProfile[],
  runtime: string,
): boolean {
  const normalized = presetId.trim();
  if (!normalized) return true;
  const preset = profiles.find((profile) => profile.id === normalized);
  return Boolean(preset && preset.provider === runtime.trim());
}

export function formFromPreset(
  profile: RuntimeProfile,
  modelProviders: ModelProvider[],
  projectRunner?: string,
): LaunchForm {
  const selection = launchSelectionFromProfile(profile);
  const provider = modelProviders.find((candidate) => candidate.id === selection.modelProviderId);
  const models = modelsForProvider(provider);
  const modelOverride =
    selection.modelOverride ||
    models[0] ||
    provider?.catalog?.default_model?.trim() ||
    "";
  return {
    runtime: selection.runtime ?? "",
    modelProviderId: selection.modelProviderId ?? "",
    modelOverride,
    reasoningEffort: displayReasoningEffortForProvider(selection.runtime ?? profile.provider, selection.reasoningEffort),
    runner: projectRunner?.trim() || selection.runner || "sandbox",
  };
}

export function launchSelectionPayload(
  presetId: string,
  form: Pick<LaunchForm, "runtime" | "modelProviderId" | "modelOverride" | "reasoningEffort">,
): { runtime_profile_id: string; model?: string; reasoning_effort?: string } | { runtime_plugin_id: string; model_provider_id: string; model: string; reasoning_effort?: string } {
  const profileId = presetId.trim();
  const reasoningEffort = displayReasoningEffortForProvider(form.runtime, form.reasoningEffort);
  if (profileId) {
    const model = form.modelOverride.trim();
    return {
      runtime_profile_id: profileId,
      ...(model ? { model } : {}),
      ...(reasoningEffort ? { reasoning_effort: reasoningEffort } : {}),
    };
  }
  return {
    runtime_plugin_id: form.runtime.trim(),
    model_provider_id: form.modelProviderId.trim(),
    model: form.modelOverride.trim(),
    ...(reasoningEffort ? { reasoning_effort: reasoningEffort } : {}),
  };
}

type InitialLaunchStateInput = {
  plugins: RuntimePlugin[];
  modelProviders: ModelProvider[];
  profiles: RuntimeProfile[];
  projectRunner?: string;
};

export function simpleLaunchFormForRuntime(
  runtime: string,
  plugins: RuntimePlugin[],
  modelProviders: ModelProvider[],
  projectRunner?: string,
): LaunchForm {
  const plugin = plugins.find((candidate) => candidate.id === runtime);
  const compatible = selectableModelProviders(modelProviders, plugin);
  const provider = preferredLaunchProvider(compatible);
  const models = modelsForProvider(provider);
  return {
    runtime,
    modelProviderId: provider?.id ?? "",
    modelOverride: models[0] ?? "",
    reasoningEffort: displayReasoningEffortForProvider(runtime, ""),
    runner: projectRunner?.trim() || "sandbox",
  };
}

export function initialLaunchState(input: InitialLaunchStateInput): {
  form: LaunchForm;
  presetId: string;
  presetOpen: boolean;
} {
  return {
    form: defaultLaunchForm({
      plugins: input.plugins,
      modelProviders: input.modelProviders,
      projectRunner: input.projectRunner,
    }),
    presetId: "",
    presetOpen: false,
  };
}

export function defaultLaunchForm(input: DefaultLaunchFormInput): LaunchForm {
  const runtimes = launchRuntimes(input.plugins);
  const runtime =
    runtimes.find((plugin) => plugin.id === DEFAULT_LAUNCH_RUNTIME_ID)?.id ?? runtimes[0]?.id ?? "";
  const plugin = input.plugins.find((candidate) => candidate.id === runtime);
  const compatible = selectableModelProviders(input.modelProviders, plugin);
  const provider = preferredLaunchProvider(compatible);
  const models = modelsForProvider(provider);
  return {
    runtime,
    modelProviderId: provider?.id ?? "",
    modelOverride: models[0] ?? "",
    reasoningEffort: displayReasoningEffortForProvider(runtime, ""),
    runner: input.projectRunner?.trim() || "sandbox",
  };
}
