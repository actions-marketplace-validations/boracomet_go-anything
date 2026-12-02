package gate

import (
	"errors"
	"fmt"
	"go/ast"
	"go/printer"
	"go/token"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// harnessMissing is the line a check that needs the two sides run says when the harness is not
// there: never a pass, never a silent skip.
func harnessMissing(what string, err error) string {
	return fmt.Sprintf("the record and diff harness is missing, so %s did not run: %v", what, err)
}

const harnessFix = "install the harness (`internal/harness` registers itself with core.SetHarness), then run gate again"

// apiCheck: the port still has the signatures the manifest lists. Every export is a top-level
// function `port.<GoName>` that takes the export's parameters (and `stdout *strings.Builder`
// after them, when the original prints) and ends its results in `error`.
func apiCheck(m *core.Manifest, files []*goFile) Check {
	funcs := map[string]*ast.FuncDecl{}
	for _, f := range production(files) {
		if f.AST == nil || !strings.HasPrefix(f.Rel, core.PortDir+"/") {
			continue
		}
		for _, d := range f.AST.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil {
				funcs[fd.Name.Name] = fd
			}
		}
	}
	var missing, wrong []string
	var names []string
	for _, e := range m.Exports {
		name := GoName(e.Name)
		names = append(names, name)
		fd, ok := funcs[name]
		if !ok {
			missing = append(missing, name)
			continue
		}
		params := paramTypes(fd)
		want := len(e.Params)
		switch {
		case len(params) == want:
		case len(params) == want+1 && params[len(params)-1] == "*strings.Builder":
		default:
			wrong = append(wrong, fmt.Sprintf("%s takes %d parameters, the manifest lists %d", name, len(params), want))
			continue
		}
		if !returnsError(fd) {
			wrong = append(wrong, name+" does not end its results in `error`")
		}
	}
	var problems []string
	if len(missing) > 0 {
		problems = append(problems, "missing exports: "+strings.Join(missing, ", "))
	}
	problems = append(problems, wrong...)
	if len(problems) > 0 {
		return Check{Name: "api", Status: Fail, Detail: strings.Join(problems, "\n"),
			Fix: "export the missing functions from " + core.PortFile + " with the signatures the manifest lists, then build again"}
	}
	detail := "exports " + strings.Join(names, ", ")
	if len(m.Exports) == 0 {
		detail = "the manifest lists no exports"
	}
	if len(m.Classes) > 0 {
		detail += fmt.Sprintf("; %s in the manifest not checked yet (classes are not in this version)", count(len(m.Classes), "class"))
	}
	return pass("api", detail)
}

// paramTypes spells out the type of every parameter, one entry per parameter.
func paramTypes(fd *ast.FuncDecl) []string {
	var out []string
	for _, field := range fd.Type.Params.List {
		var b strings.Builder
		_ = printer.Fprint(&b, token.NewFileSet(), field.Type)
		n := max(len(field.Names), 1)
		for i := 0; i < n; i++ {
			out = append(out, b.String())
		}
	}
	return out
}

func returnsError(fd *ast.FuncDecl) bool {
	res := fd.Type.Results
	if res == nil || len(res.List) == 0 {
		return false
	}
	id, ok := res.List[len(res.List)-1].Type.(*ast.Ident)
	return ok && id.Name == "error"
}

// summarize groups mismatches by their id, so forty failing cases from one bug read as one
// line, and shows the first few groups.
func summarize(ms []core.Mismatch) string {
	type group struct {
		first core.Mismatch
		n     int
	}
	var order []string
	groups := map[string]*group{}
	for _, m := range ms {
		key := m.ID
		if key == "" {
			key = m.Fn + "|" + m.Where + "|" + m.Path + "|" + m.Kind
		}
		if g, ok := groups[key]; ok {
			g.n++
			continue
		}
		groups[key] = &group{first: m, n: 1}
		order = append(order, key)
	}
	var lines []string
	for i, key := range order {
		if i == 5 {
			lines = append(lines, fmt.Sprintf("%d more distinct differences", len(order)-5))
			break
		}
		g := groups[key]
		line := fmt.Sprintf("%s (case %d): %s", g.first.Fn, g.first.Index, g.first.Where)
		if g.first.Path != "" {
			line += " at " + g.first.Path
		}
		if g.first.Kind != "" {
			line += " (" + g.first.Kind + ")"
		}
		if g.first.Detail != "" {
			line += ": " + g.first.Detail
		}
		if g.n > 1 {
			line += fmt.Sprintf(" [%d cases]", g.n)
		}
		lines = append(lines, line)
	}
	return strings.Join(lines, "\n")
}

// behaviorDetail is what gate says about the cases a recording accepts through
// known-diffs.jsonl: they are cases the port answers differently from the original, each a
// judgement a person made, so they are never counted as plain matches.
func behaviorDetail(matched, total, accepted int) string {
	if accepted == 0 {
		return fmt.Sprintf("%d/%d recorded cases match", matched, total)
	}
	return fmt.Sprintf("%d/%d recorded cases match exactly, %d more accepted as known differences (%s)", matched, total, accepted, core.KnownDiffsFile)
}

// behaviorCheck turns the harness's diff into the behavior line.
func behaviorCheck(moduleDir string, rep *core.DiffReport, err error) Check {
	if err != nil {
		if errors.Is(err, core.ErrNotImplemented) {
			return Check{Name: "behavior", Status: Fail, Detail: harnessMissing("the recorded cases were not replayed against the port", err), Fix: harnessFix}
		}
		return Check{Name: "behavior", Status: Fail, Detail: lastLines(err.Error(), 15)}
	}
	if len(rep.Mismatches) == 0 && rep.Matched+rep.Known == rep.Total {
		return pass("behavior", behaviorDetail(rep.Matched, rep.Total, rep.Known))
	}
	detail := fmt.Sprintf("%d of %d recorded cases differ\n%s", len(rep.Mismatches), rep.Total, summarize(rep.Mismatches))
	if len(rep.Mismatches) == 0 {
		detail = fmt.Sprintf("only %d of %d recorded cases were replayed and matched", rep.Matched+rep.Known, rep.Total)
	}
	return Check{Name: "behavior", Status: Fail, Detail: detail,
		Fix: fmt.Sprintf("%s diff %s to see each mismatch; fix the port, or list an intended difference in %s", core.Name, moduleDir, core.KnownDiffsFile)}
}

// acceptedDiffsCheck is the check that makes accepting known differences a decision: entries
// added since the last passing gate, or more than a tenth of the cases, fail until someone
// names the number with `--accept-known-diffs`. accepted is the cases the diff counted through
// the list. It is nil when the list is empty; a list that cannot be read fails.
func acceptedDiffsCheck(moduleDir string, accepted, total int, base *Baseline, opts Options) *Check {
	entries, err := knownDiffs(moduleDir)
	if err != nil {
		c := fail("accepted diffs", err.Error())
		return &c
	}
	if len(entries) == 0 {
		return nil
	}
	before := 0
	if base != nil && base.KnownDiffs != nil {
		before = *base.KnownDiffs
	}
	added := max(len(entries)-before, 0)
	said := 0
	if opts.AcceptKnownDiffs != nil {
		said = *opts.AcceptKnownDiffs
	}
	acceptedBefore := 0
	if base != nil && base.KnownDiffsAccepted != nil {
		acceptedBefore = *base.KnownDiffsAccepted
	}
	var problems []string
	if added > said {
		nobase := ""
		if base == nil {
			nobase = " (there is no baseline, so every entry counts)"
		}
		problems = append(problems, fmt.Sprintf("%d %s added to %s since the last passing gate%s: each one makes a case that differs count as a match; read them, and if they are meant, run `%s gate %s --accept-known-diffs %d`",
			added, plural(added, "entry was", "entries were"), core.KnownDiffsFile, nobase, core.Name, moduleDir, len(entries)))
	}
	if accepted*10 > total && accepted > max(said, acceptedBefore) {
		problems = append(problems, fmt.Sprintf("%d of %d recorded cases (%d%%) are accepted as known differences, more than a tenth: that is a different port, not an intended change; if it is meant, run `%s gate %s --accept-known-diffs %d`",
			accepted, total, accepted*100/max(total, 1), core.Name, moduleDir, accepted))
	}
	if len(problems) > 0 {
		c := Check{Name: "accepted diffs", Status: Fail, Detail: strings.Join(problems, "\n"),
			Fix: fmt.Sprintf("read each entry of %s; if they are meant, run `%s gate %s --accept-known-diffs <how many>`", core.KnownDiffsFile, core.Name, moduleDir)}
		return &c
	}
	said2 := ""
	if said > 0 {
		said2 = fmt.Sprintf("; %d named by --accept-known-diffs", said)
	}
	c := pass("accepted diffs", fmt.Sprintf("%d of %d cases accepted as known differences, %s in %s%s", accepted, total, count(len(entries), "entry"), core.KnownDiffsFile, said2))
	return &c
}

// staleKnownCheck fails on a known-differences entry that no longer differs: the list cannot
// outlive the differences it explains.
func staleKnownCheck(stale []string) *Check {
	if len(stale) == 0 {
		return nil
	}
	sort.Strings(stale)
	c := Check{Name: "known diffs", Status: Fail,
		Detail: fmt.Sprintf("%s of %s no longer differ%s: remove %s", count(len(stale), "entry"), core.KnownDiffsFile, plural(len(stale), "s", ""), strings.Join(stale, ", ")),
		Fix:    "remove the entries that no longer happen from " + core.KnownDiffsFile}
	return &c
}
