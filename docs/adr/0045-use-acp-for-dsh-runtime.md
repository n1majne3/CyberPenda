# Use ACP for the DSH Runtime

## Status

Accepted

## Context

CyberPenda integrates DeepSeek Harness (DSH) `@deepseek-ai/dsh`. Compatibility analysis used 0.2.3-alpha.4; Runtime images resolve npm `latest` at build time.

DSH headless mode is a one-shot task runner. It can stream machine-readable output and resume a native session in a later process, but it does not expose live permission responses, follow-up turns in the same process, or semantic interrupt-then-replace control. DSH ACP mode exposes a persistent JSON-RPC Session with `session/new`, `session/resume`, `session/prompt`, cancellation, permission responses, close, model selection, and reasoning-effort selection. ACP rejects a concurrent prompt while one prompt is in flight.

## Decision

CyberPenda uses a narrow ProviderSession bridge over DSH ACP as the DSH Runtime control plane. CyberPenda does not implement a custom DSH driver because the observed ACP protocol supplies the required Runtime semantics. The observed ACP command accepts no positional or option arguments beyond help, so persistent launch rejects Runtime custom CLI arguments explicitly; advanced customization belongs in Custom Configuration.

The bridge owns ACP process setup and the `initialize`, `session/new`, and `session/resume` exchange. CyberPenda owns opaque turn correlation because ACP does not expose a provider-native turn id. ACP `session/prompt` completes only at turn end, so the bridge returns turn-start metadata after the prompt write and emits the terminal result when the ACP response arrives.

`session/resume` returned an empty success object for the observed revision. The durable identity is therefore the validated native Session id that CyberPenda supplied.

ACP updates are committed semantic updates, not token deltas. Runtime Output normalization treats agent text and reasoning chunks as completed items.

Runtime Turn Selection uses ACP config options before `session/prompt`. The model option value is DSH's opaque JSON tuple of provider id and model id. When an endpoint-specific custom patch declares reasoning levels, an explicit Runtime Turn Selection sends CyberPenda's vocabulary unchanged because the declared levels use the same names. An unspecified DSH selection stays absent; the generic high default applies only to Runtimes with a provider-independent reasoning default. An empty DSH continuation selection, when the request key is present, is the provider-default selection; it clears a previous explicit effort instead of inheriting it. An omitted key remains a no-change selection.

DSH native Session discovery scans the DSH project-key directories for the owner workdir. Sandbox sessions use the container-visible `/task/workdir` key even though recovery reads artifacts through the host task mount. ACP resume needs only the durable Session id; the artifact path is operator metadata.

Config Projection writes one DSH patch document. A DSH patch entry replaces the whole `config` object of its target row. Generated entries therefore stay before custom entries, so the advanced Runtime overlay can adapt vendor-specific provider rows. `!!js` expressions are rejected because CyberPenda cannot preserve their executable semantics through the Go YAML boundary. `apiKeyEnv` remains the credential reference; credential values are projected only through the existing environment boundary.

MCP configuration is a separate ACP document. MCP stdio environment values and HTTP header values never enter the process environment. Provider event and diagnostic redaction reads exact values for secret-shaped environment or header names at the projection boundary and applies the existing redactor length guard.

When DSH rejects a model or reasoning effort, `runtime.providerSessionAdapter.emitFailure` identifies the rejected field in a local message. The raw RPC error stays inside the bridge to protect provider data.

## Consequences

- DSH can truthfully declare persistent Session, follow-up turn, interruption, interrupt-then-replace, permission response, and native resume capabilities.
- DSH declares in-turn steering false because ACP rejects a concurrent prompt.
- The bridge is a semantic translation boundary, not a transparent raw stream. Provider diagnostics are copied through redaction.
- Runtime images float to `latest`; image builds must re-verify DSH ACP compatibility.
- The advanced Runtime overlay cannot use DSH `!!js` patch expressions. Configuration that needs environment data must use CyberPenda fields and credential references.

- Generated pi-ai model entries do not declare `reasoningEfforts` because CyberPenda has no vendor-verified per-model reasoning capability data. DSH treats hand-declared models without that metadata as non-reasoning and rejects unsupported effort selection instead of silently falling back. DSH therefore has no implicit reasoning-effort request; operators can declare accurate endpoint-specific levels in custom configuration and then select a level explicitly.
- Profile Config Import treats the generated patch prefix as projection-owned. It stores only entries after that prefix as the Custom Config File. This preserves DSH patch ordering: operators customize behavior by appending later overriding entries rather than editing generated entries in place.
- The bridge receives only the names of projected credential environment variables through non-secret metadata. It uses those names to collect exact values already present in the process environment for diagnostic redaction. The metadata never carries credential values in argv, configuration, snapshots, events, or transcripts.
- Config Projection rejects exact materialized credential values copied into Custom Configuration. Credential references must stay references.
- The observed ACP child sometimes exits nonzero after abrupt standard-input EOF. The bridge treats child exit after owner-initiated input close as completed shutdown, while a child exit before input close remains a transport failure.
- `@deepseek-ai/dsh-subprocess` scrubs inherited variables matching `/KEY|PASSWORD|SECRET|TOKEN/i` from bash subprocesses, removing `PENTEST_INTERFACE_TOKEN`. CyberPenda also projects the Continuation grant as `PENTEST_INTERFACE_AUTH` for DSH, the DSH bridge forwards it when absent, and `pentestctl` falls back to it under the same redaction and Omitted Blackboard rules.
