# SysReptor report capability parity

This matrix records the first CyberPenda report milestone. It does not copy SysReptor implementation details.

| Capability | CyberPenda state | Milestone result |
| --- | --- | --- |
| Structured project/report fields | Project metadata, Scope, report title, typed section identifiers, and Markdown bodies form `project-report-document/v1`. | Implemented |
| Structured findings | Findings carry title, lifecycle status, severity, category, summary, description, proof, impact, recommendation, reproduction steps, references, CVSS 3.1/4.0, assets, Fact anchors, and Evidence. | Implemented |
| Finding templates | The data model can represent template output, but there is no template library or template inheritance workflow. | Deferred |
| Markdown authoring | Report sections and long-form Finding fields render through Goldmark with GFM tables, footnotes, and code highlighting. Raw Markdown HTML is omitted. | Implemented |
| Evidence, images, figures, and code blocks | Evidence is typed, hash-addressed, linked to Findings, and rendered with source metadata. Markdown images and figures parse, but binary image embedding is not yet implemented. | Partial |
| CVSS, severity, status, remediation, references | Typed validation covers severity, lifecycle status, CVSS 3.1/4.0 vectors, remediation, and reference lists. | Implemented |
| Customizable report design | `default/v1` is built in. The canonical document carries a template identity so user designs can compile to the same pipeline later. | Deferred |
| HTML intermediate representation | Canonical JSON renders to deterministic, print-oriented HTML before PDF generation. | Implemented |
| PDF rendering | A print adapter writes PDF snapshots. WeasyPrint is preferred for complete CSS print cross-references; Chromium is a fallback. | Implemented |
| TOC, page numbers, headers, footers, tables, figures | The default template emits cover metadata, TOC, page counters, headers, footers, scope tables, finding entries, and evidence blocks. TOC leader page numbers require a renderer with `target-counter` support. | Implemented with renderer constraint |
| Versioning, review, comments | Every render writes an immutable content-hash snapshot with canonical JSON, HTML, optional PDF, renderer, revision, actor, and error state. Review and comment workflows are absent. | Partial |
| API and automation | Operator and Project Interface APIs can read/write report sections, render snapshots, download artifacts, and import Nessus output. The internal report service is the automation seam. | Implemented |
| Scanner/tool importers | Nessus XML v2 ReportItems import as idempotent draft Findings with raw XML retained as a hashed artifact. Other scanner importers are absent. | Partial |
| Archiving, export, auditability | Immutable snapshots expose HTML, canonical JSON, and PDF downloads. Raw scanner input and Evidence hashes remain traceable. | Implemented |
| Realtime collaboration | Not in the first milestone. The model does not prevent later revision or collaboration support. | Out of scope |
| Approval workflow, SSO, multilingual templates, enterprise permissions | Not required for the first milestone. | Out of scope |
