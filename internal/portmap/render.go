package portmap

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
)

func noun(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func list(items []string) string {
	if len(items) == 0 {
		return "-"
	}
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = "`" + s + "`"
	}
	return strings.Join(quoted, ", ")
}

// cliPath writes a path as a command line takes it: quoted when it holds a space.
func cliPath(p string) string {
	if strings.ContainsAny(p, " \t'\"") {
		return "'" + strings.ReplaceAll(p, "'", `'\''`) + "'"
	}
	return p
}

// rootArg is ` <repo>` for a repository other than the current folder.
func rootArg(repo string) string {
	if repo == "" || repo == "." {
		return ""
	}
	return " " + cliPath(repo)
}

// Empty says there is nothing to map: no unit of the original, no port, and no reason `analyze`
// could not list them. `map --write` refuses such a folder (upstream #1707).
func (m *PortMap) Empty() bool {
	return m.AnalyzeError == "" && m.PortedUnits()+len(m.NotPorted)+m.CoveredByBroken == 0 && len(m.Ports) == 0
}

// Markdown is the map as `map` prints it. repo is the folder as the user named it (it goes into
// the regenerate command); written says the text is the content of MapFile.
func (m *PortMap) Markdown(repo string, written bool) string {
	var b strings.Builder
	name := filepath.Base(m.Root)
	fmt.Fprintf(&b, "# Port map: %s\n\n", name)
	ported := m.PortedUnits()
	total := ported + len(m.NotPorted) + m.CoveredByBroken
	of := fmt.Sprint(total)
	if m.AnalyzeError != "" {
		of = "the"
	}
	units := "units have"
	if total == 1 && m.AnalyzeError == "" {
		units = "unit has" // one unit reads "1 of 1 unit has", not "units have"
	}
	fmt.Fprintf(&b, "%d of %s %s a Go port", ported, of, units)
	anyRecorded := false
	for _, p := range m.Ports {
		anyRecorded = anyRecorded || p.Recorded
	}
	switch n := m.Changed(); {
	case len(m.Ports) == 0:
		b.WriteString(".\n\n")
	case n == 0 && !anyRecorded:
		b.WriteString("; none recorded yet.\n\n")
	case n == 0:
		b.WriteString("; no original changed since it was recorded.\n\n")
	case n == 1:
		b.WriteString("; **1 changed upstream** since it was recorded: re-record it and run `diff`.\n\n")
	default:
		fmt.Fprintf(&b, "; **%d changed upstream** since they were recorded: re-record them and run `diff`.\n\n", n)
	}
	if n := m.Untrusted(); n > 0 {
		fmt.Fprintf(&b, "**%d %s cannot be trusted** (cases edited or removed, or inputs dropped): `%s record` it again.\n\n",
			n, noun(n, "recording", "recordings"), core.Name)
	}
	if len(m.ModuleErrors) > 0 {
		b.WriteString("## Port module folders that could not be read\n\n")
		fmt.Fprintf(&b, "A folder under `go/` whose manifest does not parse: fix its `%s` and run `map` again. A unit the file still names is not listed as unported, so it does not read as work to do:\n\n", core.ManifestFile)
		for _, e := range m.ModuleErrors {
			fmt.Fprintf(&b, "- %s\n", e)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Ports\n\n")
	if len(m.Ports) == 0 {
		fmt.Fprintf(&b, "None yet: `%s bridge` starts one.\n\n", core.Name)
	} else {
		b.WriteString("| Unit | Module | In Go | Kept in the original | Cases | Last diff | Original | Last change |\n| --- | --- | --- | --- | ---: | ---: | --- | --- |\n")
		for _, p := range m.Ports {
			diff := "not run"
			if p.LastDiff != nil {
				diff = fmt.Sprintf("%d/%d", p.LastDiff.Matched, p.LastDiff.Total)
			}
			var original string
			switch {
			case len(p.RecordingProblems) > 0:
				original = fmt.Sprintf("**cannot be trusted**: `%s record %s`", core.Name, cliPath(p.Module))
			case !p.Recorded:
				original = "not recorded"
			case p.ChangedUpstream != "":
				original = fmt.Sprintf("**changed**: `%s record %s`", core.Name, cliPath(p.Module))
			default:
				original = "unchanged"
			}
			change := "none"
			if e := p.LastChange; e != nil {
				change = fmt.Sprintf("%s: %s", e.Time[:min(10, len(e.Time))], audit.Summary(*e))
			}
			fmt.Fprintf(&b, "| `%s` | `%s` | %s | %s | %d | %s | %s | %s |\n", p.Unit, p.Module, list(p.InGo), list(p.KeptInOriginal), p.Cases, diff, original, change)
		}
		b.WriteString("\n")
	}

	b.WriteString("## Not ported yet\n\n")
	switch {
	case m.AnalyzeError != "":
		fmt.Fprintf(&b, "`analyze` could not list the units: %s\n\n", m.AnalyzeError)
	case total == 0:
		b.WriteString("No unit to port was found.\n\n")
	case len(m.NotPorted) == 0:
		b.WriteString("Every unit `analyze` found has a port.\n\n")
	default:
		b.WriteString("In the order `analyze` suggests.\n\n| Unit | Status | Lines | Exports | Readiness |\n| --- | --- | ---: | ---: | ---: |\n")
		var left, stays []Unported
		blocked, keep := 0, 0
		for _, u := range m.NotPorted {
			fmt.Fprintf(&b, "| `%s` | %s | %d | %d | %d |\n", u.Unit, u.Status.Label(), u.LOC, u.Exports, u.Readiness)
			switch u.Status {
			case analyze.Keep:
				keep++
				stays = append(stays, u)
			case analyze.Blocked:
				blocked++
				stays = append(stays, u)
			default:
				left = append(left, u)
			}
		}
		b.WriteString("\n")
		// A unit that stays in the original is not work to do: say so in its own short list, with
		// the reason `analyze` gave, or the table above reads as remaining work.
		if len(stays) > 0 {
			fmt.Fprintf(&b, "%d of these %s no port on purpose (%d blocked, %d kept in the original), so %d %s left to port:\n\n",
				len(stays), noun(len(stays), "unit has", "units have"), blocked, keep, len(left), noun(len(left), "unit is", "units are"))
			for _, u := range stays {
				why := ""
				if len(u.Reasons) > 0 {
					rs := make([]string, len(u.Reasons))
					for i, r := range u.Reasons {
						rs[i] = strings.TrimRight(r, ".")
					}
					why = ", " + strings.Join(rs, "; ")
				}
				fmt.Fprintf(&b, "- `%s`: %s%s\n", u.Unit, u.Status.Label(), why)
			}
			b.WriteString("\n")
		}
	}
	cmd := fmt.Sprintf("%s map%s --write", core.Name, rootArg(repo))
	if written {
		fmt.Fprintf(&b, "Regenerate with `%s`. Commit this file: when the original changes upstream, the next map marks every port whose recording it outdated.\n", cmd)
	} else {
		fmt.Fprintf(&b, "Write `%s` with `%s`: when the original changes upstream, the next map marks every port whose recording it outdated.\n", MapFile, cmd)
	}
	return b.String()
}
