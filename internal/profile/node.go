package profile

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/lang/ts"
)

// key identifies a function: its file, name and first line.
type key struct {
	file string
	name string
	line int
}

// callerAcc is one caller's share of a function.
type callerAcc struct {
	ms       float64
	calls    uint64
	hasCalls bool
}

// acc is one function's numbers before advice.
type acc struct {
	selfMs   float64
	totalMs  float64
	calls    uint64
	hasCalls bool
	callers  map[key]*callerAcc
	// spawnMs is the waiting on child processes this function started itself.
	spawnMs float64
	// waitsMs is the waiting on child processes under this function, its callees' included.
	waitsMs float64
	// blockedMs is the time in blocking calls it makes itself (`time.sleep`, a socket read, a
	// lock, a queue, a future): the same work in Go still waits.
	blockedMs float64
	// handsOff: it starts threads or hands work to a pool; the work runs where the profile does
	// not look.
	handsOff bool
}

func (a *acc) caller(k key) *callerAcc {
	if a.callers == nil {
		a.callers = map[key]*callerAcc{}
	}
	c := a.callers[k]
	if c == nil {
		c = &callerAcc{}
		a.callers[k] = c
	}
	return c
}

func get(m map[key]*acc, k key) *acc {
	a := m[k]
	if a == nil {
		a = &acc{}
		m[k] = a
	}
	return a
}

// nodeLaunch is how the workload starts with the CPU profiler on.
type nodeLaunch struct {
	// args are the arguments after the program.
	args []string
	// nodeOptions is the `NODE_OPTIONS` to set, which also reaches the node processes a wrapper
	// starts; empty for none.
	nodeOptions string
}

// isNode reports whether program is node itself rather than a wrapper such as `npx` or `npm`.
func isNode(program string) bool {
	base := filepath.Base(program)
	return strings.TrimSuffix(base, filepath.Ext(base)) == "node"
}

// cpuProfProbe is the command that asks a node for its version and whether it allows
// `--cpu-prof` in `NODE_OPTIONS`. It runs in the workload's directory (root), where a relative
// path or a version manager's shim finds the node the workload gets, and without `NODE_OPTIONS`,
// so a preload named there runs once, in the workload.
func cpuProfProbe(ctx context.Context, program, root string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, program, "-p", "process.version + ' ' + process.allowedNodeEnvironmentFlags.has('--cpu-prof')")
	cmd.Dir = root
	cmd.Env = envWithout("NODE_OPTIONS")
	return cmd
}

// nodeRefusingCPUProfOption is the version of a node that refuses `--cpu-prof` in
// `NODE_OPTIONS` (22.14 does; 22.23 and 26 do not allow it either), asked of the node itself.
// Empty when it accepts the flag or could not be asked.
func nodeRefusingCPUProfOption(program, root string) string {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	out, err := output(cpuProfProbe(ctx, program, root))
	if err != nil {
		return ""
	}
	first, _, _ := strings.Cut(strings.TrimSpace(out), "\n")
	version, allowed, ok := strings.Cut(strings.TrimSpace(first), " ")
	if !ok || allowed != "false" {
		return ""
	}
	return version
}

// makeNodeLaunch chooses how to switch the profiler on. `NODE_OPTIONS` reaches every node
// process, wrappers' children included, so it is used unless the node refuses `--cpu-prof` there
// (refused names that node's version). Such a node gets the flags as arguments, which every node
// accepts, and a wrapper is refused before it runs.
func makeNodeLaunch(command []string, refused, dir, inherited string) (nodeLaunch, error) {
	if refused != "" {
		if !isNode(command[0]) {
			return nodeLaunch{}, fmt.Errorf("this Node (%s) refuses --cpu-prof in NODE_OPTIONS, so `profile` cannot "+
				"reach the node that `%s` starts. Run the script with `node` directly, or use a newer Node "+
				"(24 allows it).", refused, command[0])
		}
		args := []string{"--cpu-prof", "--cpu-prof-dir=" + dir}
		args = append(args, command[1:]...)
		return nodeLaunch{args: args}, nil
	}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(dir)
	options := strings.TrimSpace(inherited + ` --cpu-prof --cpu-prof-dir="` + quoted + `"`)
	return nodeLaunch{args: command[1:], nodeOptions: options}, nil
}

// runNode runs a node workload under `--cpu-prof` and reads the profiles it wrote: functions, the
// ms of waits on child processes no user function owns, and the run's ms.
func init() { Profilers.Register(core.LangTS, nodeProfiler{}) }

// defaultLanguage is the language `profile` assumes when no language plugin claims the
// repository, as `analyze` does: TS/JS.
const defaultLanguage = core.LangTS

// nodeProfiler runs the workload with node's --cpu-prof.
type nodeProfiler struct{}

func (nodeProfiler) Run(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, error) {
	f, u, t, _, err := runNode(ctx, root, command, work)
	return f, u, t, err
}

// RunMapped is Run that also says which compiled scripts were reported at the sources their
// source maps name.
func (nodeProfiler) RunMapped(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, []ScriptMap, error) {
	return runNode(ctx, root, command, work)
}

func (nodeProfiler) Note() string { return "" }

func (nodeProfiler) SpawnCalls(path, source string) []spawnCall { return jsSpawnCalls(path, source) }

func (nodeProfiler) Functions(file string, data []byte) []lang.Fn {
	return ts.ExportedFunctions(file, string(data))
}

func (nodeProfiler) Compiled(string) []Compiled { return nil }

func runNode(ctx context.Context, root string, command []string, work string) (map[key]*acc, float64, float64, []ScriptMap, error) {
	dir := filepath.Join(work, "node")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, 0, 0, nil, err
	}
	probed := "node"
	if isNode(command[0]) {
		probed = command[0]
	}
	refused := nodeRefusingCPUProfOption(probed, root)
	launch, err := makeNodeLaunch(command, refused, dir, os.Getenv("NODE_OPTIONS"))
	if err != nil {
		return nil, 0, 0, nil, err
	}
	env := os.Environ()
	if launch.nodeOptions != "" {
		env = append(envWithout("NODE_OPTIONS"), "NODE_OPTIONS="+launch.nodeOptions)
	}
	argv := append([]string{command[0]}, launch.args...)
	if _, err := runWorkload(ctx, root, argv, env); err != nil {
		return nil, 0, 0, nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, 0, 0, nil, err
	}
	functions := map[key]*acc{}
	var total, unowned float64
	maps := &scriptMaps{}
	for _, e := range entries {
		data, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, 0, 0, nil, err
		}
		var p cpuProfile
		if err := json.Unmarshal(data, &p); err != nil {
			return nil, 0, 0, nil, fmt.Errorf("reading %s: %w", e.Name(), err)
		}
		total += mergeCPUProfileMapped(root, &p, functions, &unowned, maps)
	}
	if total == 0 {
		return nil, 0, 0, nil, fmt.Errorf("no CPU profile was written: is the workload a node process?")
	}
	return functions, unowned, total, maps.summary(), nil
}

// cpuProfile is the part of a `.cpuprofile` this reads.
type cpuProfile struct {
	Nodes     []cpuNode `json:"nodes"`
	Samples   []int     `json:"samples"`
	StartTime float64   `json:"startTime"`
	EndTime   float64   `json:"endTime"`
}

type cpuNode struct {
	ID        uint64   `json:"id"`
	HitCount  float64  `json:"hitCount"`
	Children  []uint64 `json:"children"`
	CallFrame struct {
		FunctionName string `json:"functionName"`
		URL          string `json:"url"`
		LineNumber   int64  `json:"lineNumber"`
		ColumnNumber int64  `json:"columnNumber"`
	} `json:"callFrame"`
}

// frame is a `.cpuprofile` node: its key when it is user code, its own time, its children.
type frame struct {
	key      *key
	selfMs   float64
	children []uint64
	// spawn: `execSync` and its kin, where the thread blocks until the child process exits.
	spawn bool
}

// nodeSpawns are the `node:child_process` functions that block until the child exits.
var nodeSpawns = []string{"execSync", "execFileSync", "spawnSync"}

func isNodeSpawn(name string) bool {
	for _, s := range nodeSpawns {
		if s == name {
			return true
		}
	}
	return false
}

func anonymous(name string) bool { return strings.HasPrefix(name, "(anonymous)") }

// mergeCPUProfile adds one `.cpuprofile` to functions, and to unowned the waits on child
// processes with no user frame above them; it returns the profile's duration in ms.
func mergeCPUProfile(root string, p *cpuProfile, functions map[key]*acc, unowned *float64) float64 {
	return mergeCPUProfileMapped(root, p, functions, unowned, &scriptMaps{})
}

// mergeCPUProfileMapped is mergeCPUProfile reporting the frames of compiled scripts at the
// sources their maps name.
func mergeCPUProfileMapped(root string, p *cpuProfile, functions map[key]*acc, unowned *float64, maps *scriptMaps) float64 {
	if p.Nodes == nil {
		return 0
	}
	samples := max(len(p.Samples), 1)
	durationMs := (p.EndTime - p.StartTime) / 1000
	perSample := durationMs / float64(samples)
	byID := make(map[uint64]*frame, len(p.Nodes))
	isChild := map[uint64]bool{}
	var order []uint64
	for _, n := range p.Nodes {
		name := n.CallFrame.FunctionName
		url := n.CallFrame.URL
		line := int(n.CallFrame.LineNumber + 1)
		if line < 0 {
			line = 0
		}
		var k *key
		if file, ok := relative(root, url); ok {
			placed := true
			switch at := maps.place(root, file, int(n.CallFrame.LineNumber), int(n.CallFrame.ColumnNumber)); {
			case at.library:
				placed = false
			case at.file != "":
				file, line = at.file, at.line
			}
			if placed {
				shown := name
				if name == "" {
					shown = fmt.Sprintf("(anonymous):%d", line)
				}
				k = &key{file, shown, line}
			}
		}
		for _, c := range n.Children {
			isChild[c] = true
		}
		if _, dup := byID[n.ID]; !dup {
			order = append(order, n.ID)
		}
		byID[n.ID] = &frame{
			key:      k,
			selfMs:   n.HitCount * perSample,
			children: n.Children,
			spawn:    url == "node:child_process" && isNodeSpawn(name),
		}
	}
	// Inclusive time per node, depth first.
	memo := map[uint64]float64{}
	var total func(id uint64) float64
	total = func(id uint64) float64 {
		if t, ok := memo[id]; ok {
			return t
		}
		f := byID[id]
		if f == nil {
			return 0
		}
		memo[id] = 0 // a cycle in a corrupt profile ends here
		t := f.selfMs
		for _, c := range f.children {
			t += total(c)
		}
		memo[id] = t
		return t
	}
	// Walk from the roots, tracking the repo frames on the stack: recursion counts once, and a
	// callee's caller is the nearest *named* repo frame above it (callbacks are skipped).
	type item struct {
		id     uint64
		active []key
	}
	var stack []item
	for i := len(order) - 1; i >= 0; i-- {
		if id := order[i]; !isChild[id] {
			stack = append(stack, item{id: id})
		}
	}
	for len(stack) > 0 {
		it := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		f := byID[it.id]
		if f == nil {
			continue
		}
		if f.spawn {
			// The outermost blocking call: everything under it is the wait (`execSync` calls
			// `spawnSync`). It goes to the nearest named user frame, as callers do, and counts
			// once for each frame on the stack.
			waited := total(it.id)
			if owner, ok := nearestNamed(it.active); ok {
				get(functions, owner).spawnMs += waited
				seen := map[key]bool{}
				for _, k := range it.active {
					if !seen[k] {
						seen[k] = true
						get(functions, k).waitsMs += waited
					}
				}
			} else if len(it.active) > 0 {
				owner := it.active[len(it.active)-1]
				get(functions, owner).spawnMs += waited
				seen := map[key]bool{}
				for _, k := range it.active {
					if !seen[k] {
						seen[k] = true
						get(functions, k).waitsMs += waited
					}
				}
			} else {
				*unowned += waited
			}
			continue
		}
		next := it.active
		if f.key != nil {
			k := *f.key
			inclusive := total(it.id)
			a := get(functions, k)
			a.selfMs += f.selfMs
			if !contains(it.active, k) {
				a.totalMs += inclusive
				if caller, ok := nearestNamed(it.active); ok && caller != k {
					a.caller(caller).ms += inclusive
				}
			}
			// Anonymous callbacks stay on the stack too; the caller lookup above skips them.
			next = append(append([]key(nil), it.active...), k)
		}
		for i := len(f.children) - 1; i >= 0; i-- {
			stack = append(stack, item{id: f.children[i], active: next})
		}
	}
	return durationMs
}

func contains(keys []key, k key) bool {
	for _, x := range keys {
		if x == k {
			return true
		}
	}
	return false
}

// nearestNamed is the innermost frame of the stack that is not an anonymous callback.
func nearestNamed(active []key) (key, bool) {
	for i := len(active) - 1; i >= 0; i-- {
		if !anonymous(active[i].name) {
			return active[i], true
		}
	}
	return key{}, false
}

// sortedKeys lists a function map's keys in a fixed order.
func sortedKeys(m map[key]*acc) []key {
	keys := make([]key, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		a, b := keys[i], keys[j]
		if a.file != b.file {
			return a.file < b.file
		}
		if a.line != b.line {
			return a.line < b.line
		}
		return a.name < b.name
	})
	return keys
}
