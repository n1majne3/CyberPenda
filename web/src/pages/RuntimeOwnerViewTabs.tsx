import type { ReactNode } from "react";
import { FloatingScrollControls, TimelineScrollControls } from "./RuntimeOwnerChrome";
import { tabClass } from "./runtimeOwnerView";

type RuntimeOwnerWorkspaceView = "conversation" | "timeline" | "blackboard";

export function RuntimeOwnerViewTabs({
  activeView,
  hasSessionBlackboard,
  metadata,
  selectView,
  autoFollow,
  scrollToTop,
  scrollToLatest,
  scrollTimelineToTop,
  scrollTimelineToBottom,
}: {
  activeView: RuntimeOwnerWorkspaceView;
  hasSessionBlackboard: boolean;
  metadata?: ReactNode;
  selectView: (view: RuntimeOwnerWorkspaceView) => void;
  autoFollow: boolean;
  scrollToTop: () => void;
  scrollToLatest: () => void;
  scrollTimelineToTop: () => void;
  scrollTimelineToBottom: () => void;
}) {
  return (
    <div className="mb-1 flex min-w-0 shrink-0 flex-wrap items-center gap-2 border-b border-border pb-1">
      <div className="flex shrink-0 items-center rounded-md bg-muted/60 p-0.5">
      <button
        type="button"
        className={tabClass(activeView === "conversation")}
        aria-pressed={activeView === "conversation"}
        onClick={() => selectView("conversation")}
      >
        Conversation
      </button>
      <button
        type="button"
        className={tabClass(activeView === "timeline")}
        aria-pressed={activeView === "timeline"}
        onClick={() => selectView("timeline")}
      >
        Timeline
      </button>
      {hasSessionBlackboard && <button
        type="button"
        className={tabClass(activeView === "blackboard")}
        aria-pressed={activeView === "blackboard"}
        onClick={() => selectView("blackboard")}
      >
        Blackboard
      </button>}
      </div>
      {metadata && <div className="order-3 min-w-0 flex-1 basis-full overflow-hidden lg:order-2 lg:basis-auto">{metadata}</div>}
      <div className="order-2 ml-auto shrink-0 lg:order-3">
        {activeView === "conversation" ? (
          <FloatingScrollControls autoFollow={autoFollow} onTop={scrollToTop} onBottom={scrollToLatest} />
        ) : activeView === "timeline" ? (
          <TimelineScrollControls onTop={scrollTimelineToTop} onBottom={scrollTimelineToBottom} />
        ) : null}
      </div>
    </div>
  );
}
