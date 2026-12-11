import { buildModelProviderPayload } from "./modelProviderForm";
import { type Form, splitLines } from "./modelProviderProtocols";

export type DraftModelList = { key: string; models: string[] };

export function endpointsKey(endpoints: { protocol: string; base_url: string }[]): string {
  return endpoints
    .map((endpoint) => `${endpoint.protocol}\0${endpoint.base_url}`)
    .sort()
    .join("\0");
}

export function draftModelListKey(form: Form, providerId: string, creating: boolean): string {
  const apiKey = form.api_key.trim();
  const credentialKey = apiKey && apiKey !== "[configured]" ? `typed:${apiKey}` : `provider:${providerId}`;
  return [creating ? "new" : providerId, endpointsKey(buildModelProviderPayload(form).endpoints), credentialKey].join("\0");
}

export function dropInvalidatedDraftDefault(next: Form, draft: DraftModelList | null, providerId: string, creating: boolean): Form {
  if (!draft || draftModelListKey(next, providerId, creating) === draft.key) return next;
  const defaultModel = next.default_model;
  if (!defaultModel || !draft.models.includes(defaultModel)) return next;
  const stillAvailable = splitLines(next.manual_models).includes(defaultModel) || (next.refreshed_models ?? []).includes(defaultModel);
  return stillAvailable ? next : { ...next, default_model: "" };
}

export function dropMissingDraftDefault(current: Form, listedModels: string[], expectedKey: string, providerId: string, creating: boolean): Form {
  if (draftModelListKey(current, providerId, creating) !== expectedKey) return current;
  const defaultModel = current.default_model;
  if (!defaultModel || listedModels.includes(defaultModel) || splitLines(current.manual_models).includes(defaultModel)) return current;
  return { ...current, default_model: "" };
}
