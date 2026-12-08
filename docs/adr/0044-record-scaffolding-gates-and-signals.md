# Record scaffolding gates and their measurable signals

## Context

Each orchestration mechanism in CyberPenda exists to compensate for a model
capability that is currently limited: a long-lived commander because one
context window degrades over hours, an independent Auditor because models
overstate progress or declare dead ends too early, and hand-written
coordination rules because models cannot yet rewrite them reliably.

These mechanisms are scaffolding, not permanent structure. An earlier review
showed that an SOP written for a weaker model became a ceiling when the model
improved. The system therefore needs a recorded way to decide when to remove a
mechanism, not only when to add one.

## Decision

Every scaffolding mechanism records three things in this table: the **gate**
that a model must cross, the **signal** that measures the crossing, and the
**removal** that becomes safe after it.

| Mechanism | Gate | Signal | Removal |
| --- | --- | --- | --- |
| Decide/Execute command layer | Long-horizon autonomous execution | Solve rate of a single un-orchestrated Runtime on long tasks approaches the orchestrated solve rate | Thin the command layer; move toward state-driven dispatch |
| Independent Auditor | Confidence calibration | Share of terminal negative conclusions later contradicted, or attempts that repeat another attempt's summary without new evidence | Check only key checkpoints instead of every result |
| Hand-written coordination rules (`steps.yaml`, dispatch contract) | Reliable attribution and self-rewrite | A meta-agent's rule change improves a hidden test set the agent cannot read | Let the meta-agent maintain coordination rules under the same validation gate |
| Harness Steering prompts | Instruction following | Runtime re-does rejected actions after steering | Reduce steering cadence |

Two rules apply to every row:

1. Signals come from stored records, not from model self-report. Auditor metrics
   (`pentestctl orchestration audit`) and Blackboard health queries provide them.
2. A change that removes scaffolding must improve the hidden evaluation set. A
   gain on a visible benchmark alone is not evidence.

## Considered options

- Keeping scaffolding decisions informal was rejected: the earlier review showed
  that a model upgrade silently turns useful rules into a ceiling.
- Removing scaffolding by benchmark score alone was rejected: the visible set can
  be learned, and the score does not show calibration or cost.

## Consequences

The table is advisory. Removing a mechanism still needs an explicit code change
and tests. When a signal crosses its threshold, this ADR is updated with the
measurement and the decision. Signals that cannot be measured yet stay in the
table as open questions.
