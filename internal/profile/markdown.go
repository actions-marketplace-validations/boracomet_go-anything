package profile

import (
	"fmt"
	"strings"
)

// Markdown is the report as `profile` prints it.
func (r *Report) Markdown() string {
	var out strings.Builder
	title := strings.Join(r.Command, " ")
	if r.Pprof != nil {
		title = "pprof (sampled CPU time)"
	}
	fmt.Fprintf(&out, "# Profile: `%s`\n\n%.0f ms in all; %.0f%% of it in the repository's own code.\n\n",
		title, float64(r.TotalMs), float64(r.RepoPct))
	if r.Pprof != nil && r.Pprof.DurationMs != nil {
		fmt.Fprintf(&out, "Recorded wall duration %.1f ms.\n\n", float64(*r.Pprof.DurationMs))
	}
	shown := r.Hot
	if len(shown) > Shown {
		shown = shown[:Shown]
	}
	if len(r.Hot) == 0 {
		out.WriteString("No hot function to port: the profile found no significant time in the " +
			"repository's own code.\n")
	} else {
		out.WriteString("| Function | File | Total | Self | Calls | Unit |\n" +
			"| --- | --- | ---: | ---: | ---: | --- |\n")
		for _, h := range shown {
			calls, unit := "-", "-"
			if h.Calls != nil {
				calls = fmt.Sprint(*h.Calls)
			}
			if h.Unit != nil {
				unit = "`" + *h.Unit + "`"
			}
			fmt.Fprintf(&out, "| `%s` | `%s:%d` | %.0f%% (%.0f ms) | %.0f ms | %s | %s |\n",
				h.Name, h.File, h.Line, float64(h.TotalPct), float64(h.TotalMs), float64(h.SelfMs), calls, unit)
		}
	}
	if notes := r.Notes(); len(notes) > 0 {
		out.WriteString("\n## How far to trust this\n\n")
		for _, n := range notes {
			fmt.Fprintf(&out, "- %s\n", n)
		}
	}
	if summary := r.ChildSummary(); summary != "" {
		fmt.Fprintf(&out, "\n## Child processes\n\n%s %s\n", summary, ChildAdvice)
		if len(r.ChildProcesses) > 0 {
			out.WriteString("\n| Command | Called from | Time |\n| --- | --- | ---: |\n")
		}
		for _, c := range r.ChildProcesses {
			command := "-"
			if c.Command != nil {
				command = "`" + *c.Command + "`"
			}
			fmt.Fprintf(&out, "| %s | `%s` (`%s:%d`) | %.0f%% (%.0f ms) |\n",
				command, c.Function, c.File, c.Line, float64(c.Share), float64(c.Ms))
		}
	}
	if len(r.Compiled) > 0 {
		out.WriteString("\n## Already compiled\n\nThese run as machine code already; Go is unlikely to make them " +
			"much faster:\n\n")
		for _, c := range r.Compiled {
			fmt.Fprintf(&out, "- `%s` (`%s:%d`): %s\n", c.Name, c.File, c.Line, c.By)
		}
	}
	var toPort strings.Builder
	seen := map[string]bool{}
	for _, h := range shown {
		if h.Unit == nil || isTopLevel(h.Name, h.Line) {
			continue
		}
		if seen[h.Name] {
			continue
		}
		seen[h.Name] = true
		fmt.Fprintf(&toPort, "- **`%s`** (%.0f%%): %s\n", h.Name, float64(h.TotalPct), h.Advice)
	}
	if toPort.Len() > 0 {
		out.WriteString("\n## What to port\n\n")
		out.WriteString(toPort.String())
	}
	return out.String()
}
