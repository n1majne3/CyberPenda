---
name: verify-runtime-steering
description: Checks runtime-level steering across all CyberPenda runtimes (codex, claude_code, dsh, pi, fake): mode selection, in-turn preconditions and fallback, interrupt-then-replace settlement ordering, and dead-turn non-resurrection. Use when changing providerSessionAdapter steering/wire/event/settlement code, prepareNativeSteerForProvider, runNativeSteerTurn, runtime plugin steering capabilities, or provider bridge steering handlers.
---

# Verify all-runtime steering

**Properties:**
1. **NoDeadTurnResurrection:** A provider Runtime Turn that has already terminated is never resurrected as `activeTurnID` by an `interrupt` RPC response.
2. **ReplaceOnlyAfterSettlement:** `InterruptThenReplace` never sends the replacement Turn before the interrupted Turn has settled (and, when Continuation advancement succeeds, the `settled` callback has advanced the Runtime Continuation).
3. **InTurnSteerPrecondition:** `SteerInTurn` never targets a non-`work` Turn, a changed/completed Turn when `expectedTurnId` is required (`codex`, `fake`), or a runtime that forbids it (`claude_code`, `dsh`, `pi` per ADR 0041).
4. **NoStuckControlBusy:** Every completed steer operation clears `ControlBusy`.

**Harm:** Resurrecting a terminated Turn leaves the Runtime Owner stuck `busy` forever and causes the next steer to hang until timeout; sending a replacement before settlement overlaps two turns on one persistent session; misrouted same-turn steers mutate a Harness Control Turn or queue behind an uninterruptible generation.

## Run the check

1. Read `docs/specs/runtime-native-steer.md`, `docs/adr/0018-separate-work-turns-from-harness-control-turns.md`, `docs/adr/0041-pi-steering-replaces-the-in-flight-turn.md`, and `docs/adr/0045-use-acp-for-dsh-runtime.md`.
2. Diff covered code against the sync commit before interpreting a pass:

   ```bash
   git diff dc834f902e83e64ec8e48e4ff5f5cf3ea32ff8ac -- internal/runtime/provider_adapter*.go internal/daemon/provider_session_control.go internal/daemon/steer_executor.go internal/runtimeplugin/builtin.go internal/testsupport/fakeprovider/session.go cmd/pentest-provider-bridge/main.go cmd/pentest-provider-bridge/dsh_wire.go cmd/pentest-claude-sdk-bridge/bridge.mjs
   ```

3. Run the verification check from the repository root:

   ```bash
   python3 -I verification/runtime-steering/check.py
   ```

   Requirements: Go per `go.mod`, Java 11+, Python 3.11+. The first run downloads pinned TLC `1.7.4` (TLC 2.19), verifies its SHA-256, and caches it in the system temp directory. No Model Provider, Docker, or provider binary is started.
4. Read every TLA+ result with the pstack `/statechart` skill against `verification/runtime-steering/RuntimeSteering.tla`, `verification/runtime-steering/RuntimeSteering.cfg`, and `verification/runtime-steering/view.mjs`. It renders the shortest counterexample path for any violated invariant and draws the state transition chart when all invariants hold.
5. After changing the model, runner, test harness, or covered steering protocol, run the sensitivity check:

   ```bash
   python3 -I verification/runtime-steering/check.py --self-test
   ```

   It must confirm that the fixed model satisfies all 4 invariants (216 distinct states), that skipping settlement fails both TLC (`ReplaceOnlyAfterSettlement`) and the real-code Go overlay mutant (`REPLACE_BEFORE_SETTLE:`), and that the current baseline reproduces any open findings.

## Scope

The TLA+ model exhaustively explores one Runtime Owner across all five builtin runtimes (`codex`, `claude_code`, `dsh`, `pi`, `fake`), one steer request, an initial idle or active (`work` or `control`) Turn, asynchronous provider turn termination, Codex `-32601` method-not-found fallback, and replacement failure paths.

The real-code Go harness runs via `-overlay` against `NewCodexProviderSession`, `NewClaudeCodeProviderSession`, `NewDSHProviderSession`, `NewPiProviderSession`, `fakeprovider.New`, `prepareNativeSteerForProvider`, and `runNativeSteerTurn` with deterministic scripted transports. Workspace files are never modified.

Limits: this does not verify SQLite crash recovery across daemon restarts (covered by `verify-accepted-steering`), live provider subprocesses (`codex`, `claude`, `dsh`, `pi`), PTY/container transport, multi-owner concurrency, `prepareSend` (`pi/set_model`, `dsh/set_config_option`) provider-side error semantics, or `spec.advance` failures inside `newSteerEmitProtocol` (which record `transitionErr` and fail closed after `spec.operation` returns rather than aborting the replacement send).

## Coverage record

Sync commit: `dc834f902e83e64ec8e48e4ff5f5cf3ea32ff8ac`

| Code | Model action or assumption |
| --- | --- |
| `internal/runtimeplugin/builtin.go`: `BuiltinPlugins` | `InitialInTurnCap` capability matrix for `codex`, `claude_code`, `dsh`, `pi`, `fake` |
| `internal/daemon/provider_session_control.go`: `prepareNativeSteerForProvider` | `PrepareSteer`: idle -> `send_turn`, Pi ADR 0041 force-replace, non-work / selectionChanged / forceReplace -> `interrupt_then_replace`, else `in_turn_steer` if supported |
| `internal/runtime/provider_adapter_steering.go`: `SteerInTurn` | `InTurnSteerPreconditionFails`, `BeginInTurnSteer`, `InTurnSteerAcknowledged`, `InTurnSteerMethodNotFoundFallback` |
| `internal/runtime/provider_adapter_steering.go`: `InterruptThenReplace` | `BeginInterruptThenReplace`, `InterruptResponseReturns`, `SettlementObserved`, `AdvanceContinuationAndSendReplace`, `ReplaceSendSucceeds`, `ReplaceSendFails` |
| `internal/runtime/provider_adapter_wire.go`: `native` (lines 114, 174-188) | `InterruptResurrectsTurn`: `mode != ProviderSessionModeInTurnSteer` writes `s.activeTurnID = turnID` on `interrupt` response with `startGeneration == 0` |
| `internal/runtime/provider_adapter_events.go`: `HandleEvent`, `recordProviderTurnEvent` | `ProviderTurnTerminates`: clears `activeTurnID` and records settlement when `interruptActive` |
| `internal/runtime/provider_adapter_settlement.go`: `waitForSettlement` | `WaitSettlementBeforeSend`, `SettlementObserved` |
| `internal/runtime/provider_adapter_codex.go`, `provider_adapter_claude.go`, `provider_adapter_dsh.go`, `provider_adapter_pi.go` | Per-runtime wire methods (`turn/*`, `claude/*`, `dsh/*`, `pi/*`) and `steerRequiresExpectedTurn` |
| `internal/daemon/steer_executor.go`: `runNativeSteerTurn`, `newSteerEmitProtocol` | `AdvanceContinuationAndSendReplace`: advances Continuation on `settled` before replacement `send` |
| `internal/testsupport/fakeprovider/session.go`: `SteerInTurn` | `fake` runtime expected-turn precondition check |
| `cmd/pentest-provider-bridge/main.go`, `dsh_wire.go`, `cmd/pentest-claude-sdk-bridge/bridge.mjs` | Assumed bridge event mapping (`pi/agent_end`, `dsh/turn_cancelled`, `claude/turn/completed`) |

## Diagnose and maintain

- **TLC counterexample:** read it with `/statechart`, translate each step into the covered functions above, and replay it against the real Go adapters.
- **Real defect vs modeling error:** if the Go harness reproduces the TLC counterexample on unmodified code, it is a real defect — keep the property and report it; do not weaken the model. If the Go harness contradicts TLC, fix the model to match the real atomic steps.
- **Open finding at sync commit:** `NoDeadTurnResurrection` fails on all four real runtimes (`codex`, `claude_code`, `dsh`, `pi`) because `internal/runtime/provider_adapter_wire.go` sets `s.activeTurnID = turnID` when an `interrupt` response returns after the turn's terminal event already cleared `s.activeTurnID`. Once fixed in product code, set `InterruptResurrectsTurn = FALSE` in `RuntimeSteering.cfg`, update `--self-test` to expect baseline pass, and confirm both TLC and Go pass.
- **Intended protocol change:** update `RuntimeSteering.tla`, `RuntimeSteering.cfg`, `view.mjs`, `runtime_steering_test.go.txt`, and `check.py` together, then run `--self-test`.
- Move the sync commit forward **only after** confirming every row in the coverage record matches the code at the new commit.

Use `/pstack:maintain-formal-verification-skill` when a relevant change did not recheck this mapping.
