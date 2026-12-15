import { apiGet, type CredentialBinding, type ModelProvider } from "./api";

type BindingSource = Pick<CredentialBinding, "credential_ref" | "source">;

export function credentialBindingsPath(projectId?: string) {
  return projectId ? `/api/projects/${encodeURIComponent(projectId)}/credential-bindings` : "/api/credential-bindings";
}

export function bindingDestination(binding: BindingSource) {
  return binding.source.destination_env?.trim() || (binding.source.kind === "env" ? binding.source.value?.trim() : "") || "";
}

export function modelCredentialEnvNames(providers: ModelProvider[], runtime?: string) {
  const names = new Set(providers.map((provider) => provider.api_key_env).filter(Boolean));
  if (runtime === undefined || runtime === "codex") names.add("OPENAI_API_KEY");
  if (runtime === undefined || runtime === "claude_code") {
    names.add("ANTHROPIC_API_KEY");
    names.add("ANTHROPIC_AUTH_TOKEN");
  }
  return names;
}

export function isModelKeyBinding(binding: BindingSource, names: ReadonlySet<string>) {
  return names.has(binding.credential_ref) || names.has(bindingDestination(binding));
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
  modelKeyEnvs: ReadonlySet<string>,
) {
  const effective = new Map(defaults.map((binding) => [binding.credential_ref, binding]));
  const isModelKey = (binding: CredentialBinding | undefined) =>
    binding && isModelKeyBinding(binding, modelKeyEnvs);
  for (const binding of local) {
    if (isModelKey(binding) || isModelKey(effective.get(binding.credential_ref))) continue;
    effective.set(binding.credential_ref, binding);
  }
  return [...effective.values()].sort((a, b) => a.credential_ref.localeCompare(b.credential_ref));
}

export function projectCredentialBindingsForManagement(
  defaults: CredentialBinding[],
  local: CredentialBinding[],
  protectedEnvs: ReadonlySet<string>,
) {
  const effective = effectiveProjectCredentialBindings(defaults, local, protectedEnvs);
  const visibleIds = new Set(effective.map((binding) => binding.id));
  return [...effective, ...local.filter((binding) => !visibleIds.has(binding.id))]
    .sort((a, b) => a.credential_ref.localeCompare(b.credential_ref));
}
