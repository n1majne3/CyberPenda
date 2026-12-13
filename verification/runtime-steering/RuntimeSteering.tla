------------------------- MODULE RuntimeSteering -------------------------
EXTENDS Naturals

CONSTANTS
    Providers,
    InterruptResurrectsTurn,
    WaitSettlementBeforeSend,
    AbortReplaceOnAdvanceFail

VARIABLES
    provider,
    inTurnCap,
    activeTurn,
    activeTurnKind,
    providerTurn,
    terminatedTurns,
    controlBusy,
    controlMode,
    expectedTurn,
    snapActiveTurn,
    settled,
    continuation,
    opPhase,
    replaceSentBeforeSettle,
    inTurnViolation

vars == <<
    provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
    terminatedTurns, controlBusy, controlMode, expectedTurn, snapActiveTurn,
    settled, continuation, opPhase, replaceSentBeforeSettle, inTurnViolation
>>

InitialInTurnCap(p) == p \in {"codex", "pi", "fake"}
PiForceReplace(p) == p = "pi"
RequiresExpectedTurn(p) == p \in {"codex", "fake"}
UsesProviderAdapter(p) == p \in {"codex", "claude_code", "dsh", "pi"}

Init ==
    /\ provider \in Providers
    /\ inTurnCap = InitialInTurnCap(provider)
    /\ activeTurn \in {0, 1}
    /\ activeTurnKind \in IF activeTurn = 0 THEN {"none"} ELSE {"work", "control"}
    /\ providerTurn = activeTurn
    /\ terminatedTurns = {}
    /\ controlBusy = FALSE
    /\ controlMode = "none"
    /\ expectedTurn = 0
    /\ snapActiveTurn = 0
    /\ settled = FALSE
    /\ continuation = 1
    /\ opPhase = "idle"
    /\ replaceSentBeforeSettle = FALSE
    /\ inTurnViolation = FALSE

\* Provider finishes its active turn asynchronously and delivers its terminal
\* notification to HandleEvent / recordProviderTurnEvent.
ProviderTurnTerminates ==
    /\ providerTurn # 0
    /\ LET t == providerTurn
           interruptActive == controlBusy /\ controlMode = "interrupt_then_replace"
       IN
       /\ providerTurn' = 0
       /\ terminatedTurns' = terminatedTurns \cup {t}
       /\ activeTurn' = IF activeTurn = t THEN 0 ELSE activeTurn
       /\ activeTurnKind' = IF activeTurn = t THEN "none" ELSE activeTurnKind
       /\ settled' = IF interruptActive /\ (activeTurn = 0 \/ activeTurn = t) THEN TRUE ELSE settled
    /\ UNCHANGED <<
        provider, inTurnCap, controlBusy, controlMode, expectedTurn,
        snapActiveTurn, continuation, opPhase, replaceSentBeforeSettle, inTurnViolation
       >>

\* prepareNativeSteerForProvider snapshots TurnState and picks the steer mode
\* for any runtime (codex, claude_code, dsh, pi, fake).
PrepareSteer ==
    /\ opPhase = "idle"
    /\ \E selectionChanged \in {FALSE, TRUE}, forceReplace \in {FALSE, TRUE}:
        IF activeTurn = 0 THEN
            /\ controlMode' = "send_turn"
            /\ expectedTurn' = 0
            /\ opPhase' = "prepared"
        ELSE IF forceReplace \/ selectionChanged \/ PiForceReplace(provider) \/ activeTurnKind # "work" THEN
            /\ controlMode' = "interrupt_then_replace"
            /\ expectedTurn' = activeTurn
            /\ opPhase' = "prepared"
        ELSE IF inTurnCap THEN
            /\ controlMode' = "in_turn_steer"
            /\ expectedTurn' = activeTurn
            /\ opPhase' = "prepared"
        ELSE
            /\ controlMode' = "interrupt_then_replace"
            /\ expectedTurn' = activeTurn
            /\ opPhase' = "prepared"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlBusy, snapActiveTurn, settled, continuation,
        replaceSentBeforeSettle, inTurnViolation
       >>

\* SendTurn path (idle session): begin -> native(send) -> activeTurn = 2.
BeginSendTurn ==
    /\ opPhase = "prepared"
    /\ controlMode = "send_turn"
    /\ controlBusy' = TRUE
    /\ opPhase' = "send_sending"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, snapActiveTurn, settled,
        continuation, replaceSentBeforeSettle, inTurnViolation
       >>

SendTurnSucceeds ==
    /\ opPhase = "send_sending"
    /\ activeTurn' = 2
    /\ activeTurnKind' = "work"
    /\ providerTurn' = 2
    /\ controlBusy' = FALSE
    /\ opPhase' = "done"
    /\ UNCHANGED <<
        provider, inTurnCap, terminatedTurns, controlMode, expectedTurn,
        snapActiveTurn, settled, continuation, replaceSentBeforeSettle, inTurnViolation
       >>

SendTurnFails ==
    /\ opPhase = "send_sending"
    /\ controlBusy' = FALSE
    /\ opPhase' = "done"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, snapActiveTurn, settled,
        continuation, replaceSentBeforeSettle, inTurnViolation
       >>

\* SteerInTurn precondition check (provider_adapter_steering.go:97-116 and
\* fakeprovider/session.go:178-192). Fails closed if active turn completed or
\* changed before dispatch.
InTurnSteerPreconditionFails ==
    /\ opPhase = "prepared"
    /\ controlMode = "in_turn_steer"
    /\ RequiresExpectedTurn(provider)
    /\ (activeTurn = 0 \/ expectedTurn = 0 \/ expectedTurn # activeTurn)
    /\ opPhase' = "done"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlBusy, controlMode, expectedTurn, snapActiveTurn,
        settled, continuation, replaceSentBeforeSettle, inTurnViolation
       >>

BeginInTurnSteer ==
    /\ opPhase = "prepared"
    /\ controlMode = "in_turn_steer"
    /\ (~RequiresExpectedTurn(provider) \/ (activeTurn # 0 /\ expectedTurn = activeTurn))
    /\ controlBusy' = TRUE
    /\ opPhase' = "in_turn_sending"
    /\ inTurnViolation' = (inTurnViolation
                           \/ activeTurnKind # "work"
                           \/ provider \in {"claude_code", "dsh", "pi"}
                           \/ (RequiresExpectedTurn(provider) /\ expectedTurn # activeTurn))
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, snapActiveTurn, settled,
        continuation, replaceSentBeforeSettle
       >>

InTurnSteerAcknowledged ==
    /\ opPhase = "in_turn_sending"
    /\ controlBusy' = FALSE
    /\ opPhase' = "done"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, snapActiveTurn, settled,
        continuation, replaceSentBeforeSettle, inTurnViolation
       >>

\* Codex App Server returns JSON-RPC -32601 (method not found):
\* adapter disables InTurnSteer and falls back to InterruptThenReplace.
InTurnSteerMethodNotFoundFallback ==
    /\ opPhase = "in_turn_sending"
    /\ provider = "codex"
    /\ inTurnCap' = FALSE
    /\ controlBusy' = FALSE
    /\ controlMode' = "interrupt_then_replace"
    /\ opPhase' = "prepared"
    /\ UNCHANGED <<
        provider, activeTurn, activeTurnKind, providerTurn, terminatedTurns,
        expectedTurn, snapActiveTurn, settled, continuation,
        replaceSentBeforeSettle, inTurnViolation
       >>

\* InterruptThenReplace (provider_adapter_steering.go:11-84):
\* Captures snapshot.activeTurnID in begin(). If idle, skips interrupt.
BeginInterruptThenReplace ==
    /\ opPhase = "prepared"
    /\ controlMode = "interrupt_then_replace"
    /\ controlBusy' = TRUE
    /\ snapActiveTurn' = activeTurn
    /\ settled' = FALSE
    /\ opPhase' = IF activeTurn = 0 THEN "itr_settled" ELSE "itr_interrupting"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, continuation,
        replaceSentBeforeSettle, inTurnViolation
       >>

\* native(interrupt) response returns (provider_adapter_wire.go:174-188).
\* In the current code, UsesProviderAdapter sets activeTurn := snapActiveTurn
\* unconditionally when mode # InTurnSteer, even if snapActiveTurn already
\* terminated concurrently (InterruptResurrectsTurn = TRUE).
InterruptResponseReturns ==
    /\ opPhase = "itr_interrupting"
    /\ activeTurn' = IF InterruptResurrectsTurn /\ UsesProviderAdapter(provider)
                     THEN snapActiveTurn
                     ELSE activeTurn
    /\ opPhase' = IF WaitSettlementBeforeSend THEN "itr_waiting_settle" ELSE "itr_settled"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurnKind, providerTurn, terminatedTurns,
        controlBusy, controlMode, expectedTurn, snapActiveTurn, settled,
        continuation, replaceSentBeforeSettle, inTurnViolation
       >>

InterruptFails ==
    /\ opPhase = "itr_interrupting"
    /\ controlBusy' = FALSE
    /\ opPhase' = "done"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, snapActiveTurn, settled,
        continuation, replaceSentBeforeSettle, inTurnViolation
       >>

\* waitForSettlement unblocks once terminal HandleEvent recorded settlement.
SettlementObserved ==
    /\ opPhase = "itr_waiting_settle"
    /\ settled = TRUE
    /\ opPhase' = "itr_settled"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlBusy, controlMode, expectedTurn, snapActiveTurn,
        settled, continuation, replaceSentBeforeSettle, inTurnViolation
       >>

\* steerEmitProtocol advances Continuation on settled before sending replacement.
AdvanceContinuationAndSendReplace ==
    /\ opPhase = "itr_settled"
    /\ continuation' = 2
    /\ replaceSentBeforeSettle' = (replaceSentBeforeSettle \/ providerTurn = 1)
    /\ opPhase' = "itr_sending"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlBusy, controlMode, expectedTurn, snapActiveTurn,
        settled, inTurnViolation
       >>

\* steerEmitProtocol cancels opCtx when spec.advance fails so InterruptThenReplace aborts before send.
AdvanceContinuationFails ==
    /\ opPhase = "itr_settled"
    /\ IF AbortReplaceOnAdvanceFail THEN
           /\ controlBusy' = FALSE
           /\ opPhase' = "done"
           /\ UNCHANGED replaceSentBeforeSettle
       ELSE
           /\ controlBusy' = controlBusy
           /\ opPhase' = "itr_sending"
           /\ replaceSentBeforeSettle' = TRUE
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, snapActiveTurn,
        settled, continuation, inTurnViolation
       >>

ReplaceSendSucceeds ==
    /\ opPhase = "itr_sending"
    /\ activeTurn' = 2
    /\ activeTurnKind' = "work"
    /\ providerTurn' = 2
    /\ controlBusy' = FALSE
    /\ opPhase' = "done"
    /\ UNCHANGED <<
        provider, inTurnCap, terminatedTurns, controlMode, expectedTurn,
        snapActiveTurn, settled, continuation, replaceSentBeforeSettle, inTurnViolation
       >>

ReplaceSendFails ==
    /\ opPhase = "itr_sending"
    /\ controlBusy' = FALSE
    /\ opPhase' = "done"
    /\ UNCHANGED <<
        provider, inTurnCap, activeTurn, activeTurnKind, providerTurn,
        terminatedTurns, controlMode, expectedTurn, snapActiveTurn, settled,
        continuation, replaceSentBeforeSettle, inTurnViolation
       >>

Done ==
    /\ opPhase = "done"
    /\ UNCHANGED vars

Next ==
    \/ ProviderTurnTerminates
    \/ PrepareSteer
    \/ BeginSendTurn
    \/ SendTurnSucceeds
    \/ SendTurnFails
    \/ InTurnSteerPreconditionFails
    \/ BeginInTurnSteer
    \/ InTurnSteerAcknowledged
    \/ InTurnSteerMethodNotFoundFallback
    \/ BeginInterruptThenReplace
    \/ InterruptResponseReturns
    \/ InterruptFails
    \/ SettlementObserved
    \/ AdvanceContinuationAndSendReplace
    \/ AdvanceContinuationFails
    \/ ReplaceSendSucceeds
    \/ ReplaceSendFails
    \/ Done

\* Invariants
NoDeadTurnResurrection == activeTurn \notin terminatedTurns
ReplaceOnlyAfterSettlement == ~replaceSentBeforeSettle
InTurnSteerPrecondition == ~inTurnViolation
NoStuckControlBusy == (opPhase = "done") => ~controlBusy

=============================================================================
