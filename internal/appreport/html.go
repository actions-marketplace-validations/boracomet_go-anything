package appreport

import (
	"bytes"
	"fmt"
	"html/template"
	"strings"
)

// RenderHTML renders r as a single self-contained printable HTML document with inline light/dark
// and print CSS, zero external assets, and full HTML escaping.
func RenderHTML(r *Report) (string, error) {
	var buf bytes.Buffer
	if err := reportTmpl.Execute(&buf, r); err != nil {
		return "", err
	}
	return buf.String(), nil
}

var reportTmpl = template.Must(template.New("app-report").Funcs(template.FuncMap{
	"fmtMatched": func(u UnitReport) string {
		if u.Matched == nil {
			return "missing"
		}
		return fmt.Sprintf("%d / %d", *u.Matched, u.Cases)
	},
	"fmtFallback": func(u UnitReport) string {
		if u.FallbackRatePct == nil {
			return "missing"
		}
		return fmt.Sprintf("%.1f%% (%d/%d)", *u.FallbackRatePct, u.FallbackCases, u.Cases)
	},
	"fmtGate": func(u UnitReport) string {
		if u.GateStatus == "missing" {
			return "missing"
		}
		if u.GateDate != "" {
			return u.GateStatus + " (" + u.GateDate + ")"
		}
		return u.GateStatus
	},
	"fmtMutate": func(u UnitReport) string {
		switch u.MutateStatus {
		case "missing":
			return "missing"
		case "passed":
			return fmt.Sprintf("passed (%d killed)", u.MutateKilled)
		case "survived":
			return fmt.Sprintf("survived (%d killed, %d survived)", u.MutateKilled, u.MutateSurvived)
		default:
			return fmt.Sprintf("%s (%d killed, %d survived)", u.MutateStatus, u.MutateKilled, u.MutateSurvived)
		}
	},
	"badgeClass": func(status string) string {
		switch strings.ToLower(status) {
		case "passed", "fresh", "clear", "present":
			return "badge pass"
		case "failed", "tampered", "survived", "open":
			return "badge fail"
		case "stale", "dropped", "unverified":
			return "badge warn"
		default:
			return "badge missing"
		}
	},
	"join": strings.Join,
}).Parse(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>go-anything Evidence Report — {{.Repo}}</title>
<style>
:root {
  --bg: #ffffff;
  --fg: #14171a;
  --muted: #57606a;
  --surface: #f6f8fa;
  --border: #d0d7de;
  --pass-bg: #dafbe1;
  --pass-fg: #116329;
  --fail-bg: #ffebe9;
  --fail-fg: #a40e26;
  --warn-bg: #fff8c5;
  --warn-fg: #7d4e00;
  --miss-bg: #eaeef2;
  --miss-fg: #424a53;
  --code-bg: #eff1f3;
}
@media (prefers-color-scheme: dark) {
  :root {
    --bg: #0d1117;
    --fg: #e6edf3;
    --muted: #8b949e;
    --surface: #161b22;
    --border: #30363d;
    --pass-bg: #133922;
    --pass-fg: #56d364;
    --fail-bg: #49161b;
    --fail-fg: #ff7b72;
    --warn-bg: #3b2e07;
    --warn-fg: #e3b341;
    --miss-bg: #21262d;
    --miss-fg: #b1bac4;
    --code-bg: #1f242c;
  }
}
* { box-sizing: border-box; }
body {
  margin: 0;
  padding: 2rem;
  background: var(--bg);
  color: var(--fg);
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, Helvetica, Arial, sans-serif;
  line-height: 1.5;
}
header {
  border-bottom: 1px solid var(--border);
  padding-bottom: 1rem;
  margin-bottom: 1.5rem;
}
h1 { margin: 0 0 0.25rem 0; font-size: 1.6rem; }
h2 { margin: 2rem 0 0.75rem 0; font-size: 1.15rem; border-bottom: 1px solid var(--border); padding-bottom: 0.3rem; }
.meta { color: var(--muted); font-size: 0.9rem; }
.cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(150px, 1fr));
  gap: 0.75rem;
  margin: 1rem 0 1.5rem 0;
}
.card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 6px;
  padding: 0.75rem 1rem;
  break-inside: avoid;
}
.card .label { color: var(--muted); font-size: 0.8rem; text-transform: uppercase; letter-spacing: 0.03em; }
.card .val { font-size: 1.4rem; font-weight: 600; margin-top: 0.15rem; }
table {
  width: 100%;
  border-collapse: collapse;
  font-size: 0.9rem;
  margin-bottom: 1rem;
}
th, td {
  text-align: left;
  padding: 0.5rem 0.6rem;
  border-bottom: 1px solid var(--border);
  vertical-align: top;
}
th { background: var(--surface); font-weight: 600; }
.badge {
  display: inline-block;
  padding: 0.1rem 0.45rem;
  border-radius: 999px;
  font-size: 0.78rem;
  font-weight: 600;
  white-space: nowrap;
}
.badge.pass { background: var(--pass-bg); color: var(--pass-fg); }
.badge.fail { background: var(--fail-bg); color: var(--fail-fg); }
.badge.warn { background: var(--warn-bg); color: var(--warn-fg); }
.badge.missing { background: var(--miss-bg); color: var(--miss-fg); }
code {
  background: var(--code-bg);
  padding: 0.1rem 0.35rem;
  border-radius: 4px;
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 0.85em;
}
ul { padding-left: 1.3rem; margin: 0.5rem 0; }
li { margin: 0.25rem 0; }
.note { color: var(--muted); font-size: 0.85rem; }
section { break-inside: avoid; }
@media print {
  :root {
    --bg: #ffffff;
    --fg: #000000;
    --muted: #333333;
    --surface: #f4f4f4;
    --border: #999999;
    --pass-bg: #e6f4ea;
    --pass-fg: #0d5221;
    --fail-bg: #fce8e6;
    --fail-fg: #8c0c1f;
    --warn-bg: #fef7e0;
    --warn-fg: #6b4200;
    --miss-bg: #eeeeee;
    --miss-fg: #333333;
    --code-bg: #f0f0f0;
  }
  body { padding: 0; font-size: 10pt; }
  thead { display: table-header-group; }
  tr, .card { break-inside: avoid; }
}
</style>
</head>
<body>
<header>
  <h1>go-anything Evidence Report: {{.Repo}}</h1>
  <div class="meta">Generated {{.GeneratedAt}} &middot; Schema <code>{{.Schema}}</code> &middot; No raw recorded inputs included &middot; Missing evidence is listed as missing, never as a pass.</div>
</header>

<section aria-label="Summary">
  <div class="cards">
    <div class="card"><div class="label">Ported Units</div><div class="val">{{.Summary.PortedUnits}}</div></div>
    <div class="card"><div class="label">Unported Units</div><div class="val">{{.Summary.UnportedUnits}}</div></div>
    <div class="card"><div class="label">Enabled</div><div class="val">{{.Summary.EnabledUnits}}</div></div>
    <div class="card"><div class="label">Gates Passed</div><div class="val">{{.Summary.GatesPassed}}</div></div>
    <div class="card"><div class="label">Gates Failed / Stale / Missing</div><div class="val">{{.Summary.GatesFailed}} / {{.Summary.GatesStale}} / {{.Summary.GatesMissing}}</div></div>
    <div class="card"><div class="label">Stale Recordings</div><div class="val">{{.Summary.StaleRecordings}}</div></div>
    <div class="card"><div class="label">Cases (Matched / Total)</div><div class="val">{{.Summary.TotalMatched}} / {{.Summary.TotalCases}}</div></div>
    <div class="card"><div class="label">Accepted Diffs / Dropped</div><div class="val">{{.Summary.AcceptedDiffs}} / {{.Summary.DroppedCases}}</div></div>
    <div class="card"><div class="label">Unmet Obligations</div><div class="val">{{.Summary.UnmetObligations}}</div></div>
    <div class="card"><div class="label">Missing Evidence Items</div><div class="val">{{.Summary.MissingEvidence}}</div></div>
  </div>
</section>

<section>
  <h2>Ported Units</h2>
  {{- if .Units}}
  <table>
    <thead>
      <tr>
        <th>Unit / Module</th>
        <th>Cases</th>
        <th>Matched</th>
        <th>Accepted Diffs</th>
        <th>Dropped</th>
        <th>Recording</th>
        <th>Gate &amp; Date</th>
        <th>Mutate</th>
        <th>Fallback Rate</th>
        <th>Enabled</th>
      </tr>
    </thead>
    <tbody>
      {{- range .Units}}
      <tr>
        <td><strong>{{.Unit}}</strong><br><code>{{.Module}}</code> <span class="note">({{.Language}})</span></td>
        <td>{{.Cases}}</td>
        <td>{{fmtMatched .}}</td>
        <td>{{.AcceptedDiffs}}</td>
        <td>{{.DroppedCases}}</td>
        <td>
          <span class="{{badgeClass .RecordingStatus}}">{{.RecordingStatus}}</span>
          {{- if .ChangedUpstream}}<br><span class="note">stale: {{.ChangedUpstream}}</span>{{end}}
        </td>
        <td>
          <span class="{{badgeClass .GateStatus}}">{{fmtGate .}}</span>
          {{- if .GateFailed}}<br><span class="note">failed: {{join .GateFailed ", "}}</span>{{end}}
        </td>
        <td><span class="{{badgeClass .MutateStatus}}">{{fmtMutate .}}</span></td>
        <td>{{fmtFallback .}}</td>
        <td>{{- if .Enabled}}<span class="badge pass">on</span>{{else}}<span class="badge missing">off</span>{{end}}</td>
      </tr>
      {{- end}}
    </tbody>
  </table>
  {{- else}}
  <p class="note">No ported units found in this repository (missing).</p>
  {{- end}}
</section>

<section>
  <h2>Unmet Obligations</h2>
  <p>Standing: <span class="{{badgeClass .Obligations.Status}}">{{.Obligations.Status}}</span>
  {{- if .Obligations.Reason}} &mdash; {{.Obligations.Reason}}{{end}}</p>
  {{- if eq .Obligations.Status "open"}}
  <ul>
    <li>Uncovered obligations: {{.Obligations.UncoveredCount}}
      {{- if .Obligations.UncoveredIDs}} ({{range $i, $id := .Obligations.UncoveredIDs}}{{if $i}}, {{end}}<code>{{$id}}</code>{{end}}){{end}}
    </li>
    <li>Unattested families: {{len .Obligations.UnattestedFamilies}}
      {{- range .Obligations.UnattestedFamilies}}
        &mdash; <code>{{.Family}}</code> ({{.State}}, {{.Obligations}} listed, {{.Unlisted}} unlisted)
      {{- end}}
    </li>
    <li>Wildcard expected outputs: {{.Obligations.WildcardsCount}}
      {{- if .Obligations.WildcardCases}} ({{range $i, $c := .Obligations.WildcardCases}}{{if $i}}, {{end}}<code>{{$c}}</code>{{end}}){{end}}
    </li>
    <li>Unexplained front-door fallbacks: {{.Obligations.FallbacksCount}}</li>
  </ul>
  {{- else if eq .Obligations.Status "clear"}}
  <p class="note">No open obligations block lift ({{.Obligations.WaivedCount}} waived, {{.Obligations.AttestedCount}} families attested).</p>
  {{- end}}
</section>

<section>
  <h2>What Has No Evidence</h2>
  {{- if .NoEvidence}}
  <ul>
    {{- range .NoEvidence}}
    <li>{{.}}</li>
    {{- end}}
  </ul>
  {{- else}}
  <p class="note">No missing evidence items detected.</p>
  {{- end}}
  {{- if .Unported}}
  <h3>Unported Units</h3>
  <table>
    <thead>
      <tr><th>Unit</th><th>LOC</th><th>Exports</th><th>Readiness Status</th></tr>
    </thead>
    <tbody>
      {{- range .Unported}}
      <tr><td><code>{{.Unit}}</code></td><td>{{.LOC}}</td><td>{{.Exports}}</td><td><span class="badge missing">{{.Status}}</span></td></tr>
      {{- end}}
    </tbody>
  </table>
  {{- end}}
</section>

<section>
  <h2>Rollback Steps</h2>
  <ul>
    {{- range .Rollback}}
    <li><strong>{{.Scope}}</strong>: {{.Action}}{{- if .Command}} &mdash; <code>{{.Command}}</code>{{end}}</li>
    {{- end}}
  </ul>
</section>
</body>
</html>
`))
