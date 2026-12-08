import type { RuntimeOwnerView } from "@/lib/runtimeOwner/types";

export function runtimeOwnerWithLifecycle(
  current: RuntimeOwnerView | null,
  sessionID: string,
  lifecycle: NonNullable<RuntimeOwnerView["lifecycle"]>,
): RuntimeOwnerView | null {
  if (!current || current.id !== sessionID) return current;
  return {
    ...current,
    lifecycle,
    status: lifecycle === "archived" ? "archived" : current.status === "archived" ? "stopped" : current.status,
    runtimeControls: current.runtimeControls ? { ...current.runtimeControls, resume_available: lifecycle === "open" } : current.runtimeControls,
    capabilities: {
      ...current.capabilities,
      archive: lifecycle === "open",
      restore: lifecycle === "archived",
      delete: lifecycle === "archived",
    },
  };
}
