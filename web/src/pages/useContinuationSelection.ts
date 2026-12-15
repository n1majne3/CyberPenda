import { useEffect, useState } from "react";
import { apiGet, type ModelProvider, type RuntimePlugin, type RuntimeProfile } from "@/lib/api";
import type { RuntimeOwnerView } from "@/lib/runtimeOwner/types";
import { displayReasoningEffortForProvider, modelReasoning, selectableModelProviders } from "./runtimeProfileForm";
import { modelsForProvider } from "./taskLaunchForm";

export function useContinuationCatalog() {
  const [profiles, setProfiles] = useState<RuntimeProfile[]>([]);
  const [modelProviders, setModelProviders] = useState<ModelProvider[]>([]);
  const [runtimePlugins, setRuntimePlugins] = useState<RuntimePlugin[]>([]);

  useEffect(() => {
    Promise.all([
      apiGet<{ profiles: RuntimeProfile[] }>("/api/runtime-profiles").then((d) => setProfiles(d.profiles ?? [])),
      apiGet<{ providers: ModelProvider[] }>("/api/model-providers").then((d) => setModelProviders(d.providers ?? [])),
      apiGet<{ plugins: RuntimePlugin[] }>("/api/runtime-plugins").then((d) => setRuntimePlugins(d.plugins ?? [])),
    ]).catch(() => {});
  }, []);

  return { profiles, modelProviders, runtimePlugins };
}

export function useContinuationSelection({
  owner,
  profiles,
  modelProviders,
  runtimePlugins,
}: {
  owner: RuntimeOwnerView | null;
  profiles: RuntimeProfile[];
  modelProviders: ModelProvider[];
  runtimePlugins: RuntimePlugin[];
}) {
  const [continuationModelProvider, setContinuationModelProvider] = useState("");
  const [continuationModelOverride, setContinuationModelOverride] = useState("");
  const [continuationReasoningEffort, setContinuationReasoningEffort] = useState("");
  const [turnSelectionSeeded, setTurnSelectionSeeded] = useState(false);

  /* eslint-disable react-hooks/set-state-in-effect */
  useEffect(() => {
    if (turnSelectionSeeded || !owner) return;
    const preceding = owner.runtimeControls?.turn_selection;
    if (!preceding) {
      setTurnSelectionSeeded(true);
      return;
    }
    setContinuationModelProvider(preceding.model_provider_id?.trim() ?? "");
    setContinuationModelOverride(preceding.model?.trim() ?? "");
    const provider = owner.runtimeControls?.runtime_provider ?? owner.activeContinuation?.runtimeProvider ?? owner.latestContinuation?.runtimeProvider ?? owner.runtimeConfiguration?.runtime_plugin_id ?? "";
    setContinuationReasoningEffort(displayReasoningEffortForProvider(provider, preceding.reasoning_effort));
    setTurnSelectionSeeded(true);
  }, [owner, turnSelectionSeeded]);
  /* eslint-enable react-hooks/set-state-in-effect */

  const currentProfileRuntimeProvider = owner?.runtimeConfiguration?.runtime_plugin_id ?? profiles.find((profile) => profile.id === owner?.runtimeProfileID)?.provider;
  const currentRuntimeProvider =
    owner?.runtimeControls?.runtime_provider ??
    owner?.activeContinuation?.runtimeProvider ??
    owner?.latestContinuation?.runtimeProvider ??
    currentProfileRuntimeProvider;
  const runtimePlugin = runtimePlugins.find((plugin) => plugin.id === currentRuntimeProvider);
  const continuationModelProviders = selectableModelProviders(
    modelProviders,
    runtimePlugin,
    continuationModelProvider,
  );
  const selectedContinuationModelProvider =
    continuationModelProviders.find((provider) => provider.id === continuationModelProvider) ??
    modelProviders.find((provider) => provider.id === continuationModelProvider);
  const continuationModelOptions = modelsForProvider(selectedContinuationModelProvider);

  const overrideKey = `${continuationModelProvider}:${continuationModelOptions.join(",")}`;
  const [lastOverrideKey, setLastOverrideKey] = useState("");
  if (lastOverrideKey !== overrideKey) {
    setLastOverrideKey(overrideKey);
    if (!continuationModelProvider) {
      if (continuationModelOverride) setContinuationModelOverride("");
    } else if (!continuationModelOverride || !continuationModelOptions.includes(continuationModelOverride)) {
      setContinuationModelOverride(continuationModelOptions[0] ?? "");
    }
  }

  const reasoning = modelReasoning(
    currentRuntimeProvider ?? "", selectedContinuationModelProvider, continuationModelOverride, continuationReasoningEffort,
  );

  function continuationModelPayload() {
    const providerID = continuationModelProvider.trim();
    const model = continuationModelOverride.trim();
    const payload: {
      model_provider_id?: string;
      model?: string;
      reasoning_effort: string;
    } = {
      reasoning_effort: reasoning.value,
    };
    if (providerID) payload.model_provider_id = providerID;
    if (model) {
      payload.model = model;
    }
    return payload;
  }

  function selectContinuationModelProvider(providerID: string) {
    setContinuationModelProvider(providerID);
    const provider = continuationModelProviders.find((item) => item.id === providerID) ??
      modelProviders.find((item) => item.id === providerID);
    setContinuationModelOverride(modelsForProvider(provider)[0] ?? "");
  }

  return {
    continuationModelProvider,
    continuationModelOverride,
    setContinuationModelOverride,
    continuationReasoningEffort: reasoning.value,
    continuationReasoningOptions: reasoning.options,
    setContinuationReasoningEffort,
    setTurnSelectionSeeded,
    currentRuntimeProvider,
    continuationModelProviders,
    continuationModelOptions,
    continuationModelPayload,
    selectContinuationModelProvider,
  };
}
