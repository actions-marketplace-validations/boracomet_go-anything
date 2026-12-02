package profile

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/lang/ts"
	"github.com/boracomet/go-anything/internal/risks"
)

// batchNote ends the advice to batch: `bridge --batch` is not built yet.
const batchNote = "`--batch` is not built in go-anything yet: until it is, port the caller with it."

// unitRef is the analyzed unit that holds a function, and whether it may move to Go.
type unitRef struct {
	id       string
	portable bool
}

// exportInfo is an exported function of a hot file, read and judged as `bridge` reads and judges
// it: kept is why `bridge` leaves it in the source language, empty when it can cross.
type exportInfo struct {
	name   string
	line   int
	params []string
	kept   string
}

// judgeExports reads the exported functions of one file the way `bridge` reads a unit made of
// that file: each with the reason `bridge` would keep it in the source language.
func judgeExports(root string, l core.Lang, file string) []exportInfo {
	p, err := core.PluginFor(l)
	if err != nil {
		return nil
	}
	ue, err := p.Exports(root, file)
	if err != nil || ue == nil {
		return nil
	}
	// Every function with its parameters, kept ones included: Kept carries only the reason.
	var fns []lang.Fn
	if data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(file))); err == nil {
		switch l {
		case core.LangPython:
			fns, _ = python.FileExports(file, data)
		case core.LangTS:
			fns = ts.ExportedFunctions(file, string(data))
		}
	}
	paramsOf := func(name string, line int) []string {
		var byName []string
		found := false
		for _, f := range fns {
			if f.Name != name {
				continue
			}
			if f.Line == line {
				return paramNames(f.Params)
			}
			if !found {
				byName, found = paramNames(f.Params), true
			}
		}
		return byName
	}
	var out []exportInfo
	for _, e := range ue.Exports {
		out = append(out, exportInfo{name: e.Name, line: e.Line, params: paramNames(e.Params)})
	}
	for _, k := range ue.Kept {
		if strings.HasPrefix(k.Reason, "class: ") {
			continue
		}
		out = append(out, exportInfo{name: k.Name, line: k.Line, params: paramsOf(k.Name, k.Line), kept: k.Reason})
	}
	return out
}

func paramNames(ps []core.Param) []string {
	names := make([]string, 0, len(ps))
	for _, p := range ps {
		names = append(names, p.Name)
	}
	return names
}

// findExport is the export `name` at `line`, else the first of that name.
func findExport(list []exportInfo, name string, line int) *exportInfo {
	for i := range list {
		if list[i].name == name && list[i].line == line {
			return &list[i]
		}
	}
	for i := range list {
		if list[i].name == name {
			return &list[i]
		}
	}
	return nil
}

// compiledIn finds every Python function in the repository that a decorator compiles.
func compiledIn(root string, l core.Lang) []Compiled {
	if l != core.LangPython {
		return nil
	}
	ws, err := python.Plugin{}.Discover(root)
	if err != nil {
		return nil
	}
	var out []Compiled
	for _, f := range ws.Files {
		if f.Kind != lang.Source {
			continue
		}
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(f.Path)))
		if err != nil {
			continue
		}
		for _, c := range risks.PythonCompiled(string(data)) {
			out = append(out, Compiled{Name: c.Name, File: f.Path, Line: c.Line, By: c.Compiler})
		}
	}
	return out
}

// pythonBody is the body of the Python function `name` defined at or just after `line`.
func pythonBody(text, name string, line int) (string, bool) {
	lines := strings.Split(text, "\n")
	start := max(line-1, 0)
	indent := func(l string) int { return len(l) - len(strings.TrimLeft(l, " \t")) }
	def := -1
	for i := start; i < min(len(lines), start+20); i++ {
		t := strings.TrimLeft(lines[i], " \t")
		d, ok := strings.CutPrefix(t, "def ")
		if !ok {
			d, ok = strings.CutPrefix(t, "async def ")
		}
		if ok && strings.HasPrefix(d, name) && strings.HasPrefix(strings.TrimLeft(d[len(name):], " \t"), "(") {
			def = i
			break
		}
	}
	if def < 0 {
		return "", false
	}
	base := indent(lines[def])
	var body []string
	for _, l := range lines[def+1:] {
		if strings.TrimSpace(l) != "" && indent(l) <= base {
			break
		}
		body = append(body, l)
	}
	return strings.Join(body, "\n"), true
}

func isIdentChar(c rune) bool {
	return c == '_' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c > 127
}

// callsFn reports whether the body calls `name(` as a whole word.
func callsFn(body, name string) bool {
	needle := name + "("
	for from := 0; ; {
		i := strings.Index(body[from:], needle)
		if i < 0 {
			return false
		}
		i += from
		if i == 0 {
			return true
		}
		r := []rune(body[:i])
		if !isIdentChar(r[len(r)-1]) {
			return true
		}
		from = i + 1
	}
}

// compiledAdvice is the advice for a hot function that is compiled already, or that calls
// compiled code; ok is false when it is neither.
func compiledAdvice(root string, h *Hot, compiled []Compiled) (string, bool) {
	for _, c := range compiled {
		if c.File == h.File && c.Name == h.Name {
			return fmt.Sprintf("Already compiled by %s (`%s:%d`): a Go port is unlikely to run it much faster. "+
				"Port it for a pure Go app, not for speed.", c.By, c.File, c.Line), true
		}
	}
	data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(h.File)))
	if err != nil {
		return "", false
	}
	body, ok := pythonBody(string(data), h.Name, h.Line)
	if !ok {
		return "", false
	}
	var called []Compiled
	for _, c := range compiled {
		if callsFn(body, c.Name) {
			called = append(called, c)
		}
	}
	if len(called) == 0 {
		return "", false
	}
	names := make([]string, len(called))
	for i, c := range called {
		names[i] = "`" + c.Name + "`"
	}
	first := called[0]
	return fmt.Sprintf("%s It calls %s compiled by %s (`%s:%d`): the profiler counts that compiled time here, so "+
		"porting this may gain little; port the Python around those calls, or measure without them.",
		h.Advice, strings.Join(names, ", "), first.By, first.File, first.Line), true
}

// isTopLevel reports whether a function is a file's top level: Python's `<module>`, Node's module
// function on line 1.
func isTopLevel(name string, line int) bool {
	return name == "<module>" || (line == 1 && anonymous(name))
}

// pascal is a name in PascalCase: `fuzzy_score` is `FuzzyScore`.
func pascal(name string) string {
	var b strings.Builder
	up := true
	for _, c := range name {
		switch {
		case c == '_' || c == '-':
			up = true
		case up:
			b.WriteString(strings.ToUpper(string(c)))
			up = false
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

// buildReport turns the functions the profiler found into the report: it maps each hot function
// to its unit, judges whether it can cross the bridge, and says what to do about it.
func buildReport(root string, l core.Lang, command []string, functions map[key]*acc, unownedMs, totalMs float64) *Report {
	if !(totalMs > 0) {
		totalMs = 0
	}
	var analysis *analyze.Report
	if r, err := analyze.Run(root, analyze.Options{Lang: l}); err == nil {
		analysis = r
	}
	unitOf := func(file string) *unitRef {
		if analysis == nil {
			return nil
		}
		for _, u := range analysis.Units {
			for _, f := range u.Files {
				if f == file {
					return &unitRef{u.ID, u.Status != analyze.Keep && u.Status != analyze.Blocked}
				}
			}
		}
		return nil
	}
	keys := sortedKeys(functions)
	// Each hot file's exported functions, read and judged once.
	judged := map[string][]exportInfo{}
	for _, k := range keys {
		a := functions[k]
		if _, done := judged[k.file]; !done && inRepo(root, k.file) && totalMs > 0 && a.totalMs/totalMs >= 0.01 {
			judged[k.file] = judgeExports(root, l, k.file)
		}
	}
	repoSelf := 0.0
	for _, k := range keys {
		if inRepo(root, k.file) {
			repoSelf += functions[k].selfMs
		}
	}
	callsIn := map[string][]spawnCall{}
	var childProcesses []ChildProcess
	spawned := 0.0
	for _, k := range keys {
		a := functions[k]
		spawned += a.spawnMs
		if !(totalMs > 0 && a.spawnMs/totalMs >= 0.01) {
			continue
		}
		calls, ok := callsIn[k.file]
		if !ok {
			calls = spawnCallsIn(root, l, k.file)
			callsIn[k.file] = calls
		}
		line, program := k.line, (*string)(nil)
		if ln, prog, found := spawnSite(calls, k.name, k.line); found {
			line, program = ln, prog
		}
		childProcesses = append(childProcesses, ChildProcess{
			Command:  program,
			File:     k.file,
			Line:     line,
			Function: k.name,
			Ms:       Float(a.spawnMs),
			Share:    Float(100 * a.spawnMs / totalMs),
		})
	}
	sort.SliceStable(childProcesses, func(i, j int) bool { return childProcesses[i].Ms > childProcesses[j].Ms })
	// Every wait counts once, at the frame that starts it, so the parts add up to the whole.
	childPct := 0.0
	if totalMs > 0 {
		childPct = min(100*(unownedMs+spawned)/totalMs, 100)
	}
	if childPct < 1 {
		childPct = 0
	}

	var hot []Hot
	for _, k := range keys {
		a := functions[k]
		if !(inRepo(root, k.file) && totalMs > 0 && a.totalMs/totalMs >= 0.01) {
			continue
		}
		hot = append(hot, hotFunction(root, l, k, a, totalMs, unitOf(k.file), findExport(judged[k.file], k.name, k.line)))
	}
	sort.SliceStable(hot, func(i, j int) bool { return hot[i].TotalMs > hot[j].TotalMs })
	compiled := compiledIn(root, l)
	for i := range hot {
		if advice, ok := compiledAdvice(root, &hot[i], compiled); ok {
			hot[i].Advice = advice
		}
	}
	repoPct := 0.0
	if totalMs > 0 && repoSelf > 0 {
		repoPct = min(100*repoSelf/totalMs, 100)
	}
	return &Report{
		Schema:         Schema,
		Language:       l,
		Command:        append([]string(nil), command...),
		TotalMs:        Float(totalMs),
		RepoPct:        Float(repoPct),
		Hot:            hot,
		Compiled:       compiled,
		ChildPct:       Float(childPct),
		ChildProcesses: childProcesses,
	}
}
