import { useEffect, useRef } from "react";
import { listenRuntimeOwnerCommand, type RuntimeOwnerCommand, type RuntimeOwnerCommandAction } from "@/lib/runtimeOwnerCommands";
import { ACTIVE_OWNER_STATUSES } from "@/lib/runtimeOwner/status";
import type { RuntimeOwnerKind, RuntimeOwnerView } from "@/lib/runtimeOwner/types";

export function useRuntimeOwnerCommandEvents({
  ownerKind,
  ownerID,
  owner,
  requestStop,
  resumeNative,
  startLifecycle,
}: {
  ownerKind: RuntimeOwnerKind;
  ownerID: string | undefined;
  owner: RuntimeOwnerView | null;
  requestStop: () => void;
  resumeNative: () => Promise<void>;
  startLifecycle: (owner: RuntimeOwnerView, action: "archive" | "restore") => void;
}) {
  const handlersRef = useRef({ owner, requestStop, resumeNative, startLifecycle });
  const pendingCommandRef = useRef<RuntimeOwnerCommand | null>(null);
  useEffect(() => {
    handlersRef.current = { owner, requestStop, resumeNative, startLifecycle };
  });

  useEffect(() => listenRuntimeOwnerCommand((command) => {
    if (!ownerID || command.ownerKind !== ownerKind || command.ownerId !== ownerID) return;
    const current = handlersRef.current.owner;
    if (!current || current.id !== ownerID) {
      pendingCommandRef.current = command;
      return;
    }
    runOwnerCommand(command.action, current, handlersRef.current);
  }), [ownerID, ownerKind]);

  useEffect(() => {
    const pending = pendingCommandRef.current;
    if (!owner || !pending || pending.ownerKind !== ownerKind || pending.ownerId !== ownerID) return;
    pendingCommandRef.current = null;
    runOwnerCommand(pending.action, owner, handlersRef.current);
  }, [owner, ownerID, ownerKind]);
}

function runOwnerCommand(
  action: RuntimeOwnerCommandAction,
  owner: RuntimeOwnerView,
  handlers: {
    requestStop: () => void;
    resumeNative: () => Promise<void>;
    startLifecycle: (owner: RuntimeOwnerView, action: "archive" | "restore") => void;
  },
) {
  const running = ACTIVE_OWNER_STATUSES.has(owner.status);
  if (action === "stop" && running) {
    handlers.requestStop();
    return;
  }
  if (action === "resume" && owner.kind === "task" && !running) {
    void handlers.resumeNative();
    return;
  }
  if (owner.kind === "session" && action === "archive" && owner.lifecycle === "open") handlers.startLifecycle(owner, "archive");
  if (owner.kind === "session" && action === "restore" && owner.lifecycle === "archived") handlers.startLifecycle(owner, "restore");
}
