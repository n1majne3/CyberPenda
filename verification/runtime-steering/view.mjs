export const title = "Runtime Steering Protocol (All Runtimes)";

export const colors = {
  ready: "blue",
  steering: "orange",
  replacing: "purple",
  done: "teal",
};

export const state = (v) => {
  const dead = v.terminatedTurns.includes(v.activeTurn);
  if (dead) return "Dead turn resurrected as active";
  switch (v.opPhase) {
    case "idle":
      return v.activeTurn === 0 ? "Idle session" : "Active turn running";
    case "prepared":
      return `Prepared (${v.controlMode})`;
    case "send_sending":
      return "Sending new turn";
    case "in_turn_sending":
      return "Sending in-turn steer";
    case "itr_interrupting":
      return v.providerTurn === 0 ? "Interrupting (turn already ended)" : "Interrupting active turn";
    case "itr_waiting_settle":
      return "Waiting for settlement";
    case "itr_settled":
      return "Settled, advancing continuation";
    case "itr_sending":
      return "Sending replacement turn";
    case "done":
      return v.activeTurn === 2 ? "Done (replacement active)" : "Done";
    default:
      return v.opPhase;
  }
};

export const group = (v) => {
  if (v.opPhase === "idle") return "ready";
  if (v.opPhase === "done") return "done";
  if (v.controlMode === "interrupt_then_replace") return "replacing";
  return "steering";
};

export const step = (action, from, to) => {
  switch (action) {
    case "ProviderTurnTerminates":
      return "active turn finishes on provider";
    case "PrepareSteer":
      return `select ${to.controlMode}`;
    case "BeginSendTurn":
      return "send new turn";
    case "SendTurnSucceeds":
      return "new turn starts";
    case "SendTurnFails":
      return "new turn fails";
    case "InTurnSteerPreconditionFails":
      return "precondition fails closed";
    case "BeginInTurnSteer":
      return "send same-turn steer";
    case "InTurnSteerAcknowledged":
      return "same-turn steer acknowledged";
    case "InTurnSteerMethodNotFoundFallback":
      return "method not found, fall back to replace";
    case "BeginInterruptThenReplace":
      return to.opPhase === "itr_settled" ? "already idle, skip interrupt" : "send interrupt";
    case "InterruptResponseReturns":
      return "interrupt RPC returns";
    case "InterruptFails":
      return "interrupt RPC fails";
    case "SettlementObserved":
      return "settlement observed";
    case "AdvanceContinuationAndSendReplace":
      return "advance continuation and send replacement";
    case "AdvanceContinuationFails":
      return to.opPhase === "done" ? "continuation advance fails, abort replace" : "continuation advance fails, still sends replace";
    case "ReplaceSendSucceeds":
      return "replacement turn starts";
    case "ReplaceSendFails":
      return "replacement turn fails";
    case "Done":
      return null;
    default:
      return action;
  }
};
