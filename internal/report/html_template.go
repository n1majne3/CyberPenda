package report

import "html/template"

var reportHTMLTemplate = template.Must(template.New("report").Parse(`<!doctype html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<style>
@page { size: A4; margin: 22mm 18mm 20mm 18mm; @top-center { content: "CyberPenda Confidential"; font-size: 8pt; color: #667085; } @bottom-right { content: "Page " counter(page) " of " counter(pages); font-size: 8pt; color: #667085; } }
* { box-sizing: border-box; }
body { margin: 0; color: #182230; font-family: Inter, ui-sans-serif, system-ui, -apple-system, BlinkMacSystemFont, "Segoe UI", sans-serif; font-size: 10.5pt; line-height: 1.55; }
main { max-width: 860px; margin: 0 auto; padding: 32px; }
h1, h2, h3 { line-height: 1.2; margin: 0 0 12px; }
h1 { font-size: 25pt; }
h2 { font-size: 17pt; border-bottom: 1px solid #d0d5dd; padding-bottom: 5px; margin-top: 28px; }
h3 { font-size: 13pt; margin-top: 20px; }
p { margin: 0 0 10px; }
a { color: #155eef; text-decoration: none; }
.cover { min-height: 220px; display: flex; flex-direction: column; justify-content: center; border-bottom: 3px solid #155eef; margin-bottom: 24px; }
.meta { color: #667085; font-size: 9pt; }
.counts { display: flex; gap: 8px; margin: 16px 0; }
.count { border: 1px solid #d0d5dd; border-radius: 5px; padding: 7px 10px; min-width: 82px; }
.count strong { display: block; font-size: 15pt; }
.toc { border: 1px solid #d0d5dd; padding: 14px 18px; margin: 16px 0 28px; }
.toc div { margin: 4px 0; }
.toc a::after { content: leader('.') target-counter(attr(href), page); color: #667085; }
section { break-inside: auto; }
.finding + .finding { break-before: page; }
.badge { display: inline-block; border: 1px solid #98a2b3; border-radius: 999px; padding: 1px 7px; margin-right: 4px; font-size: 8pt; text-transform: uppercase; }
.severity-critical, .severity-high { border-color: #d92d20; color: #d92d20; }
.severity-medium { border-color: #dc6803; color: #dc6803; }
dl { display: grid; grid-template-columns: 150px 1fr; gap: 5px 12px; margin: 10px 0 14px; }
dt { color: #667085; font-weight: 600; }
dd { margin: 0; min-width: 0; overflow-wrap: anywhere; word-break: break-all; }
table { width: 100%; border-collapse: collapse; margin: 10px 0 14px; font-size: 9pt; }
th, td { border: 1px solid #d0d5dd; padding: 5px 7px; text-align: left; vertical-align: top; }
th { background: #f2f4f7; }
pre { white-space: pre-wrap; overflow-wrap: anywhere; border: 1px solid #d0d5dd; border-radius: 5px; padding: 9px !important; font-size: 8.5pt; line-height: 1.4; }
code { font-family: "Geist Mono", ui-monospace, SFMono-Regular, Menlo, Consolas, monospace; }
.evidence { border-left: 3px solid #98a2b3; padding-left: 12px; margin: 10px 0; }
.evidence-image { display: block; max-width: 100%; max-height: 150mm; object-fit: contain; border: 1px solid #d0d5dd; border-radius: 5px; margin: 8px 0; }
.small { color: #667085; font-size: 8.5pt; }
@media screen { main { max-width: none; padding: 20px; } }
@media print { main { max-width: none; padding: 0; } a { color: inherit; } }
</style>
</head>
<body>
<main>
<header class="cover">
<p class="meta">CyberPenda report · {{.GeneratedAt}}</p>
<h1>{{.Title}}</h1>
<p>{{.Project.Name}}</p>
{{if .Project.Description}}<p class="meta">{{.Project.Description}}</p>{{end}}
<div class="counts"><div class="count"><strong>{{.Counts.Total}}</strong>Findings</div>{{range .Counts.BySeverity}}<div class="count"><strong>{{.Count}}</strong>{{.Value}}</div>{{end}}</div>
</header>
<nav class="toc" aria-label="Table of contents">
<strong>Contents</strong>
{{range .Sections}}<div><a href="#{{.Anchor}}">{{.Title}}</a></div>{{end}}
<div><a href="#scope">Scope</a></div>
<div><a href="#findings">Findings</a></div>
{{range .Appendices}}<div><a href="#{{.Anchor}}">{{.Title}}</a></div>{{end}}
</nav>
{{range .Sections}}<section id="{{.Anchor}}"><h2>{{.Title}}</h2>{{.HTML}}</section>{{end}}
<section id="scope"><h2>Scope</h2>{{if .ScopeRows}}<dl>{{range .ScopeRows}}<dt>{{.Label}}</dt><dd>{{.Value}}</dd>{{end}}</dl>{{else}}<p>No scope entries recorded.</p>{{end}}</section>
<section id="findings"><h2>Findings</h2>
{{if not .Findings}}<p>No Findings recorded.</p>{{end}}
{{range .Findings}}<article class="finding" id="finding-{{.ID}}">
<h3>{{.Title}}</h3>
<p><span class="badge severity-{{.Severity}}">{{.Severity}}</span><span class="badge">{{.Status}}</span>{{if .Category}}<span class="badge">{{.Category}}</span>{{end}}</p>
<dl>
<dt>Finding ID</dt><dd>{{.ID}}</dd>
{{if .CVSSVector}}<dt>CVSS</dt><dd>{{.CVSSVersion}} {{.CVSSVector}}</dd>{{end}}
{{if .Summary}}<dt>Summary</dt><dd>{{.Summary}}</dd>{{end}}
</dl>
{{if .DescriptionHTML}}<h4>Description</h4>{{.DescriptionHTML}}{{end}}
{{if .ProofHTML}}<h4>Proof</h4>{{.ProofHTML}}{{end}}
{{if .ReproductionHTML}}<h4>Reproduction steps</h4>{{.ReproductionHTML}}{{end}}
{{if .ImpactHTML}}<h4>Impact</h4>{{.ImpactHTML}}{{end}}
{{if .RecommendationHTML}}<h4>Recommendation</h4>{{.RecommendationHTML}}{{end}}
{{if .References}}<h4>References</h4><ul>{{range .References}}<li>{{.}}</li>{{end}}</ul>{{end}}
{{if .Assets}}<h4>Affected assets</h4><ul>{{range .Assets}}<li>{{.AssetValue}} <span class="small">({{.AssetType}})</span></li>{{end}}</ul>{{end}}
{{if .FactAnchors}}<h4>FGS fact anchors</h4><ul>{{range .FactAnchors}}<li>{{.Summary}} <span class="small">({{.FactKey}}, version {{.Version}})</span></li>{{end}}</ul>{{end}}
{{if .Evidence}}<h4>Evidence</h4>{{range .Evidence}}<div class="evidence"><strong>{{.Summary}}</strong><dl><dt>Evidence ID</dt><dd>{{.ID}}</dd><dt>Type</dt><dd>{{.ArtifactType}}</dd>{{if .ArtifactRef}}<dt>Artifact</dt><dd>{{.ArtifactRef}}</dd>{{end}}{{if .SHA256}}<dt>SHA-256</dt><dd>{{.SHA256}}</dd>{{end}}{{if .CapturedAt}}<dt>Captured</dt><dd>{{.CapturedAt}}</dd>{{end}}</dl>{{if .ImageData}}<img class="evidence-image" src="{{.ImageData}}" alt="{{.Summary}}">{{end}}{{if .Snapshot}}<pre><code>{{.Snapshot}}</code></pre>{{end}}</div>{{end}}{{end}}
</article>{{end}}
</section>
{{range .Appendices}}<section id="{{.Anchor}}"><h2>{{.Title}}</h2>{{.HTML}}</section>{{end}}
</main>
</body>
</html>`))
