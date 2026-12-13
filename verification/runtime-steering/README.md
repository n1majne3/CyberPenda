# All-Runtime Steering Protocol Verification

Verifies the runtime-level steering contract across all five CyberPenda runtimes (`codex`, `claude_code`, `dsh`, `pi`, and `fake`):

1. **NoDeadTurnResurrection**: A provider Runtime Turn that has already terminated is never resurrected as `activeTurnID` by an `interrupt` RPC response.
2. **ReplaceOnlyAfterSettlement**: `InterruptThenReplace` never sends the replacement Turn before the interrupted Turn has settled (and, assuming `spec.advance` succeeds, the `settled` callback has advanced the Runtime Continuation; `spec.advance` errors are handled fail-closed after `spec.operation` returns).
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

## Validated result at sync commit `dc834f902e83e64ec8e48e4ff5f5cf3ea32ff8ac`

- **Open finding (`NoDeadTurnResurrection`)**: Violated in both TLC (236 states, 4-step shortest counterexample) and the real-code Go harness across all four real runtimes (`codex`, `claude_code`, `dsh`, `pi`).
  - Cause: in `internal/runtime/provider_adapter_wire.go` (`native`), only `method == s.methods.send` tracks `pendingStartTerminalTurns`, but lines 176-187 run `s.activeTurnID = turnID` for every `mode != ProviderSessionModeInTurnSteer` (including `interrupt`). When a turn's terminal event (`turn/completed`, `claude/turn/completed`, `dsh/turn_cancelled`, `pi/agent_end`) clears `s.activeTurnID = ""` before the `interrupt` RPC response arrives, the response resurrects the dead turn as `s.activeTurnID`.
  - If `InterruptTurn` was called, it returns success while stuck `TurnBusy() == true` on the dead turn. If `InterruptThenReplace` was called and the subsequent `send` fails, the session remains stuck `TurnBusy() == true` on the dead turn.
- **Passing properties**: `ReplaceOnlyAfterSettlement`, `InTurnSteerPrecondition`, `NoStuckControlBusy`, and `NoDeadlock` all hold in TLC (216 distinct states in the fixed-model check) and pass all 68 real-code Go subtests across all five runtimes.
- **Negative controls (`--self-test`)**: Removing `waitForSettlement` breaks both TLC (`ReplaceOnlyAfterSettlement`) and the real-code Go overlay (`REPLACE_BEFORE_SETTLE:` on all four real runtimes).
