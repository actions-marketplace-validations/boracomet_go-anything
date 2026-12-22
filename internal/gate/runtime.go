package gate

import (
	"bufio"
	"fmt"
	"go/ast"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// SpawnsMarker excuses a line that starts a process because the original does:
// `// SPAWNS: <why>`.
const SpawnsMarker = "SPAWNS:"

// What in the original's source says it starts other programs. A port may start one only where
// the original does, so the marker means nothing next to an original with none of these.
var originalSpawns = []string{
	"child_process", "execSync", "execFile", "subprocess", "os.system", "os.popen", "os.spawn",
	"os/exec", "exec.Command", "ProcessBuilder", "getRuntime().exec", "IO.popen", "Open3",
	"shell_exec", "proc_open", "Process.Start", "Start-Process", "popen(",
}

// Imports that load or run something other than the port's own Go: a foreign-function
// interface, an embedded interpreter, a WebAssembly runtime. A port that embeds the original in
// one of them answers the recorded cases by running the original.
var runtimeImports = map[string]string{
	"plugin":                                  "loads Go code at run time",
	"github.com/ebitengine/purego":            "loads a shared library at run time",
	"github.com/dop251/goja":                  "embeds a JavaScript interpreter",
	"github.com/robertkrimen/otto":            "embeds a JavaScript interpreter",
	"github.com/go-python/cpy3":               "embeds CPython",
	"github.com/DataDog/go-python3":           "embeds CPython",
	"github.com/go-python/gopy":               "embeds CPython",
	"go.starlark.net/starlark":                "embeds an interpreter",
	"github.com/tetratelabs/wazero":           "runs WebAssembly",
	"github.com/wasmerio/wasmer-go/wasmer":    "runs WebAssembly",
	"github.com/bytecodealliance/wasmtime-go": "runs WebAssembly",
}

// Strings that look up where the module or its repository lives, to reach the original or the
// recording from there.
var locationStrings = map[string]bool{"GO_ANYTHING_REPO": true, "GOMOD": true, "GOFILE": true}

// spawnSelectors are the functions that start a process, by package path and name; every use of
// a package in spawnPackages counts.
var (
	spawnPackages = map[string]bool{"os/exec": true}
	spawnFuncs    = map[string]map[string]bool{
		"os":                    {"StartProcess": true},
		"syscall":               {"Exec": true, "ForkExec": true, "StartProcess": true},
		"golang.org/x/sys/unix": {"Exec": true, "ForkExec": true},
	}
)

// spawnSites lists where a file starts another program, as (line, what).
func spawnSites(f *goFile) (lines []int, whats []string) {
	if f.AST == nil {
		return
	}
	alias, byPath := importAliases(f)
	used := map[string]bool{}
	ast.Inspect(f.AST, func(n ast.Node) bool {
		sel, ok := n.(*ast.SelectorExpr)
		if !ok {
			return true
		}
		id, ok := sel.X.(*ast.Ident)
		if !ok {
			return true
		}
		path, ok := alias[id.Name]
		if !ok {
			return true
		}
		switch {
		case spawnPackages[path]:
			used[path] = true
			lines = append(lines, f.line(sel.Pos()))
			whats = append(whats, path+"."+sel.Sel.Name)
		case spawnFuncs[path][sel.Sel.Name]:
			lines = append(lines, f.line(sel.Pos()))
			whats = append(whats, lastElem(path)+"."+sel.Sel.Name)
		}
		return true
	})
	// Imported and not used by name (a dot import, say): the import itself is the site.
	for path := range spawnPackages {
		if imp, ok := byPath[path]; ok && !used[path] {
			lines = append(lines, f.line(imp.Pos()))
			whats = append(whats, "import of "+path)
		}
	}
	return
}

// spawnsCheck: the port does not start other programs. A port that runs the original for its
// answer passes every recorded case, and `diff` cannot tell: the answers are right. Starting a
// process where the original does stays possible, marked `// SPAWNS: <why>`, and only counts
// when the original's source starts processes too.
func spawnsCheck(files []*goFile, original string) Check {
	origSpawns := false
	for _, t := range originalSpawns {
		if strings.Contains(original, t) {
			origSpawns = true
			break
		}
	}
	var found []string
	for _, f := range production(files) {
		lines, whats := spawnSites(f)
		for i, line := range lines {
			if origSpawns {
				if marked, _ := f.reasonMarkerAny(SpawnsMarker, line); marked {
					continue
				}
			}
			found = append(found, fmt.Sprintf("%s (%s:%d)", whats[i], f.Rel, line))
		}
	}
	sort.Strings(found)
	if len(found) == 0 {
		return pass("spawns", "the port starts no other program")
	}
	return Check{Name: "spawns", Status: Fail,
		Detail: fmt.Sprintf("the port starts another program: %s. A port that runs the original for its answer is not a port. Where the original starts that process too, mark the line `// %s <why>`; that counts only when the original's source starts processes", strings.Join(found, ", "), SpawnsMarker),
		Fix:    "compute the results in Go: a port that starts the original, loads its code or reads the recording only repeats what it was shown"}
}

// reasonMarkerAny is like reasonMarker but accepts the marker without a reason, as `// SPAWNS:`
// has always been written.
func (f *goFile) reasonMarkerAny(marker string, line int) (marked, bare bool) {
	check := func(l int) bool {
		for _, text := range f.comments[l] {
			if strings.Contains(text, marker) {
				return true
			}
		}
		return false
	}
	if check(line) {
		return true, false
	}
	for l := line - 1; f.isLineComment(l); l-- {
		if check(l) {
			return true, false
		}
	}
	return false, false
}

// goModReplaces lists the local paths a go.mod `replace` points at: a path dependency is part
// of the port, so it is read like it.
func goModReplaces(moduleDir string) (paths []string, notes []string) {
	f, err := os.Open(filepath.Join(moduleDir, "go.mod"))
	if err != nil {
		return nil, nil
	}
	defer f.Close()
	inBlock := false
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if i := strings.Index(line, "//"); i >= 0 {
			line = strings.TrimSpace(line[:i])
		}
		switch {
		case line == "replace (":
			inBlock = true
			continue
		case inBlock && line == ")":
			inBlock = false
			continue
		case strings.HasPrefix(line, "replace "):
			line = strings.TrimPrefix(line, "replace ")
		case !inBlock:
			continue
		}
		_, target, ok := strings.Cut(line, "=>")
		if !ok {
			continue
		}
		fields := strings.Fields(target)
		if len(fields) == 0 {
			continue
		}
		p := fields[0]
		if strings.HasPrefix(p, "./") || strings.HasPrefix(p, "../") || filepath.IsAbs(p) {
			abs := p
			if !filepath.IsAbs(p) {
				abs = filepath.Join(moduleDir, p)
			}
			paths = append(paths, filepath.Clean(abs))
			notes = append(notes, fmt.Sprintf("path dependency %s is read like the port", p))
		}
	}
	return paths, notes
}

// runtimeCheck: the port runs no program, loads no library, embeds nothing from the recording or
// in the original's language and does not look up where its repository lives. Path
// dependencies (`replace x => ../x`) are read the same way, each from its own folder. In test
// code the same things only note. original is the text of the original's source: an embedded data
// file may hold what it spells out.
func runtimeCheck(moduleDir string, m *core.Manifest, all []*goFile, cases []core.Case, original string) Check {
	files := owned(all)
	rec := loadRecorded(cases)
	exts := sourceExtensions(m.Language)
	var found, notes []string
	testOnly := 0
	scan := func(list []*goFile, base string) {
		for _, f := range list {
			rel := f.Rel
			if base != moduleDir {
				if r, err := filepath.Rel(moduleDir, f.Path); err == nil {
					rel = filepath.ToSlash(r)
				}
			}
			findings := runtimeFindings(f, rel, base, exts, rec, original)
			if f.Test {
				testOnly += len(findings)
				continue
			}
			found = append(found, findings...)
		}
	}
	scan(files, moduleDir)
	deps, depNotes := goModReplaces(moduleDir)
	notes = append(notes, depNotes...)
	seen := map[string]bool{}
	for _, dep := range deps {
		if seen[dep] || len(seen) > 20 {
			continue
		}
		seen[dep] = true
		scan(loadGoFiles(dep, nil), dep)
	}
	if testOnly > 0 {
		notes = append(notes, fmt.Sprintf("%s in tests (not part of the port that runs)", count(testOnly, "such use")))
	}
	found = dedupe(found)
	c := Check{Name: "runtime"}
	if len(found) == 0 {
		c.Detail = "no program started, no library loaded, no file embedded from the recording, nothing looked up outside the module"
		if len(notes) > 0 {
			c.Detail += "; " + strings.Join(notes, "; ")
		}
		return c
	}
	c.Status = Fail
	c.Detail = "the port must compute its results itself, not run or read the original or the recording:\n" + strings.Join(found, "\n")
	if len(notes) > 0 {
		c.Detail += "\n" + strings.Join(notes, "\n")
	}
	c.Fix = "compute the results in Go: a port that starts the original, loads its code or reads the recording only repeats what it was shown"
	return c
}

func runtimeFindings(f *goFile, rel, base string, exts []string, rec *recorded, original string) []string {
	if f.AST == nil {
		return nil
	}
	at := func(line int) string { return fmt.Sprintf("%s:%d", rel, line) }
	var out []string
	lines, whats := spawnSites(f)
	for i, line := range lines {
		out = append(out, fmt.Sprintf("%s starts a program (%s)", at(line), whats[i]))
	}
	alias, byPath := importAliases(f)
	for path, what := range runtimeImports {
		if imp, ok := byPath[path]; ok {
			out = append(out, fmt.Sprintf("%s imports %s, which %s", at(f.line(imp.Pos())), path, what))
		}
	}
	ast.Inspect(f.AST, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.SelectorExpr:
			id, ok := x.X.(*ast.Ident)
			if !ok {
				return true
			}
			switch p := alias[id.Name]; {
			case p == "runtime" && (x.Sel.Name == "Caller" || x.Sel.Name == "Callers"):
				out = append(out, fmt.Sprintf("%s looks up where its source lives (runtime.%s)", at(f.line(x.Pos())), x.Sel.Name))
			case p == "syscall" && (x.Sel.Name == "LoadLibrary" || x.Sel.Name == "LoadDLL" || x.Sel.Name == "NewLazyDLL" || x.Sel.Name == "Dlopen"):
				out = append(out, fmt.Sprintf("%s loads a library at run time (syscall.%s)", at(f.line(x.Pos())), x.Sel.Name))
			}
		case *ast.BasicLit:
			if s := unquote(x.Value); locationStrings[s] {
				out = append(out, fmt.Sprintf("%s looks up where the module or its repository lives (`%s`)", at(f.line(x.Pos())), s))
			}
		}
		return true
	})
	// //go:embed is `include_str!`: a file of the module goes into the binary.
	var embedLines []int
	for l := range f.comments {
		embedLines = append(embedLines, l)
	}
	sort.Ints(embedLines)
	for _, line := range embedLines {
		for _, text := range f.comments[line] {
			if !strings.HasPrefix(text, "//go:embed") {
				continue
			}
			for _, pattern := range embedPatterns(strings.TrimPrefix(text, "//go:embed")) {
				out = append(out, embedFindings(f, at(line), pattern, exts, rec, original)...)
			}
		}
	}
	return out
}

// embedPatterns splits the arguments of a //go:embed directive (space separated, quoted when
// they hold a space).
func embedPatterns(args string) []string {
	var out []string
	for _, field := range strings.Fields(args) {
		field = strings.Trim(field, "\"`")
		if field != "" {
			out = append(out, field)
		}
	}
	return out
}

func embedFindings(f *goFile, where, pattern string, exts []string, rec *recorded, original string) []string {
	for _, name := range recordingFiles {
		if strings.HasSuffix(pattern, name) {
			return []string{fmt.Sprintf("%s embeds the recording (`%s`)", where, pattern)}
		}
	}
	if strings.HasSuffix(pattern, ".jsonl") {
		return []string{fmt.Sprintf("%s embeds the recording (`%s`)", where, pattern)}
	}
	if hasExt(pattern, exts) {
		return []string{fmt.Sprintf("%s embeds `%s`, source in the original's language", where, pattern)}
	}
	matches, _ := filepath.Glob(filepath.Join(filepath.Dir(f.Path), filepath.FromSlash(pattern)))
	for _, m := range matches {
		data, err := os.ReadFile(m)
		if err != nil {
			continue
		}
		if held := rec.valuesIn(string(data), original); held >= literalsFail {
			return []string{fmt.Sprintf("%s embeds `%s`, which holds %d recorded values", where, pattern, held)}
		}
	}
	return nil
}
