package gate

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/cases"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// What a green gate does not say about the port, because the recording never compared it: the
// error paths no recorded call reached, the files, the network and the programs the original
// touches, and the functions its results hold. rust-anything's `not_compared`.

// notComparedListed is how many places one of these checks writes out: the first ones to look at in
// a unit with many, and all of them in most.
const notComparedListed = 20

// notComparedChecks are the `error cases` check, down to each error path when it passed, then
// `side effects` and, when a recorded result holds a function, `function results`, or when one
// held an instance of a class, `instance results`.
func notComparedChecks(moduleDir string, m *core.Manifest, raised []RaiseSite, errorCases Check) []Check {
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return []Check{errorCases, warn("side effects", "not known: "+err.Error())}
	}
	lines := make([]obligations.RaiseLine, len(raised))
	for i, r := range raised {
		lines[i] = obligations.RaiseLine{Export: r.Export, File: r.File, Line: r.Line, Text: r.Text}
	}
	sources := obligations.ReadUnit(m, root, lines)
	recorded, ok := recordedLines(moduleDir)
	if ok && errorCases.Status == Pass {
		errorCases = errorPathsCheck(moduleDir, root, m, sources, recorded, errorCases)
	}
	out := []Check{errorCases, sideEffectsCheck(m, sources)}
	switch m.Language {
	case core.LangTS:
		if c := functionResultsCheck(recorded); c != nil {
			out = append(out, *c)
		}
	case core.LangPython:
		if c := instanceResultsCheck(moduleDir, root, m); c != nil {
			out = append(out, *c)
		}
	}
	return out
}

// recordedLines is the recording as the evidence rules read it; false when there is none to read.
func recordedLines(moduleDir string) ([]evidence.UnitCase, bool) {
	if recordingNotOpened(moduleDir) != "" {
		return nil, false
	}
	data, err := os.ReadFile(filepath.Join(moduleDir, core.CasesFile))
	if err != nil {
		return nil, false
	}
	return evidence.ParseCases(string(data)), true
}

// listed joins the first of the items and counts the rest.
func listed(items []string, between string) string {
	if more := len(items) - notComparedListed; more > 0 {
		items = append(append([]string(nil), items[:notComparedListed]...), fmt.Sprintf("and %d more", more))
	}
	return strings.Join(items, between)
}

// decidedPaths are the ids a person waived, or bound to a case by hand. A decisions file that
// cannot be read is the coverage check's to fail.
func decidedPaths(root string) map[string]bool {
	ids, err := standing.WaivedIDs(root)
	if err != nil {
		ids = map[string]bool{}
	}
	if _, err := os.Stat(filepath.Join(root, evidence.BindingsFile)); err == nil {
		if _, bound, err := standing.CheckAndBound(root); err == nil {
			for _, id := range bound {
				ids[id] = true
			}
		}
	}
	return ids
}

// errorPathsCheck is check, which says that every function that fails has a failing case, with
// the error paths no recorded call reached: nothing compared the port there. A path whose message
// the rule cannot read is listed as not known and does not warn.
func errorPathsCheck(moduleDir, root string, m *core.Manifest, sources obligations.UnitSources, recorded []evidence.UnitCase, check Check) Check {
	var missed, unknown []evidence.Reach
	for _, r := range evidence.ReachOf(m, root, recorded, sources.Errors) {
		switch r.Kind {
		case evidence.Missed:
			missed = append(missed, r)
		case evidence.Unknown:
			unknown = append(unknown, r)
		}
	}
	if len(missed)+len(unknown) > 0 {
		decided := decidedPaths(root)
		open := func(all []evidence.Reach) (out []evidence.Reach) {
			for _, r := range all {
				if !decided[r.Path.ID] {
					out = append(out, r)
				}
			}
			return out
		}
		missed, unknown = open(missed), open(unknown)
	}
	places := func(all []evidence.Reach, why bool) string {
		lines := make([]string, len(all))
		for i, r := range all {
			lines[i] = r.Path.Site + " " + r.Path.Name + ": " + *r.Path.Detail
			if why {
				lines[i] += ": " + r.Why
			}
		}
		return listed(lines, "\n")
	}
	// A pass prints its first line only, so what is not known is counted there.
	var aside []string
	if len(unknown) > 0 {
		aside = append(aside, "not known whether a recorded call reached "+count(len(unknown), "error path"))
	}
	if len(sources.Unread) > 0 {
		aside = append(aside, "not every error path is listed")
	}
	if len(aside) > 0 && len(missed) == 0 {
		check.Detail += "; " + strings.Join(aside, "; ") + " (`gate --json` says where)"
	}
	if len(missed) > 0 {
		check.Status = Warn
		check.Detail += fmt.Sprintf("\nno recorded call reached %s, so nothing compared the port there:\n%s\nadd an input that gets there to a file, such as %s, and run `%s record %s --inputs <file>`",
			count(len(missed), "error path"), places(missed, false), missed[0].Candidate, core.Name, shellQuote(moduleDir))
		// The registry lists the error paths of these languages, so a person can decide on one.
		if obligations.ReadsCalls(m.Language) {
			check.Detail += fmt.Sprintf("\nif it is not worth a case, run `%s obligations waive %s --reason \"<why>\" --repo .`", core.Name, shellQuote(missed[0].Path.ID))
		}
	}
	if len(unknown) > 0 {
		check.Detail += fmt.Sprintf("\nnot known whether a recorded call reached %s:\n%s", count(len(unknown), "error path"), places(unknown, true))
	}
	if len(sources.Unread) > 0 {
		check.Detail += "\nnot every error path is listed: " + strings.Join(sources.Unread, ", ") + " could not be read whole"
	}
	return check
}

// sideEffectsCheck: the calls the original makes directly that change a file, use the network or
// start a program. Only returned values, errors and printed text are compared, so a port that
// leaves such a call out still matches.
func sideEffectsCheck(m *core.Manifest, sources obligations.UnitSources) Check {
	const name = "side effects"
	unread := strings.Join(sources.Unread, ", ")
	switch {
	case !obligations.ReadsCalls(m.Language):
		return warn(name, fmt.Sprintf("nothing looked for calls that change files, use the network or start programs in %s (direct calls are read in TypeScript, JavaScript and Python only)", m.Language.DisplayName()))
	case len(sources.Outside) == 0 && unread != "":
		return warn(name, "not known: "+unread+" could not be read whole")
	case len(sources.Outside) == 0:
		return pass(name, "found no direct call that changes a file, uses the network or starts a program (direct calls only: what a method of another object, another file or a package does is not read)")
	}
	calls := make([]string, len(sources.Outside))
	for i, o := range sources.Outside {
		calls[i] = fmt.Sprintf("%s:%d %s: `%s` %s", o.File, o.Line, o.Owner, o.Call, o.Effect.Words())
	}
	detail := fmt.Sprintf("the original makes %s whose effect is not compared, so a port that skips it still matches; compare it by hand or with a test of your own (direct calls only):\n%s",
		count(len(calls), "direct call"), listed(calls, "\n"))
	if unread != "" {
		detail += "\nthere can be more: " + unread + " could not be read whole"
	}
	return warn(name, detail)
}

// isFunctionMark: the value is how the recorder writes a function, by its name.
func isFunctionMark(v jsonv.Value) bool {
	if v.Kind() != jsonv.Object || len(v.Members()) != 1 {
		return false
	}
	name, ok := v.Get("$function")
	return ok && name.Kind() == jsonv.String
}

func holdsFunction(v jsonv.Value) bool {
	if isFunctionMark(v) {
		return true
	}
	switch v.Kind() {
	case jsonv.Array:
		for _, x := range v.Items() {
			if holdsFunction(x) {
				return true
			}
		}
	case jsonv.Object:
		members := v.Members()
		// `{"$object": ...}` holds data that only looks like a mark.
		if len(members) == 1 && members[0].Key == "$object" && members[0].Value.Kind() == jsonv.Object {
			members = members[0].Value.Members()
		}
		for _, x := range members {
			if holdsFunction(x.Value) {
				return true
			}
		}
	}
	return false
}

// eachReturn calls visit with every value a recorded call returned: a function's under its name, a
// step's of a scenario as `Class.method`.
func eachReturn(recorded []evidence.UnitCase, visit func(name string, ok jsonv.Value)) {
	note := func(name string, result jsonv.Value) {
		if ok, returned := result.Get("ok"); returned {
			visit(name, ok)
		}
	}
	text := func(v jsonv.Value, key string) string {
		if x, ok := v.Get(key); ok && x.Kind() == jsonv.String {
			return x.Str()
		}
		return ""
	}
	for _, c := range recorded {
		if name := text(c.Value, "fn"); name != "" {
			note(name, c.Value)
			continue
		}
		class := text(c.Value, "class")
		calls, _ := c.Value.Get("calls")
		results, _ := c.Value.Get("results")
		if class == "" || calls.Kind() != jsonv.Array || results.Kind() != jsonv.Array {
			continue
		}
		// The first result is the constructor's.
		for i, step := range calls.Items() {
			if method := text(step, "method"); method != "" && i+1 < len(results.Items()) {
				note(class+"."+method, results.Items()[i+1])
			}
		}
	}
}

// functionResultsCheck: the recorder keeps a function by its name, so a result that is one
// compares nothing and fails, and one inside a result is said. nil when no result holds one.
func functionResultsCheck(recorded []evidence.UnitCase) *Check {
	type returns struct{ functions, all int }
	whole := map[string]*returns{}
	inside := map[string]bool{}
	eachReturn(recorded, func(name string, ok jsonv.Value) {
		if whole[name] == nil {
			whole[name] = &returns{}
		}
		whole[name].all++
		if isFunctionMark(ok) {
			whole[name].functions++
		} else if holdsFunction(ok) {
			inside[name] = true
		}
	})
	var lines []string
	keep := map[string]bool{}
	names := make([]string, 0, len(whole))
	for name := range whole {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		if r := whole[name]; r.functions > 0 {
			lines = append(lines, fmt.Sprintf("`%s` returned a function on %d of its %d recorded returns", name, r.functions, r.all))
			head, _, _ := strings.Cut(name, ".")
			keep["--keep "+head] = true
		}
	}
	said := ""
	if len(inside) > 0 {
		said = listed(quotedKeys(inside), ", ") + " returned data with a function inside: only the function's name is recorded, so what it does is not compared"
	}
	switch {
	case len(lines) > 0:
		detail := listed(lines, "\n") + "\nonly the function's name is recorded, so a port that returns any function with that name would match"
		if said != "" {
			detail += "\n" + said
		}
		return &Check{Name: "function results", Status: Fail, Detail: detail,
			Fix: "keep it in the original: bridge the unit again with `--force " + strings.Join(sortedKeys(keep), " ") + "` (port/port.go stays) and record again"}
	case said != "":
		c := warn("function results", said)
		return &c
	}
	return nil
}

// almostOnlyErrors is a note for each export that returned a value on at most one in twenty of
// its recorded calls: a matching recording says little about the values it returns.
func almostOnlyErrors(moduleDir string, m *core.Manifest) []string {
	recorded, err := cases.Read(moduleDir)
	if err != nil {
		return nil
	}
	exported := map[string]bool{}
	for _, e := range m.Exports {
		exported[e.Name] = true
	}
	var out []string
	for _, s := range cases.AlmostOnlyErrors(cases.Summaries(recorded)) {
		if exported[s.Name] {
			out = append(out, fmt.Sprintf("`%s` was compared almost only on errors: %d of its %s returned a value", s.Name, s.Cases-s.Threw, count(s.Cases, "recorded call")))
		}
	}
	return out
}
