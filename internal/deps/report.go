package deps

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Counts summarizes report totals.
type Counts struct {
	Total   int `json:"total"`
	NPM     int `json:"npm,omitempty"`
	PyPI    int `json:"pypi,omitempty"`
	Known   int `json:"known,omitempty"`
	Unknown int `json:"unknown,omitempty"`
	Dev     int `json:"dev,omitempty"`
}

// Report is the machine-readable and Markdown-renderable result of `go-anything deps`.
type Report struct {
	Schema    string       `json:"schema"`
	Mode      string       `json:"mode"`
	Query     string       `json:"query,omitempty"`
	Ecosystem string       `json:"ecosystem,omitempty"`
	Root      string       `json:"root,omitempty"`
	Manifests []string     `json:"manifests,omitempty"`
	Found     bool         `json:"found,omitempty"`
	Entries   []Entry      `json:"entries,omitempty"`
	Packages  []RepoDep    `json:"packages,omitempty"`
	Unknown   []UnknownDep `json:"unknown,omitempty"`
	Counts    *Counts      `json:"counts,omitempty"`
}

// JSON encodes the report as indented JSON with a trailing newline.
func (r *Report) JSON() ([]byte, error) {
	data, err := json.MarshalIndent(r, "", "  ")
	if err != nil {
		return nil, err
	}
	return append(data, '\n'), nil
}

// Markdown renders the report for terminal reading.
func (r *Report) Markdown() string {
	switch r.Mode {
	case "lookup":
		return r.markdownLookup()
	case "scan":
		return r.markdownScan()
	case "list":
		return r.markdownList()
	default:
		return ""
	}
}

func (r *Report) markdownLookup() string {
	var b strings.Builder
	if !r.Found || len(r.Entries) == 0 {
		if r.Ecosystem != "" {
			fmt.Fprintf(&b, "%s (%s): unknown — not in the offline catalog.\n", r.Query, r.Ecosystem)
		} else {
			fmt.Fprintf(&b, "%s: unknown — not in the offline catalog.\n", r.Query)
		}
		b.WriteString("Run `go-anything deps --list` to see all cataloged packages, or see docs/deps.md to add one.")
		return b.String()
	}
	for i, e := range r.Entries {
		if i > 0 {
			b.WriteString("\n\n")
		}
		writeEntryMarkdown(&b, e, "")
	}
	return strings.TrimRight(b.String(), "\n")
}

func (r *Report) markdownScan() string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Dependencies in %s\n\n", r.Root)
	fmt.Fprintf(&b, "Manifests: %s\n", strings.Join(r.Manifests, ", "))
	if r.Counts != nil {
		fmt.Fprintf(&b, "Direct dependencies: %d (%d dev) — %d known, %d unknown\n",
			r.Counts.Total, r.Counts.Dev, r.Counts.Known, r.Counts.Unknown)
	}

	if len(r.Packages) > 0 {
		b.WriteString("\n## Known dependencies\n")
		for _, dep := range r.Packages {
			b.WriteByte('\n')
			tag := dep.Source
			if dep.Dev {
				tag = "dev, " + tag
			}
			writeEntryMarkdown(&b, dep.Entry, tag)
		}
	}

	if len(r.Unknown) > 0 {
		b.WriteString("\n## Unknown dependencies\n\n")
		for _, u := range r.Unknown {
			devMark := ""
			if u.Dev {
				devMark = " [dev]"
			}
			fmt.Fprintf(&b, "- `%s` (%s%s, %s): unknown\n", u.Name, u.Ecosystem, devMark, u.Source)
		}
	}

	if len(r.Packages) == 0 && len(r.Unknown) == 0 {
		b.WriteString("\nNo direct dependencies declared.\n")
	}

	return strings.TrimRight(b.String(), "\n")
}

func (r *Report) markdownList() string {
	var b strings.Builder
	b.WriteString("# Cataloged packages\n")
	if r.Counts != nil {
		fmt.Fprintf(&b, "\nTotal: %d (npm: %d, pypi: %d)\n", r.Counts.Total, r.Counts.NPM, r.Counts.PyPI)
	}
	var current Ecosystem
	for _, e := range r.Entries {
		if e.Ecosystem != current {
			current = e.Ecosystem
			fmt.Fprintf(&b, "\n## %s\n\n", current)
		}
		goSummary := "no direct equivalent"
		if !e.NoDirectEquivalent && len(e.Go) > 0 {
			pkgs := make([]string, len(e.Go))
			for i, g := range e.Go {
				if g.Stdlib {
					pkgs[i] = g.Pkg + " (stdlib)"
				} else {
					pkgs[i] = g.Pkg
				}
			}
			goSummary = strings.Join(pkgs, ", ")
		}
		fmt.Fprintf(&b, "- `%s` [%s] -> %s\n", e.Name, e.Category, goSummary)
	}
	return strings.TrimRight(b.String(), "\n")
}

func writeEntryMarkdown(b *strings.Builder, e Entry, extraTag string) {
	if extraTag != "" {
		fmt.Fprintf(b, "### %s (%s; %s)\n", e.Name, e.Ecosystem, extraTag)
	} else {
		fmt.Fprintf(b, "## %s (%s)\n", e.Name, e.Ecosystem)
	}
	if e.Summary != "" {
		fmt.Fprintf(b, "%s\n", e.Summary)
	}
	if len(e.Aliases) > 0 {
		fmt.Fprintf(b, "Aliases: %s\n", strings.Join(e.Aliases, ", "))
	}

	if e.NoDirectEquivalent {
		fmt.Fprintf(b, "\n**No direct equivalent.** %s\n", e.Advice)
	}
	if len(e.Go) > 0 {
		b.WriteString("\nGo packages:\n")
		for _, g := range e.Go {
			origin := "third-party"
			if g.Stdlib {
				origin = "stdlib"
			}
			fmt.Fprintf(b, "- `%s` (%s): %s\n", g.Pkg, origin, g.When)
		}
	}
	if len(e.Differences) > 0 {
		b.WriteString("\nBehavior differences:\n")
		for _, d := range e.Differences {
			if d.Evidence == EvidenceRun && d.Test != "" {
				fmt.Fprintf(b, "- %s [evidence: run (%s)]\n", d.Note, d.Test)
			} else {
				fmt.Fprintf(b, "- %s [evidence: unverified]\n", d.Note)
			}
		}
	}
	if len(e.Pitfalls) > 0 {
		b.WriteString("\nPitfalls:\n")
		for _, p := range e.Pitfalls {
			fmt.Fprintf(b, "- %s\n", p)
		}
	}
}
