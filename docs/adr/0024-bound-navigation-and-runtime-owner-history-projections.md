# Bound navigation and Runtime Owner history projections

## Status

Accepted

## Context

One navigation request can scan all historical Tasks. A complete Timeline and
Transcript can make a long Task expensive to load and render. Request count is
not a useful bound.

## Decision

The Project Navigation Projection includes every Project, a fixed number of
recent Tasks per Project, the selected Task, and every Task that has a live busy
Runtime. Query work and response content do not grow with total Task history.
The bound is Project count times the fixed summary size, plus active Runtime
count and the selected Task. Runtime Activity comes from live Runtime state
through the same decoration path as the Project Task list, not durable Task
status. The Runtime Owner Workspace first loads a bounded Runtime Owner History
Window. Older Timeline and Transcript content remains available through backward
paging.

History cursor presence is part of the protocol. An absent `after` cursor asks
for the initial bounded window. An explicit `after` cursor, including `after=0`,
asks only for a live-tail delta and never resends the synthetic seq-0 Goal row.
A `before` cursor asks for a backward page and takes precedence when both
cursors are present. The returned cursor is the maximum Seq of the full
projection, so live-tail polling cannot miss items between the window edge and
the tail.

An oversized history item is returned as a truncated preview with a visible
marker and an owner-authorized detail reference. Preview text, map-entry count,
and map-key length are bounded. The newest item is never silently dropped: when
the page is empty, its bounded preview is included even if that preview fills
the byte budget. A backward page boundary never splits entries that share one
provider-record Seq; group atomicity takes precedence over the exact count and
byte bounds while per-item preview bounds still apply.

## Consequences

Navigation cost grows with Project count and the fixed per-Project summary, not
Task history. An unchanged refresh does not resend the projection. Runtime Owner
history APIs need backward pagination. The UI replaces owner-local state on
navigation and keeps rendered history bounded. Live tail updates do not move an
operator who reads older history; the UI reports unseen events until the
operator returns to the tail.
