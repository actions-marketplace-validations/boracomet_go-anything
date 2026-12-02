package profile

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func write(t *testing.T, root, rel, text string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func tmp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func k(file, name string, line int) key { return key{file, name, line} }

func mk(total float64) *acc { return &acc{selfMs: total, totalMs: total} }

func hotNamed(t *testing.T, r *Report, name string) *Hot {
	t.Helper()
	for i := range r.Hot {
		if r.Hot[i].Name == name {
			return &r.Hot[i]
		}
	}
	t.Fatalf("no hot function %q in %+v", name, r.Hot)
	return nil
}

func TestAFileAsTheRootIsRefusedBeforeTheWorkloadRuns(t *testing.T) {
	dir := tmp(t)
	write(t, dir, "package.json", "{}")
	file := filepath.Join(dir, "package.json")
	_, err := Profile(context.Background(), file, []string{"node", "-e", "1"}, "")
	want := file + " is a file; `profile` takes the folder of the repository"
	if err == nil || err.Error() != want {
		t.Fatalf("got %v, want %q", err, want)
	}
}

func TestAMissingFolderIsNoFolderNotAnOSError(t *testing.T) {
	missing := filepath.Join(tmp(t), "missing")
	_, err := Profile(context.Background(), missing, []string{"python3", "x.py"}, "")
	if err == nil || err.Error() != "no folder "+missing {
		t.Fatalf("got %v", err)
	}
}

func TestNoWorkloadIsSaid(t *testing.T) {
	_, err := Profile(context.Background(), tmp(t), nil, "")
	if err == nil || !strings.Contains(err.Error(), "give the workload to run after `--`") {
		t.Fatalf("got %v", err)
	}
}

func TestLanguagesNotProfiledNameTheProfilerToUse(t *testing.T) {
	for lang, want := range map[core.Lang]string{
		core.LangPHP:        "`profile` does not run PHP workloads yet; use SPX",
		core.LangJava:       "`profile` does not run Java workloads yet; use JFR",
		core.LangRuby:       "`profile` does not run Ruby workloads yet; use `stackprof`",
		core.LangC:          "for C, use `perf record -g`",
		core.LangSwift:      "Instruments' Time Profiler",
		core.LangCSharp:     "dotnet-trace",
		core.LangPowerShell: "Measure-Command",
		core.LangKotlin:     "JFR",
	} {
		_, err := Profile(context.Background(), tmp(t), []string{"x"}, lang)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: got %v, want it to contain %q", lang, err, want)
		}
	}
	_, err := ProfileFor(context.Background(), "go", tmp(t), []string{"swift", "main.swift"}, core.LangSwift)
	if err == nil || !strings.Contains(err.Error(), "`go` does not run Swift workloads yet") || strings.Contains(err.Error(), "`profile` does not run") {
		t.Fatalf("got %v", err)
	}
}

func TestPythonNeedsTheInterpreter(t *testing.T) {
	root := tmp(t)
	write(t, root, "pyproject.toml", "[project]\nname = \"x\"\n")
	_, err := Profile(context.Background(), root, []string{"node", "x.js"}, core.LangPython)
	if err == nil || !strings.Contains(err.Error(), "for Python, give the interpreter and script") {
		t.Fatalf("got %v", err)
	}
}

func TestCompiledCodeChangesTheAdvice(t *testing.T) {
	root := tmp(t)
	write(t, root, "pyproject.toml", "[project]\nname = \"sim\"\n")
	write(t, root, "sim/physics.py", "from numba import njit\n\n@njit(cache=True)\ndef step(x, dt):\n    return x + dt\n\n"+
		"def run(xs):\n    out = []\n    for x in xs:\n        out.append(step(x, 0.1))\n    return out\n\n"+
		"def other(xs):\n    return [x * 2 for x in xs]\n")
	compiled := compiledIn(root, core.LangPython)
	if len(compiled) != 1 || compiled[0].Name != "step" || compiled[0].Line != 4 || compiled[0].By != "numba" {
		t.Fatalf("compiled = %+v", compiled)
	}
	hot := func(name string, line int) *Hot {
		return &Hot{Name: name, File: "sim/physics.py", Line: line, Advice: "Port it."}
	}
	own, ok := compiledAdvice(root, hot("step", 3), compiled)
	if !ok || !strings.HasPrefix(own, "Already compiled by numba (`sim/physics.py:4`)") {
		t.Fatal(own)
	}
	caller, ok := compiledAdvice(root, hot("run", 7), compiled)
	if !ok || !strings.HasPrefix(caller, "Port it. It calls `step` compiled by numba") {
		t.Fatal(caller)
	}
	if _, ok := compiledAdvice(root, hot("other", 13), compiled); ok {
		t.Fatal("other calls nothing compiled")
	}
	if len(compiledIn(root, core.LangTS)) != 0 {
		t.Fatal("TS has no compiled decorators")
	}
}

func TestFunctionsBridgeKeepsInJSAreNotOfferedForPorting(t *testing.T) {
	root := tmp(t)
	write(t, root, "package.json", `{"name":"demo","type":"module"}`)
	write(t, root, "lib.ts", "export function sumBy<T>(items: T[], pick: (item: T) => number): number {\n  let s = 0;\n  for (const it of items) s += pick(it);\n  return s;\n}\nexport function double(n: number): number { return n * 2; }\n")
	write(t, root, "plug.js", "export function each(items, visit) { for (const it of items) visit(it); }\nexport function half(n) { return n / 2; }\n")
	write(t, root, "plug.d.ts", "export declare function each<T>(items: T[], visit: (item: T) => void): void;\nexport declare function half(n: number): number;\n")
	fns := map[key]*acc{
		k("lib.ts", "sumBy", 1):  mk(60),
		k("plug.js", "each", 1):  mk(20),
		k("plug.js", "half", 2):  mk(10),
		k("lib.ts", "double", 6): mk(5),
	}
	r := buildReport(root, core.LangTS, []string{"node", "bench.mjs"}, fns, 0, 100)
	for _, name := range []string{"sumBy", "each"} {
		h := hotNamed(t, r, name)
		if h.JSOnly == nil || *h.JSOnly != "takes or returns a function" {
			t.Errorf("%s: js_only = %v", name, h.JSOnly)
		}
		if !strings.HasPrefix(h.Advice, "Hot, but `bridge` keeps `"+name+"` in TypeScript/JavaScript: takes or returns a function.") {
			t.Errorf("%s: %s", name, h.Advice)
		}
	}
	for _, name := range []string{"half", "double"} {
		h := hotNamed(t, r, name)
		if h.JSOnly != nil || !strings.HasPrefix(h.Advice, "Hot and exported by") {
			t.Errorf("%s: %v %s", name, h.JSOnly, h.Advice)
		}
	}
}

func pyProject(t *testing.T) string {
	root := tmp(t)
	write(t, root, "pyproject.toml", "[project]\nname = \"demo\"\nversion = \"0.1.0\"\n")
	write(t, root, "demo/__init__.py", "")
	return root
}

func TestAPythonGeneratorIsNotOfferedForPorting(t *testing.T) {
	root := pyProject(t)
	write(t, root, "demo/mod.py", "def squares(xs):\n    for x in xs:\n        yield x * x\n\n\ndef collatz(n):\n    steps = 0\n    while n != 1:\n        n = n // 2 if n % 2 == 0 else 3 * n + 1\n        steps += 1\n    return steps\n")
	fns := map[key]*acc{k("demo/mod.py", "squares", 1): mk(60), k("demo/mod.py", "collatz", 6): mk(30)}
	r := buildReport(root, core.LangPython, []string{"python3", "bench.py"}, fns, 0, 100)
	sq := hotNamed(t, r, "squares")
	if sq.JSOnly == nil || !strings.HasPrefix(*sq.JSOnly, "generator") {
		t.Fatalf("js_only = %v", sq.JSOnly)
	}
	if !strings.HasPrefix(sq.Advice, "Hot, but `bridge` keeps `squares` in Python: generator") {
		t.Fatal(sq.Advice)
	}
	if c := hotNamed(t, r, "collatz"); c.JSOnly != nil || !strings.HasPrefix(c.Advice, "Hot and exported by") {
		t.Fatalf("%v %s", c.JSOnly, c.Advice)
	}
}

func TestARedefinedPythonFunctionIsJudgedByTheDefinitionThatRan(t *testing.T) {
	root := pyProject(t)
	write(t, root, "demo/mod.py", "def calc(xs):\n    for x in xs:\n        yield x * x\n\n\ndef calc(n):\n    steps = 0\n    while n != 1:\n        n = n // 2 if n % 2 == 0 else 3 * n + 1\n        steps += 1\n    return steps\n")
	r := buildReport(root, core.LangPython, []string{"python3", "bench.py"}, map[key]*acc{k("demo/mod.py", "calc", 6): mk(90)}, 0, 100)
	if c := hotNamed(t, r, "calc"); c.JSOnly != nil {
		t.Fatalf("js_only = %v: %s", *c.JSOnly, c.Advice)
	}
}

func TestFramesOutsideUserCodeAreDropped(t *testing.T) {
	root := "/repo"
	for _, f := range []string{"node:internal/main", "file:///repo/node_modules/x/index.js", "/usr/lib/python3.13/json/__init__.py"} {
		if got, ok := relative(root, f); ok {
			t.Errorf("%s kept as %s", f, got)
		}
	}
	if got, ok := relative(root, "file:///repo/src/fuzzy.ts"); !ok || got != "src/fuzzy.ts" {
		t.Errorf("got %q %v", got, ok)
	}
	// A workload script elsewhere is user code, shown with its full path.
	if got, ok := relative(root, "/tmp/bench.ts"); !ok || got != "/tmp/bench.ts" {
		t.Errorf("got %q %v", got, ok)
	}
	if !inRepo(root, "src/fuzzy.ts") || inRepo(root, "/tmp/bench.ts") {
		t.Error("inRepo")
	}
}

func TestWindowsFileURLsResolveAgainstTheProjectRoot(t *testing.T) {
	root := "C:/repo"
	if got, ok := relative(root, "file:///C:/repo/src/fuzzy.ts"); !ok || got != "src/fuzzy.ts" {
		t.Errorf("got %q %v", got, ok)
	}
	if _, ok := relative(root, "file:///C:/repo/node_modules/x/index.js"); ok {
		t.Error("node_modules kept")
	}
	bench := "file:///C:/Users/me/AppData/Local/Temp/bench.mjs"
	if got, ok := relative(root, bench); !ok || got != "C:/Users/me/AppData/Local/Temp/bench.mjs" {
		t.Errorf("got %q %v", got, ok)
	}
	if got, _ := fileURLPath("file:///C:/My%20Repo/a.ts", root); got != "C:/My Repo/a.ts" {
		t.Errorf("got %q", got)
	}
	if got, _ := fileURLPath("file:///repo/a.ts", root); got != "/repo/a.ts" {
		t.Errorf("got %q", got)
	}
}

func TestAUnixRootThatLooksLikeADrivePathKeepsItsLeadingSlash(t *testing.T) {
	root := "/C:/repo"
	if got, ok := relative(root, "file:///C:/repo/src/a.ts"); !ok || got != "src/a.ts" {
		t.Errorf("got %q %v", got, ok)
	}
	if got, _ := fileURLPath("file:///C:/repo/src/a.ts", root); got != "/C:/repo/src/a.ts" {
		t.Errorf("got %q", got)
	}
}

func TestADriveLookingFolderInsideAUnixRootStaysInTheRepository(t *testing.T) {
	root := tmp(t)
	write(t, root, "C:/src/hot.mjs", "")
	got, ok := relative(root, "file://"+root+"/C:/src/hot.mjs")
	if !ok || got != "C:/src/hot.mjs" || !inRepo(root, got) {
		t.Fatalf("got %q %v", got, ok)
	}
	other, ok := relative(root, "file:///C:/Users/me/bench.mjs")
	if !ok || other != "/C:/Users/me/bench.mjs" || inRepo(root, "C:/Users/me/bench.mjs") {
		t.Fatalf("got %q %v", other, ok)
	}
}

func TestARelativeScriptPathUnderTheRepositoryIsKept(t *testing.T) {
	root := tmp(t)
	write(t, root, "bench.py", "")
	for in, want := range map[string]string{"bench.py": "bench.py", "./bench.py": "bench.py"} {
		if got, ok := relative(root, in); !ok || got != want {
			t.Errorf("%s: got %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"missing.py", "<frozen runpy>", "~"} {
		if _, ok := relative(root, in); ok {
			t.Errorf("%s kept", in)
		}
	}
}

func TestRuntimeLibraryPathsAreMatchedByComponent(t *testing.T) {
	root := "/repo"
	for in, want := range map[string]string{
		"/repo/lib64/python3_tools/work.py": "lib64/python3_tools/work.py",
		"/repo/lib/python3_tools/work.py":   "lib/python3_tools/work.py",
	} {
		if got, ok := relative(root, in); !ok || got != want {
			t.Errorf("%s: got %q %v", in, got, ok)
		}
	}
	for _, in := range []string{"/usr/lib64/python3.12/subprocess.py", "/usr/lib/python3.9/os.py",
		"/usr/lib/python3/dist-packages/yaml/__init__.py", "/usr/lib/python3/apt/package.py"} {
		if _, ok := relative(root, in); ok {
			t.Errorf("%s kept", in)
		}
	}
}

func TestEncodedPathsInTheRepository(t *testing.T) {
	root := "/repo/work area"
	p := &cpuProfile{StartTime: 0, EndTime: 10_000, Samples: []int{1},
		Nodes: []cpuNode{nodeOf(1, "hot", "file:///repo/work%20area/step%23one%25.mjs", 0, 1)}}
	fns := map[key]*acc{}
	mergeCPUProfile(root, p, fns, new(float64))
	if fns[k("step#one%.mjs", "hot", 0)] == nil {
		t.Fatalf("%v", sortedKeys(fns))
	}
	if got, ok := relative(root, "/repo/work area/step%20.mjs"); !ok || got != "step%20.mjs" {
		t.Errorf("got %q %v", got, ok)
	}
}

func nodeOf(id uint64, name, url string, line int64, hits float64, children ...uint64) cpuNode {
	n := cpuNode{ID: id, HitCount: hits, Children: children}
	n.CallFrame.FunctionName = name
	n.CallFrame.URL = url
	n.CallFrame.LineNumber = line - 1
	return n
}

func TestCPUProfileTimesAndCallers(t *testing.T) {
	f := "file:///repo/src/search.ts"
	p := &cpuProfile{EndTime: 10_000, Samples: make([]int, 10), Nodes: []cpuNode{
		nodeOf(1, "(root)", "", 0, 0, 2),
		nodeOf(2, "matched", f, 9, 1, 3),
		nodeOf(3, "", f, 10, 1, 4),
		nodeOf(4, "fuzzyScore", f, 2, 5, 5),
		nodeOf(5, "fuzzyScore", f, 2, 3),
	}}
	fns := map[key]*acc{}
	if ms := mergeCPUProfile("/repo", p, fns, new(float64)); ms != 10 {
		t.Fatalf("ms = %v", ms)
	}
	fuzzy := fns[k("src/search.ts", "fuzzyScore", 2)]
	if fuzzy.selfMs != 8 || fuzzy.totalMs != 8 {
		t.Errorf("recursion counts once: %v %v", fuzzy.selfMs, fuzzy.totalMs)
	}
	if len(fuzzy.callers) != 1 || fuzzy.callers[k("src/search.ts", "matched", 9)] == nil {
		t.Errorf("the caller is the named function, not the callback: %v", fuzzy.callers)
	}
	if fns[k("src/search.ts", "matched", 9)].totalMs != 10 {
		t.Error("matched total")
	}
	if fns[k("src/search.ts", "(anonymous):10", 10)] == nil {
		t.Error("anonymous callback missing")
	}
}

func TestCPUProfileBlockingChildProcessesGoToTheCaller(t *testing.T) {
	f, cp := "file:///repo/lib.js", "node:child_process"
	p := &cpuProfile{EndTime: 10_000, Samples: make([]int, 10), Nodes: []cpuNode{
		nodeOf(1, "(root)", "", 0, 0, 2),
		nodeOf(2, "main", f, 1, 0, 3, 6, 7),
		nodeOf(3, "runAll", f, 3, 0, 4),
		nodeOf(4, "", f, 4, 0, 8),
		nodeOf(8, "execSync", cp, 945, 0, 5),
		nodeOf(5, "spawnSync", cp, 823, 6),
		nodeOf(6, "crunch", f, 11, 3),
		nodeOf(7, "spawn", cp, 700, 1),
	}}
	fns := map[key]*acc{}
	mergeCPUProfile("/repo", p, fns, new(float64))
	at := func(n string, l int) *acc { return fns[k("lib.js", n, l)] }
	if a := at("runAll", 3); a.spawnMs != 6 || a.waitsMs != 6 {
		t.Errorf("runAll %v %v", a.spawnMs, a.waitsMs)
	}
	if a := at("main", 1); a.spawnMs != 0 || a.waitsMs != 6 || a.totalMs != 10 {
		t.Errorf("main %v %v %v", a.spawnMs, a.waitsMs, a.totalMs)
	}
	if a := at("crunch", 11); a.spawnMs != 0 || a.waitsMs != 0 {
		t.Errorf("crunch %v %v", a.spawnMs, a.waitsMs)
	}
	if a := at("(anonymous):4", 4); a.spawnMs != 0 || a.waitsMs != 6 {
		t.Errorf("callback %v %v", a.spawnMs, a.waitsMs)
	}
}

func TestCPUProfileWaitsWithNoUserFrameStillCountForTheRun(t *testing.T) {
	lib, cp := "file:///repo/node_modules/timers-lib/index.js", "node:child_process"
	p := &cpuProfile{EndTime: 10_000, Samples: make([]int, 10), Nodes: []cpuNode{
		nodeOf(1, "(root)", "", 0, 0, 2, 6),
		nodeOf(2, "tick", lib, 3, 0, 3),
		nodeOf(3, "execSync", cp, 945, 0, 4),
		nodeOf(4, "spawnSync", cp, 823, 7),
		nodeOf(6, "main", "file:///repo/app.js", 1, 0, 7),
		nodeOf(7, "execSync", cp, 945, 2),
	}}
	fns := map[key]*acc{}
	var unowned float64
	mergeCPUProfile("/repo", p, fns, &unowned)
	if unowned != 7 {
		t.Fatalf("unowned = %v", unowned)
	}
	if fns[k("app.js", "main", 1)].spawnMs != 2 {
		t.Fatal("main spawn")
	}
	r := buildReport("/nonexistent-go-anything", core.LangTS, []string{"node"}, fns, unowned, 10)
	if r.ChildPct != 90 {
		t.Fatalf("child_pct = %v", r.ChildPct)
	}
}

func rawEntry(file, name string, line int, total float64, stdlib bool, callers ...entryCaller) entry {
	return entry{File: file, Line: line, Name: name, Calls: 1, Total: total, Stdlib: stdlib, Callers: callers}
}

func caller(file, name string, line int, total float64) entryCaller {
	return entryCaller{File: file, Line: line, Name: name, Calls: 1, Total: total}
}

func TestPythonWaitsOnSubprocessGoToTheRepositoryCaller(t *testing.T) {
	root := "/repo"
	sp := "/usr/lib64/python3.12/subprocess.py"
	lib := "/repo/.venv/lib/python3.12/site-packages/gitlib/cmd.py"
	std := func(file string) bool { return strings.HasPrefix(file, "/usr/lib64/python3.12/") }
	e := func(file, name string, line int, total float64, cs ...entryCaller) entry {
		return rawEntry(file, name, line, total, std(file), cs...)
	}
	bench, tool, ast := "/repo/bench.py", "/repo/tool.py", "/usr/lib64/python3.12/ast.py"
	entries := []entry{
		e(bench, "<module>", 1, 200),
		e(tool, "run_all", 5, 90, caller(bench, "<module>", 1, 90)),
		e(tool, "shell_all", 12, 10, caller(bench, "<module>", 1, 10)),
		e(sp, "run", 464, 85, caller(tool, "run_all", 5, 85)),
		e(sp, "communicate", 1090, 84, caller(sp, "run", 464, 84)),
		e("~", "<built-in method posix.system>", 0, 9, caller(tool, "shell_all", 12, 9)),
		e(tool, "even", 20, 40, caller(bench, "<module>", 1, 40), caller(tool, "odd", 25, 40)),
		e(tool, "odd", 25, 40, caller(tool, "even", 20, 40)),
		e(sp, "check_output", 400, 2, caller(tool, "even", 20, 2)),
		e(tool, "fetch", 30, 30, caller(bench, "<module>", 1, 30)),
		e(lib, "execute", 10, 30, caller(tool, "fetch", 30, 30)),
		e(sp, "__exit__", 1100, 25, caller(lib, "execute", 10, 25)),
		e(tool, "visit_Call", 40, 12, caller(bench, "<module>", 1, 12), caller(ast, "visit", 410, 12)),
		e(ast, "visit", 410, 12, caller(ast, "generic_visit", 420, 12)),
		e(ast, "generic_visit", 420, 12, caller(tool, "visit_Call", 40, 12)),
		e(sp, "run", 464, 10, caller(tool, "visit_Call", 40, 10)),
		e("/repo/pkg/subprocess.py", "run", 3, 20, caller(bench, "<module>", 1, 20)),
	}
	fns, _ := ingestEntries(root, entries)
	at := func(file, n string, l int) [2]float64 {
		a := fns[k(file, n, l)]
		if a == nil {
			t.Fatalf("no %s", n)
		}
		return [2]float64{a.spawnMs, a.waitsMs}
	}
	for _, c := range []struct {
		file, name string
		line       int
		want       [2]float64
	}{
		{"tool.py", "run_all", 5, [2]float64{85, 85}},
		{"tool.py", "shell_all", 12, [2]float64{9, 9}},
		{"tool.py", "even", 20, [2]float64{2, 2}},
		{"tool.py", "odd", 25, [2]float64{0, 0}},
		{"tool.py", "fetch", 30, [2]float64{25, 25}},
		{"tool.py", "visit_Call", 40, [2]float64{10, 10}},
		{"bench.py", "<module>", 1, [2]float64{0, 85 + 9 + 2 + 25 + 10}},
		{"pkg/subprocess.py", "run", 3, [2]float64{0, 0}},
	} {
		if got := at(c.file, c.name, c.line); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
	if fns[k("pkg/subprocess.py", "run", 3)].totalMs != 20 {
		t.Error("the repository's own subprocess.py is user code")
	}
	started := 0.0
	for key, a := range fns {
		if strings.HasSuffix(key.file, "cmd.py") || strings.Contains(key.file, "lib64") {
			t.Errorf("library frame kept: %v", key)
		}
		started += a.spawnMs
	}
	if started != 85+9+2+25+10 {
		t.Errorf("started = %v", started)
	}
}

func TestPythonWaitsComeFromTheStandardLibraryOnly(t *testing.T) {
	sp := "/usr/lib/python3.12/subprocess.py"
	fake := "/repo/.venv/lib/python3.12/site-packages/runner/subprocess.py"
	lib := "/repo/.venv/lib/python3.12/site-packages/sched/jobs.py"
	entries := []entry{
		rawEntry("/repo/app.py", "crunch", 1, 50, false),
		rawEntry(fake, "run", 1, 45, false, caller("/repo/app.py", "crunch", 1, 45)),
		rawEntry(lib, "job", 1, 20, false),
		rawEntry(sp, "run", 1, 20, true, caller(lib, "job", 1, 20)),
	}
	fns, unowned := ingestEntries("/repo", entries)
	c := fns[k("app.py", "crunch", 1)]
	if c.spawnMs != 0 || c.waitsMs != 0 || unowned != 20 {
		t.Fatalf("%v %v %v", c.spawnMs, c.waitsMs, unowned)
	}
}

func TestSharedHelpersAndRecursionDoNotConfirmAWait(t *testing.T) {
	sp := "/usr/lib/python3.12/subprocess.py"
	e := func(name string, total float64, cs ...entryCaller) entry {
		return rawEntry("/repo/app.py", name, 1, total, false, cs...)
	}
	c := func(name string, total float64) entryCaller { return caller("/repo/app.py", name, 1, total) }
	spawn := func(total float64, by string) entry {
		return rawEntry(sp, "run", 506, total, true, c(by, total))
	}
	fns, _ := ingestEntries("/repo", []entry{
		e("<module>", 400), e("parse", 80, c("<module>", 80)), e("fetch", 80, c("<module>", 80)),
		e("helper", 160, c("parse", 80), c("fetch", 80)), spawn(80, "helper"),
	})
	waits := func(n string) float64 { return fns[k("app.py", n, 1)].waitsMs }
	if waits("helper") != 80 || waits("parse") != 0 {
		t.Errorf("helper %v parse %v", waits("helper"), waits("parse"))
	}
	fns, _ = ingestEntries("/repo", []entry{
		e("<module>", 200), e("a", 100, c("<module>", 100), c("b", 30)), e("b", 80, c("a", 80)), spawn(60, "a"),
	})
	if a, b := fns[k("app.py", "a", 1)].waitsMs, fns[k("app.py", "b", 1)].waitsMs; a != 60 || b != 0 {
		t.Errorf("a %v b %v", a, b)
	}
}

func TestChildProcessWaitsAreReportedAndNotOfferedForPorting(t *testing.T) {
	root := tmp(t)
	write(t, root, "package.json", `{"name":"demo","type":"module"}`)
	write(t, root, "lib.js", "import { execSync } from \"node:child_process\";\n\nexport function runAll(n) {\n  let out = 0;\n  for (let i = 0; i < n; i++) {\n    out += execSync(\"sleep 0.2\").length;\n  }\n  return out;\n}\n\nexport function crunch(n) {\n  let s = 0;\n  for (let i = 0; i < n; i++) s = (s + i * i) % 1000003;\n  return s;\n}\n")
	build := func(wait, cpu float64) *Report {
		fns := map[key]*acc{
			k("lib.js", "runAll", 3):  {totalMs: wait, spawnMs: wait, waitsMs: wait},
			k("lib.js", "crunch", 11): {selfMs: cpu, totalMs: cpu},
		}
		return buildReport(root, core.LangTS, []string{"node", "bench.mjs"}, fns, 0, 100)
	}
	r, spawns, quiet := build(40, 55), build(60, 30), build(0, 90)
	if r.ChildPct != 40 || spawns.ChildPct != 60 || quiet.ChildPct != 0 {
		t.Fatalf("%v %v %v", r.ChildPct, spawns.ChildPct, quiet.ChildPct)
	}
	c := r.ChildProcesses[0]
	if c.Command == nil || *c.Command != "sleep" || c.File != "lib.js" || c.Line != 6 || c.Function != "runAll" || c.Share != 40 {
		t.Fatalf("%+v", c)
	}
	ra := hotNamed(t, r, "runAll")
	if ra.ChildPct == nil || *ra.ChildPct != 100 || !strings.Contains(ra.Advice, ChildAdvice) {
		t.Fatalf("%v %s", ra.ChildPct, ra.Advice)
	}
	if hotNamed(t, r, "crunch").ChildPct != nil {
		t.Fatal("crunch does not wait")
	}
	md := r.Markdown()
	for _, want := range []string{
		"## Child processes\n\n40% of the run waits on child processes (`sleep` from `lib.js:6`). Porting code will not speed this up",
		"| `sleep` | `runAll` (`lib.js:6`) | 40% (40 ms) |",
	} {
		if !strings.Contains(md, want) {
			t.Errorf("missing %q in\n%s", want, md)
		}
	}
	if !strings.Contains(string(mustJSON(t, r)), `"command": "sleep"`) {
		t.Error("json lacks the command")
	}
	if len(quiet.ChildProcesses) != 0 || strings.Contains(quiet.Markdown(), "Child processes") {
		t.Error("nothing waits: no section")
	}
	q := string(mustJSON(t, quiet))
	if strings.Contains(q, "child_processes") || strings.Contains(q, "child_pct") {
		t.Errorf("no field when nothing waits:\n%s", q)
	}
}

func mustJSON(t *testing.T, r *Report) []byte {
	t.Helper()
	b, err := r.JSON()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestAllHotRowsAreKeptButOnlyShownAreSerialized(t *testing.T) {
	root := tmp(t)
	write(t, root, "package.json", `{"name":"demo","type":"module"}`)
	write(t, root, "lib.js", "export function parse(text) {\n  return text.split(\",\").length;\n}\n")
	fns := map[key]*acc{}
	for i := 0; i < 25; i++ {
		spawn := 0.0
		if i == 0 {
			spawn = 40
		}
		fns[k("lib.js", "wait"+string(rune('a'+i)), 100+i)] = &acc{totalMs: 40, waitsMs: 40, spawnMs: spawn}
	}
	fns[k("lib.js", "parse", 1)] = mk(30)
	r := buildReport(root, core.LangTS, []string{"node"}, fns, 0, 100)
	if len(r.Hot) != 26 {
		t.Fatalf("hot = %d", len(r.Hot))
	}
	if strings.Count(string(mustJSON(t, r)), `"advice"`) != Shown {
		t.Error("json holds more than Shown rows")
	}
	if strings.Contains(r.Markdown(), "`parse`") {
		t.Error("parse is the 26th row and is not shown")
	}
}

func TestANodeThatRefusesTheOptionIsProfiledThroughArguments(t *testing.T) {
	dir := "/tmp/prof dir"
	cmd := func(c ...string) []string { return c }
	l, err := makeNodeLaunch(cmd("node", "app.mjs", "--n", "3"), "v22.14.0", dir, "")
	want := cmd("--cpu-prof", "--cpu-prof-dir=/tmp/prof dir", "app.mjs", "--n", "3")
	if err != nil || strings.Join(l.args, "|") != strings.Join(want, "|") || l.nodeOptions != "" {
		t.Fatalf("%+v %v", l, err)
	}
	l, _ = makeNodeLaunch(cmd("/usr/bin/node", "app.mjs"), "v20.0.0", dir, "")
	if l.args[0] != "--cpu-prof" {
		t.Fatal(l.args)
	}
	_, err = makeNodeLaunch(cmd("npx", "tsx", "app.ts"), "v22.14.0", dir, "")
	if err == nil || !strings.Contains(err.Error(), "v22.14.0") || !strings.Contains(err.Error(), "`npx`") || !strings.Contains(err.Error(), "`node` directly") {
		t.Fatal(err)
	}
	l, _ = makeNodeLaunch(cmd("npm", "run", "bench"), "", dir, "--max-old-space-size=4096")
	if strings.Join(l.args, " ") != "run bench" ||
		l.nodeOptions != `--max-old-space-size=4096 --cpu-prof --cpu-prof-dir="/tmp/prof dir"` {
		t.Fatalf("%+v", l)
	}
}

func TestTheNodeIsAskedForItsVersionAndFlags(t *testing.T) {
	p := cpuProfProbe("./bin/node")
	if p[0] != "./bin/node" || p[1] != "-p" || !strings.Contains(p[2], "allowedNodeEnvironmentFlags.has('--cpu-prof')") {
		t.Fatal(p)
	}
}

func TestAScriptTopLevelIsNotOfferedForPorting(t *testing.T) {
	root := tmp(t)
	write(t, root, "pyproject.toml", "[project]\nname = \"lev\"\n")
	write(t, root, "lib.py", "def lev(a, b):\n    return abs(len(a) - len(b))\n")
	write(t, root, "app.py", "from lib import lev\n\nfor _ in range(30000):\n    lev(\"kitten\", \"sitting\")\n")
	fns := map[key]*acc{
		k("app.py", "<module>", 1): {selfMs: 1, totalMs: 118, calls: 1, hasCalls: true},
		k("lib.py", "lev", 1):      {selfMs: 76, totalMs: 116, calls: 3000, hasCalls: true},
	}
	r := buildReport(root, core.LangPython, []string{"python3"}, fns, 0, 274)
	top := hotNamed(t, r, "<module>")
	if strings.Contains(top.Advice, "port the exported function") {
		t.Fatal(top.Advice)
	}
	toPort := strings.SplitN(r.Markdown(), "## What to port", 2)[1]
	if strings.Contains(toPort, "`<module>`") || !strings.Contains(toPort, "`lev`") {
		t.Fatal(toPort)
	}
}

func TestATopLevelCallerIsNotOfferedForPorting(t *testing.T) {
	root := tmp(t)
	write(t, root, "pyproject.toml", "[project]\nname = \"lev\"\n")
	write(t, root, "lib.py", "def lev(a, b):\n    return abs(len(a) - len(b))\n")
	write(t, root, "app.py", "from lib import lev\n\nfor _ in range(30000):\n    lev(\"kitten\", \"sitting\")\n")
	module := k("app.py", "<module>", 1)
	n := uint64(30000)
	fns := map[key]*acc{
		module: {selfMs: 50, totalMs: 350, calls: 1, hasCalls: true},
		k("lib.py", "lev", 1): {selfMs: 300, totalMs: 300, calls: 30000, hasCalls: true,
			callers: map[key]*callerAcc{module: {ms: 300, calls: n, hasCalls: true}}},
	}
	r := buildReport(root, core.LangPython, []string{"python3"}, fns, 0, 350)
	lev := hotNamed(t, r, "lev")
	if strings.Contains(lev.Advice, "port `<module>`") || !strings.Contains(lev.Advice, "port it (`go-anything bridge") {
		t.Fatal(lev.Advice)
	}
}

func TestASleepIsWaitingAndAShortRunIsNotAdviceToPort(t *testing.T) {
	root := tmp(t)
	write(t, root, "demo/io.py", "import time\n\ndef load_all(names):\n    for n in names:\n        time.sleep(0.05)\n\ndef crunch(n):\n    return sum(range(n))\n")
	abs := filepath.Join(root, "demo/io.py")
	entries := []entry{
		{File: abs, Name: "load_all", Line: 3, Calls: 1, Total: 303},
		{File: "~", Name: "<built-in method time.sleep>", Calls: 6, Self: 303, Total: 303,
			Callers: []entryCaller{{File: abs, Name: "load_all", Line: 3, Calls: 6, Total: 303}}},
		{File: abs, Name: "crunch", Line: 7, Calls: 1, Self: 120, Total: 120},
	}
	fns, unowned := ingestEntries(root, entries)
	r := buildReport(root, core.LangPython, []string{"python3"}, fns, unowned, 450)
	load := hotNamed(t, r, "load_all")
	if !load.MostlyWaits() || !strings.Contains(load.Advice, "spent waiting") || strings.Contains(load.Advice, "port it") {
		t.Fatalf("%v %s", load.ChildPct, load.Advice)
	}
	if hotNamed(t, r, "crunch").MostlyWaits() {
		t.Fatal("crunch does not wait")
	}
	for _, c := range [][2]float64{{25, 31}, {10, 400}} {
		fns := map[key]*acc{k("demo/io.py", "crunch", 7): mk(c[0])}
		r := buildReport(root, core.LangPython, []string{"python3"}, fns, 0, c[1])
		if advice := r.Hot[0].Advice; !strings.HasPrefix(advice, "Too little to call hot") {
			t.Errorf("%v: %s", c, advice)
		}
	}
	md := r.Markdown()
	if !strings.Contains(md, "How far to trust this") || !strings.Contains(md, "cProfile") {
		t.Fatal(md)
	}
}

func TestExecutablePathsStayWhole(t *testing.T) {
	js := "import { execFileSync, spawnSync, execSync } from \"node:child_process\";\nexecFileSync(\"/opt/My Tools/worker\", []);\nspawnSync(\"ffmpeg\", [\"-i\", \"a b\"]);\nexecSync(\"sleep 0.2\");\nexecFileSync(`/opt/${dir}/worker`, []);\n"
	got := programs(jsSpawnCalls("a.js", js))
	if want := "/opt/My Tools/worker|ffmpeg|sleep|<nil>"; got != want {
		t.Errorf("js: %s", got)
	}
	py := "import subprocess\nsubprocess.run([\"/opt/My Tools/worker\", \"-x\"])\nsubprocess.run(\"git status\", shell=True)\n"
	if got, want := programs(pythonSpawnCalls(py)), "/opt/My Tools/worker|git"; got != want {
		t.Errorf("py: %s", got)
	}
}

func programs(calls []spawnCall) string {
	var out []string
	for _, c := range calls {
		if c.program == nil {
			out = append(out, "<nil>")
		} else {
			out = append(out, *c.program)
		}
	}
	return strings.Join(out, "|")
}

func TestACallbackWaitAndADirectCallThatDisagreeNameNoProgram(t *testing.T) {
	src := "import { execSync } from \"node:child_process\";\nexport function sync(xs, cold) {\n  if (cold) execSync(\"git status\");\n  xs.forEach((x) => execSync(`sleep ${x}`));\n}\nexport function outer() {\n  function inner() { return execSync(\"git log\"); }\n  execSync(\"make\");\n  return inner();\n}\n"
	calls := jsSpawnCalls("a.js", src)
	if _, _, ok := spawnSite(calls, "sync", 2); ok {
		t.Error("sync: two programs name none")
	}
	if line, p, ok := spawnSite(calls, "outer", 6); !ok || line != 8 || p == nil || *p != "make" {
		t.Errorf("outer: %v %v %v", line, p, ok)
	}
	if line, p, ok := spawnSite(calls, "inner", 7); !ok || line != 7 || p == nil || *p != "git" {
		t.Errorf("inner: %v %v %v", line, p, ok)
	}
}

func TestTheProgramInACommandLine(t *testing.T) {
	for _, c := range []struct {
		in           string
		interpolated bool
		want         string
	}{
		{"sleep 0.2", false, "sleep"},
		{"TOKEN=abc LANG=C deploy --now", false, "deploy"},
		{"TOKEN=abc", false, ""},
		{"TOKEN='abc def' deploy", false, ""},
		{"ls ", true, "ls"},
		{"git", true, ""},
		{"a|b c", false, ""},
		{"$HOME/bin/x run", false, ""},
	} {
		if got, _ := firstWord(c.in, c.interpolated); got != c.want {
			t.Errorf("%q: got %q want %q", c.in, got, c.want)
		}
	}
}

type siteSummary struct {
	scopes  string
	line    int
	program string
}

func summarize(calls []spawnCall) []siteSummary {
	var out []siteSummary
	for _, c := range calls {
		p := "<nil>"
		if c.program != nil {
			p = *c.program
		}
		var sc []string
		for _, s := range c.scopes {
			sc = append(sc, string(rune('0'+s/10))+string(rune('0'+s%10)))
		}
		out = append(out, siteSummary{strings.Join(sc, ","), c.line, p})
	}
	return out
}

func TestJavaScriptSpawnCallsAndTheirPrograms(t *testing.T) {
	src := "import { execSync, execFileSync } from \"node:child_process\";\nimport * as cp from \"node:child_process\";\nexecSync(\"make\");\nexport function runAll(xs) {\n  // old: execSync(\"echo hi\")\n  const sep = '}';\n  return xs.map((x) =>\n    execSync(`sleep ${x}`).length);\n}\nexport function both() { return execSync(\"git status\") + cp.execSync(\"npm test\"); }\nexport function many(\n  opts: { cwd: string },\n): void {\n  execFileSync(\n    \"ffmpeg\",\n    [\"-i\", opts.cwd],\n  );\n  cp.spawnSync(`${opts.cwd}/bin`, []);\n}\n"
	got := summarize(jsSpawnCalls("lib.ts", src))
	want := []siteSummary{{"", 3, "make"}, {"04,07", 8, "sleep"}, {"10", 10, "git"}, {"10", 10, "npm"}, {"11", 14, "ffmpeg"}, {"11", 18, "<nil>"}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, got[i], want[i])
		}
	}
}

func TestPythonSpawnCallsAndTheirPrograms(t *testing.T) {
	src := "import os\nimport subprocess as sp\nfrom subprocess import check_output as co\n\nsp.run([\"make\"])\n\ndef run_all(\n    n: int,\n) -> None:\n    \"\"\"e.g. sp.run([\"echo\"])\"\"\"\n    sp.run(\n        [\"git\", \"status\"],\n    )\n\n\n@cache\ndef shell():\n    os.system(\"\"\"sleep 0.1\"\"\")\n    co(args=(\"ls\", \"-l\"))\n    sp.check_call(f\"{tool} run\")\n    sp.Popen(f\"tar {flags}\")\n    other.run(\"nope\")\n    run(\"not imported\")\n"
	got := summarize(pythonSpawnCalls(src))
	want := []siteSummary{{"", 5, "make"}, {"07", 11, "git"}, {"16", 18, "sleep"}, {"16", 19, "ls"}, {"16", 20, "<nil>"}, {"16", 21, "tar"}}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("%d: got %v want %v", i, got[i], want[i])
		}
	}
}

func TestTheSiteOfAFunctionsChildProcess(t *testing.T) {
	root := tmp(t)
	write(t, root, "tool.py", "import os, subprocess\n\nsubprocess.run([\"make\"])\n\ndef same():\n    subprocess.run([\"git\", \"fetch\"])\n    subprocess.check_output([\"git\", \"log\"])\n\ndef mixed(x):\n    os.system(\"make\")\n    subprocess.run(x)\n\ndef other(p):\n    return p.check_output()\n")
	write(t, root, "lib.js", "import { execSync } from \"node:child_process\";\nexecSync(\"make\");\nexport function runAll(xs) {\n  return xs.map((x) => execSync(`sleep ${x}`));\n}\n")
	py, js := spawnCallsIn(root, core.LangPython, "tool.py"), spawnCallsIn(root, core.LangTS, "lib.js")
	if len(spawnCallsIn(root, core.LangPython, "/elsewhere/tool.py")) != 0 || len(spawnCallsIn(root, core.LangPython, "../tool.py")) != 0 {
		t.Error("files outside the repository have no sites")
	}
	check := func(name string, calls []spawnCall, fn string, line, wantLine int, wantProg string) {
		l, p, ok := spawnSite(calls, fn, line)
		if wantProg == "" && wantLine == 0 {
			if ok {
				t.Errorf("%s: want no site, got %d %v", name, l, p)
			}
			return
		}
		if !ok || l != wantLine || p == nil || *p != wantProg {
			t.Errorf("%s: got %d %v %v", name, l, p, ok)
		}
	}
	check("top level", py, "<module>", 1, 3, "make")
	check("same", py, "same", 5, 6, "git")
	check("mixed", py, "mixed", 9, 0, "")
	check("other", py, "other", 13, 0, "")
	check("js top", js, "(anonymous):1", 1, 2, "make")
	check("runAll", js, "runAll", 3, 4, "sleep")
	check("callback", js, "(anonymous):4", 4, 4, "sleep")
}

func TestFindsTheArgumentThatVariesPerItem(t *testing.T) {
	root := tmp(t)
	write(t, root, "search.ts", "export function matched(query: string, all: string[]) {\n  return all.map(key => ({ key, score: fuzzyScore(query, key) }))\n}\n")
	write(t, root, "search.py", "def best(q, keys):\n    for k in keys:\n        yield score(q, k)\n")
	write(t, root, "nested.ts", "function main() {\n  for (const query of queries) {\n    for (const text of items) {\n      if (score(query, text) > 0) hits++\n    }\n  }\n}\n")
	write(t, root, "indexed.js", "function main(texts) {\n  for (let i = 0; i < texts.length; i++) {\n    score(query, texts[i]);\n  }\n}\n")
	params := []string{"query", "text"}
	for _, c := range []struct {
		file, name, callee, want string
	}{
		{"search.ts", "matched", "fuzzyScore", "text"},
		{"search.py", "best", "score", "text"},
		{"nested.ts", "main", "score", "text"},
		{"indexed.js", "main", "score", "text"},
		{"search.ts", "matched", "missing", ""},
	} {
		if got := batchParam(root, k(c.file, c.name, 1), c.callee, params); got != c.want {
			t.Errorf("%s: got %q want %q", c.file, got, c.want)
		}
	}
}

func TestLoopVariablesInGoJavaRuby(t *testing.T) {
	items, indexes := loopVariables("for _, t := range texts {\n\tSlugify(t, 30)\n}\nfor i := range xs {}\nfor (String w : words) {}\nfor (int j = 0; j < n; j++) {}\ntexts.map { |x| f(x) }\nxs.each do |y, k|\n")
	if strings.Join(items, ",") != "t,w,x,y" || strings.Join(indexes, ",") != "i,j" {
		t.Fatalf("%v %v", items, indexes)
	}
}

func TestRepoPctIsNeverNegativeZero(t *testing.T) {
	root := "/nonexistent-go-anything-repo-pct"
	cmd := []string{"node", "-e", "1"}
	check := func(r *Report, ms string) {
		t.Helper()
		if r.RepoPct != 0 || strings.Contains(string(mustJSON(t, r)), "-0") {
			t.Errorf("repo_pct %v\n%s", r.RepoPct, mustJSON(t, r))
		}
		if !strings.Contains(string(mustJSON(t, r)), `"repo_pct": 0.0`) {
			t.Errorf("json:\n%s", mustJSON(t, r))
		}
		md := r.Markdown()
		if !strings.Contains(md, ms+" ms in all; 0% of it in the repository's own code.") || strings.Contains(md, "-0%") {
			t.Errorf("md:\n%s", md)
		}
	}
	check(buildReport(root, core.LangTS, cmd, map[key]*acc{}, 0, 6), "6")
	check(buildReport(root, core.LangTS, cmd, map[key]*acc{k("/external/runtime.js", "run", 100): mk(6)}, 0, 6), "6")
	negZero := func(v float64) map[key]*acc { return map[key]*acc{k("app.js", "main", 1): {selfMs: v}} }
	check(buildReport(root, core.LangTS, cmd, negZero(-0.5), 0, 6), "6")
	check(buildReport(root, core.LangTS, cmd, map[key]*acc{}, 0, 0), "0")
}

func TestEmptyHotMarkdownOmitsEmptyTableAndWhatToPort(t *testing.T) {
	root := "/nonexistent"
	cmd := []string{"node", "-e", "1"}
	empty := buildReport(root, core.LangTS, cmd, map[key]*acc{}, 0, 10)
	md := empty.Markdown()
	if !strings.Contains(md, "No hot function to port: the profile found no significant time in the repository's own code.") ||
		strings.Contains(md, "| Function | File |") || strings.Contains(md, "## What to port") {
		t.Fatal(md)
	}
	top := buildReport(root, core.LangTS, cmd, map[key]*acc{k("app.ts", "<module>", 1): {selfMs: 20, totalMs: 20, calls: 1, hasCalls: true}}, 0, 20)
	if len(top.Hot) == 0 {
		t.Fatal("no hot")
	}
	md = top.Markdown()
	if !strings.Contains(md, "| Function | File |") || strings.Contains(md, "## What to port") {
		t.Fatal(md)
	}
}

func TestJSONIsParsableAndKeepsTheReferenceFields(t *testing.T) {
	root := tmp(t)
	write(t, root, "package.json", `{"name":"demo","type":"module"}`)
	write(t, root, "lib.js", "export function half(n) { return n / 2; }\n")
	r := buildReport(root, core.LangTS, []string{"node", "x"}, map[key]*acc{k("lib.js", "half", 1): mk(60)}, 0, 100)
	var v map[string]any
	if err := jsonUnmarshal(mustJSON(t, r), &v); err != nil {
		t.Fatal(err)
	}
	if v["schema"] != Schema || v["language"] != "ts" {
		t.Fatal(v)
	}
	h := v["hot"].([]any)[0].(map[string]any)
	for _, f := range []string{"name", "file", "line", "unit", "exported", "self_ms", "total_ms", "total_pct", "callers", "advice", "portable", "params"} {
		if _, ok := h[f]; !ok {
			t.Errorf("missing field %s", f)
		}
	}
}
