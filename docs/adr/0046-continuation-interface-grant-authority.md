# Continuation Interface Grant authority

## Status

Accepted

## Context

The Runtime needs semantic Blackboard capabilities without receiving trusted server identity or storing semantic Blackboard data in the Runtime. A bearer token alone cannot carry trusted provenance, because transport adapters and Runtime requests are not trusted authorities.

## Decision

`internal/projectinterface` owns the trusted Runtime and operator boundary to Blackboard v2. The project-interface protocol version is independent of the Blackboard v2 semantic schema version.

A Continuation Interface Grant binds server-side trusted execution context to one Continuation. The daemon assembles Project, Task, Session, Continuation, Runtime Configuration, Runtime Profile, Runtime Plugin, and Runner identity during Continuation pinning. A Runtime request never supplies those fields. Session authority never fabricates Project or Task identity. Actor identity is server-derived as `runtime:<runtime_plugin_id>:<continuation_id>` and is never accepted from a Runtime request.

`GrantStore` is the only authority that resolves a bearer token into trusted execution context. Transport adapters never inspect or fabricate Runtime provenance. Grant issue validates the bound durable Task or Session and Continuation rows before persistence. `IssueInTx` keeps launch, Continuation pinning, and grant authority in one atomic transaction.

Grant timestamps are server-generated. Callers cannot supply `issued_at`, `finished_at`, `revoked_at`, or `terminal_at`.

The plaintext bearer token is returned exactly once at issue and is projected only to the task-local Runtime environment and trusted MCP configuration. The store persists only the lowercase hex SHA-256 token hash. Production tokens are 32 crypto-random bytes encoded as unpadded base64url, so the token needs no transport escaping.

Grant access is the maximum Blackboard authority carried by the grant; lifecycle state can reduce that authority. Grant lifecycle closes writes before it closes reads. `open` admits new mutations. `finished` and `terminal` reject new writes but keep reads and exact idempotent replay available. `revoked` rejects every use. Read-only access never admits writes or write replay.

## Consequences

- Runtime provenance cannot be copied or invented by a transport adapter.
- Token disclosure after the issue response does not expose plaintext through the grant store.
- Finishing or terminating a Continuation does not make retained semantic history unreadable, while revocation remains the hard denial boundary.
- Launch cannot persist a pinned Continuation without its matching grant authority.
