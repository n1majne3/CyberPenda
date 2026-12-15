# Resolve Project Credential Bindings at Task launch

## Status

Accepted.

## Context

SQLite already stores global and project bindings in the same table. A Project could override a Runtime Profile's explicit Credential Reference through the API, but a binding had to be global to reach a Runtime without a Profile reference. This forced a choice between editing each Profile and making an environment variable available beyond the Project that needed it.

## Decision

- For automatic injection, select bindings by Credential Reference before reading secret sources. A Task inherits global bindings. A binding for its Project replaces the global row with the same reference, even if its Destination Environment Variable differs. A disabled row masks the global row. Deleting the project row restores inheritance. Non-Project Sessions use only the global layer.
- Take the Project ID from the server-side Task Owner for Runtime projection. Preflight uses the loaded Project for a new Task. Use the same effective environment resolver in Preflight and Config Projection. Read secret sources before a Store transaction and do not persist the materialized values in launch snapshots.
- Reject distinct effective references with the same Destination Environment Variable if the conflict includes a project binding. Report both references and the destination, not the values. Retain legacy behavior for destinations shared only by global bindings.
- Keep Model Provider key lookup and Pi/DSH provider projection unchanged (ADR 0026). Automatic project bindings cannot override Model Provider keys or the selected Runtime's native authentication variables. Explicit lookup is unchanged. The Project page shows these inherited bindings as read-only. Project PUT rejects writes to native authentication bindings by reference or destination, including attempts to mask an inherited binding.
- Keep the schema and source redaction. Only a project-scoped delete route can delete a project row, and it must match the row's Project ID.

## Consequences

Project operators manage inherited, project, and disabled bindings from Project Credentials. Changes are picked up on the next Config Projection; they do not change the environment of a live Runtime. A collision that involves a project binding blocks the affected Task but not unrelated Projects or Sessions.
