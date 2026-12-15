# Retire Legacy Blackboard v2 Without Backward Compatibility

## Status

Accepted — December 15, 2026

Amends ADR 0032 and ADR 0035 regarding legacy Blackboard v2 data retention and read compatibility.

## Context

ADR 0032 replaced Assisted Blackboard with Working Graph settlement while leaving historical tables inert. ADR 0035 adopted FGS (`Goal`, `Step`, `Fact`) as the Blackboard working model while explicitly deferring removal of legacy Blackboard v2 data, read APIs, and evidence retention until a separate decision authorized deletion.

By December 2026, all new Projects and Sessions use FGS (`blackboard_protocol = 'fgs'`), structured Findings live in `internal/finding` (`project_findings`), and Report Document generation lives in `internal/report` (ADR 0047). Maintaining the legacy Blackboard v2 packages, read-only HTTP routes, legacy Web views, and disabled-task `evidence:retain` endpoint kept ~10k lines of obsolete code and 18 unused SQLite tables in the repository.

The user explicitly authorized full removal with no backward compatibility for historical legacy Blackboard v2 data and direct removal of disabled-task `evidence:retain` without migrating it to Findings.

## Decision

1. **Decouple FGS and Continuation Interface auth**: FGS continuation launch, native-steer grant rebinding, startup file recovery, and `/api/v2/` Continuation Interface HTTP authentication run directly on `internal/projectinterface`, `task_continuations`, and `session_continuations` without `internal/blackboardv2`, `.pentest/blackboard.json`, or `blackboard_v2_*_continuation_pins`.
2. **Delete legacy Blackboard v2 code and routes**: Remove `internal/blackboardv2`, `internal/blackboardv2contract`, `internal/blackboardv2grammar`, `internal/blackboardv2input`, `internal/testsupport/blackboardfixture`, `internal/report/v2.go`, legacy daemon HTTP routes (including disabled-task `POST /api/v2/projects/{id}/tasks/{task_id}/blackboard/evidence:retain`), legacy Web views (`BlackboardExplorerPanel`, `BlackboardHealthPanel`, `BlackboardRecordPanel`, `EvidencePage`, `SolutionPage`, `web/src/lib/blackboardv2.ts`), and `scripts/generate-blackboard-v2-schema.py`.
3. **Drop legacy SQLite tables in schema v5 -> v6**: After the pending v4 -> v5 `project_findings` schema migration lands on `main`, an explicit v5 -> v6 migration will drop the 18 `blackboard_v2_*` tables and their indexes and triggers while retaining `blackboard_continuation_grants`, `session_continuation_interface_grants`, `blackboard_read_state`, and all FGS, Asset, Finding, Traffic, Orchestration, and Report tables.

## Consequences

- Historical `legacy` Blackboard v2 records are no longer readable through the daemon or Web UI.
- Disabled-task `POST /api/v2/projects/{id}/tasks/{task_id}/blackboard/evidence:retain` returns `404 Not Found`.
- `/projects/:projectId/evidence` routes directly to the FGS Blackboard view and `/projects/:projectId/solution` routes directly to the FGS Markdown report view.
- The codebase carries a single active Blackboard model (FGS) and a single Findings/Report pipeline.
