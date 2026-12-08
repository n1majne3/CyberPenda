# Record decisions from code comments

Status: Accepted

## Context

Code comments recorded decisions without review. They became stale and preserved shortcuts. The `/delete-comment` process (`.claude/skills/delete-comment/SKILL.md`) removes comments. This ADR keeps their decisions. A lint ratchet rejects new comments.

## Decisions

### LLM output is not redacted (#288)

- The Redactor masks secrets only on non-content surfaces: launch and lifecycle diagnostics, configuration previews, error text, and daemon logs.
- LLM output is persisted byte-for-byte. This includes assistant messages, reasoning, tool-call content, runtime stdout and stderr, Pi session tail lines, subagent transcript lines, and provider-session notifications.
- The Redactor always applies the shape-based patterns. When it gets known secret values (resolved runtime env values, the operator token), it also masks them by exact match. It ignores values shorter than `minRedactableSecretLen`, so that ordinary text is not changed.
- `persistProviderSessionEvent` is the only entry point for unsolicited provider notifications. It copies a fixed correlation allowlist and requires an active Continuation at receipt time. Raw protocol payload is never persisted.
- Raw reasoning content is durable transcript content. It is preferred over a provider summary, because a third-party summary is not the real reasoning. The summary is the fallback.

### Local security boundaries

- The daemon refuses any request with a non-loopback `Origin` before routing. This stops DNS-rebinding attacks against the loopback daemon (#158).
- Only the SPA fallback is public. Registered service routes require authentication.
- The database file and its WAL and SHM sidecars have mode `0600`, because the database holds literal credential secrets (#160).
- Attachment upload limits bound memory and the operator data that the daemon writes into a task workdir. Multipart parsing spills files to temporary storage.
- Semantic-debt accounting trusts a Blackboard v2 operation only by its exact registered `mcp__pentest__<operation>` identity, never by a display name (#192).

### Windows file-system constraints

- Windows cannot fsync a directory handle (golang/go#47366). After a rename, the directory sync is a Linux and macOS ordering guarantee only.
- On Windows, the exclusive byte-range lock follows the file across a rename. The Evidence publisher writes through the locked handle on all platforms, and releases the lock before it opens a verification handle. The database publisher claim guards the rest of the checkpoint.
- A read that a Windows lock blocks is a temporary state, not an integrity failure. Linux `flock` does not block the I/O of other handles.
- A stale temp file from an interrupted publisher can be read-only (`0400`). The publisher clears that mode before it opens the file.
- Pi session tail state keeps the on-disk path, because a Windows file identity is not a path that you can open. Tails drain in identity-key order, so emission is deterministic.

### Historical data stays readable

- Historical Graph v1 decoding stays in the offline migration package. The daemon, runtime, transport, and CLI paths are v2-only (#126, #127).
- A Runtime Configuration Snapshot keeps its captured Skill IDs. Preflight and Config Projection skip captured IDs that no longer resolve, such as retired Built-in Skills, and Preflight shows the skip in the check detail.
- A Task whose Runtime Profile was deleted stays readable. The captured Task Runtime Configuration is self-contained (#205).
- Task Delete keeps the durable row for Blackboard provenance and historical joins. It advances `updated_at`, so the navigation revision changes.
- The daemon does not inject a built-in Blackboard MCP server. Every configured MCP entry is user-owned configuration.
- A Disabled Blackboard Mode launch has no Mode Skill. It gets only the state-file reminder (#248).

### Model selection fails closed

- A strict Runtime Profile protocol pin never falls back to a different protocol. Resolution and Preflight fail when the provider has no compatible endpoint.
- Pi native cross-provider selection uses only the projected provider set (ADR 0015). A Task without `projected_model_provider_ids` fails closed in the daemon and in the Task Conversation UI.
- `@tintinweb/pi-subagents` matches bare model names loosely (case and `.`/`-` are equal). Only exact `providerID/modelID` selectors from the projected registry select the intended model.

### Steering and turns

- Accepted Steering commits the operator message and the dispatch record atomically before the 202 response (#194, #200). The owner-neutral FIFO queue dispatches it. The Conversation Event is a projection, not the dispatch source of truth.
- Provider control requires an active Runtime Continuation. Without one, fail closed before provider I/O; owner-level Events are no substitutes (#348).
- After a steer replaces the session, an in-flight assisted-conclusion obligation gets a new Conclusion Dispatch for the replacement Continuation. Historical dispatch identity is not changed (ADR 0021).
- A same-turn steer is Harness control. Its fallback starts a replacement Turn, which is Work (ADR 0018). The successful fallback replaces the cached method-unavailable outcome, so a retry of the same request stays idempotent.
- A same-turn steer does not take ownership of the Turn identity. The Turn stays fenced on the prompt request id that started it.
- Pi RPC reports `willRetry` on `agent_end`; `agent_settled` reports only `aborted`. The Pi adapter retains the outcome across these notifications, so settlement after failed retries cannot imply success.
- Adapters wait on `FirstSignal` of bridge `Closed` and `Terminated`; explicit cleanup and unexpected exit both end the Task-scoped run.

### Navigation and history bounds (ADR 0024)

- The Sidebar navigation inlines at most `workspaceNavigationTaskLimit` ordinary Tasks for each Project. Busy-runtime Tasks and the selected Task are added on top of this limit (#201).
- The navigation revision folds the Project and Task `updated_at` maxima (soft-deleted rows included), the busy Task set, and the selected Task. An unchanged refresh returns `changed=false` without the projection.
- Runtime Owner history reads return the newest window first. Older content pages back with a `before` cursor. One oversized item becomes a bounded preview with a detail reference (#202).

### Provider bridge

- `pentest-provider-bridge` keeps stderr for diagnostics. Diagnostics never enter the protocol stream.
- `piWire` translates the CyberPenda JSON-RPC envelope to the Pi `{type,id,...}` RPC protocol. A Pi permission or UI response is a separate frame without its own response; the translator acknowledges the outer request after it writes the frame.
- The Pi RPC stream has no child-agent content. The bridge tails the pi-subagents transcript files and forwards each line as `pi/subagent_output`. It watches every candidate temp directory because Node and Go use different environment variables.
- At start, the bridge primes each existing transcript to its end because an earlier bridge lifetime forwarded it. When the provider exits, one final pass drains remaining lines. A session id is never a glob pattern.
- A line longer than `maxSubagentOutputLineBytes` is dropped because the daemon bridge scanner (4 MiB) cannot read it and one large frame stops the provider session. `maxSubagentOutputReadBytes` bounds one pass.
- A provider exit closes daemon stdin forwarding, so the daemon does not wait forever.

### Daemon startup

- `pentestd` seeds the Redactor with the operator token, because the token has no recognizable shape. Bridge and container diagnostics go through the Redactor.
- An explicit `-container-cli` or `PENTEST_CONTAINER_CLI` always wins. `auto` tries `docker`, then `podman`, then falls back to `docker`, so a missing engine shows its error at the first Sandbox use.
- `pentest-tsecbench-client` exits after one bounded platform operation. Its exit never controls the Hosted Controller or the daemon lifecycle.

### Sandbox and Hosted Images

- A concurrent Docker removal does not confirm that the container is gone. `removeDockerContainer` waits for successful removal or a missing-container result, within its own timeout.
- `DockerCLISandboxBridgeDocker.Remove` does not inherit caller cancellation. Setup rollback must remove its container even after the launch request expires; the removal helper bounds that work.
- Kali `nmap` has file capabilities (`cap_net_admin`) outside the Docker default bounding set, so `execve` fails with `EPERM` (#286). The build guard runs the real binary, so a bad future package fails the build, not a task.
- Kali `qemu-user` 11 ships `qemu-<arch>`. The image provides both `qemu-<arch>` and `qemu-<arch>-static`, and the build fails when a pinned emulator is missing.
- `pwntools` and `frida-tools` install with pip because Kali has no package. `cmake` is in the apt layer for the `unicorn` source build. `--ignore-installed` stops pip from removing the apt-owned `python3-websockets`, which has no RECORD file.
- The Sandbox image and the TSecBench Hosted Image share one offline knowledge installer (ADR 0037).
- The Hosted Image enables only the async-capable `@tintinweb/pi-subagents` extension. The unscoped `pi-subagents` package registers a conflicting Agent tool.
- The Dockerfile always injects a fresh web build. It does not use a `dist` from git.
- Repository scans read only git-tracked files, because `runs/` holds local challenge state.

### CI workflow

- `main` uses one concurrency group for each commit and does not cancel runs, so every `main` commit is validated. Pull requests cancel superseded runs.
- `ci-result` is the only branch-protection gate. Every CI job feeds it.
- Every daemon test lands in exactly one CI shard.

### verify-go-moves

`scripts/verify-go-moves.go` proves that package directories hold the same Go declarations as at a base commit. Declarations can move between files of a package. It ignores imports per file, file names, positions, comments, and formatting. Additions, removals, content changes, build tag and directive changes, package name changes, changed grouping, and relocated `init` functions or side-effectful package variables are failures. Use it with package tests:

```sh
go run ./scripts/verify-go-moves.go -base <commit> ./internal/<package>
go run ./scripts/verify-go-moves.go --self-test
```

Exit code 0 is pass, 1 is a verification failure, and 2 is a git, read, or parse error.

### Web regression fixtures

- Web test modules group one behavior and share setup through named support modules. Route controls stay in a component-only module so Fast Refresh does not mix components and setup functions.
- `mockApi` matches routes in insertion order. Put a detail or query route before its broader list route, or the list response can hide the requested detail.
- jsdom does not measure layout. `mockConversationViewport` supplies geometry for history and auto-follow tests. Browser tests separately check measured layout and reading position.
- History replacement tests hold the next owner's response until the old rows are gone. Fake timers remain inside the polling tests; unrelated tests use real timers.
- The Runtime Profile save-feedback test holds its response until the Saving state is asserted. It does not depend on a short response timer.
- Provider endpoint composition keeps destination environment references with its credential binding. Provider-native config import follows ADR 0028; projected Pi selection follows ADR 0015. These are not visual layout changes.

### Browser API client

- A denied mutation is never recorded for retry, so it is never replayed after the operator signs in again.
- `submitOperatorToken` validates the token with the daemon before writing `sessionStorage`. A rejected token never reaches storage.
- When `sessionStorage` is disabled, the daemon cookie still carries the browser session. Sign-out still expires the cookie and then refreshes the browser session; the credential prompt appears only when that refresh fails.
- On 401 or 403 without an explicit `Authorization` header, the client asks the daemon to establish the browser session. It never replaces credentials supplied by the caller. Only GET requests may retry after a repaired cookie. A failed authorization clears any stale stored token and records a GET path for one non-mutating retry.
- Multipart POST leaves `Content-Type` unset so the browser sets the boundary. `extractErrorMessage` accepts both `{error: string}` and Blackboard v2 structured `{error:{code,message,path}}` bodies.

### Runtime Owner history and conversation follow

- Each history load carries a monotonic generation and the request owner id. A response merges only when both still match; a route change replaces owner-local state before any merge can run. Merge reads the latest history at commit time so a concurrent backward page is preserved.
- Live-tail deltas never force scroll for an operator reading older history. At the Timeline tail, chronological sort shifts `scrollTop` by the appended estimate after `flushSync`; newest-first needs no shift. Away from the tail, unseen counts accumulate. Returning to the tail clears the unseen count.
- Backward Transcript pages rely on the virtual window to compensate `scrollTop`. Backward Timeline pages shift only in chronological sort.
- Programmatic auto-follow is distinct from operator scrolling. An upward wheel or pointer input ends follow immediately, even inside the near-bottom threshold, so a live Transcript delta cannot repin. Enabling follow settles again after the end-anchored virtual window grows.
- The conversation virtual window measures the row wrapper so rendered rows cover the viewport. It slices display rows whose keys match the DOM one-to-one (#202, ADR 0024).

### Workspace Sidebar navigation client

- An unchanged navigation refresh (`changed=false`) keeps the cached projection; the daemon did not reserialize it (#201).
- A stale or deleted Session route still shows the remaining recent Sessions.
- The current Project renders inlined Tasks from the navigation projection. Other Projects load their full Task list only when the operator expands them, so the Sidebar never requests every Project on mount or refresh. Collapsing keeps the cached list.
- The first navigation and Sessions loads run even when the tab is already hidden. Later refreshes use one gated poll that suspends while the tab is hidden and backs off from 2s to 30s when no owner has a live busy runtime.
- Changing the selected Task (or leaving a Task route) refetches navigation once with the new selection context (#201).
- The search box filters Sessions and Projects by name before recent/current trimming, so a match is never cut by the cap.

### Task and history type fields

- `runtime_activity` is current process or session health, not durable Task status. Idle-capable UI requires live and idle together.
- Fixed-at-launch Pi projected Model Provider IDs follow ADR 0015; missing or empty sets fail closed for native cross-provider selection on restart.
- Independently paged child history uses a stable position. Oversized transcript or timeline rows are bounded previews with an owner-authorized detail reference. Clients poll with `?after=` from the maximum Seq and page older rows with `?before=` (ADR 0024, #202). Several timeline items may share one source Event Seq.

### Model Providers page client

- Deep-link `?selected=<id>` preselects a provider only when nothing is selected yet and the id matches a loaded provider.
- Capability-cache status is advisory; the form still works without it.
- Candidate model lists are derived inline. Manual `useMemo` over a later-mutated selected provider would be skipped by the React Compiler.
- Deleting a provider that runtime profiles still reference offers an explicit detach delete with the profile names.
- Credential bindings set `destination_env` to the generated env var name so the binding projects under the provider key the runtime expects.

### Owner event merge helpers

- `mergeTranscriptEntries` appends new rows and updates growing stable rows in place. A cumulative reasoning batch or completed provider item replaces the same stable row without changing its visible list position.
- A rebuilt window slice aggregates only its own event range; the client keeps already-loaded items and unions a rebuilt subagent block by item id ordered by item Seq (ADR 0036).
- Backward Timeline pages prepend by Seq with a filter against stale overlap. Backward Transcript pages prepend by stable id because several rows can share one Seq; the server keeps same-Seq groups atomic at the page boundary (ADR 0024).
- Child visual spawn anchors stay separate from source or update sequences.

### Runtime Owner workspace browser fixtures

- Collapsed single-line rows sit below the 72px virtual-window estimate; the window must still cover the viewport content box so the tail spacer is not a large blank band (#202).
- Mixed-height transcript smoke lives in the browser fixture. The covering/over-covering ping-pong (React error #185) is guarded in `virtualWindow.test.ts` with exact resonant geometry.
- While rows above the viewport are measured, a fixed row may shift at most by the wheel step plus slack. Scrolling up must keep measuring and shifting instead of pinning on the same tail rows.

### Agent transcript view

- The page receives the scroll container so it can shift the reading position. The row wrapper is measured so rendered rows cover the viewport (#blank band, #202).
- The latest at-tail callback is mirrored in a ref so effect closures never capture a stale one. The scroll listener attaches once the container mounts into state.
- The live Timeline/Transcript tail is the newest end of the list: top for newest-first, bottom for chronological. The page preserves reading position on live deltas instead of forcing scroll, and recomputes that state when the displayed list changes.
- A jump to a row outside the rendered window uses the estimated position so the virtualized window follows.

### Workspace Sidebar activity labels

- Direction A status dots keep the visible state text aligned with the accessible Runtime Activity label. Durable failures stay distinct from an offline Runtime (#268).
- While an owner's continuation is active, the visible word and row label use durable status from the shared runtimeOwner vocabulary so they cannot drift from the detail header badge. The dot always encodes the Runtime Activity Indicator; owners without an active continuation keep the activity wording.
- Navigation ordering reads `last_activity_at` from the projection (#193). Sidebar storage is a convenience; navigation remains usable when storage is blocked.

### Virtual window unit fixtures

- A long final transcript entry taller than the estimate must keep the window attached to the tail. Measured offsets replace the estimate grid for rows already observed.
- Growing a row above the viewport shifts every later row; the container follows so the reading position is held.
- A tall row near the window end that flips coverage between uncovered and over-covered must converge instead of ping-ponging (React error #185).

### Workspace Sidebar rows

- The current Project renders daemon-bounded inlined Tasks from the navigation projection as-is: busy Runtimes first, then five ordinary recent Tasks, then the selected Task (#201). Other Projects show the on-demand full list, bounded by `takeRecentWithCurrent` for display.
- Nested Task routes also match `/projects/:id` as a path prefix. When a Task is the primary selection, only the Task row keeps the active wash so the Project header and first Task do not merge into one box. Pass `aria-current={false}` (not `undefined`): NavLink defaults a missing value to `"page"` on path-prefix matches, including nested Task routes.
- The overflow action is hover-revealed, and stays visible while the menu is open or the button has keyboard focus.

### Project dashboard page

- Task-list failures degrade to an empty list so the rest of the dashboard stays up. Count badges stay on the shared ProjectNav chrome; the dashboard does not render a second nav.
- Scope readiness is derived from the dashboard scope summary: one required item (at least one named in-scope asset, matching the backend `ready` definition) plus optional hardening items.
- Durable Task state and live Runtime Activity map to operator-facing text for stat cards, activity feed, and Current work.

### Continuation selection composer

- Seed the composer once from the preceding Runtime Turn Selection. Later submits keep the operator's choice.
- Candidate models are derived inline; manual `useMemo` over a later-mutated selected provider would be skipped by the React Compiler.
- Keep `continuationModelOverride` valid for the selected provider by adjusting state during render (not in an effect), resetting only when the provider or option set actually changes. Every Runtime Turn sends the complete resolved selection.

### Conversation decision kernel

- Task and Session owners share one conversation decision kernel so steer, queue, and restart rules cannot drift (ADR 0018).
- A live provider session cannot change its endpoint or credentials. Persist the message or config first, then restart the Continuation so a failed stop or resume never drops the operator's request. Queue first so a failed resume retains the message for the next successful Continuation.
- Session steer is blocked when a pending model-provider switch can only be honored on the restart path. Tasks allow the switch through the queue→stop→resume pipeline. Pi native cross-provider selection requires the target in the fixed projected set; a missing or empty projected set fails closed and needs Config Projection restart (ADR 0015).

### Workspace Sidebar test fixtures

- The current Project inlines busy Tasks first, then five ordinary recent Tasks, then the selected Task (#201). When a Task is selected, the Project row must not share the active wash or claim `aria-current="page"`.
- Sessions and Projects section headers share the same idle color tokens. Search is case-insensitive across both groups; a query with no matches keeps both groups mounted with an explicit status. A fixed-token daemon behind a tunnel cannot re-establish the browser session.

### Credential bindings page

- Literal secrets are redacted to `[configured]`; leaving the field blank keeps the stored value instead of echoing the sentinel. Editing a literal may leave the value blank to keep the stored secret; any other literal save still needs a value.
- `destination_env` (the runtime env var name) is required for literal sources. For env sources it defaults to the host variable name, so the field is optional. Without a usable destination, projection fails at launch.

### Virtual window measurement

- Keep the rendered window on the final items while the view follows its live tail. The element wrapping exactly the rendered rows is measured so offsets stay exact. Stable per-row identity must match each row's `data-vw-key`.
- Row heights also change without a scroll event when a rendered row expands or collapses, so the measurement pass re-runs then too.
- Coverage extends the window end monotonically until rendered rows reach the viewport content-box bottom, not the padding edge (#202).

### Runtime Profile form and page

- Missing Reasoning Effort storage shows high without rewriting storage until the user saves. The form control always holds one of the five values and persists that explicit choice.
- Codex-only in-turn multi-agent tools: `"inherit"` stores nothing so Codex's feature default applies; `"on"` and `"off"` store the explicit choice. Unknown state also stores nothing so Config Projection writes no multi-agent keys.
- Authoritative conflict rejection lives in daemon Runtime Profile validation. A 400 leaves the draft, including Custom Args, intact. The Custom Config File is owned by the config editor import flow; a form save carries the stored overlay through so it is never wiped (ADR 0028).
- A provider switch that would drop a non-empty Custom Config File returns 409; ask the operator once and retry.

### Blackboard page fixtures

- Work and knowledge lists stay in the main column with no fixed side rail. Wide tables scroll inside a containment wrapper instead of expanding the page.
- Switching record keys while a detail or history request is in flight clears immediately so previous fields do not flash. A late response for the previous record must not overwrite the current entity view or appear under it.

### Runtime launch controls

- The launch hook and its render surface live together so Task and Session launch behavior cannot drift behind a component-only abstraction.
- Sandbox launches show the container engine (`docker` | `podman`) instead of a bare "sandbox" label, preferring engines the health report marks ready when the daemon rewrites `container_cli`.
- Every launchable Runtime Profile stays visible; the current Runtime selection does not filter the list.

### Runtime Owner adapter seam

- One adapter per owner kind owns endpoints, payload shapes, and lifecycle writes. The workspace renders and orchestrates; the conversation kernel decides verbs (ADR 0018).
- Queuing an accepted steering request is the harness delivery path. Session timelines and transcripts use the same daemon pipeline as Tasks, so rendered shapes match.
- The fake adapter records verbs for kernel tests via `recordedCalls`.

### Shared page presentation helpers

- Small presentational helpers live in `shared.tsx` so page rewrites stay focused on layout. The shell main pane fills on large screens so list and detail scroll independently.
- Prefer the rich centered empty state (dashed Card, icon avatar, title, optional description and CTA) over bare muted placeholders. Load failures use a destructive-tinted error card. Loading uses a centered card with a visible Loader2 spinner so it reads as working, not frozen.
- List grouping headings use one shared section heading style across Blackboard, Findings, Report, and Solution pages.

### Task launch page fixtures

- The launch form can render before plugins, providers, profiles, and project data land; an option from that batch is the readiness anchor.
- The profile list is not filtered by the current Runtime; groups name the Runtime. Provider options may appear from an empty initial state, but the launch-unavailable reason settles only after the runtime field loads—assert the settled text, not the first commit.

### Task detail view helpers

- Block fields render as multi-line code surfaces; other fields render inline. Argument keys that are almost always code or commands always use a monospaced block. `toolCallFields` flattens a tool call's raw JSON input into labeled key/value rows instead of a raw JSON envelope.

### Blackboard v2 client parsers

- Closed relationship tuples parse as structured arrays only (`[from, type, to]` or with reason), never by ad-hoc string splitting. Runtime-blackboard/v2 documents, record detail, and semantic-history/v2 use the dedicated validators. Stable Blackboard v2 errors are extracted from HTTP error bodies.

### Blackboard entry presentation

- Snapshot allowlist fields flatten into Work and Knowledge list rows. The Graph Explorer model is built from the current Snapshot with all types and the closed relationship grammar.
- Evidence that is missing or degraded is listed separately. Finding and Evidence presentation rows come from the current Snapshot only; grouping never merges identities or overwrites individual Finding severity—each key is one row.

### Web test fetch mock

- `mockApi` maps URL substrings to canned JSON so page smoke tests mount without a daemon. First match wins; callers order specific paths before prefixes (ADR 0039 web fixtures). Blackboard v2 health is required by ordinary Blackboard surfaces. Unconfigured endpoints default to an empty object so the page does not crash.

### Tasks page polling

- The Tasks list uses a gated poll: 2s while work is active, 30s once idle, and off while the tab is hidden. Returning to a visible tab eagerly refreshes before resuming the cadence; the interval restarts when the active flag flips so the period tracks the latest task data.

### Runtime Profile editor model

- The daemon redacts stored API keys to a sentinel in profile payloads. Creating a new profile never defaults to a hidden provider such as the fake harness; `defaultProvider` picks the first selectable non-hidden plugin id, falling back to the first plugin or `"codex"`.

### Theme provider

- The system theme provider follows the OS preference by default, persists an explicit choice to localStorage, and toggles the `.dark` class on `<html>`. Only components are exported from the file so Fast Refresh keeps a stable boundary. React to OS preference changes only while no explicit choice is stored, so a manual pick is never clobbered by the system flipping.

### CSS theme tokens (index.css tests)

- Color and surface tokens must be defined separately per theme (light vs dark). Soft alpha keeps dense list focus from reading as a solid black box. Raised cards use Geist's 2px/2px tonal lift, not a flat 1px drop; menus and modals layer multiple offsets for depth.

### Runtime owner conversation controls

- The Finish gate trusts server `RuntimeControls` only (live+idle already applied). Pi native cross-provider switching requires explicit projected set membership; Codex/Claude and legacy Pi (missing ids) restart, and an empty preceding id is a switch.

### Credential bindings page tests

- Choosing the literal kind requires both the secret value and the env var name. A blank secret keeps the stored value: Save stays enabled and sends the sentinel instead of an empty string. `destination_env` is an independent field and keeps its prefilled value.

### Blackboard record panel

- Bump a mount generation on unmount so in-flight history for a previous mount cannot apply. Surface snapshot failure as degraded state; do not swallow it silently. Invalidate any in-flight history tied to the current mount on cleanup.

### Skills page reload

- Reload skills when the selected profile changes. `loadSkills` is a component closure that also reads `profileId`, so listing it in the effect deps would force a refetch on every render; `profileId` alone is the intended trigger (the matching `eslint-disable-next-line react-hooks/exhaustive-deps` stays).

### Runtime types projection

- Codex-only in-turn multi-agent tools control: unset inherits the Codex default. Custom Config File is provider-bound raw overlay text, deep-merged at projection. Multi-agent tools projection state is `"inherit"` (projects no keys so Codex's own feature default applies), `"on"`, or `"off"` (project the explicit keys).

### Blackboard report parsers

- `report-markdown/v2` deliverable body uses a closed top-level shape; empty markdown is allowed by schema. `pentest-report/v2` and `ctf-solution/v2` are semantic projections that include Blackboard Keys.

### Runtime launch controls

- UI value maps Docker/Podman (container engines) plus Host; the backend still uses `runner=sandbox|host`. `host_proxy_only` drops `NET_ADMIN` after the firewall is installed, so it cannot host an in-container OpenVPN TUN client.

### Launch summary rail

- Shared sticky launch-summary rail so the Task and Session launch surfaces cannot drift: summary rows, primary launch button, and preflight preview. Credential readiness preview is best-effort; on failure, show the env name only.

### App shell drawer a11y

- On mobile, a closed off-canvas drawer must leave the a11y tree; desktop is always open. Restore focus after close so keyboard users return to the opener. Below `md`, the drawer is out of document flow so main uses full viewport width.

### Confirm and prompt dialogs

- Cap confirm-dialog height to the viewport and keep actions pinned so a long Task Goal cannot push Confirm/Cancel off-screen. Application-styled prompt dialog replaces native `window.prompt` for single-field input (e.g. rename): themed, focus-managed, Enter confirms, Escape cancels, and the input is pre-selected for immediate retyping.

### Model provider form path splitting

- A Z.ai-like coding path: Anthropic drops only the last segment, not the whole prefix. This is pure segment splitting, not version detection.

### Task detail virtual window tests

- The virtual window's measured coverage pass needs real row heights, so rows must not carry `content-visibility` size hints.

### Runtime owner transcript / header / composer

- Nested child transcript items use the same row machinery as the main thread: tool calls pair with their results and collapse like every other tool row.
- Keep the confirm dialog title short; put the long Task Goal only in the body so the confirm actions stay on-screen.
- When the runtime is offline but resumable and the only admitted send mode is resume, explain the state and its consequence instead of a bare badge.

### Project dashboard tests

- Keep the dashboard request pending so the initial page state is observable. The report route does not exist for CTF projects, so the footer button hides.

### Blackboard validation, types, and health

- `blackboardKey` is closed: printable ASCII, 1..96 code units. Report-markdown schema allows empty markdown; only type is enforced.
- Snapshot field allowlists are lists only — detail may add bodies/proof fields. Forbidden ordinary-Blackboard surfaces follow the v1/audit-first set.
- `blackboard-health/v2` uses a closed schema with typed field rules. Attention budget labels shown in the ordinary UI are human-readable.

### Project navigation

- Project navigation order from the operator IA (read contract §19.1): Overview → Tasks → Blackboard → Assets → Findings|Solution → Evidence → Report? → Scope. Counts are advisory chrome; a dashboard failure must not break nav.

### Agent transcript virtual window tests

- Rows outside the window are not in the DOM while the loaded history stays available in state.

### Profile config import e2e

- Once imported, the editor seed re-opens on the merged file: the structured projection plus the Custom Config File remainder.

### Vite / Vitest / test setup

- Vite preserves the browser Host so the daemon can verify its Origin. Vitest processes Tailwind/CSS so component styles are applied in jsdom. Test setup unmounts React trees between tests so the DOM does not leak state.

### Deliverable and evidence pages

- CTF Solution is over `GET /api/v2/.../reports/ctf-solution`; solved state comes only from current verified flag Solutions; structured v2 JSON supplies Blackboard Keys for detail/history navigation.
- Pentest Report is deterministic over `GET /api/v2/.../reports/pentest`; structured v2 JSON supplies Blackboard Keys; markdown remains the downloadable deliverable.
- Evidence is a focused view over the current Blackboard v2 Snapshot, bookmark-compatible with `/evidence`; detail loads by Blackboard Key.
- Non-Project Sessions intentionally use the same runtime workspace as Project Tasks; the shared page owns layout and interaction; the Session route only selects the Session owner adapter.

### Runtime profiles / project list / migration / health / visibility / status

- The removed promote endpoint must never be called from Runtime Profiles tests. Keep Project List requests pending so the initial page state is observable. Migration panel uses a compact host-only label for a provider endpoint so the native select does not overflow on narrow widths. Blackboard Health prefers `subject_key`, then `related_keys`, so dangling subjects still surface surviving links. `useDocumentVisibility` returns false when `document.visibilityState === "hidden"` so polling consumers can suspend network traffic. Runtime-owner status words for an active continuation (e.g. `"Running"`) are undefined otherwise.

### Runtime owner ids and API auth tests

- Operator-visible idempotency ids for owner writes live in `runtimeOwner/ids`. When the daemon rejects the stored token, the sign-in form starts empty.

### Demo fixture and sidebar styles

- `fgsFixture` is generated from an accepted FGS Blackboard run (VulnCastle lab) with all credentials redacted. Dense sidebar rows keep a visible focus target without the outer black focus ring filling the row.

### Theme context and transcript helpers

- Theme context is split from ThemeProvider so the component file only exports components (Fast Refresh). Subagent history keeps the user's page intact; returning to latest performs a fresh read. Timeline utils keep the provider visible so operators can tell where the child ran.

### Settings / project shell / logo / dialog / App tests

- Settings detail panel has optional sticky header/footer and an independent scroll body for fill-height layouts. Project page shell keeps section tabs in the same place on every route: sticky "All projects" + ProjectNav, then optional page header, then body. Logo keeps a stable API (`className`/`bordered`/`spin`) while using the real CyberPenda panda asset. Confirm-dialog actions stay outside the scroll body so they remain clickable. App shell is off-canvas below `md` so main can use the full narrow viewport; desktop keeps `w-64` in flow.

### local/no-comments suppressions cleared

- Web `local/no-comments` debt tracked in `eslint-suppressions.json` is cleared to zero. The file remains as an empty object and `eslint-suppressions-baseline.tsv` stays an empty baseline so any new path or raised count still fails the per-file ratchet. Do not reintroduce suppressions; delete comments or encode the constraint elsewhere.

## Consequences

- Code has no comments that record decisions. Read this ADR and the linked ADRs instead.
- New decisions go into a new ADR, not into a comment.
