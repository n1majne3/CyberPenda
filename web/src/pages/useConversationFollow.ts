import { useCallback, useEffect, useMemo, useRef, useState, type RefObject } from "react";
import { useVirtualWindow } from "@/lib/virtualWindow";
import type { OwnerHistory, RuntimeOwnerView } from "@/lib/runtimeOwner/types";
import { buildTranscriptRows, isNearScrollBottom, prefersReducedMotion } from "./runtimeOwnerView";

const TRANSCRIPT_ROW_ESTIMATE = 72;

export function useConversationFollow({
  owner,
  activeView,
  history,
  historyRef,
  commitHistory,
}: {
  owner: RuntimeOwnerView | null;
  activeView: "conversation" | "timeline" | "blackboard";
  history: OwnerHistory;
  historyRef: RefObject<OwnerHistory>;
  commitHistory: (next: OwnerHistory) => void;
}) {
  const [autoFollow, setAutoFollow] = useState(true);
  const conversationViewport = useRef<HTMLDivElement>(null);
  const conversationScrollTop = useRef(0);
  const conversationEnd = useRef<HTMLDivElement>(null);
  const autoFollowRef = useRef(true);
  const programmaticAutoFollow = useRef(false);

  const cancelAutoFollowSettlement = useCallback(() => {
    programmaticAutoFollow.current = false;
  }, []);

  const settleConversationBottom = useCallback((container: HTMLDivElement) => {
    programmaticAutoFollow.current = true;
    container.scrollTo?.({ top: container.scrollHeight, behavior: "auto" });
    conversationScrollTop.current = container.scrollTop;
  }, []);


  /* eslint-disable react-hooks/exhaustive-deps */
  useEffect(() => {
    if (!owner || activeView !== "conversation") return;
    const container = conversationViewport.current;
    if (!container) return;

    function updateAutoFollow() {
      const previousScrollTop = conversationScrollTop.current;
      const nextScrollTop = container!.scrollTop;
      conversationScrollTop.current = nextScrollTop;
      const movingAwayFromTail = nextScrollTop < previousScrollTop;
      const pinned = !movingAwayFromTail && isNearScrollBottom(container!);
      if (programmaticAutoFollow.current) {
        if (!pinned && autoFollowRef.current) {
          container!.scrollTo?.({ top: container!.scrollHeight, behavior: "auto" });
          conversationScrollTop.current = container!.scrollTop;
        }
        return;
      }
      autoFollowRef.current = pinned;
      setAutoFollow((current) => current === pinned ? current : pinned);
      if (pinned && historyRef.current.transcriptUnseen > 0) {
        commitHistory({ ...historyRef.current, transcriptUnseen: 0 });
      }
    }

    const acceptOperatorScroll = (event: Event) => {
      programmaticAutoFollow.current = false;
      if (event instanceof WheelEvent && event.deltaY < 0) {
        autoFollowRef.current = false;
        setAutoFollow(false);
      }
    };

    container.addEventListener("scroll", updateAutoFollow, { passive: true });
    container.addEventListener("wheel", acceptOperatorScroll, { passive: true });
    container.addEventListener("touchstart", acceptOperatorScroll, { passive: true });
    container.addEventListener("pointerdown", acceptOperatorScroll, { passive: true });
    container.addEventListener("keydown", acceptOperatorScroll);
    return () => {
      container.removeEventListener("scroll", updateAutoFollow);
      container.removeEventListener("wheel", acceptOperatorScroll);
      container.removeEventListener("touchstart", acceptOperatorScroll);
      container.removeEventListener("pointerdown", acceptOperatorScroll);
      container.removeEventListener("keydown", acceptOperatorScroll);
    };
  }, [owner?.id, activeView]);
  /* eslint-enable react-hooks/exhaustive-deps */

  useEffect(() => {
    if (activeView === "conversation" && autoFollowRef.current) {
      const container = conversationViewport.current;
      if (container) settleConversationBottom(container);
    }
  }, [activeView, autoFollow, history.transcript.length, settleConversationBottom]);

  const [transcriptViewport, setTranscriptViewport] = useState<HTMLDivElement | null>(null);
  const [transcriptRowsElement, setTranscriptRowsElement] = useState<HTMLDivElement | null>(null);
  const transcriptDisplayRows = useMemo(() => buildTranscriptRows(history.transcript), [history.transcript]);
  const transcriptRowKey = useCallback((index: number) => transcriptDisplayRows[index]!.entry.id, [transcriptDisplayRows]);
  const transcriptWindow = useVirtualWindow({
    itemCount: transcriptDisplayRows.length,
    viewport: transcriptViewport,
    estimateHeight: TRANSCRIPT_ROW_ESTIMATE,
    anchorEnd: autoFollow,
    windowElement: transcriptRowsElement,
    rowKey: transcriptRowKey,
  });
  const bindTranscriptViewport = useCallback((node: HTMLDivElement | null) => {
    conversationViewport.current = node;
    if (node && !autoFollowRef.current) {
      node.scrollTop = conversationScrollTop.current;
    }
    setTranscriptViewport(node);
  }, []);
  const bindTranscriptRows = useCallback((node: HTMLDivElement | null) => {
    setTranscriptRowsElement(node);
  }, []);

  function scrollToLatest() {
    const container = conversationViewport.current;
    if (!container) return;
    autoFollowRef.current = true;
    setAutoFollow(true);
    settleConversationBottom(container);
    if (historyRef.current.transcriptUnseen > 0) {
      commitHistory({ ...historyRef.current, transcriptUnseen: 0 });
    }
  }

  function scrollToTop() {
    const container = conversationViewport.current;
    if (!container) return;
    autoFollowRef.current = false;
    setAutoFollow(false);
    cancelAutoFollowSettlement();
    conversationScrollTop.current = 0;
    container.scrollTo({ top: 0, behavior: prefersReducedMotion() ? "auto" : "smooth" });
  }

  function resetConversationFollow() {
    autoFollowRef.current = true;
    setAutoFollow(true);
    conversationScrollTop.current = 0;
  }

  return {
    autoFollow,
    autoFollowRef,
    conversationEnd,
    cancelAutoFollowSettlement,
    resetConversationFollow,
    transcriptDisplayRows,
    transcriptWindow,
    bindTranscriptViewport,
    bindTranscriptRows,
    scrollToLatest,
    scrollToTop,
  };
}
