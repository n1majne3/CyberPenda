# All-Runtime Steering Protocol Verification

Verifies the runtime-level steering contract across all five CyberPenda runtimes (`codex`, `claude_code`, `dsh`, `pi`, and `fake`):

1. **NoDeadTurnResurrection**: A provider Runtime Turn that has already terminated is never resurrected as `activeTurnID` by an `interrupt` RPC response.
2. **ReplaceOnlyAfterSettlement**: `InterruptThenReplace` never sends the replacement Turn before the interrupted Turn has settled and the Runtime Continuation has advanced; if Continuation advancement fails, replacement send aborts before hitting the transport.
3. **InTurnSteerPrecondition**: `SteerInTurn` never targets a non-`work` Turn, a changed/completed Turn when `expectedTurnId` is required, or a runtime that forbids it (`claude_code`, `dsh`, `pi` per ADR 0041).
4. **NoStuckControlBusy**: Every completed steer operation clears `ControlBusy`.

## Run

From the repository root:

```bash
python3 -I verification/runtime-steering/check.py
python3 -I verification/runtime-steering/check.py --self-test
```

See [`.claude/skills/verify-runtime-steering/SKILL.md`](../../.claude/skills/verify-runtime-steering/SKILL.md) for the authoritative coverage record, sync commit, and `/statechart` workflow.

The runner pins `tlaplus/tlaplus` release `v1.7.4` (`tla2tools.jar`, TLC 2.19, SHA-256 `936a262061c914694dfd669a543be24573c45d5aa0ff20a8b96b23d01e050e88`) and caches it under the system temp directory. `--tlc-jar` accepts a verified local copy for offline runs.

## Validated result at sync commit `a85a42b246a9e6240dbf551f45615529215ee344`

- **All four properties pass**: TLC checks 222 distinct states (depth 11) with zero invariant violations or deadlocks, and all 80 real-code Go subtests pass across all five runtimes.
- **Negative controls (`--self-test`)**: All 6 model and real-code mutations fail as expected — resurrecting a dead turn on `interrupt` (`NO_DEAD_TURN_RESURRECTION:`), skipping `waitForSettlement` (`REPLACE_BEFORE_SETTLE:`), and ignoring `ctx.Err()` after failed Continuation advancement (`REPLACE_AFTER_ADVANCE_FAIL:`).
