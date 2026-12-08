import { useCallback, useRef, useState } from "react";
import { ApiError, archiveSession, restoreSession, type Session } from "@/lib/api";

export type SessionLifecycleSubject = Pick<Session, "id">;

export type SessionLifecycleAction = "archive" | "restore";
export type SessionLifecycleTransitionPhase =
  | "forward-pending"
  | "target-undoable"
  | "undo-pending"
  | "forward-failed"
  | "undo-failed";

export type SessionLifecycleTransition = {
  action: SessionLifecycleAction;
  phase: SessionLifecycleTransitionPhase;
  undoRequested: boolean;
  alreadyInTarget?: boolean;
  error?: string;
};

function targetLifecycle(action: SessionLifecycleAction): Session["lifecycle"] {
  return action === "archive" ? "archived" : "open";
}

function reverseAction(action: SessionLifecycleAction): SessionLifecycleAction {
  return action === "archive" ? "restore" : "archive";
}

function isAlreadyInTargetError(cause: unknown, action: SessionLifecycleAction): boolean {
  if (!(cause instanceof ApiError) || cause.status !== 409) return false;
  const expected = action === "archive" ? "session is already archived" : "session is not archived";
  return cause.message === expected;
}

async function runLifecycleMutation(sessionId: string, action: SessionLifecycleAction) {
  if (action === "archive") await archiveSession(sessionId);
  else await restoreSession(sessionId);
}

export function useUndoableSessionLifecycle(
  applyLifecycle: (sessionId: string, lifecycle: Session["lifecycle"]) => void,
) {
  const [transitions, setTransitions] = useState<Record<string, SessionLifecycleTransition>>({});
  const transitionsRef = useRef<Record<string, SessionLifecycleTransition>>({});

  function writeTransition(sessionId: string, transition: SessionLifecycleTransition | null) {
    const next = { ...transitionsRef.current };
    if (transition) next[sessionId] = transition;
    else delete next[sessionId];
    transitionsRef.current = next;
    setTransitions(next);
  }

  async function runUndo(session: SessionLifecycleSubject, action: SessionLifecycleAction) {
    const reverse = reverseAction(action);
    writeTransition(session.id, { action, phase: "undo-pending", undoRequested: true });
    applyLifecycle(session.id, targetLifecycle(reverse));
    try {
      await runLifecycleMutation(session.id, reverse);
      writeTransition(session.id, null);
    } catch (cause) {
      if (isAlreadyInTargetError(cause, reverse)) {
        applyLifecycle(session.id, targetLifecycle(reverse));
        writeTransition(session.id, null);
        return;
      }
      applyLifecycle(session.id, targetLifecycle(action));
      writeTransition(session.id, {
        action,
        phase: "undo-failed",
        undoRequested: false,
        error: (cause as Error).message,
      });
    }
  }

  async function start(session: SessionLifecycleSubject, action: SessionLifecycleAction) {
    const existing = transitionsRef.current[session.id];
    if (existing?.phase === "forward-pending" || existing?.phase === "undo-pending") return;
    writeTransition(session.id, { action, phase: "forward-pending", undoRequested: false });
    applyLifecycle(session.id, targetLifecycle(action));
    try {
      await runLifecycleMutation(session.id, action);
      const latest = transitionsRef.current[session.id];
      if (latest?.undoRequested) {
        await runUndo(session, action);
      } else {
        writeTransition(session.id, { action, phase: "target-undoable", undoRequested: false });
      }
    } catch (cause) {
      if (isAlreadyInTargetError(cause, action)) {
        applyLifecycle(session.id, targetLifecycle(action));
        writeTransition(session.id, { action, phase: "target-undoable", undoRequested: false, alreadyInTarget: true });
        return;
      }
      applyLifecycle(session.id, targetLifecycle(reverseAction(action)));
      writeTransition(session.id, {
        action,
        phase: "forward-failed",
        undoRequested: false,
        error: (cause as Error).message,
      });
    }
  }

  function undo(session: SessionLifecycleSubject) {
    const current = transitionsRef.current[session.id];
    if (!current) return;
    if (current.phase === "forward-pending") {
      if (!current.undoRequested) writeTransition(session.id, { ...current, undoRequested: true });
      return;
    }
    if (current.phase === "target-undoable" || current.phase === "undo-failed") {
      void runUndo(session, current.action);
    }
  }

  function dismiss(sessionId: string) {
    writeTransition(sessionId, null);
  }

  const hasTransition = useCallback((sessionId: string) => Boolean(transitionsRef.current[sessionId]), []);

  return {
    transitions,
    hasTransition,
    start: (session: SessionLifecycleSubject, action: SessionLifecycleAction) => void start(session, action),
    undo,
    dismiss,
  };
}
