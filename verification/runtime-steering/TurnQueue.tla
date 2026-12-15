----------------------------- MODULE TurnQueue -----------------------------
EXTENDS Naturals, Sequences

CONSTANTS AllowBusySend, ReplayUnknown, SkipHead
VARIABLES state, busy, sends, order, overlap

ids == 1..3
vars == <<state, busy, sends, order, overlap>>
waiting == {i \in ids : state[i] = "pending"}
fenced == {i \in ids : state[i] = "dispatch_started"}

Init ==
    /\ state = [i \in ids |-> "pending"]
    /\ busy = TRUE
    /\ sends = [i \in ids |-> 0]
    /\ order = <<>>
    /\ overlap = FALSE

FinishTurn ==
    /\ busy
    /\ busy' = FALSE
    /\ UNCHANGED <<state, sends, order, overlap>>

Cancel(i) ==
    /\ i \in waiting
    /\ sends[i] = 0
    /\ state' = [state EXCEPT ![i] = "canceled"]
    /\ UNCHANGED <<busy, sends, order, overlap>>

Fence(i, promote) ==
    /\ i \in waiting
    /\ fenced = {}
    /\ IF promote THEN busy ELSE
        /\ ~busy \/ AllowBusySend
        /\ SkipHead \/ (\A j \in waiting : i <= j)
    /\ state' = [state EXCEPT ![i] = "dispatch_started"]
    /\ sends' = [sends EXCEPT ![i] = @ + 1]
    /\ order' = IF promote THEN order ELSE Append(order, i)
    /\ overlap' = (overlap \/ (busy /\ ~promote))
    /\ UNCHANGED busy

Acknowledge(i) ==
    /\ i \in fenced
    /\ state' = [state EXCEPT ![i] = "applied"]
    /\ busy' = TRUE
    /\ UNCHANGED <<sends, order, overlap>>

StopOrLoseSession ==
    /\ state' = [i \in ids |-> CASE i \in fenced -> IF ReplayUnknown THEN "pending" ELSE "action_required"
                                [] i \in waiting -> "failed"
                                [] OTHER -> state[i]]
    /\ busy' = FALSE
    /\ UNCHANGED <<sends, order, overlap>>

Next == FinishTurn \/ StopOrLoseSession \/
    (\E i \in ids : Cancel(i) \/ Fence(i, TRUE) \/ Fence(i, FALSE) \/ Acknowledge(i))

NoBusySend == ~overlap
NoDuplicate == \A i \in ids : sends[i] <= 1
FIFO == \A i,j \in 1..Len(order) : i < j => order[i] < order[j]
CancelBeforeSend == \A i \in ids : state[i] = "canceled" => sends[i] = 0
=============================================================================
