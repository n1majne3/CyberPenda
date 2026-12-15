import type { CredentialBinding, ModelProvider } from "@/lib/api";

export type CatalogLimitFields = {
  context_window?: string;
  max_output_tokens?: string;
};

export type ModelProviderForm = {
  name: string;
  base_url: string;
  protocols: string[];
  endpoint_base_urls: Record<string, string>;
  manual_models: string;
  default_model: string;
  refreshed_models?: string[];
  api_key: string;
  limits?: Record<string, CatalogLimitFields>;
  reasoning_efforts?: Record<string, string[]>;
};

export function canSubmitModelProvider(
  form: Pick<ModelProviderForm, "name" | "base_url" | "api_key" | "protocols" | "endpoint_base_urls">,
  creating: boolean,
): boolean {
  if (!form.name.trim()) {
    return false;
  }
  if (Object.keys(endpointValidationErrors(form)).length > 0) {
    return false;
  }
  if (creating) {
    return !!form.api_key.trim();
  }
  return true;
}

export function providerApiKeyPlaceholder(binding?: CredentialBinding): string {
  if (binding?.source.kind === "literal" && binding.source.value === "[configured]") {
    return "[configured]";
  }
  return "Enter API key…";
}

export function providerToModelProviderForm(provider: ModelProvider, binding?: CredentialBinding): ModelProviderForm {
  const endpointBaseURLs = endpointBaseURLsByProtocol(provider);
  const protocols = modelProviderProtocols(provider);
  return {
    name: provider.name,
    base_url: normalizedBaseURL(provider.base_url || firstEndpointBaseURL(provider)),
    protocols,
    endpoint_base_urls: endpointBaseURLs,
    manual_models: (provider.catalog?.manual ?? []).join("\n"),
    default_model: provider.catalog?.default_model ?? "",
    refreshed_models: provider.catalog?.refreshed ?? [],
    api_key: binding?.source.kind === "literal" && binding.source.value === "[configured]" ? "[configured]" : "",
    limits: catalogLimitsToForm(provider.catalog?.limits),
    reasoning_efforts: provider.catalog?.reasoning_efforts,
  };
}

export function buildModelProviderPayload(form: ModelProviderForm, draftRefreshedModels?: string[]) {
  const manual = splitLines(form.manual_models);
  const catalogRefreshed = draftRefreshedModels ?? form.refreshed_models ?? [];
  const modelIDs = [...manual, ...catalogRefreshed];
  const limits = formLimitsPayload(form.limits, modelIDs);
  const knownModels = new Set(modelIDs);
  const efforts = Object.fromEntries(
    Object.entries(form.reasoning_efforts ?? {}).filter(([model]) => knownModels.has(model)),
  );
  const replacingRefreshed = draftRefreshedModels !== undefined;
  const defaultAvailable = !replacingRefreshed || manual.includes(form.default_model) || (draftRefreshedModels ?? []).includes(form.default_model);
  return {
    name: form.name,
    base_url: normalizedBaseURL(form.base_url),
    endpoints: form.protocols.map((protocol) => ({
      protocol,
      base_url: endpointBaseURLForProtocol(form, protocol),
    })),
    catalog: {
      manual,
      ...(replacingRefreshed ? { refreshed: draftRefreshedModels } : {}),
      ...(form.default_model && defaultAvailable ? { default_model: form.default_model } : {}),
      ...(limits ? { limits } : replacingRefreshed ? { limits: {} } : {}),
      ...(form.reasoning_efforts ? { reasoning_efforts: efforts } : {}),
    },
  };
}

function catalogLimitsToForm(
  limits?: Record<string, { context_window?: number; max_output_tokens?: number }>,
): Record<string, CatalogLimitFields> {
  const out: Record<string, CatalogLimitFields> = {};
  for (const [id, value] of Object.entries(limits ?? {})) {
    out[id] = {
      context_window: value.context_window ? String(value.context_window) : "",
      max_output_tokens: value.max_output_tokens ? String(value.max_output_tokens) : "",
    };
  }
  return out;
}

function formLimitsPayload(
  limits: Record<string, CatalogLimitFields> | undefined,
  modelIDs: string[],
): Record<string, { context_window?: number; max_output_tokens?: number }> | undefined {
  const known = new Set(modelIDs);
  const out: Record<string, { context_window?: number; max_output_tokens?: number }> = {};
  for (const id of known) {
    const row = limits?.[id];
    const window = parseLimit(row?.context_window);
    const output = parseLimit(row?.max_output_tokens);
    if (window || output) {
      out[id] = {};
      if (window) out[id].context_window = window;
      if (output) out[id].max_output_tokens = output;
    }
  }
  return Object.keys(out).length > 0 ? out : undefined;
}

function parseLimit(raw?: string): number | undefined {
  const value = Number.parseInt((raw ?? "").trim(), 10);
  return Number.isInteger(value) && value >= 1 ? value : undefined;
}

export function endpointValidationErrors(
  form: Pick<ModelProviderForm, "base_url" | "protocols" | "endpoint_base_urls">,
): Record<string, string> {
  const errors: Record<string, string> = {};
  const seen = new Set<string>();
  for (const protocol of form.protocols) {
    if (seen.has(protocol)) {
      errors[protocol] = `Duplicate endpoint protocol ${protocol}.`;
      continue;
    }
    seen.add(protocol);
    const rawBaseURL = endpointInputBaseURL(form, protocol);
    const baseURL = endpointBaseURLForProtocol(form, protocol);
    if (!rawBaseURL) {
      errors[protocol] = `${protocol} endpoint base URL is required.`;
      continue;
    }
    if (!isAbsoluteURL(rawBaseURL)) {
      errors[protocol] = `${protocol} endpoint base URL must include scheme and host.`;
      continue;
    }
    if (hasOperationSuffix(rawBaseURL) || hasOperationSuffix(baseURL)) {
      errors[protocol] = `${protocol} endpoint base URL must not include messages, responses, or chat/completions operation suffixes.`;
    }
  }
  return errors;
}

export function endpointBaseURLForProtocol(
  form: Pick<ModelProviderForm, "base_url" | "endpoint_base_urls">,
  protocol: string,
): string {
  return normalizedBaseURL(form.endpoint_base_urls[protocol] ?? deriveEndpointBaseURL(form.base_url, protocol));
}

function endpointInputBaseURL(
  form: Pick<ModelProviderForm, "base_url" | "endpoint_base_urls">,
  protocol: string,
): string {
  return normalizedBaseURL(form.endpoint_base_urls[protocol] ?? form.base_url);
}

export function modelProviderProtocols(provider: ModelProvider): string[] {
  if (provider.endpoints?.length) {
    return provider.endpoints.map((endpoint) => endpoint.protocol);
  }
  return provider.protocols ?? [];
}

function endpointBaseURLsByProtocol(provider: ModelProvider): Record<string, string> {
  const out: Record<string, string> = {};
  for (const endpoint of provider.endpoints ?? []) {
    out[endpoint.protocol] = normalizedBaseURL(endpoint.base_url);
  }
  return out;
}

function firstEndpointBaseURL(provider: ModelProvider): string {
  return provider.endpoints?.[0]?.base_url ?? "";
}

function deriveEndpointBaseURL(baseURL: string, protocol: string): string {
  const normalized = normalizedBaseURL(baseURL);
  if (protocol !== "anthropic_messages") return normalized;
  try {
    const url = new URL(normalized);
    const segments = url.pathname.split("/").filter(Boolean);
    segments.pop();
    url.pathname = segments.length ? `/${segments.join("/")}` : "";
    url.search = "";
    url.hash = "";
    return normalizedBaseURL(url.toString());
  } catch {
    return normalized;
  }
}

function normalizedBaseURL(value: string): string {
  return value.trim().replace(/\/+$/, "");
}

function isAbsoluteURL(value: string): boolean {
  try {
    const parsed = new URL(value);
    return Boolean(parsed.protocol && parsed.host);
  } catch {
    return false;
  }
}

function hasOperationSuffix(value: string): boolean {
  try {
    const segments = new URL(value).pathname.split("/").filter(Boolean).map((segment) => segment.toLowerCase());
    const last = segments.at(-1);
    if (last === "messages" || last === "responses") return true;
    return segments.length >= 2 && segments.at(-2) === "chat" && last === "completions";
  } catch {
    return false;
  }
}

function splitLines(value: string): string[] {
  return value.split(/\r?\n/).map((line) => line.trim()).filter(Boolean);
}
