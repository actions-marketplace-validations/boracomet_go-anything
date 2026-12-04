package gate

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// coverageListed is how many exports without a case the detail of `coverage` names before it
// counts the rest.
const coverageListed = 20

// CoverageLine is one line for a person: how much of the original the recorded cases ran, and
// where they did not reach. It is rust-anything's `coverage_line`. "" when nothing was measured.
func CoverageLine(c *core.Coverage) string {
	if c == nil || c.Lines == 0 {
		return ""
	}
	var files []core.FileCoverage
	for _, f := range c.Files {
		if f.Missed != "" {
			files = append(files, f)
		}
	}
	// The files with the most lines never run first; a stable sort keeps the path order of equals.
	for i := 1; i < len(files); i++ {
		for j := i; j > 0 && files[j-1].Lines-files[j-1].Reached < files[j].Lines-files[j].Reached; j-- {
			files[j-1], files[j] = files[j], files[j-1]
		}
	}
	var missed []string
	for i, f := range files {
		if i == 4 {
			missed = append(missed, fmt.Sprintf("%s, listed in the `coverage` of `gate --json`", count(len(files)-4, "more file")))
			break
		}
		missed = append(missed, f.File+": "+f.Missed)
	}
	// 99.9% must not read as 100%: below full, the share is floored.
	line := fmt.Sprintf("the recorded cases ran %d of the original's %s (%s)", c.Reached, count(c.Lines, "line"), percent(c.Reached, c.Lines))
	if len(missed) > 0 {
		line += "; never ran: " + strings.Join(missed, "; ") + fmt.Sprintf(" (add inputs that reach them with `%s record --inputs`)", core.Name)
	}
	return line
}

// percent is a whole-number share that never says 100% unless the counts are equal.
func percent(reached, lines int) string {
	if reached >= lines {
		return "100%"
	}
	return fmt.Sprintf("%d%%", reached*100/max(lines, 1))
}

// recordingNotOpened is why cases.jsonl may not be read, or "" when it may (or is absent).
func recordingNotOpened(moduleDir string) string {
	p := filepath.Join(moduleDir, core.CasesFile)
	if _, err := os.Lstat(p); err != nil {
		return ""
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return err.Error()
	}
	root, err := filepath.EvalSymlinks(moduleDir)
	if err != nil {
		return err.Error()
	}
	if rel, err := filepath.Rel(root, real); err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "it is a link that leaves the port module"
	}
	if info, err := os.Stat(real); err != nil || !info.Mode().IsRegular() {
		return "it is not an ordinary file"
	}
	return ""
}

// exportsWithoutCase are the exports and classes of the manifest that no recorded case calls.
func exportsWithoutCase(m *core.Manifest, cases []core.Case) []string {
	haveFn, haveClass := map[string]bool{}, map[string]bool{}
	for _, c := range cases {
		if c.Fn != "" {
			haveFn[c.Fn] = true
		}
		for _, mem := range c.Extra {
			if mem.Key == "class" && mem.Value.Kind() == jsonv.String {
				haveClass[mem.Value.Str()] = true
			}
		}
	}
	var missing []string
	for _, e := range m.Exports {
		if !haveFn[e.Name] {
			missing = append(missing, e.Name)
		}
	}
	for _, c := range m.Classes {
		if !haveClass[c.Name] {
			missing = append(missing, c.Name)
		}
	}
	return missing
}

// coverageCheck: every export the bridge lists needs a recorded case, and the verdict says how
// much of the original's code the recorded cases ran (measured now, by running the original under
// a coverage tool through the harness: rust-anything saves the figure when `record` runs). A
// harness that cannot measure leaves the line out and says so in a note; it never fails the
// check, which is about the exports.
func coverageCheck(ctx context.Context, h core.Harness, harnessErr error, moduleDir string, m *core.Manifest, sources []string, cases []core.Case, casesErr error, opts Options, notes *[]string) (Check, *core.Coverage) {
	var line string
	var measured *core.Coverage
	// The recording is read under the same guard as every other file of the module: a link that
	// leaves it, or a file that is not ordinary, fails the check with the reason instead of
	// reading as "no cases" (which would look like missing exports) or as what the link leads to.
	if why := recordingNotOpened(moduleDir); why != "" {
		return fail("coverage", fmt.Sprintf("%s is not opened: %s", core.CasesFile, why)), nil
	}
	if casesErr == nil && len(cases) > 0 && harnessErr == nil && h != nil {
		cov, err := h.Coverage(ctx, moduleDir, sources, core.DiffOptions{NodeArgs: opts.NodeArgs})
		switch {
		case err != nil && errors.Is(err, core.ErrNotImplemented):
			*notes = append(*notes, "coverage not measured: "+harnessMissing("the recorded cases were not run under a coverage tool", err))
		case err != nil:
			*notes = append(*notes, "coverage not measured: "+lastLines(err.Error(), 5))
		case cov == nil:
			*notes = append(*notes, "coverage not measured: the coverage tool reported no line of the original's files")
		default:
			line, measured = CoverageLine(cov), cov
		}
	}
	with := func(text string) string {
		if line == "" {
			return text
		}
		return line + "; " + text
	}
	if casesErr != nil {
		return fail("coverage", with(fmt.Sprintf("%s is not read: %v", core.CasesFile, casesErr))), measured
	}
	// An export the repository's decisions waive, or a person bound by hand, needs no case
	// (rust-anything's coverage_check); a decisions file that cannot be read fails the check
	// rather than waiving nothing or everything.
	waived := map[string]bool{}
	if root, err := m.OriginalRoot(moduleDir); err == nil {
		ids, err := standing.WaivedIDs(root)
		if err != nil {
			return fail("coverage", with(fmt.Sprintf("the waived obligations could not be read: %v", err))), measured
		}
		waived = ids
		if _, err := os.Stat(filepath.Join(root, evidence.BindingsFile)); err == nil {
			_, bound, err := standing.CheckAndBound(root)
			if err != nil {
				return fail("coverage", with(fmt.Sprintf("the obligations bound by hand could not be read: %v", err))), measured
			}
			for _, id := range bound {
				waived[id] = true
			}
		}
	}
	files := map[string]string{}
	for _, e := range m.Exports {
		files[e.Name] = e.File
	}
	for _, c := range m.Classes {
		files[c.Name] = c.File
	}
	var missing []string
	for _, name := range exportsWithoutCase(m, cases) {
		if !waived["export:"+strings.ReplaceAll(files[name], `\`, "/")+"#"+name] {
			missing = append(missing, name)
		}
	}
	if len(missing) == 0 {
		if line == "" {
			return pass("coverage", "every export has a recorded case"), measured
		}
		return pass("coverage", line), measured
	}
	named := missing
	if len(named) > coverageListed {
		named = append(append([]string(nil), missing[:coverageListed]...), fmt.Sprintf("and %d more", len(missing)-coverageListed))
	}
	return Check{Name: "coverage", Status: Fail,
		Detail: with(fmt.Sprintf("%d of the unit's exports have no recorded case: %s", len(missing), strings.Join(named, ", "))),
		Fix:    fmt.Sprintf("%s record %s with an input for each export listed (`--inputs <file>`), or keep the function in the original", core.Name, moduleDir)}, measured
}
