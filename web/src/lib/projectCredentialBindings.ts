import { apiGet, type CredentialBinding } from "./api";

export function credentialBindingsPath(projectId?: string) {
  return projectId ? `/api/projects/${encodeURIComponent(projectId)}/credential-bindings` : "/api/credential-bindings";
}

export function bindingDestination(binding: CredentialBinding) {
  return binding.source.destination_env?.trim() || (binding.source.kind === "env" ? binding.source.value?.trim() : "") || "";
}

export async function loadCredentialBindings(projectId?: string) {
  const global = apiGet<{ bindings: CredentialBinding[] }>(credentialBindingsPath());
  const project = projectId ? apiGet<{ bindings: CredentialBinding[] }>(credentialBindingsPath(projectId)) : null;
  const [defaults, local] = await Promise.all([global, project]);
  return { global: defaults.bindings ?? [], project: local?.bindings ?? [] };
}

export function effectiveProjectCredentialBindings(
  defaults: CredentialBinding[],
  local: CredentialBinding[],
  modelKeyEnvs?: ReadonlySet<string>,
) {
  const effective = new Map(defaults.map((binding) => [binding.credential_ref, binding]));
  const isModelKey = (binding: CredentialBinding | undefined) =>
    binding && modelKeyEnvs && (modelKeyEnvs.has(binding.credential_ref) || modelKeyEnvs.has(bindingDestination(binding)));
  for (const binding of local) {
    if (isModelKey(binding) || isModelKey(effective.get(binding.credential_ref))) continue;
    effective.set(binding.credential_ref, binding);
  }
  return [...effective.values()].sort((a, b) => a.credential_ref.localeCompare(b.credential_ref));
}
