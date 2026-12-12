# Implicit invariant audit

## Scope

This audit inventories the core cross-module invariants that govern steering, continuation authority, launch continuity, and FGS state. A repository does not contain a finite list named "all implicit invariants". This document therefore separates proved properties, concrete counterexamples, test evidence, and unproved residue.

A verdict applies only to the stated scope.

- **VERIFIED** means an exhaustive finite proof, a bounded model proof, a schema-enforced check, or direct executable evidence passed.
- **NOT VERIFIED** means the audit found a concrete counterexample.
- **INCONCLUSIVE** means the current evidence neither proves nor refutes the invariant.

## Reproduce the executable evidence

Run the invariant audit harness:

```sh
python3 -I verification/invariant-audit/check.py
```

Current result:

```text
PASS: exhaustive finite proofs passed and recorded counterexamples still reproduce.
```

Run the Accepted Steering proof and its mutation checks:

```sh
python3 -I verification/accepted-steering/check.py --self-test
```

Current result:

```text
PASS: bounded model and real-code crash checks; both fence-after-send mutations were rejected.
```

Run the focused package tests:

```sh
go test ./internal/projectinterface ./internal/fgs ./internal/task ./internal/session ./internal/store ./internal/steering -count=1
```

Current result: all six packages pass.

## Verdict inventory

| # | Implicit invariant | Verdict | Evidence and scope |
|---:|---|---|---|
| 1 | The Harness sends each Accepted Steering request to the Runtime at most once across daemon crashes. | **VERIFIED** | Bounded TLC proof plus real-code crash-cut tests passed. The mutation proof fails when the fence moves after send. Scope is the bounded model: one owner, two requests, bounded crash points, one dispatcher, and durable SQLite transitions. It does not prove multi-daemon exclusion, provider retry behavior, liveness, or FIFO ordering. |
| 2 | Grant lifecycle authority follows one lattice. `revoked` denies all use. `finished` and `terminal` deny new writes but permit reads. `read_only` never writes. | **VERIFIED** | Exhaustive finite proof over both access modes and all eight lifecycle timestamp combinations passed in `TestInvariantAuditGrantAuthorityLatticeExhaustive`. Scope is the pure `Grant` authority functions, not every HTTP consumer. |
| 3 | A Task grant cannot spoof the Runtime Plugin bound to its Continuation. | **NOT VERIFIED** | Counterexample reproduced. `Issue` accepted `RuntimePluginID="pi"` for a continuation whose durable provider is `"codex"`. `internal/projectinterface/grant_queries.go` validates Task ID, profile, runner, and conditionally the configuration version, but it does not compare `runtime_provider`. Session grant validation does compare provider. |
| 4 | Continuation terminal state and grant write closure are atomic. | **NOT VERIFIED** | Counterexample reproduced. The continuation status update commits before `MarkContinuationTerminal` runs. After a simulated terminal-marker failure, the continuation is `"completed"` while its full-access grant is still `"open"` and still allows writes. The Session implementation has the same order. |
| 5 | All v2 write-capability consumers interpret `read_only` the same way. | **NOT VERIFIED** | Counterexample reproduced. The asset and Finding gates admit a read-only grant because they test only `grant.Status().IsWriteable()`. The traffic gate rejects the same grant because it tests `grant.AllowsWrite()`. ADR 0046 says read-only access never admits writes, while `TestReadOnlyBlackboardGrantCanReportAssetsWhileOpen` explicitly expects asset writes. This is both an implementation inconsistency and a specification ambiguity about whether asset, Finding, traffic, and execution writes count as Blackboard writes. |
| 6 | A Task launch pin is immutable. | **VERIFIED** | Direct SQL `UPDATE` and `DELETE` are rejected by schema triggers in `TestInvariantAuditTaskLaunchPinImmutability`. Scope is SQL write operations against the current schema. |
| 7 | A Session launch pin is immutable. | **NOT VERIFIED** | Counterexample reproduced. The schema trigger rejects updates to launch fields, but direct SQL `DELETE` removes the pin. The test logs the successful deletion. |
| 8 | `last_acknowledged_revision` never moves backwards. | **VERIFIED** | Direct SQL regression is rejected and forward movement succeeds in `TestInvariantAuditAcknowledgedRevisionMonotonicity`. Scope is SQL write operations against the current schema. |
| 9 | FGS Step transitions follow the closed finite transition relation, and terminal Steps never transition. | **VERIFIED** | Exhaustive finite proof over all 25 pairs of the five Step states passed in `TestInvariantAuditFGSStepTransitionExhaustive`. Scope is the pure transition predicate. It does not prove that every caller uses the predicate correctly. |
| 10 | An invalid FGS batch leaves no partial graph. | **VERIFIED** | Focused FGS tests pass, including invalid-batch rollback coverage. SQLite uses one immediate transaction for validation, node writes, history, revision, receipt, and blocker updates. This is strong test evidence, not an exhaustive proof over all possible batches. |
| 11 | Exact FGS replay returns the same receipt, and changed payload under the same identity is rejected. | **VERIFIED** | Focused FGS tests pass. Scope is the implemented canonical JSON hash and identity comparison. Cross-process behavior depends on SQLite serialization. |
| 12 | An FGS `action_required` result blocks later intents until resolution. | **VERIFIED** | Focused FGS tests pass, and `Apply` rejects later non-resolution work while a blocker is open. This is targeted evidence, not a model-checked proof of every scan and resolution interleaving. |
| 13 | FGS Goal, Step, and correction graphs stay acyclic. | **INCONCLUSIVE** | Creation-order validation and cycle checks make cycles difficult to construct, but the audit did not produce a machine-checked inductive proof or a counterexample. Arbitrary key and dependency combinations need a dedicated bounded model. |
| 14 | A done Goal cannot retain unfinished child Goals or Steps. | **VERIFIED** | `validateGraph` enforces the rule, and focused tests cover rejection. Read-set completeness is conditional on loading the full graph for Goal completion. This is targeted evidence, not a proof for every operation mixture. |
| 15 | Outbox intent publication is atomic and never replaces a published intent. | **VERIFIED** | The implementation uses a temporary file, synchronization, and hard-link publication without replacement. Receipt publication uses atomic rename. Focused FGS tests pass. Crash consistency depends on filesystem semantics and is outside the Go test proof. |
| 16 | Project and Session semantic state remain isolated. | **VERIFIED** | Owner contracts carry kind and ID. Focused project-sharing and Session-isolation tests pass. This is targeted evidence, not a proof over every future query. |
| 17 | Bearer credentials never appear in v2 query strings. | **VERIFIED** | Both Project and Session v2 authentication paths reject requests with a nonempty `token` query parameter before operator or grant resolution. This is direct code evidence. It does not cover non-v2 endpoints, where operator query authentication is intentionally supported. |
| 18 | The grant store never persists plaintext bearer tokens. | **VERIFIED** | The schema stores `token_hash`, and resolution compares hashes. ADR 0046 records this design. This is construction evidence from the current schema and issue path, not a proof that plaintext never appears in logs, environment dumps, or runtime configuration files. |
| 19 | Only one active provider-control operation mutates one owner at a time. | **INCONCLUSIVE** | The daemon uses in-memory owner-keyed locks and active-operation maps. This supports the invariant in one daemon process. It does not prove exclusion across multiple daemon processes or after lock-map misuse. |
| 20 | A Continuation has at most one active runtime generation. | **VERIFIED** | Continuation launch checks the latest continuation inside the launch transaction and rejects a non-terminal latest row. Focused task and session tests pass. Multi-process exclusion relies on SQLite immediate transactions. This is strong evidence, not a distributed-systems proof. |
| 21 | Launch, continuation pin, and grant authority commit atomically. | **VERIFIED** | `IssueInTx` is inside the launch database transaction. Focused continuity tests pass. Scope is database state only. The Working Snapshot file is outside that transaction. |
| 22 | The Working Snapshot file and database launch state are crash-atomic. | **INCONCLUSIVE** | The launch publishes the file before database commit and restores it on handled errors. A power loss after publication and before commit can leave an uncommitted file. The current evidence does not show that this orphan grants authority or affects the next launch, so the audit neither treats it as a proven exploit nor accepts the invariant. |
| 23 | Runtime Configuration Snapshots are immutable. | **VERIFIED** | Runtime configuration rows are insert-only in production launch paths, and continuations pin version IDs. This is construction evidence. The schema does not itself reject updates. |
| 24 | Terminal continuations cannot restart as the same continuation. | **VERIFIED** | Status update compares the prior status and rejects updates from terminal states. Focused task and Session race tests pass. This does not prevent creating a replacement continuation, which is intended behavior. |
| 25 | Secrets never persist in Runtime Configuration Snapshots, events, or Blackboard state. | **INCONCLUSIVE** | Redaction tests exist in several paths, but the universal negative covers arbitrary provider config, runtime output, attachments, and future fields. No finite proof was produced. |
| 26 | Challenge workflow external operations happen at most once. | **INCONCLUSIVE** | The audit did not build a model of platform registration, submission, cancellation, or retry behavior. No counterexample was confirmed. |

## Principal counterexamples in code terms

### Runtime Plugin spoof

1. Create a Task continuation with `runtime_provider="codex"`.
2. Issue a Task grant with `RuntimePluginID="pi"` and otherwise matching owner, profile, runner, and configuration values.
3. `GrantStore.Issue` accepts the grant.

The durable grant now claims plugin `pi` for a continuation pinned to `codex`.

### Terminal grant remains writable

1. Issue a full-access grant for a continuation.
2. Update the continuation to `completed`.
3. Fail or crash after the continuation status commit and before `MarkContinuationTerminal` commits.
4. Read the grant.

The continuation is terminal, but the grant is open and writable.

### Session launch pin deletion

1. Insert a Session launch pin.
2. Execute `DELETE FROM blackboard_v2_session_continuation_pins WHERE continuation_id='cont'`.
3. SQLite accepts the deletion.

The launch-field update trigger does not prevent deletion.

### Read-only write-gate mismatch

1. Construct one principal whose grant has `Access=read_only` and open lifecycle state.
2. Pass it to the asset write gate. The gate admits it.
3. Pass it to the Finding write gate. The gate admits it.
4. Pass it to the traffic write gate. The gate rejects it.

The same credential therefore has different write authority on adjacent v2 APIs.

## Unverified residue

The largest unproved risks are concurrency and universal negatives. They need explicit models or narrower properties before they can be proved.

- Multi-process daemon behavior. Most control exclusion uses process-local locks.
- FGS graph acyclicity and blocker ordering under arbitrary operation sequences.
- Filesystem crash atomicity that spans the Working Snapshot file and SQLite commit.
- Secret redaction across every runtime output, event, attachment, snapshot, and log path.
- External Challenge Workflow operations across network retries and process crashes.
- Liveness properties. The proofs here concern safety, not guaranteed progress.

## Interpretation

The audit did not verify the whole repository. It verified the high-risk invariants that are visible in ADRs, schemas, state machines, and cross-module control flow. Four concrete defects or contradictions are reproducible now: Runtime Plugin spoofing, non-atomic terminal grant closure, Session pin deletion, and inconsistent read-only write gates. The read-only gate mismatch also needs a product decision because existing tests intentionally expect different behavior on different v2 APIs.
