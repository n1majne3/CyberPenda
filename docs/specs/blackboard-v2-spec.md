# Blackboard v2 Specification

> Compatibility document. FGS owns Runtime writes. This document
> defines readable legacy v2 data, retired interfaces, and the one remaining
> operator-owned write.

- **Status:** accepted boundary
- **Runtime snapshot schema:** `runtime-blackboard/v2`
- **Evidence retention result schema:** `evidence-retention-result/v2`

## 1. Current boundary

FGS owns semantic writes through Goals, Steps, Facts, and Outbox ingestion.

Production v2 is read-only except for operator-owned Evidence retention. Read compatibility covers Snapshots, Semantic Health, detail, history, Reports, and rows.

Legacy semantic writes are not callable. Compatibility schemas and fixtures describe historical data only. Retired interfaces are:

- HTTP `POST /api/v2/projects/{project_id}/blackboard/changes`
- HTTP `POST /api/v2/projects/{project_id}/blackboard/evidence:retain`
- HTTP `POST /api/v2/projects/{project_id}/blackboard/attempts/{key}:checkpoint`
- HTTP `POST /api/v2/projects/{project_id}/continuation:finish`
- the matching legacy Session change, checkpoint, and finish routes
- the legacy `pentestctl blackboard` CLI and generated semantic Mode Skills/instructions
- trusted Runtime tools `blackboard_change`, `blackboard_record_attempt_result`, `blackboard_retain_evidence`, `blackboard_checkpoint_attempt`, and `blackboard_finish`
- trusted Runtime read tools `blackboard_read` and `blackboard_history`
- legacy semantic synchronization, mutable Working Snapshot advancement, and the active assisted Blackboard conclusion owner projection

## 2. Retained operator-owned Evidence retention

A Disabled Task can contribute selected output without Runtime Blackboard authority. An authenticated operator calls:

`POST /api/v2/projects/{project_id}/tasks/{task_id}/blackboard/evidence:retain`

The request uses `Idempotency-Key` and the closed `retainEvidenceRequest` input. The server validates ownership, durably binds actor and first source Continuation, copies the Workdir file into managed artifact storage, derives integrity metadata, writes one Evidence Artifact, and records the operator origin.

The result is `evidence-retention-result/v2` with Project revision, Evidence key, and Evidence version. Exact replay returns the stored result. This write uses no Runtime Attempt, semantic change batch, produced relationship, checkpoint, or Working Snapshot advancement.

## 3. Retained read-only data model

Historical records keep their types: Entity, Exploration Objective, Attempt, Project Fact, Finding, Solution, and Evidence Artifact. Typed relationships, superseded data, merged data, and Key Redirects remain readable.

Snapshot, Health, detail, and Report reads use revision ETags. History is always non-conditional `200` with `Cache-Control: no-store`; no page-specific validator, `If-None-Match`, or `304` is defined.

Readers interpret those rows. Tests seed historical rows directly without restoring production writes.

## 4. Continuity and recovery

Launch Pins, initial Working Snapshots, Continuation Interface Grants, and native-session recovery metadata remain active for launch identity, authorization, and recovery. They do not revive semantic writes. A pinned non-revoked Grant remains readable after its Continuation becomes terminal. Revoked Grants and unpinned Continuations cannot read through the interface.

Working Snapshots are historical launch inputs. Runtime writes do not mutate them. Resume uses current FGS state, not legacy reconciliation markers or interrupted Attempt checkpoints.

## 5. Schema compatibility

`blackboard-v2.schema.json` is the generated contract for the surviving interface and historical fixtures. OpenAPI is authoritative for callable routes: read-only routes plus Disabled Task operator Evidence retention.
