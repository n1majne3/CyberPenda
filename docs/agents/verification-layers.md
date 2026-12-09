# Verification layers

Use the strongest layer that can decide the question. When a tool can decide a rule, put the rule in that tool. Use prose and review only for judgment that no tool can decide.

A partial adoption must use an exact ratchet: name every exception, never add a new exception, and remove the baseline when the debt is gone.

## Layer contract

| Layer | Use for | CyberPenda controls | Remaining gaps |
| --- | --- | --- | --- |
| Codebase shape | Make illegal states unrepresentable. Use deep modules, clear ownership, small public APIs, syntax-tree codemods, and dead-code deletion. | Go and TypeScript types, ADRs, file-size hook, comment and agent-text ratchets, Go import-boundary contract | No dead-code or unused-export gate. `cmd/pentest-provider-bridge/main.go` has one ratcheted import of Runtime internals. |
| Static analysis | Decide rules before runtime evidence exists. | `go vet`, `gofmt`, TypeScript, ESLint, architecture-model contracts | No staticcheck-style unused/dead-code analysis. |
| Testing | Check behavior on examples and generated inputs. Prefer integration and end-to-end tests. | Go integration tests, race/shuffle lifecycle contracts, Vitest, Playwright, container smokes, workflow contracts, property-based credential-codec coverage | Property-based and fuzz coverage is small. Mutation testing is limited to the Accepted Steering sensitivity check. |
| Formal methods | Prove crash, ordering, or distributed-state properties across a state space. | TLA+/TLC Accepted Steering model, real crash-cut tests, model and code mutation sensitivity | Only one protocol is modeled. The code-to-model sync review remains manual. |
| Runtime evidence | Check what real execution does. | Durable events and Receipts, redactors, Preflight, transcripts, sandbox and Hosted smokes | Metrics and tracing are not unified across daemon, Runtime, and Hosted execution. Canary deployment is not applicable to the single-operator local daemon. |
| Feedback loop | Make the layers fast, reproducible, and hard to bypass. | Parallel CI lanes, docs-only contracts, Windows coverage, image builds, aggregate `ci-result` gate | Keep lanes parallel; do not make the critical path slower without a stronger failure signal. |
| Agent judgment | Decide only what tools cannot decide. | `AGENTS.md`, repository skills, ADR review | Must not substitute for a decidable tool rule. |

## Change rules

- Prefer a type, module, or API change over a test that only detects the same mistake later.
- Prefer a static or contract check over reviewer memory.
- Prefer one integration or end-to-end test over several isolated tests that mock the boundary under test.
- Add a property-based test when a pure function has an invariant over a large input space.
- Add or extend a formal model only with a real-code check and a mutation that proves the check can fail.
- Do not add a feature flag or compatibility path when deleting the old path is safe.
