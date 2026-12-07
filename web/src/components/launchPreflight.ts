import type { PreflightResult } from "@/lib/api";
import type { useTranslation } from "react-i18next";

export const SANDBOX_PREFLIGHT_CHECKS = new Set([
  "container_engines",
  "container_engine",
  "sandbox_runtime_root",
  "sandbox_vpn_tun",
]);

export const PREFLIGHT_CHECK_LABELS: Record<string, string> = {
  runtime_configuration: "Runtime configuration",
  runtime_profile: "Runtime profile",
  custom_args: "Custom args",
  skills: "Skills",
  runtime_extensions: "Extension packages",
  runtime_extension_requirements: "Extension requirements",
  model_provider: "Model provider",
  runner: "Runner",
  host_activation: "Host activation",
  credentials: "Credentials",
  container_engines: "Docker / Podman availability",
  container_engine: "Selected engine",
  sandbox_runtime_root: "Runtime root",
  sandbox_vpn_tun: "VPN TUN",
};

export function preflightCheckLabel(name: string) {
  return PREFLIGHT_CHECK_LABELS[name] ?? name.replaceAll("_", " ");
}

export function formatAPIKeyStatus(modelProvider: NonNullable<PreflightResult["model_provider"]>): string {
  if (modelProvider.api_key_source && modelProvider.api_key_env) return `${modelProvider.api_key_source} via ${modelProvider.api_key_env}`;
  return modelProvider.api_key_source || modelProvider.api_key_env || "not configured";
}

type Translate = ReturnType<typeof useTranslation>["t"];

function engineDetail(detail: string, t: Translate): string {
  const via = detail.match(/^(.+?) via (.+)$/);
  if (via) return t("launch.preflightDetail.engineVia", { name: via[1], cli: via[2] });
  return detail;
}

function containerEngineAvailability(detail: string, t: Translate): string {
  return detail.split("; ").map((segment) => {
    const unavailable = segment.match(/^([^:]+): unavailable$/);
    if (unavailable) return t("launch.preflightDetail.engineUnavailable", { engine: unavailable[1] });
    const available = segment.match(/^([^:]+): (.+)$/);
    if (available) return t("launch.preflightDetail.engineAvailable", { engine: available[1], detail: engineDetail(available[2], t) });
    return segment;
  }).join("; ");
}

export function formatPreflightDetail(name: string, detail: string, t: Translate): string {
  const exactKeys: Record<string, string> = {
    "no enabled runtime extensions": "launch.preflightDetail.noEnabledRuntimeExtensions",
    "no enabled skills": "launch.preflightDetail.noEnabledSkills",
    "model provider is required": "launch.preflightDetail.modelProviderRequired",
    "model provider API key environment variable is not configured": "launch.preflightDetail.modelProviderAPIKeyMissing",
    "VPN TUN cannot combine with host_proxy_only network": "launch.preflightDetail.vpnHostProxyOnly",
    "VPN TUN requires a ready container engine": "launch.preflightDetail.vpnRequiresReadyEngine",
    "rootless container engines cannot grant NET_ADMIN and /dev/net/tun for OpenVPN": "launch.preflightDetail.vpnRootless",
    "host runner requires explicit activation": "launch.preflightDetail.hostActivationRequired",
    "no credential references": "launch.preflightDetail.noCredentialReferences",
    "inline profile API keys configured": "launch.preflightDetail.inlineProfileKeysConfigured",
    "invalid Blackboard Mode": "launch.preflightDetail.invalidBlackboardMode",
    "preflight cancelled": "launch.preflightDetail.preflightCancelled",
    "daemon default runtime root will be used at launch": "launch.preflightDetail.defaultRuntimeRoot",
  };
  const exactKey = exactKeys[detail];
  if (exactKey) return t(exactKey);

  let match = detail.match(/^(\d+) enabled skill\(s\)(?:, (\d+) captured skill\(s\) unavailable and skipped)?$/);
  if (match) {
    const skills = t("launch.preflightDetail.enabledSkills", { count: Number(match[1]) });
    return match[2]
      ? t("launch.preflightDetail.capturedSkillsSkipped", { skills, count: Number(match[2]) })
      : skills;
  }
  match = detail.match(/^no enabled skills, (\d+) captured skill\(s\) unavailable and skipped$/);
  if (match) {
    return t("launch.preflightDetail.capturedSkillsSkipped", {
      skills: t("launch.preflightDetail.noEnabledSkills"),
      count: Number(match[1]),
    });
  }
  match = detail.match(/^(\d+) enabled runtime extension\(s\)$/);
  if (match) return t("launch.preflightDetail.enabledRuntimeExtensions", { count: Number(match[1]) });

  if (name === "model_provider") {
    match = detail.match(/^model provider protocol is incompatible with runtime(?:: (.+))?$/);
    if (match) return t("launch.preflightDetail.modelProviderProtocolIncompatible", { protocol: match[1] ?? "" });
    match = detail.match(/^model provider model is required(?:: (.+))?$/);
    if (match) return t("launch.preflightDetail.modelProviderModelRequired", { model: match[1] ?? "" });
    match = detail.match(/^model provider API key environment variable is not configured: (.+)$/);
    if (match) return t("launch.preflightDetail.modelProviderAPIKeyMissingEnvSuffix", { env: match[1] });
    match = detail.match(/^model provider API key environment variable (.+) is not configured$/);
    if (match) return t("launch.preflightDetail.modelProviderAPIKeyMissingEnv", { env: match[1] });
    match = detail.match(/^(.+) via (.+)$/);
    if (match) return t("launch.preflightDetail.modelProviderReady", { model: match[1], env: match[2] });
  }

  if (name === "model_context_window") {
    match = detail.match(/^(\d+) tokens$/);
    if (match) return t("launch.preflightDetail.modelContextWindow", { count: Number(match[1]) });
  }

  if (name === "container_engines") return containerEngineAvailability(detail, t);

  if (name === "container_engine") {
    match = detail.match(/^selected (\S+) — (.+)$/);
    if (match) {
      const windowsNote = "; Windows host paths use bind mounts into the Desktop Linux VM (ADR 0025)";
      const hasWindowsNote = match[2].endsWith(windowsNote);
      const engineText = hasWindowsNote ? match[2].slice(0, -windowsNote.length) : match[2];
      const localized = engineDetail(engineText, t);
      const suffix = hasWindowsNote ? `; ${t("launch.preflightDetail.windowsBindMountNote")}` : "";
      return `${t("launch.preflightDetail.selectedEngine", { engine: match[1], detail: localized })}${suffix}`;
    }
    match = detail.match(/^selected (\S+) is not ready: (.+)$/);
    if (match) return t("launch.preflightDetail.engineNotReady", { engine: match[1], detail: match[2] });
  }

  if (name === "sandbox_vpn_tun") {
    match = detail.match(/^(.+) can grant \/dev\/net\/tun and NET_ADMIN at container create$/);
    if (match) return t("launch.preflightDetail.vpnSupported", { engine: match[1] });
  }

  if (name === "sandbox_runtime_root") {
    match = detail.match(/^writable; sandbox bind source (.+?)( \(Windows path normalized for Desktop Linux containers\))?$/);
    if (match) {
      const localized = t("launch.preflightDetail.runtimeRootWritable", { path: match[1] });
      return match[2] ? `${localized} (Windows path normalized for Desktop Linux containers)` : localized;
    }
  }

  match = detail.match(/^unsupported runner "([^"]+)" \(expected sandbox or host\)$/);
  if (match) return t("launch.preflightDetail.unsupportedRunner", { runner: match[1] });

  return detail;
}
