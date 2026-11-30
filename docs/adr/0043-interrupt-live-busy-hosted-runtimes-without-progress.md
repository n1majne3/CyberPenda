# Interrupt live busy Hosted Runtimes without progress

## Status

Accepted

## Context

A Hosted Runtime can stop making forward progress while its durable Task remains `running` and its Runtime Activity remains `live` and busy. The existing recovery paths do not cover this state: a failed, interrupted, or stopped Runtime can resume, and a live idle Runtime can receive Harness Steering, but a wedged busy Turn cannot receive a queued or in-turn steer that it never reaches.

The Hosted Controller needs a bounded local recovery decision because TSecBench has no external control channel into one running Hosted evaluation.

## Decision

The Hosted Controller watches forward Hosted Transcript progress while a Task is `running`, Runtime Activity is `live`, and the Turn is busy. If progress stops for the configured no-progress threshold, the Controller sends Harness Steering with `force_replace` and a unique request id. The default threshold is three minutes because the parent Decide loop emits activity about every 90 seconds.

Forward progress means Runtime conversation content: tool calls, tool results, reasoning, Subagent Conversation Blocks, ordinary runtime output, and assistant messages. Continuation rows, error rows, user and system messages, and the Runtime process lifecycle row are control-plane noise and do not reset the watchdog. This prevents Harness Steering caused by the watchdog itself from looking like recovery.

A Turn must be continuously live busy for the same threshold before the watchdog can interrupt it. When the Runtime leaves the live-busy state, the busy window resets; a later busy Turn receives a fresh full threshold.

Each stall episode has at most two recovery attempts with a threshold-length cooldown. Genuine forward progress resets that budget. If interrupt-then-replace is rejected with a conflict, the Controller tries one daemon-chosen steer mode and records both outcomes.

## Consequences

A Provider retry loop, quota failure, or other in-flight wedge can be interrupted even though the Runtime still looks busy. The recovery is bounded, so a permanently unhealthy Runtime does not interrupt forever.

The classification is conservative at the Transcript boundary. A Runtime that emits only error rows counts as stalled. A Runtime that continues to emit ordinary runtime-output noise can avoid the watchdog even when it makes no useful progress.
