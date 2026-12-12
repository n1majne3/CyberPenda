# Use one versioned Blackboard v2 Project Interface

Blackboard v2 is a read-only historical interface plus operator-owned Evidence retention. FGS owns Project and Session semantic writes. This ADR replaces trusted Runtime writes through v2.

The legacy semantic write model is not callable. Retired interfaces include semantic change batches, Runtime Attempt results, Runtime Evidence retention, Attempt checkpoints, Continuation finish, legacy synchronization, the active assisted Blackboard conclusion owner projection, the `pentestctl blackboard` CLI, generated semantic Mode Skills and instructions, trusted tools `blackboard_change`, `blackboard_record_attempt_result`, `blackboard_retain_evidence`, `blackboard_checkpoint_attempt`, `blackboard_finish`, `blackboard_read`, `blackboard_history`, `/api/v2/projects/{project_id}/blackboard/changes`, `/api/v2/projects/{project_id}/continuation:finish`, and matching Session writes.

Surviving HTTP reads Snapshot, Health, detail, history, Pentest Report, and CTF Solution Report. Its only write is operator Evidence retention for a Disabled Task at `/api/v2/projects/{project_id}/tasks/{task_id}/blackboard/evidence:retain`. The server owns artifact storage, integrity metadata, idempotency, operator identity, and `evidence-retention-result/v2`. The first reservation binds actor and source Continuation; replacement cannot change Trusted Origin or expose replacement output through that key. No Runtime Attempt production relationship is required.

Historical rows, relationships, `blackboard_conclusion` Events, Semantic History, Launch Pins, Working Snapshots, and interface grants remain valid for continuity, recovery, read-only compatibility, reporting, and Evidence payload ownership. Pinned non-revoked terminal Grants remain readable.
