import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { createRequire } from "node:module";
import { join } from "node:path";
import { runInNewContext } from "node:vm";

const ts = createRequire(new URL("../../web/package.json", import.meta.url))("typescript");
const [t3, orca, paseo] = process.argv.slice(2);
if (!paseo) throw new Error("Supply T3 Code, Orca and Paseo checkout directories in that order.");

function load(file, modules = {}) {
  const source = readFileSync(file, "utf8");
  const result = ts.transpileModule(source, {
    compilerOptions: { module: ts.ModuleKind.CommonJS, target: ts.ScriptTarget.ES2023 },
  });
  const exports = {};
  runInNewContext(result.outputText, {
    exports, structuredClone,
    require(name) {
      if (!Object.hasOwn(modules, name)) throw new Error(`Unexpected dependency ${name} in ${file}`);
      return modules[name];
    },
  }, { filename: file, timeout: 1000 });
  return exports;
}

const orchestration = join(t3, "apps/server/src/orchestration-v2");
const order = load(join(orchestration, "QueuedRunOrder.ts"), {
  "effect/DateTime": { toEpochMillis: (ms) => ms },
});
const ids = ["A", "B", "C"];
const runs = ids.map((id, ordinal) => ({ userMessageId: id, ordinal, status: "queued", requestedAt: ordinal }));
const queueOrder = () => order.queuedRunsInDeliveryOrder({ runs, messages: ids.map((id) => ({ id })) })
  .map((run) => run.userMessageId).join("");
assert.equal(queueOrder(), "ABC");
runs[1].status = "running";
assert.equal(queueOrder(), "AC");
const receipts = load(join(orchestration, "Adapters/CodexSteerReceipts.ts"), {
  "@t3tools/contracts": { ProviderDriverKind: { make: String } },
});
const live = { pendingSteers: new Map([["B", { status: "pending" }]]), input: { message: {} }, subagent: null };
assert.equal(receipts.recordCodexSteers(live, null).length, 0);
assert.equal(receipts.recordCodexSteers(live, "B")[0].status, "completed");
assert.equal(receipts.recordCodexSteers(live, "B").length, 0);
console.log("T3 Code   ABC -> AC when B runs, matching Codex receipt consumed once");

const chat = join(orca, "src/main/native-chat");
const rows = load(join(chat, "agent-session-journal/queued-messages/queued-message-table.ts"));
const states = ["waiting", "returned", "dispatched", "withdrawn"];
assert.deepEqual(states.filter((state) => rows.isUnsettledQueuedMessage({ state })), ["waiting", "returned"]);
const gate = load(join(chat, "agent-session-wire/delivery/structured-agent-session-queued-gate.ts"), {
  "./structured-agent-session-input-readiness": {},
  "../options/structured-agent-session-message-options": {},
  "../../../../shared/agent-session/lifecycle/provider-switch/agent-session-provider-switch": {},
  "../operations/structured-agent-session-send-preparation": { structuredAgentSessionSendBlock: () => null },
});
const hold = (working, prompt) => gate.structuredQueueHold({
  record: {}, work: { working: () => working, hasActionablePrompt: () => prompt },
});
assert.equal(hold(true, true), "prompt");
assert.equal(hold(true, false), "working");
assert.equal(hold(false, false), null);
console.log("Orca      prompt > working > idle, only waiting and returned cards are unsettled");

const agent = join(paseo, "packages/server/src/server/agent/agent-messages");
const depth = readFileSync(join(agent, "store.ts"), "utf8").match(/MAX_AGENT_QUEUE_DEPTH = (\d+)/);
assert.ok(depth);
const queue = load(join(agent, "internal/queue-state.ts"), { "../store.js": { MAX_AGENT_QUEUE_DEPTH: Number(depth[1]) } });
let state = queue.createEmptyRecipientQueueState();
for (const id of ids) {
  state = queue.enqueueIntoQueue(state, {
    id, text: id, recipientId: "thread", attachments: [], held: true, urgency: "normal", enqueuedAt: "2026-12-14T00:00:00Z",
  }).nextState;
}
const promoted = queue.promoteInQueue(state, "B", "steer");
assert.equal(promoted.result.promoted.map((item) => item.id).join(""), "AB");
const dispatch = queue.markDispatchingInQueue(promoted.nextState, ["A"], "2026-12-14T00:00:01Z");
assert.equal(queue.withdrawFromQueue(dispatch.nextState, "A").result.status, "already_dispatching");
assert.equal(queue.withdrawFromQueue(dispatch.nextState, "C").result.status, "withdrawn");
console.log("Paseo     promoting B releases AB, withdrawing dispatching A refused, C withdrawn");
