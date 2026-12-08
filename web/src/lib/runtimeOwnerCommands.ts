import type { RuntimeOwnerKind } from "@/lib/runtimeOwner/types";

export type RuntimeOwnerCommandAction = "archive" | "restore" | "stop" | "resume";

export type RuntimeOwnerCommand = {
  action: RuntimeOwnerCommandAction;
  ownerKind: RuntimeOwnerKind;
  ownerId: string;
};

export const runtimeOwnerCommandEvent = "cyberpenda:runtime-owner-command";

export function dispatchRuntimeOwnerCommand(command: RuntimeOwnerCommand) {
  window.dispatchEvent(new CustomEvent<RuntimeOwnerCommand>(runtimeOwnerCommandEvent, { detail: command }));
}

export function listenRuntimeOwnerCommand(handler: (command: RuntimeOwnerCommand) => void) {
  function listener(event: Event) {
    const command = (event as CustomEvent<RuntimeOwnerCommand>).detail;
    if (!command || typeof command !== "object") return;
    handler(command);
  }
  window.addEventListener(runtimeOwnerCommandEvent, listener);
  return () => window.removeEventListener(runtimeOwnerCommandEvent, listener);
}
