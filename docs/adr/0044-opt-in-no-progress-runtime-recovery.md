# Opt in to no-progress Runtime recovery

## Status

Accepted

## Context

ADR 0043 added a Hosted Controller watchdog for a live busy Hosted Runtime that produces no forward progress. That controller is outside the daemon and uses TSecBench recovery text. The behavior is useful outside Hosted evaluation, but automatic interruption of an operator's Task is a privileged recovery action. CyberPenda also already has Accepted Steering, Runtime Activity, and a shared Transcript projection.

Two integration prototypes were compared with focused tests:

1. **Reuse the Hosted Controller loop.** This needed no daemon seam, but it polls the public API, duplicates Runtime Activity ownership, and keeps the capability unavailable to ordinary Tasks. Its recovery directive necessarily names the Hosted client and scoring workflow.
2. **Recover in the daemon through Accepted Steering.** The daemon already owns provider-session health, Task control serialization, Continuation transition, and the durable steering state machine. Focused tests showed that control rows created by the recovery itself do not count as progress, ordinary Runtime output does count as progress, interrupt-then-replace is bounded to two attempts, and a provider without that capability can fall back to the daemon-chosen steer mode.

A raw Task Event classifier was not sufficient. Runtime output Events can project to tool calls, tool results, reasoning, or Subagent Conversation Blocks only after the shared Transcript projection parses them. The progress classifier therefore belongs to the Transcript boundary.

## Decision

Add the optional Task Run Control `no_progress_recovery_seconds`. Zero or omission disables recovery. When the value is positive, the daemon watches that running Task while its Runtime Activity is live and busy. If neither new forward Transcript progress nor a fresh busy window occurs inside the threshold, the daemon submits a generic Harness Steering message with `interrupt_then_replace` preferred through the durable Accepted Steering queue. If that mode is unavailable, it tries the daemon-chosen native steer mode once.

Forward progress means the shared Transcript definition: tool calls, tool results, reasoning, Subagent Conversation Blocks, ordinary Runtime output, and assistant messages. Continuation rows, error rows, user and system messages, and Runtime process lifecycle rows are control-plane noise.

Each stall episode has at most two recovery attempts with a threshold-length cooldown. Forward progress resets the attempt budget. Leaving the live busy state resets only the busy window, not the episode budget. A non-terminal watchdog Steering request blocks another watchdog request for the same Task. Episode counters are daemon-local; a daemon restart starts a new episode after existing non-terminal Steering settles.

A watchdog request carries the Transcript cursor observed before acceptance. Before provider delivery, the Harness scans events after that cursor again. If forward progress resumed while the request waited in the FIFO queue, the request settles as failed recovery-precondition change and no provider control is sent. Recovery uses the Turn Selection pinned by the active Continuation, plus later applied native-turn selections; a queued resume-only model change is not applied early.
 The `runtime-no-progress-` request prefix is reserved for daemon-generated watchdog records; operator Task steering with that prefix is rejected.

The watchdog stores no hosted data and has no platform-specific directive. Hosted ledger, scoring, client, quota, hint, abandon, and Challenge Pass Clock semantics remain in the Hosted Controller and Hosted Skill.

## Consequences

Operators and automated launchers must opt in explicitly. Existing Tasks do not change behavior.

The daemon uses the existing Accepted Steering state machine rather than direct provider control. Recovery therefore remains idempotent, serialized per owner, restart-aware, and Continuation-safe.

A Runtime that emits ordinary output can avoid the watchdog even when that output is not useful work. This conservative false-negative is intentional; error-only output counts as stalled.

The current launch UI does not expose the control yet. API clients can set it in `run_controls`. A product decision is still needed before exposing automatic interruption as a general UI default or control.
