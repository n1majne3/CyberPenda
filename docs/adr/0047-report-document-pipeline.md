# Report document pipeline

## Status

Accepted

## Context

CyberPenda already owns structured Findings, Evidence, Assets, FGS Fact anchors, and Project Scope. Its report surface renders flat Markdown. That format cannot support reliable editing, print layout, render snapshots, machine validation, or incremental agent updates.

SysReptor shows the required production shape: typed report and Finding fields, Markdown long-form content, a customizable design, an HTML intermediate representation, and print-oriented PDF rendering. CyberPenda must not copy SysReptor code. It needs the same architectural separation inside its Go, React, and SQLite system.

A rendering probe compared one print fixture across Chromium 143 and WeasyPrint 66. The fixture used A4 `@page` rules, margin headers, page counters, a cross-referenced table of contents, tables, figures, and a code block. Chromium completed three runs in 0.376, 0.335, and 0.324 seconds. WeasyPrint completed them in 0.813, 0.794, and 0.827 seconds. Both emitted page-margin content and total page counters. Only WeasyPrint emitted `target-counter` leaders in the table of contents. The probe measured one small local document. Startup dominated both numbers, so they do not predict large-report cost.

## Decision

CyberPenda uses a versioned Report Document as the canonical report model. The document is structured data. It stores Project metadata, Scope, report sections, ordered Findings, Evidence references, and render provenance. Markdown remains the long-form field format. Rendered HTML and PDF are derived artifacts, never the source of truth.

The first pipeline is:

`scanner output or Project artifacts -> structured Findings + report sections -> canonical Report Document JSON -> deterministic HTML -> optional immutable PDF snapshot`.

Nessus XML v2 is the first importer boundary. Importing is idempotent by scanner host, port, protocol, plugin, and rendered Finding title. The raw XML is retained once below the Artifact Root by content hash. Imported Evidence references that raw artifact and carries the plugin output snapshot. Other scanner formats must use the same boundary instead of writing report prose directly.

Report writing uses a hybrid model. Structured metadata stays typed. Executive summary, methodology, descriptions, proof, impact, recommendation, and appendix content stay Markdown. A pure Markdown report is rejected because it loses validation and partial update semantics. A fully structured prose model is rejected because security reports need flexible long-form content.

The first template is built in and schema-driven. User-editable template layout is a later capability. The template seam separates field data from presentation so custom designs can be added without changing Finding storage.

HTML is the stable intermediate representation. PDF rendering is an adapter decision. The daemon prefers WeasyPrint when it is installed because the probe showed complete print-cross-reference behavior. It falls back to Chromium because Chromium is faster and more commonly installed. The renderer is an external process boundary with a timeout and direct argv execution. PDF generation returns an explicit unavailable error when no renderer exists; HTML generation remains local and deterministic.

Every render request builds canonical JSON with stable key order through Go JSON encoding. The document hash identifies an immutable snapshot. Rerendering unchanged input returns the existing snapshot. Snapshot files live below the managed Artifact Root. SQLite records snapshot metadata only.

Agent authority uses the same Project Interface boundary as Findings. Runtime writers can create snapshots through authenticated Project Interface routes. Runtime-provided Markdown is untrusted input. Markdown rendering omits raw HTML. The report template is server-owned.

Realtime collaboration, comments, approval workflow, multilingual templates, user-designed layouts, SSO, and scanner-plugin federation are outside this milestone. The canonical document and snapshot model must not block them.

## Consequences

- Findings can be edited and rerendered without rewriting report prose.
- A snapshot can be audited because its canonical input, HTML, PDF, renderer, and hash are retained.
- PDF support depends on the host renderer installation, while HTML preview and export always work.
- Existing databases created before this baseline fail explicitly because CyberPenda uses hard schema cuts.
- Browser-delivered report HTML is generated from escaped data and raw Markdown HTML is omitted.
- Later report designers must compile to the same document model instead of bypassing it.
