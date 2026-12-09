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

## Consequences

Navigation cost grows with Project count and the fixed per-Project summary, not
Task history. An unchanged refresh does not resend the projection. Runtime Owner
history APIs need backward pagination. The UI replaces owner-local state on
navigation and keeps rendered history bounded. Live tail updates do not move an
operator who reads older history; the UI reports unseen events until the
operator returns to the tail.
