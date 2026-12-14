import type { RuntimeOwnerAdapter } from "./adapter";
import type { ConversationSelection, ConversationSendMode, RuntimeOwnerView } from "./types";

export { newSteerRequestID } from "./ids";

export type ConversationKernelState = {
  running: boolean;
  nativeSteerAvailable: boolean;
  interruptSteerAvailable: boolean;
  queueSteerAvailable: boolean;
  resumeAvailable: boolean;
  nativeResumeAvailable: boolean;
  precedingProviderID: string;
  selectedProviderID: string;
  runtimeProvider: string;
  nativeSteerMode?: string;
  forceReplace?: boolean;
};

export type ConversationAction = {
  run: (message: string, selection: ConversationSelection, adapter: RuntimeOwnerAdapter, attachments: File[], isCurrent?: () => boolean, onAdmitted?: () => void) => Promise<void>;
};

export function resolveConversationAction(
  owner: RuntimeOwnerView,
  state: ConversationKernelState,
  requestID: string,
): ConversationAction {
  const switchingProvider =
    state.running &&
    state.selectedProviderID !== "" &&
    state.selectedProviderID !== state.precedingProviderID &&
    !canPiNativeCrossProvider({
      runtimeProvider: state.runtimeProvider,
      nativeSteerAvailable: state.nativeSteerAvailable || state.interruptSteerAvailable,
      projectedModelProviderIDs: owner.runtimeControls?.projected_model_provider_ids,
      targetProviderID: state.selectedProviderID,
    });

  if (owner.kind === "session") {
    if (switchingProvider) {
      return {
        run: async (message, selection, adapter, attachments, isCurrent = () => true, onAdmitted) => {
          await adapter.stop();
          if (!isCurrent()) return;
          await adapter.sendMessage(message, selection, attachments);
          onAdmitted?.();
        },
      };
    }
    if (state.running && (state.nativeSteerAvailable || state.interruptSteerAvailable)) {
      return {
        run: async (message, selection, adapter, attachments, _isCurrent, onAdmitted) => {
          await adapter.steer({ text: message, selection, requestID, native: true, forceReplace: state.forceReplace, attachments });
          onAdmitted?.();
        },
      };
    }
    if (state.running && state.queueSteerAvailable) {
      return {
        run: async (message, selection, adapter, attachments, _isCurrent, onAdmitted) => {
          await adapter.queueSteer(message, selection, attachments, owner.runtimeControls?.next_turn_available ? requestID : undefined);
          onAdmitted?.();
        },
      };
    }
    return {
      run: async (message, selection, adapter, attachments, _isCurrent, onAdmitted) => {
        await adapter.sendMessage(message, selection, attachments);
        onAdmitted?.();
      },
    };
  }

  if (switchingProvider) {
    if (!state.queueSteerAvailable) {
      throw new Error("Model provider switching is unavailable for this Task");
    }
    return {
      run: async (message, selection, adapter, _attachments, isCurrent = () => true, onAdmitted) => {
        await adapter.queueSteer(message, selection, []);
        onAdmitted?.();
        if (!isCurrent()) return;
        await adapter.stop();
        if (!isCurrent()) return;
        await adapter.resume(selection);
      },
    };
  }
  if (state.running && (state.nativeSteerAvailable || state.interruptSteerAvailable)) {
    return {
      run: async (message, selection, adapter, _attachments, _isCurrent, onAdmitted) => {
        await adapter.steer({
          text: message,
          selection,
          requestID,
          native: state.nativeSteerAvailable,
          forceReplace: state.forceReplace,
        });
        onAdmitted?.();
      },
    };
  }
  if (state.running && state.queueSteerAvailable) {
    return {
      run: async (message, selection, adapter, _attachments, _isCurrent, onAdmitted) => {
        await adapter.queueSteer(message, selection, [], owner.runtimeControls?.next_turn_available ? requestID : undefined);
        onAdmitted?.();
      },
    };
  }
  if (!state.running && state.queueSteerAvailable && state.resumeAvailable) {
    return {
      run: async (message, selection, adapter, _attachments, isCurrent = () => true, onAdmitted) => {
        await adapter.queueSteer(message, selection, []);
        onAdmitted?.();
        if (!isCurrent()) return;
        await adapter.resume(selection);
      },
    };
  }
  throw new Error("Task conversation is unavailable for this runtime state");
}

export function resolveConversationSendMode(input: {
  running: boolean;
  nativeSteerAvailable: boolean;
  interruptSteerAvailable: boolean;
  queueSteerAvailable: boolean;
  resumeAvailable: boolean;
}): ConversationSendMode {
  if (input.running) {
    if (input.nativeSteerAvailable) return "native";
    if (input.interruptSteerAvailable) return "interrupt";
    if (input.queueSteerAvailable) return "queue";
    return "unavailable";
  }
  return input.queueSteerAvailable && input.resumeAvailable ? "resume" : "unavailable";
}

export function conversationSendLabel(mode: ConversationSendMode, nativeSteerMode?: string, selectionChanged = false): string {
  switch (mode) {
    case "native":
      if (selectionChanged || nativeSteerMode === "interrupt_then_replace") return "Interrupt and send";
      if (nativeSteerMode === "in_turn_steer") return "Steer";
      return "Send";
    case "interrupt":
      return "Interrupt and send";
    case "queue":
      return "Queue message";
    case "resume":
      return "Resume and send";
    default:
      return "Send unavailable";
  }
}

export function conversationModeText(mode: ConversationSendMode): string {
  switch (mode) {
    case "native":
      return "Direct";
    case "interrupt":
      return "Replace";
    case "queue":
      return "Queued";
    case "resume":
      return "Resume";
    default:
      return "Unavailable";
  }
}

export function conversationQueueUnavailable(owner: RuntimeOwnerView, selectedProviderID: string): boolean {
  return (
    owner.kind === "session" &&
    (owner.status === "running" || owner.status === "paused") &&
    selectedProviderID !== "" &&
    selectedProviderID !== (owner.runtimeControls?.turn_selection?.model_provider_id?.trim() ?? "")
  );
}

export function canPiNativeCrossProvider(input: {
  runtimeProvider: string;
  nativeSteerAvailable: boolean;
  projectedModelProviderIDs?: string[] | null;
  targetProviderID: string;
}): boolean {
  if (input.runtimeProvider !== "pi" || !input.nativeSteerAvailable) {
    return false;
  }
  const target = input.targetProviderID.trim();
  if (!target) {
    return false;
  }
  const projected = (input.projectedModelProviderIDs ?? [])
    .map((id) => id.trim())
    .filter(Boolean);
  if (projected.length === 0) {
    return false;
  }
  return projected.includes(target);
}

export function steerPendingState(state: string | undefined): boolean {
  return (
    state === "pending" ||
    state === "requested" ||
    state === "acknowledged" ||
    state === "settled" ||
    state === "started"
  );
}
