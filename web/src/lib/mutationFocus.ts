export type MutationFocusTarget = "project-next-action" | "runtime-composer";

export function mutationFocusState(target: MutationFocusTarget) {
  return { mutationFocus: { target } };
}

export function mutationFocusTarget(state: unknown): MutationFocusTarget | undefined {
  if (!state || typeof state !== "object") return undefined;
  const focus = (state as { mutationFocus?: unknown }).mutationFocus;
  if (!focus || typeof focus !== "object") return undefined;
  const target = (focus as { target?: unknown }).target;
  return target === "project-next-action" || target === "runtime-composer" ? target : undefined;
}
