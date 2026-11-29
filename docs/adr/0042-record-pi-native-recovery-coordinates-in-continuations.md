# Record Pi native recovery coordinates in Continuations

## Status

Accepted

## Context

Pi 1.6.1 persists its session as an append-only entry tree. Its `get_entries` and `get_tree` RPC commands expose the leaf and compaction coordinates needed to understand that tree. When a Pi process stops while a tool is running, the assistant entry can contain a tool call without a persisted tool result. Pi does not later prove whether the command ran.

CyberPenda already owns the Runtime Continuation boundary at which a Pi native session is resumed. FGS remains the semantic fact authority, so Pi transcript text and compaction summaries must not become a second fact store. The daemon needs only durable recovery primitives: coordinates and bounded evidence that execution may have happened.

## Decision

CyberPenda projects Pi settings with `defaultTools` containing `+tool_search`, so Pi keeps its normal default tools and can load additional tools on demand.

The Pi provider bridge exposes the native `compact`, `get_entries`, and `get_tree` RPC commands. The daemon does not compact a session by itself because compaction is model work. It reads entries and tree coordinates at Continuation boundaries and records a bounded, continuation-scoped native recovery state. The state stores leaf/cursor positions, tree shape counts, compaction coordinates without summary text, and unresolved tool calls with a bounded action preview.

When a resumed Pi session has an unresolved tool call, the daemon adds a bounded recovery notice to the Runtime Turn input. The notice states that the command may already have run and tells the model to verify state before deciding whether to run it again. This notice is recovery evidence, not a semantic conclusion and not an autonomous compaction or retry decision.

Task and Session Continuation detail exposes the same native recovery state. FGS, the Working Graph, and Attempt checkpoints remain the semantic authority for what is true.

## Consequences

A Pi Runtime can resume without blindly repeating a command whose interruption prevented a durable result. Operators and tests can inspect the continuation-scoped coordinates without reading raw provider protocol payloads.

Pi compaction remains under explicit control. CyberPenda stores only positions and bounded execution evidence; it does not treat Pi summaries as facts. A later Pi format change must be handled as a provider compatibility change.
