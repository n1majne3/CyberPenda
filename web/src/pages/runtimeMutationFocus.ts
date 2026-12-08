import { ACTIVE_OWNER_STATUSES } from "@/lib/runtimeOwner/status";
import type { RuntimeOwnerView } from "@/lib/runtimeOwner/types";
import type { ConversationOperation } from "@/lib/runtimeOwner/conversationState";

export type RuntimeMutationFocusOperation = Extract<ConversationOperation, "stop" | "resume">;
export type RuntimeMutationFocusRequest = {
  operation: RuntimeMutationFocusOperation;
  outcome: "success" | "failure";
};

export function runtimeMutationFocusKey(
  request: RuntimeMutationFocusRequest,
  owner: RuntimeOwnerView,
  resumeAvailable: boolean,
): string | null {
  const running = ACTIVE_OWNER_STATUSES.has(owner.status);
  if (request.operation === "stop" && request.outcome === "success" && !running) {
    return owner.kind === "task" && owner.capabilities.resumeWithoutMessage && resumeAvailable ? "runtime-resume" : "runtime-message-input";
  }
  if (request.operation === "resume" && request.outcome === "success" && running) return "runtime-message-input";
  if (request.operation === "stop" && request.outcome === "failure" && running) return "runtime-stop";
  if (request.operation === "resume" && request.outcome === "failure" && !running) return "runtime-resume";
  return null;
}

export function focusRuntimeMutationTarget(key: string | null) {
  if (!key) return;
  window.requestAnimationFrame(() => {
    const active = document.activeElement;
    const focusIsInMutationFlow = active === document.body || active === document.documentElement
      || (active instanceof HTMLElement && active.closest('[data-focus-key="runtime-stop"], [data-focus-key="runtime-resume"]') !== null);
    if (!focusIsInMutationFlow) return;
    const target = document.querySelector<HTMLElement>(`[data-focus-key="${key}"]`);
    if (!target || target.hasAttribute("disabled")) return;
    target.focus();
  });
}
