import { buildModelProviderPayload } from "./modelProviderForm";
import { type Form } from "./modelProviderProtocols";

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
