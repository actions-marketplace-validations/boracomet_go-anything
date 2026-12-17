package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/python"
	"github.com/boracomet/go-anything/internal/risks"
)

// cprofileRunPy runs a Python script or `-m module` under cProfile while propagating SystemExit
// codes that `python -m cProfile` otherwise swallows (#1681).
const cprofileRunPy = `
import cProfile, importlib.machinery, io, os, runpy, sys

out = os.path.abspath(sys.argv[1])
args = sys.argv[2:]
if not args:
    sys.exit(2)

prof = cProfile.Profile()
if args[0] == "-m":
    if len(args) < 2:
        sys.exit(2)
    modname = args[1]
    launch_dir = os.getcwd()
    if sys.path:
        sys.path[0] = launch_dir
    else:
        sys.path.insert(0, launch_dir)
    sys.argv[:] = args[1:]
    try:
        prof.runcall(runpy.run_module, modname, run_name="__main__", alter_sys=True)
    finally:
        prof.dump_stats(out)
else:
    progname = args[0]
    prog_dir = os.path.dirname(os.path.abspath(progname))
    if sys.path:
        sys.path[0] = prog_dir
    else:
        sys.path.insert(0, prog_dir)
    sys.argv[:] = args
    with io.open_code(progname) as fp:
        code = compile(fp.read(), progname, "exec")
    spec = importlib.machinery.ModuleSpec(name="__main__", loader=None, origin=progname)
    globs = {
        "__spec__": spec,
        "__file__": spec.origin,
        "__name__": spec.name,
        "__package__": None,
        "__cached__": None,
    }
    try:
        prof.runctx(code, globs, None)
    finally:
        prof.dump_stats(out)
`

// pstatsPy turns cProfile's output into JSON: one entry per function, with its callers.
const pstatsPy = `
import json, os, pstats, sys, sysconfig
stats = pstats.Stats(sys.argv[1]).stats
stdlib = os.path.realpath(sysconfig.get_paths()["stdlib"])
def in_stdlib(file):
    return file[:1] not in ("", "<", "~") and os.path.dirname(os.path.realpath(file)) == stdlib
out = []
for (file, line, name), (cc, nc, tt, ct, callers) in stats.items():
    out.append({
        "file": file, "line": line, "name": name, "calls": nc, "self": tt * 1000, "total": ct * 1000,
        "stdlib": in_stdlib(file),
        "callers": [{"file": f, "line": l, "name": n, "calls": c[1], "total": c[3] * 1000} for (f, l, n), c in callers.items()],
    })
json.dump(out, open(sys.argv[2], "w"))
`

// entry is one function of cProfile's output, as pstatsPy writes it.
type entry struct {
	File    string        `json:"file"`
	Line    int           `json:"line"`
	Name    string        `json:"name"`
	Calls   uint64        `json:"calls"`
	Self    float64       `json:"self"`
	Total   float64       `json:"total"`
	Stdlib  bool          `json:"stdlib"`
	Callers []entryCaller `json:"callers"`
}

type entryCaller struct {
	File  string  `json:"file"`
	Line  int     `json:"line"`
	Name  string  `json:"name"`
	Calls uint64  `json:"calls"`
	Total float64 `json:"total"`
}

func (e entry) raw() key       { return key{e.File, e.Name, e.Line} }
func (c entryCaller) raw() key { return key{c.File, c.Name, c.Line} }
func (c entryCaller) relKey(root string) (key, bool) {
	file, ok := relative(root, c.File)
	if !ok {
		return key{}, false
	}
	return key{file, c.Name, c.Line}, true
}

// runPython runs a Python workload under cProfile and reads its statistics.
func init() { Profilers.Register(core.LangPython, pythonProfiler{}) }

// pythonProfiler runs the workload under cProfile.
type pythonProfiler struct{}

func (pythonProfiler) Run(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, error) {
	return runPython(ctx, root, command, work)
}

func (pythonProfiler) Note() string {
	return "Python is profiled with cProfile, which traces every call and slows call-heavy code several " +
		"times: the times are of the profiled run, and a function with many small calls looks hotter " +
		"than it is."
}

func (pythonProfiler) SpawnCalls(_, source string) []spawnCall { return pythonSpawnCalls(source) }

func (pythonProfiler) Functions(file string, data []byte) []lang.Fn {
	fns, _ := python.FileExports(file, data)
	return fns
}

// Compiled finds every Python function in the repository that a decorator compiles.
func (pythonProfiler) Compiled(root string) []Compiled {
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

func runPython(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, error) {
	program := filepath.Base(command[0])
	if !strings.HasPrefix(program, "python") {
		return nil, 0, 0, fmt.Errorf("for Python, give the interpreter and script: `go-anything profile . -- python3 bench.py`")
	}
	stats := filepath.Join(work, "profile.pstats")
	runner := filepath.Join(work, "cprofile_run.py")
	if err := os.WriteFile(runner, []byte(cprofileRunPy), 0o600); err != nil {
		return nil, 0, 0, err
	}
	argv := append([]string{command[0], runner, stats}, command[1:]...)
	took, err := runWorkload(ctx, root, argv, os.Environ())
	if err != nil {
		return nil, 0, 0, err
	}
	totalMs := float64(took.Microseconds()) / 1000
	jsonPath := filepath.Join(work, "profile.json")
	script := filepath.Join(work, "pstats_json.py")
	if err := os.WriteFile(script, []byte(pstatsPy), 0o644); err != nil {
		return nil, 0, 0, err
	}
	// Isolated (`-I`): the interpreter that reads the statistics is not the workload, and the
	// environment's PYTHONPATH and the current folder must not change what it imports.
	if _, err := runWorkload(ctx, work, []string{command[0], "-I", script, stats, jsonPath}, os.Environ()); err != nil {
		return nil, 0, 0, fmt.Errorf("reading the cProfile output failed: %w", err)
	}
	data, err := os.ReadFile(jsonPath)
	if err != nil {
		return nil, 0, 0, err
	}
	var entries []entry
	if err := json.Unmarshal(data, &entries); err != nil {
		return nil, 0, 0, fmt.Errorf("reading the cProfile output: %w", err)
	}
	functions, unowned := ingestEntries(root, entries)
	return functions, unowned, totalMs, nil
}

// ingestEntries reads function entries from a tracing profiler (cProfile): file, line, name,
// calls, self and total ms, and callers with their calls and ms. It also returns the ms of waits
// on child processes that no user function owns.
func ingestEntries(root string, entries []entry) (map[key]*acc, float64) {
	functions := map[key]*acc{}
	for _, e := range entries {
		file, ok := relative(root, e.File)
		if !ok {
			continue
		}
		a := get(functions, key{file, e.Name, e.Line})
		a.selfMs += e.Self
		a.totalMs += e.Total
		a.hasCalls = true
		a.calls += e.Calls
		for _, c := range e.Callers {
			ck, ok := c.relKey(root)
			if !ok {
				continue
			}
			slot := a.caller(ck)
			slot.ms += c.Total
			slot.hasCalls = true
			slot.calls += c.Calls
		}
	}
	unowned := childWaits(root, entries, functions)
	blockedWaits(root, entries, functions)
	return functions, unowned
}

// pythonBlocking reports whether a call in Python's runtime blocks the calling thread: a sleep, a
// socket, a lock, a queue, a future, a thread join. cProfile measures wall time, so this time
// lands on the caller as if it were work.
func pythonBlocking(file, name string, stdlib bool) bool {
	if file == "~" {
		has := func(s string) bool { return strings.Contains(name, s) }
		if has("time.sleep") || has("select.select") || has("select.poll") || has("posix.waitpid") {
			return true
		}
		if has("_thread.lock' objects") && (has("'acquire'") || has("'__enter__'")) {
			return true
		}
		if has("_socket.socket' objects") {
			for _, m := range []string{"'recv", "'accept'", "'connect'", "'sendall'", "'send'"} {
				if has(m) {
					return true
				}
			}
		}
		return false
	}
	if !stdlib {
		return false
	}
	in := func(names ...string) bool {
		for _, n := range names {
			if name == n {
				return true
			}
		}
		return false
	}
	switch baseName(file) {
	case "threading.py":
		return in("wait", "join", "_wait_for_tstate_lock", "acquire")
	case "queue.py":
		return in("get", "put", "join")
	case "_base.py":
		return in("result", "exception", "wait", "as_completed")
	case "selectors.py":
		return in("select")
	case "socket.py":
		return in("accept", "readinto", "recv_into")
	case "ssl.py":
		return in("read", "recv", "do_handshake")
	case "pool.py":
		return in("get", "wait", "map", "join")
	}
	return false
}

// pythonHandsOff reports whether a call starts threads or gives work to a pool: what it runs is
// not in the profile.
func pythonHandsOff(file, name string, stdlib bool) bool {
	if !stdlib {
		return false
	}
	in := func(names ...string) bool {
		for _, n := range names {
			if name == n {
				return true
			}
		}
		return false
	}
	switch baseName(file) {
	case "threading.py":
		return name == "start"
	case "thread.py", "process.py":
		return in("submit", "map")
	case "pool.py":
		return in("apply_async", "map_async", "starmap", "imap")
	}
	return false
}

func baseName(file string) string {
	if i := strings.LastIndexAny(file, `/\`); i >= 0 {
		return file[i+1:]
	}
	return file
}

func stdlibFiles(entries []entry) map[string]bool {
	out := map[string]bool{}
	for _, e := range entries {
		if e.Stdlib {
			out[e.File] = true
		}
	}
	return out
}

// blockedWaits charges each user function the blocking time of the calls it makes itself, and
// notes the ones that start threads.
func blockedWaits(root string, entries []entry, functions map[key]*acc) {
	stdlib := stdlibFiles(entries)
	for _, e := range entries {
		std := stdlib[e.File]
		blocking := pythonBlocking(e.File, e.Name, std)
		handsOff := pythonHandsOff(e.File, e.Name, std)
		if !blocking && !handsOff {
			continue
		}
		for _, c := range e.Callers {
			ck, ok := c.relKey(root)
			if !ok {
				continue
			}
			if a := functions[ck]; a != nil {
				if blocking {
					a.blockedMs += c.Total
				}
				a.handsOff = a.handsOff || handsOff
			}
		}
	}
}

// pythonSpawn reports whether a call waits for a child process: `subprocess.run` and its kin, a
// `Popen`'s `communicate`, `wait` and `__exit__` (`with Popen(...)`), and `os.system` (a Python
// wrapper on some versions, a builtin on others).
func pythonSpawn(file, name string) bool {
	base := baseName(file)
	if base == "subprocess.py" {
		switch name {
		case "run", "call", "check_call", "check_output", "getoutput", "getstatusoutput",
			"communicate", "wait", "__exit__":
			return true
		}
	}
	if base == "os.py" && name == "system" {
		return true
	}
	return file == "~" && (name == "<built-in method posix.system>" || name == "<built-in method nt.system>")
}

// childWaits finds the waits on child processes in a tracing profile (Python's `subprocess`
// calls). The caller edges are followed through library frames too (`fetch` -> a library's
// `run_git` -> `subprocess.run`): each user function gets the waits under it (waitsMs) and the
// ones it starts with no user function in between (spawnMs). It returns the waits no user
// function owns.
func childWaits(root string, entries []entry, functions map[key]*acc) float64 {
	stdlib := stdlibFiles(entries)
	isSpawn := func(k key) bool {
		return pythonSpawn(k.file, k.name) && (k.file == "~" || stdlib[k.file])
	}
	found := false
	for _, e := range entries {
		if isSpawn(e.raw()) {
			found = true
			break
		}
	}
	if !found {
		return 0
	}
	ids := map[key]int{}
	var keys []key
	id := func(k key) int {
		if i, ok := ids[k]; ok {
			return i
		}
		keys = append(keys, k)
		ids[k] = len(keys) - 1
		return len(keys) - 1
	}
	type edge struct {
		caller, callee int
		ms             float64
	}
	var edges []edge
	type spawnEdge struct {
		caller int
		ms     float64
	}
	var spawnEdges []spawnEdge
	type total struct {
		i int
		t float64
	}
	var totals []total
	for _, e := range entries {
		me := e.raw()
		spawner := isSpawn(me)
		i := id(me)
		totals = append(totals, total{i, e.Total})
		for _, c := range e.Callers {
			ck := c.raw()
			if spawner {
				// The outermost waiting call: `subprocess.run` calls `communicate`, which calls
				// `wait`; each wait counts once.
				if !isSpawn(ck) {
					spawnEdges = append(spawnEdges, spawnEdge{id(ck), c.Total})
				}
			} else if !isSpawn(ck) {
				edges = append(edges, edge{id(ck), i, c.Total})
			}
		}
	}
	n := len(keys)
	g := &graph{
		total:   make([]float64, n),
		spawn:   make([]float64, n),
		callees: make([][]link, n),
		callers: make([][]int, n),
	}
	for _, t := range totals {
		g.total[t.i] += t.t
	}
	for _, s := range spawnEdges {
		g.spawn[s.caller] += s.ms
	}
	for _, e := range edges {
		if e.caller != e.callee && g.total[e.callee] > 0 {
			g.callees[e.caller] = append(g.callees[e.caller], link{e.callee, min(e.ms/g.total[e.callee], 1)})
			g.callers[e.callee] = append(g.callers[e.callee], e.caller)
		}
	}
	user := make([]*key, n)
	for i, k := range keys {
		if isSpawn(k) {
			continue
		}
		if file, ok := relative(root, k.file); ok {
			uk := key{file, k.name, k.line}
			user[i] = &uk
		}
	}
	waits := g.confirmed()
	// Waits started by library frames and reaching a frame through library frames only, so a
	// user function's own waits are not listed again for its user caller, nor for itself when it
	// recurses through a library (`ast.NodeVisitor`).
	foreign := g.waits(func(c int) bool { return user[c] == nil })
	owned := 0.0
	for i, k := range user {
		if k == nil {
			continue
		}
		a := functions[*k]
		if a == nil {
			continue
		}
		a.waitsMs += waits[i]
		started := g.spawn[i]
		for _, l := range g.callees[i] {
			if user[l.to] == nil {
				started += l.share * foreign[l.to]
			}
		}
		a.spawnMs += started
		owned += started
	}
	sum := 0.0
	for _, s := range g.spawn {
		sum += s
	}
	return max(sum-owned, 0)
}

// link is a call edge: the callee and the share of its time spent under this caller.
type link struct {
	to    int
	share float64
}

// graph is a call graph over a tracing profile's frames.
type graph struct {
	total []float64
	// spawn is the waits on child processes started by this frame itself.
	spawn []float64
	// callees: caller -> [(callee, share of the callee's time spent under this caller)]
	callees [][]link
	callers [][]int
}

// relevantFrames marks the frames above a wait: only those matter.
func (g *graph) relevantFrames(only func(int) bool) []bool {
	relevant := make([]bool, len(g.total))
	var todo []int
	for i := range g.total {
		if g.spawn[i] > 0 && only(i) {
			todo = append(todo, i)
		}
	}
	for len(todo) > 0 {
		i := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if relevant[i] {
			continue
		}
		relevant[i] = true
		for _, c := range g.callers[i] {
			if !relevant[c] {
				todo = append(todo, c)
			}
		}
	}
	return relevant
}

// waits counts the waits under each frame, counting only the frames `only` accepts: its own, plus
// each callee's in the share of the callee's time spent under it, never more than its own time.
// Recursion (a cycle of calls) shares one total, so no wait goes around a cycle twice.
func (g *graph) waits(only func(int) bool) []float64 {
	n := len(g.total)
	relevant := g.relevantFrames(only)
	waits := make([]float64, n)
	component := make([]int, n)
	for i := range component {
		component[i] = -1
	}
	for id, scc := range sccs(g.callees, relevant) {
		for _, m := range scc {
			component[m] = id
		}
		own := 0.0
		for _, m := range scc {
			if only(m) {
				own += g.spawn[m]
			}
		}
		under := 0.0
		for _, m := range scc {
			for _, l := range g.callees[m] {
				if relevant[l.to] && component[l.to] != id && only(l.to) {
					under += l.share * waits[l.to]
				}
			}
		}
		for _, m := range scc {
			waits[m] = min(own+under, max(g.total[m], g.spawn[m]))
		}
	}
	return waits
}

// confirmed counts the waits known to happen under each frame: its own, plus from each callee
// the part the callee's other callers cannot account for (its waits less the time it spent under
// them). A per-caller share would charge a shared helper's waits to callers that only ran its CPU
// work. Calls within a recursive component confirm nothing for the other members.
func (g *graph) confirmed() []float64 {
	n := len(g.total)
	relevant := g.relevantFrames(func(int) bool { return true })
	waits := make([]float64, n)
	component := make([]int, n)
	for i := range component {
		component[i] = -1
	}
	for id, scc := range sccs(g.callees, relevant) {
		for _, m := range scc {
			component[m] = id
		}
		for _, m := range scc {
			under := 0.0
			for _, l := range g.callees[m] {
				if relevant[l.to] && component[l.to] != id {
					under += max(waits[l.to]-(1-l.share)*g.total[l.to], 0)
				}
			}
			waits[m] = min(g.spawn[m]+under, max(g.total[m], g.spawn[m]))
		}
	}
	return waits
}

// sccs returns the strongly connected components of the relevant frames, callees before their
// callers (Tarjan's algorithm, without recursion).
func sccs(edges [][]link, relevant []bool) [][]int {
	n := len(edges)
	const unset = -1
	index := make([]int, n)
	low := make([]int, n)
	onStack := make([]bool, n)
	for i := range index {
		index[i] = unset
	}
	var stack []int
	var out [][]int
	next := 0
	for start := 0; start < n; start++ {
		if !relevant[start] || index[start] != unset {
			continue
		}
		index[start], low[start] = next, next
		next++
		stack = append(stack, start)
		onStack[start] = true
		type step struct{ v, e int }
		work := []step{{start, 0}}
		for len(work) > 0 {
			top := &work[len(work)-1]
			v, e := top.v, top.e
			if e < len(edges[v]) {
				top.e++
				w := edges[v][e].to
				if !relevant[w] {
					continue
				}
				if index[w] == unset {
					index[w], low[w] = next, next
					next++
					stack = append(stack, w)
					onStack[w] = true
					work = append(work, step{w, 0})
				} else if onStack[w] {
					low[v] = min(low[v], index[w])
				}
				continue
			}
			work = work[:len(work)-1]
			if len(work) > 0 {
				parent := work[len(work)-1].v
				low[parent] = min(low[parent], low[v])
			}
			if low[v] == index[v] {
				var scc []int
				for len(stack) > 0 {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w] = false
					scc = append(scc, w)
					if w == v {
						break
					}
				}
				out = append(out, scc)
			}
		}
	}
	return out
}
