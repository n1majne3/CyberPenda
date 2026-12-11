import { apiPut, type ModelProvider } from "@/lib/api";
import { type Form } from "./modelProviderProtocols";

export async function saveCredentialSource(provider: ModelProvider, form: Form) {
  const value = form.api_key.trim();
  if (!value || value === "[configured]") return;
  await apiPut("/api/credential-bindings", {
    credential_ref: provider.api_key_env,
    source: { kind: "literal", value, destination_env: provider.api_key_env },
  });
}
