# Opt in to no-progress Runtime recovery

## Status

Accepted

## Context

ADR 0043 added a Hosted Controller watchdog for a live busy Hosted Runtime that produces no forward progress. That controller uses TSecBench recovery text. The behavior is useful outside Hosted evaluation, but automatic interruption of an operator Runtime Owner is privileged.

Two integration prototypes were compared with focused tests:

1. **Reuse the Hosted Controller loop.** This needed no daemon seam, but it polls the public API, duplicates Runtime Activity ownership, and keeps recovery unavailable to ordinary Tasks and Sessions. Its directive names the Hosted client and scoring workflow.
2. **Recover in the daemon through Accepted Steering.** The daemon already owns provider-session health, owner control serialization, Continuation transition, and the durable steering state machine. Tests showed correct noise classification, bounded interrupt-then-replace, and daemon-chosen fallback.

A raw Task Event classifier was not sufficient. Runtime output Events project to tool calls, tool results, reasoning, or Subagent Conversation Blocks only after Transcript parsing. The progress classifier therefore belongs to the Transcript boundary.

## Decision

Add the optional owner-local Run Control `no_progress_recovery_seconds` to Tasks and Sessions. Zero or omission disables recovery. When positive, the daemon watches that running Task or open Session while its Runtime Activity is live and busy. If neither new forward Transcript progress nor a fresh busy window occurs inside the threshold, the daemon submits a generic Harness Steering message through the durable Accepted Steering queue. It prefers `interrupt_then_replace`; if unavailable, it tries the daemon-chosen native steer mode once.

Forward progress means the shared Transcript definition: tool calls, tool results, reasoning, Subagent Conversation Blocks, ordinary Runtime output, and assistant messages. Continuation, error, user, system, and Runtime process lifecycle rows are control-plane noise.

Each stall episode has at most two recovery attempts with a threshold-length cooldown. Forward progress resets the attempt budget. Leaving live busy resets only the busy window. A non-terminal watchdog Steering request blocks another watchdog request for the same Runtime Owner. Episode counters are daemon-local; restart begins a new episode after non-terminal Steering settles.

A watchdog request carries the Transcript cursor observed before acceptance. Before provider delivery, the Harness scans events after that cursor again. If forward progress resumed while the request waited in the FIFO queue, the request settles as failed recovery-precondition change and no provider control is sent. Recovery uses the Turn Selection pinned by the active Continuation, plus later applied native-turn selections; a queued resume-only model change is not applied early. Interrupt-then-replace Continuation boundaries keep that same configuration pin for both owner kinds. The `runtime-no-progress-` request prefix is reserved for daemon-generated watchdog records; operator Task or Session steering with that prefix is rejected.

The watchdog stores no hosted data and has no platform-specific directive. Hosted ledger, scoring, client, quota, hint, abandon, and Challenge Pass Clock semantics remain in the Hosted Controller and Hosted Skill.

## Consequences

Operators and automated launchers must opt in explicitly. Existing Tasks and Sessions do not change behavior. Session storage uses an additive `sessions.no_progress_recovery_seconds` column outside the immutable baseline checksum, so existing stores keep their baseline identity and receive the default zero column when opened.

The daemon uses the existing Accepted Steering state machine rather than direct provider control. Recovery remains idempotent, serialized per owner, restart-aware, and Continuation-safe.

Ordinary output avoids the watchdog even when it is not useful work. This conservative false-negative is intentional; error-only output counts as stalled.

API clients can set the control in `run_controls` for either owner kind. The launch UI intentionally does not expose it. The Hosted Controller keeps its existing watchdog; this core watchdog does not replace or duplicate that Hosted loop.
