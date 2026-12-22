// Package spec is the one description of the commands an agent can run: the MCP server builds its
// tools from it, `setup` and the skill are checked against it, and the tests that keep the three
// doors (the command line, the tools and the skill) in agreement read it.
//
// rust-anything keeps this knowledge in two places, a hand-written JSON schema per tool inside
// `mcp.rs` and a test that compares it with `--help` (`tests/tools.rs`). Here the table is data,
// so the server cannot offer a tool the table does not describe, and the agreement tests can say
// which side is missing.
//
// rust-anything's own `spec.rs` is the "new app, spec first" workflow (`new`, `spec approve`,
// `spec check`); it is internal/newapp here, and its `new` and `spec_check` tools are in [Tools].
package spec

import "github.com/boracomet/go-anything/internal/core"

// Kind is the JSON type of one tool argument.
type Kind string

const (
	String  Kind = "string"
	Integer Kind = "integer"
	Number  Kind = "number"
	Boolean Kind = "boolean"
	Strings Kind = "strings" // an array of strings
	// Object is an object whose values are strings, numbers, booleans or null: the `match` of the
	// `result` tool. It has no command line option of the same shape (the command repeats
	// `--match field=value`), so a tool with one reads it itself.
	Object Kind = "object"
)

// Param is one argument of a tool, and the command line option or argument it stands for.
type Param struct {
	// Name is the argument's name in the tool, in snake_case.
	Name string
	Kind Kind
	// Description is what an agent reads about the argument.
	Description string
	// Enum lists the only values a string argument (or each string of a Strings one) takes.
	Enum []string
	// Required arguments must be given; the command line may default them.
	Required bool
	// Pos is the 1-based place of a positional argument of the command, 0 for an option.
	Pos int
	// Flag is the option's long name without dashes ("node-arg" for the argument node_args).
	Flag string
	// Negatable options have a `--no-<flag>` twin: false is sent as that, so a tool can save the
	// opposite of an earlier true; for a list, `[]` is, and clears what is saved.
	Negatable bool
	// Min is the smallest value of an integer argument; 0 when not set.
	Min int
	// Unit is what an integer argument counts ("second"), for the message that refuses a value
	// below Min: "`timeout` must be an integer of at least 1 second".
	Unit string
	// Rest arguments are an array of words that go after `--` on the command line, with the
	// option named by Flag switched on: the test command of `record --from-tests -- npx jest`.
	// With no Flag the words are the command's own: the workload of `go [root] -- python3 app.py`.
	Rest bool
}

// Hints say how a tool behaves, as the MCP tool annotations do.
type Hints struct {
	ReadOnly    bool
	Destructive bool
	Idempotent  bool
	// OpenWorld tools run the original's code or other programs.
	OpenWorld bool
}

// Tool is one step as an MCP tool, and the command it runs.
type Tool struct {
	Name        string
	Title       string
	Description string
	// Command is the command line path, without the program name: {"gate"}.
	Command []string
	Hints   Hints
	Params  []Param
	// Fixed are options the tool always runs the command with, after the command path:
	// `obligations --check`.
	Fixed []string
	// JSON tools run with `--json` and answer with what the command printed.
	JSON bool
	// CLIOnly lists the options of the command no argument stands for: the terminal needs them
	// (where output goes, how it is printed) and a tool does not.
	CLIOnly []string
}

// Required lists the names of the arguments a call must give.
func (t Tool) Required() []string {
	var names []string
	for _, p := range t.Params {
		if p.Required {
			names = append(names, p.Name)
		}
	}
	return names
}

// Param finds an argument by name.
func (t Tool) Param(name string) (Param, bool) {
	for _, p := range t.Params {
		if p.Name == name {
			return p, true
		}
	}
	return Param{}, false
}

// Offered says whether a tool of this name is in the table.
func Offered(name string) bool {
	for _, t := range Tools() {
		if t.Name == name {
			return true
		}
	}
	return false
}

// Pending is a tool of rust-anything's server that this build does not offer yet, because the
// command behind it is a later milestone. Adding one later is: write its entry in [Tools] and
// delete its row here; the agreement tests fail until both are done.
type Pending struct {
	// Tool is the name of the tool in rust-anything's `tools/list`.
	Tool string
	// Command is the go-anything command it will run.
	Command string
	// Milestone is the PLAN.md milestone that builds the command.
	Milestone string
	// Reference is the rust-anything source the tool comes from.
	Reference string
}

// NotOffered lists every tool of rust-anything 5.1.1's server that go-anything does not offer
// yet. [Tools] and NotOffered together name all 31 of them.
var NotOffered = []Pending{}

// NoTool lists the commands that have no tool on purpose, as in rust-anything: a tool that sets
// up the agent's own configuration, or reports on the machine, or clears build output is the
// person's decision, not the agent's. `brief` prints for a person what `cases`, `confidence`
// and `report` give as data.
var NoTool = []string{"setup", "mcp", "doctor", "clean", "brief", "help", "completion"}

// detailParam is the `detail` argument of the tools whose answer has a summary view (the result
// budget, package delivery): `analyze`, `obligations` and `obligations_check`.
func detailParam() Param {
	return Param{Name: "detail", Kind: String, Flag: "detail", Enum: []string{"auto", "summary", "complete"},
		Description: "How much to give. `auto` (the default): the complete result when its JSON fits the delivery budget " +
			"(32,768 bytes, about 11,000 tokens; GO_ANYTHING_RESULT_BUDGET_BYTES sets it, 0 turns it off), otherwise its " +
			"summary view with `delivery` facts, the complete result being kept for the `result` tool. `summary`: the " +
			"summary view whatever the size. `complete`: everything in one answer whatever the size."}
}

// moduleParam is the first argument of every tool that works on one port module.
func moduleParam() Param {
	return Param{Name: "module", Kind: String, Required: true, Pos: 1,
		Description: "Folder of the port module (holds go-anything.json)."}
}

func nodeArgs() Param {
	return Param{Name: "node_args", Kind: Strings, Flag: "node-arg",
		Description: `Extra arguments for node, e.g. ["--import=tsx"].`}
}

func resolveFrom() Param {
	return Param{Name: "resolve_from", Kind: String, Flag: "resolve-from",
		Description: "TS/JS: resolve npm packages the original imports from this folder's node_modules when its own tree has none installed."}
}

func toleranceParams() []Param {
	return []Param{
		{Name: "float_tolerance", Kind: Number, Flag: "float-tolerance"},
		{Name: "allow_large_tolerance", Kind: Boolean, Flag: "allow-large-tolerance",
			Description: "Allow a float_tolerance above 1e-6."},
	}
}

// Tools is every tool this build can offer, in the order `tools/list` gives them (rust-anything's
// order, without the tools of [NotOffered]).
func Tools() []Tool {
	tools := []Tool{
		{
			Name: "analyze", Title: "Analyze repository", Command: []string{"analyze"}, JSON: true,
			Hints:   Hints{ReadOnly: true, Idempotent: true},
			CLIOnly: []string{"out", "sarif"},
			Description: "Map a repository (Python or TypeScript/JavaScript): units, port order (waves), readiness, " +
				"risks with file:line, the bridge each unit needs, and where to start: the best first ports.",
			Params: []Param{
				{Name: "root", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "lang", Kind: String, Flag: "lang", Enum: []string{"python", "ts"},
					Description: "Source language; detected from the repository when omitted."},
				{Name: "whole_app", Kind: Boolean, Flag: "whole-app",
					Description: "Plan a whole-app port: entry points and shape (cli, server, library), every dependency " +
						"(imported or declared) with its Go fit, pieces in port order (units that import each other move " +
						"together), and numbered decisions for the user, each with a recommended answer."},
				{Name: "package", Kind: Strings, Flag: "package",
					Description: "Plan only these packages (name or folder). The result's `scope` says how many files were planned and what was left out."},
				{Name: "include", Kind: Strings, Flag: "include",
					Description: "Plan only files matching these gitignore-style patterns. `**` plans everything."},
				{Name: "exclude", Kind: Strings, Flag: "exclude",
					Description: "Leave out files matching these gitignore-style patterns."},
				detailParam(),
			},
		},
		{
			Name: "bridge", Title: "Scaffold port module", Command: []string{"bridge"},
			Description: "Write the port module of one unit, `<root>/go/<unit>-go/`: go.mod, go-anything.json, stubs to port in " +
				"port/port.go, the generated cgo side (main.go, wire.go) and the wrapper the original's callers load " +
				"(ctypes for Python, koffi for TypeScript/JavaScript). Never overwrites port/port.go. Read the " +
				"repository's port rules (`rules`) before writing the port.",
			Params: []Param{
				{Name: "root", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "unit", Kind: String, Required: true, Pos: 2,
					Description: "Unit id from analyze, or a source file inside a unit to bridge on its own."},
				{Name: "lang", Kind: String, Flag: "lang", Enum: []string{"python", "ts"},
					Description: "Source language of the unit; detected when omitted."},
				{Name: "out", Kind: String, Flag: "out", Description: "The port module's folder; defaults to `<root>/go/<unit>-go`."},
				{Name: "name", Kind: String, Flag: "name", Description: "The module name; defaults to `<unit>-go`."},
				{Name: "kind", Kind: String, Flag: "kind", Enum: []string{"cshared", "wasm"},
					Description: "TS/JS units: the C shared library loaded with koffi (default) or a WebAssembly module (GOOS=wasip1) that runs with no package. Other languages have their own bridge."},
				{Name: "force", Kind: Boolean, Flag: "force",
					Description: "Write the generated files of an existing port module again (port/port.go is kept)."},
				{Name: "exports", Kind: String, Flag: "exports",
					Description: `Read the unit's exports from this JSON file instead of the language plugin: {"files", "exports", "classes", "kept"}.`},
				{Name: "keep", Kind: Strings, Flag: "keep",
					Description: "Exports to keep in the original: `name` or `name: reason`."},
				{Name: "batch", Kind: Strings, Flag: "batch",
					Description: "Batch classes, `function:param`: the function runs over many `param` values kept in Go, on all cores, in one call. A `<Function>Index` type in port/port.go replaces the default per-item loop."},
				{Name: "as_json", Kind: Strings, Flag: "as-json",
					Description: "Type parameters the app only fills with data (`T` in `paginate<T>(items: T[])`): bridged as JSON values instead of keeping the export in the original."},
				{Name: "end_state", Kind: String, Flag: "end-state", Enum: core.EndStates,
					Description: "What the bindings are for once the port is done; ask the user before bridging. replace: the original is deleted after cut-over. bindings: callers keep importing it for good, so the bindings are public API. scaffold: the bindings are deleted at cut-over."},
			},
		},
		{
			Name: "refresh", Title: "Regenerate bindings", Command: []string{"refresh"},
			Hints: Hints{Idempotent: true},
			Description: "Regenerate the port module's cgo side and its wrapper (the Python package or index.cjs) from the " +
				"signatures in port/port.go, after changing them. A parameter the port now takes by pointer is changed in " +
				"place and written back to the caller's object. Never touches port/port.go.",
			Params: []Param{moduleParam(),
				{Name: "batch", Kind: Strings, Flag: "batch",
					Description: "Batch classes to add, `function:param`: the function runs over many `param` values kept in Go, on all cores, in one call. A `<Function>Index` type in port/port.go replaces the default per-item loop."},
			},
		},
		{
			Name: "record", Title: "Record original behavior", Command: []string{"record"},
			Hints: Hints{OpenWorld: true},
			Description: "Run the original functions on generated edge-case inputs (non-ASCII, emoji, -0, NaN, ...) plus " +
				"optional extra inputs, and save the results as cases.jsonl: the behavior the port must match.",
			Params: append([]Param{
				moduleParam(),
				{Name: "cases", Kind: Integer, Flag: "cases", Description: "Generated cases per function (default 200)."},
				{Name: "inputs", Kind: String, Flag: "inputs",
					Description: `JSONL file of extra cases: {"fn": name, "args": [...]}, plus "kwargs": {...} for Python arguments passed by keyword.`},
			}, append(withTolerance(
				"Numeric code: floats match when they differ by at most this times the larger magnitude (absolute below 1), e.g. 1e-9. Saved with the port module for diff and gate; 0 removes it. Above 1e-6 needs allow_large_tolerance: it forgives differences that are not rounding.",
			),
				Param{Name: "ignore_key_order", Kind: Boolean, Flag: "ignore-key-order", Negatable: true,
					Description: "Compare objects regardless of key order, now and in every later diff and gate; false saves the opposite."},
				Param{Name: "messages", Kind: Boolean, Flag: "messages", Negatable: true,
					Description: "Compare error messages as well as error classes, now and in every later diff and gate. Off by default: a thrown error matches on its class only. false saves the opposite."},
				nodeArgs(),
				resolveFrom(),
				Param{Name: "allow_dropped", Kind: Integer, Flag: "allow-dropped",
					Description: "Let record leave out up to this many generated inputs it could not record (the original ended the run). Default 0: record fails and keeps the old recording. gate refuses a recording that dropped any."},
				Param{Name: "test_command", Kind: Strings, Flag: "from-tests", Rest: true,
					Description: "TS/JS or Python: also record every call the original's own test suite makes to the unit's functions. The test command as words, e.g. [\"npx\", \"jest\"] or [\"pytest\"]; it runs in the original's folder. Cannot be combined with sandbox."},
				Param{Name: "pin_clock", Kind: Boolean, Flag: "pin-clock", Negatable: true,
					Description: "TS/JS and Python: true pins the clock and random numbers on both sides while recording and diffing (TZ=UTC, Date.now, new Date, Math.random; time.time, datetime.now, date.today, random), kept for later runs; false stops pinning."},
				Param{Name: "profile", Kind: String, Flag: "profile", Enum: []string{"host", "android"},
					Description: "Record on this machine (default) or on a connected Android device (Java and Kotlin units)."},
				Param{Name: "device", Kind: String, Flag: "device",
					Description: "Android device serial; picked automatically when only one is connected."},
				Param{Name: "sandbox", Kind: Boolean, Flag: "sandbox",
					Description: "Run the original with no network, its repository read-only and a CPU limit and, on Linux only, a memory limit: bubblewrap on Linux, sandbox-exec on macOS. Fails when the tool is missing rather than recording unsandboxed. Not with test_command or profile android."},
				Param{Name: "explore_states", Kind: Integer, Flag: "explore-states",
					Description: "TS/JS and Python classes: explore up to this many distinct states of each class (default 100; 0 explores nothing). Every method is called in every state reached, and each transition is recorded followed by the calls that tell the state it reaches from every other state, so a port that answers right but lands in the wrong state fails diff. record prints a line per class, and recorded-from.json keeps it as `explored`."},
				Param{Name: "explore_depth", Kind: Integer, Flag: "explore-depth",
					Description: "The longest call sequence state exploration follows (default 8)."},
			)...),
			// `--module` is the terminal's: the tool's `module` is the port module's folder.
			CLIOnly: []string{"module"},
		},
		{
			Name: "explore", Title: "Explore class states", Command: []string{"explore"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true, OpenWorld: true},
			Description: "Explore every state a class of the original reaches (TS/JS and Python), breadth first: from the constructor, " +
				"call every method on small shared arguments in every state found. A state is the instance's own fields and what " +
				"each call answers there. Returns each class's states (by the shortest call sequence that reaches them, with their " +
				"fields), transitions, per-method coverage, which bound stopped the search, and the number of scenarios `record` " +
				"adds for them (`summaries`, `lines`). Reads `explore.json` in the module for chosen arguments and bounds; leaves " +
				"the recording as it was.",
			Params: []Param{
				moduleParam(),
				{Name: "class", Kind: String, Flag: "class", Description: "Only this class."},
				{Name: "states", Kind: Integer, Flag: "states", Min: 1, Description: "Stop after this many distinct states of a class (default 100)."},
				{Name: "depth", Kind: Integer, Flag: "depth", Description: "The longest call sequence to follow (default 8)."},
				{Name: "dot", Kind: String, Flag: "dot",
					Description: "Also write the state graph as Graphviz DOT to this new file, in a folder that exists (an existing file is refused)."},
				nodeArgs(),
				resolveFrom(),
				{Name: "sandbox", Kind: Boolean, Flag: "sandbox",
					Description: "Run the original as record's sandbox does: no network, its repository read-only and a CPU limit and, on Linux only, a memory limit."},
			},
		},
		{
			Name: "build", Title: "Build port module", Command: []string{"build"},
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Build the port module: its C shared library into build/ (go build -buildmode=c-shared), the one binary " +
				"every source language loads, or its WebAssembly module for a wasm bridge. With `profile: \"android\"`, build the " +
				"JNI library for Android ABIs into `jniLibs/` (Java and Kotlin units; needs the Android NDK).",
			Params: []Param{moduleParam(),
				{Name: "profile", Kind: String, Flag: "profile", Enum: []string{"host", "android"},
					Description: "Build for this machine (default) or for Android."},
				{Name: "abi", Kind: Strings, Flag: "abi", Enum: []string{"arm64-v8a", "armeabi-v7a", "x86_64", "x86"},
					Description: "Android ABIs; defaults to arm64-v8a, armeabi-v7a and x86_64."},
				{Name: "api", Kind: Integer, Flag: "api", Min: 26, Description: "Android API level (at least 26; default 26)."},
				{Name: "ndk", Kind: String, Flag: "ndk", Description: "Android NDK root; found from ANDROID_NDK_HOME or the SDK when omitted."},
				{Name: "jni_libs", Kind: String, Flag: "jni-libs", Description: "Where to install the Android libraries; defaults to `<module>/jniLibs`."},
			},
		},
		{
			Name: "diff", Title: "Diff port against recording", Command: []string{"diff"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Replay cases.jsonl against the built port, called as the original's callers call it, and list " +
				"mismatches. `comparison` says what was loosened (float tolerance, key order, error messages) and `recording` " +
				"whether the recording can be trusted (changed original, edited cases, no fingerprint, dropped cases); a " +
				"failed verdict sets isError and `verdict: \"fail\"`.",
			Params: append([]Param{
				moduleParam(),
				{Name: "ignore_key_order", Kind: Boolean, Flag: "ignore-key-order", Negatable: true,
					Description: "Compare objects regardless of key order for this run; false compares key order whatever record saved."},
			}, append(withTolerance(
				"Floats match within this tolerance for this run (the one saved by record otherwise). Above 1e-6 needs allow_large_tolerance.",
			),
				nodeArgs(),
				Param{Name: "all", Kind: Boolean, Flag: "all", Description: "List every mismatch, not only the first 20 (the distinct differences always count them all)."},
				Param{Name: "group", Kind: String, Flag: "group",
					Description: "Show the mismatches of one distinct difference, by the `id` the groups list. The verdict stays the whole diff's. Not with all."},
				Param{Name: "show", Kind: Integer, Flag: "show", Min: 1,
					Description: "How many mismatches of group to show (default 5). Needs group."},
				Param{Name: "redact", Kind: Boolean, Flag: "redact",
					Description: "Mismatches as shapes only: where they differ, types, lengths and hashes, never values or arguments; safe to paste into an issue or hand to another agent."},
				Param{Name: "write_known_failures", Kind: Boolean, Flag: "write-known-failures",
					Description: "List every case that fails now in known-failures.txt, replacing it, while the port is under way. A listed case is still reported as a difference, never as a match: `known_failures` counts passing, known-failing and failing cases, and gate fails on a listed case unless it is given accept_known_failures. Refused when the port lacks a function or the recording cannot be trusted. Not with group."},
				Param{Name: "prune_known_failures", Kind: Boolean, Flag: "prune-known-failures",
					Description: "Delete the entries of known-failures.txt that no longer fail (`known_failures.fixed` names them)."},
				Param{Name: "profile", Kind: String, Flag: "profile", Enum: []string{"host", "android"},
					Description: "Diff on this machine (default) or on a connected Android device, against the library built for its ABI (Java and Kotlin units)."},
				Param{Name: "device", Kind: String, Flag: "device",
					Description: "Android device serial; picked automatically when only one is connected."},
				Param{Name: "jni_libs", Kind: String, Flag: "jni-libs",
					Description: "Android libraries folder to diff; defaults to `<module>/jniLibs`."},
			)...),
		},
		{
			Name: "profile", Title: "Profile a workload", Command: []string{"profile"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Run a real workload (a command: a node or python3 script) under the language's profiler and rank " +
				"the repository's hot functions by inclusive time, with their callers, call counts and advice: what to port " +
				"together, which loops to batch, what is already compiled, and the time spent waiting on child processes, " +
				"which porting does not shorten. Compiled JavaScript whose script names a source map (`//# sourceMappingURL=`, " +
				"tsc's `sourceMap`) is reported at the TypeScript source and line the map gives; `source_maps` lists each " +
				"such script with its sources, why one could not be used, and sources edited since the build. With `pprof`, " +
				"import a local symbolized CPU profile exported by Pyroscope or Go (protobuf, optionally gzip) instead of " +
				"running a workload. With `hotpath`, `root` is a finished port module, and the profile is of the functions " +
				"inside the port on its recorded cases. Profile before porting: leaf functions called one at a time are slower in " +
				"Go once each call crosses the bridge.",
			Params: []Param{
				{Name: "root", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "command", Kind: Strings, Rest: true,
					Description: `The workload, run in root: ["node", "bench.mjs"] or ["python3", "bench.py"]. Required unless ` + "`pprof` or `hotpath`" + ` is given.`},
				{Name: "lang", Kind: String, Flag: "lang", Enum: []string{"ts", "python", "c", "ruby", "java", "kotlin", "php", "csharp", "powershell", "swift", "rust"},
					Description: "Source language; detected from the repository when omitted."},
				{Name: "pprof", Kind: String, Flag: "pprof",
					Description: "Path to a regular file containing a symbolized pprof CPU profile (protobuf, optionally gzip). MCP uses stdin for JSON-RPC. Use the CLI to import from stdin."},
				{Name: "strip_prefix", Kind: String, Flag: "strip-prefix",
					Description: "Map this profile source directory (for example `/app`) to the repository root. Only with `pprof`."},
				{Name: "hotpath", Kind: Boolean, Flag: "hotpath",
					Description: "Profile the functions inside the finished port module `root`, without the bridge: shares of the port's own time, not a comparison with the original. Not with command, pprof, strip_prefix or lang."},
			},
		},
		{
			Name: "go", Title: "Run the hot-path loop", Command: []string{"go"}, JSON: true,
			Hints:   Hints{Destructive: true, OpenWorld: true},
			CLIOnly: []string{"root"},
			Description: "The hot-path loop in one call: profile the workload, pick the top portable function (the outermost " +
				"loop), bridge it into `<root>/go/<function>-go`, record generated cases plus the calls the workload makes, " +
				"write TASK.md, hand the port to `agent` (claude, codex, or a command reading the prompt on stdin), then build, " +
				"diff and gate, and switch the unit on with `enable` only when every case matches, gate passes and `bench` " +
				"shows it is not slower as its callers call it. Without `agent` it stops at `waiting_for_port`: port " +
				"port/port.go as TASK.md says and call go again; finished steps are kept. Returns the stage " +
				"(waiting_for_port, thin, mismatch, gate_failed, slower, on, passed), where `thin` means too few recorded " +
				"cases to trust a port against and cases accepted through known-diffs.jsonl stop it at mismatch, the speedup, " +
				"the pick, the steps and what to do next. TASK.md includes the repository's port rules (`rules`).",
			Params: []Param{
				{Name: "root", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "command", Kind: Strings, Required: true, Rest: true,
					Description: `The workload, run in root: ["python3", "app.py"].`},
				{Name: "agent", Kind: String, Flag: "agent",
					Description: "claude, codex, or a command that reads a prompt on stdin. Omit to port it yourself."},
				{Name: "function", Kind: String, Flag: "function", Description: "Port this hot function instead of the profile's pick."},
				{Name: "lang", Kind: String, Flag: "lang", Enum: []string{"python", "ts"},
					Description: "Source language; detected from the repository when omitted."},
				{Name: "count", Kind: Integer, Flag: "count",
					Description: "Generated cases per function (default 200); fewer come out for untyped parameters, and the outcome says how many were generated and how many captured."},
				{Name: "rounds", Kind: Integer, Flag: "rounds", Min: 1,
					Description: "Agent turns: the port, then one per failing diff or gate (default 3). Needs agent."},
				{Name: "stop_on_repeat", Kind: Boolean, Flag: "stop-on-repeat",
					Description: "Stop at two consecutive complete failed comparisons with identical mismatches, port source and built library. The stage stays `mismatch` and the unit stays off; incomplete runs, wasm, batch checks, compile errors and gate failures are left to the turn limit, and a passing result is never reused. Needs agent."},
				{Name: "min_cases", Kind: Integer, Flag: "min-cases",
					Description: "Recorded cases that did not throw in the original, at least, before the port goes to the agent or is switched on (default 20); the stage is `thin` below it."},
			},
		},
		{
			Name: "enable", Title: "Switch a unit on", Command: []string{"enable"}, JSON: true,
			Hints: Hints{Destructive: true, Idempotent: true},
			Description: "Switch a ported unit on (Python or TypeScript/JavaScript): one marked block in each original source " +
				"file rebinds the unit's functions to the built Go module, for every caller, with no import changed. " +
				"`GO_ANYTHING_MODE=old` or `GO_ANYTHING_UNIT_<NAME>=original` runs the original for one run. Refuses while " +
				"recorded cases differ unless `force`, `partial`, or `only` names functions that match, and, as `gate` does, " +
				"while the recording is stale, edited, empty or missing cases for an export, or while the last `gate` of exactly " +
				"this port failed in `behavior`, `batch`, `canary` or `held-out`; `force` goes past those too and " +
				"says so in the result `notes` and the audit log.",
			Params: []Param{
				moduleParam(),
				{Name: "only", Kind: Strings, Flag: "only", Description: "Switch on only these exported functions."},
				{Name: "partial", Kind: Boolean, Flag: "partial",
					Description: "Switch on only the functions whose recorded cases all match; leave the rest in the original."},
				{Name: "force", Kind: Boolean, Flag: "force", Description: "Switch it on even when a check fails."},
			},
		},
		{
			Name: "disable", Title: "Switch a unit off", Command: []string{"disable"}, JSON: true,
			Hints:       Hints{Destructive: true, Idempotent: true},
			Description: "Switch a unit off: removes exactly the lines enable added, leaving the source files byte for byte as they were.",
			Params:      []Param{moduleParam()},
		},
		{
			Name: "report", Title: "Write a report card", Command: []string{"report"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Write `<module>/report/REPORT.md`, `card.svg` and `report.json` for a pull request or README: the unit, " +
				"recorded cases matched (diff), speedup call included (bench), whether it is on or off, and the machine. " +
				"Builds first; a number comes from a bench run and is marked not measured when there is none.",
			Params: []Param{
				moduleParam(),
				{Name: "out", Kind: String, Flag: "out", Description: "Output folder; defaults to `<module>/report`."},
				{Name: "min_ms", Kind: Integer, Flag: "min-ms", Min: 1,
					Description: "Time the port first, with at least this many milliseconds per function and side, and report that fresh result instead of the one bench saved."},
				nodeArgs(),
				resolveFrom(),
			},
		},
		{
			Name: "bench", Title: "Benchmark port", Command: []string{"bench"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Time the recorded cases on the original and on the built Go module, crossing the bridge included; " +
				"speedup below 1 means the port is slower as its callers call it. With `compare` ([before, after]), " +
				"compares two saved bench --json reports offline by function without running either program. " +
				"Returns one row per function in `rows`.",
			Params: []Param{
				{Name: "module", Kind: String, Pos: 1,
					Description: "Folder of the port module (holds go-anything.json). Omit when using `compare`."},
				{Name: "min_ms", Kind: Integer, Flag: "min-ms",
					Description: "Minimum measured time per function and side, in milliseconds (default 200)."},
				nodeArgs(),
				{Name: "baseline", Kind: Boolean, Flag: "baseline",
					Description: "Time the original alone, before there is a port (TS/JS; nothing is built, no bench result is saved). Returns one row per function in `rows`, with `original_ns` only. Not with explain or batch_sweep."},
				{Name: "batch_sweep", Kind: String, Flag: "batch-sweep",
					Description: "TS/JS: for one function with a batch (`bridge --batch function:param`), time the recorded calls across batch sizes: the original once per item against the port's batch class, in paired trials. Returns `rows` per size and `smallest_win`, the smallest size from which the batch keeps winning (null when none). Separate from the ordinary bench options."},
				{Name: "batch_sizes", Kind: String, Flag: "batch-sizes",
					Description: "Up to 16 comma-separated sizes for batch_sweep, such as 1,2,5,10. Default steps through 1/2/5 multiples to the recording size."},
				{Name: "explain", Kind: Boolean, Flag: "explain",
					Description: "Say per function what the numbers allow to conclude and what to do about it; `rows` stays, and `explain` lists the lines."},
				{Name: "compare", Kind: Strings, Flag: "compare",
					Description: "Two saved bench --json files ([before, after]) to compare offline without running either program."},
				resolveFrom(),
			},
		},
		{
			Name: "fuzz", Title: "Fuzz port against original", Command: []string{"fuzz"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Live differential test: generate fresh inputs from a new seed (the record generator, without the cases " +
				"already recorded), run them through the original and the built port, and report mismatches the recording " +
				"missed. Returns the seed to replay, counts, the first mismatches and, in `smaller`, the first one on the smallest " +
				"input the search found; `keep` appends mismatching (or all) " +
				"fresh cases to cases.jsonl so the next diff and gate check them. Works for Python and TypeScript/JavaScript " +
				"ports.",
			Params: []Param{
				moduleParam(),
				{Name: "cases", Kind: Integer, Flag: "cases", Description: "Fresh cases per function in each round (default 200)."},
				{Name: "seed", Kind: Integer, Flag: "seed",
					Description: "Seed of the first round; random when omitted (returned as `seed`). Later rounds count up from it."},
				{Name: "time", Kind: Number, Flag: "time",
					Description: "Keep running new rounds until this many seconds have passed; one round when omitted."},
				{Name: "keep", Kind: String, Flag: "keep", Enum: []string{"mismatches", "all"},
					Description: "Append the mismatching fresh cases, or all of them, to cases.jsonl."},
				{Name: "generator", Kind: String, Flag: "generator",
					Description: `Command that prints each round's inputs in record's --inputs format ({"fn": .., "args": [..]}), in place of the built-in generator; it runs with GO_ANYTHING_SEED and GO_ANYTHING_CASES set, so a seed replays it. A non-zero exit or a bad line fails the run.`},
				{Name: "journal", Kind: String, Flag: "journal",
					Description: "A shadow module's mismatch journal (the file GO_ANYTHING_SHADOW_JOURNAL named): replay its calls in place of generated inputs (no generator, seed or time with it). Each call runs twice through the original and is compared only when both answers agree; `keep` appends the ones the port still gets wrong. The result's `journal` counts the lines, the new calls, and those not compared because the original answered differently twice."},
				{Name: "explore_states", Kind: Integer, Flag: "explore-states",
					Description: "TS/JS and Python classes: in every round, explore up to this many distinct states of each class as record does, with argument values drawn from the round's seed (default 100; 0 explores nothing). Every transition is run followed by the calls that tell the state it reaches from every other state. The result's `explored` counts the fresh cases that came from it."},
				{Name: "explore_depth", Kind: Integer, Flag: "explore-depth",
					Description: "The longest call sequence state exploration follows (default 8)."},
				{Name: "sandbox", Kind: Boolean, Flag: "sandbox",
					Description: "Run the original with no network, its repository read-only and a CPU limit, as record's sandbox does; fails when the sandbox tool is missing. The port's side is not sandboxed."},
				nodeArgs(),
				resolveFrom(),
			},
		},
		{
			Name: "shadow", Title: "Generate shadow module", Command: []string{"shadow"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Generate a drop-in shadow module that runs the original and the Go port side by side and reports " +
				"mismatches; GO_ANYTHING_MODE=old|shadow|new switches at runtime.",
			Params: []Param{
				moduleParam(),
				{Name: "out", Kind: String, Flag: "out", Description: "Where to write the module; defaults to `<module>/shadow/`."},
				{Name: "sample", Kind: Number, Flag: "sample",
					Description: "TS/JS and Python: compare this share of calls (above 0, at most 1); the rest run the original alone. Every call when omitted."},
				{Name: "until", Kind: String, Flag: "until",
					Description: "TS/JS and Python: compare until the end of this UTC day (YYYY-MM-DD); after it the original runs alone, so a forgotten shadow stops costing calls."},
				{Name: "side_effects", Kind: Strings, Flag: "side-effects",
					Description: "TS/JS and Python: exports or classes with side effects (writes, sends, charges). The original runs alone for them and the port is never called, so nothing happens twice. A name that is no export or class is refused."},
			},
		},
		{
			Name: "map", Title: "Map the port", Command: []string{"map"}, JSON: true,
			Hints:   Hints{ReadOnly: true, Idempotent: true},
			CLIOnly: []string{"write", "check"},
			Description: "Port map of a repository: each unit of the original with the port module that ports it, its functions " +
				"in Go and kept in the original, its cases and last diff, the units not ported yet in the order analyze " +
				"suggests, every port whose original changed since it was recorded (`changed_upstream`: re-record it and " +
				"diff), and each port's last switch from the audit log. Read-only; the CLI's `map --write` saves it as " +
				"go/PORT_MAP.md.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "modules", Kind: Strings, Flag: "modules",
					Description: "Folders with port modules kept outside the repository."},
			},
		},
		{
			Name: "result", Title: "Read a kept result", Command: []string{"result"},
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "Read a part of a complete result that was too large to give whole. A tool whose answer is over the " +
				"delivery budget (`analyze`, `obligations`, `obligations_check`) gives its summary view and " +
				"`delivery.result_id`; this tool reads the complete result it kept (for 7 days, in the user cache): `pointer` " +
				"selects a part by JSON pointer (every item of a summary list has its own `at`), `match` keeps the items of a " +
				"list whose fields have the given values, `offset` and `limit` page the list (`next_offset` is null on the " +
				"last page). A list gives the items that fit the budget, each with its `at`; an object too large to give " +
				"gives the outline of its keys. Read-only.",
			Params: []Param{
				{Name: "id", Kind: String, Required: true, Pos: 1, Description: "The 64 hexadecimal digits of `delivery.result_id`."},
				{Name: "pointer", Kind: String, Flag: "pointer",
					Description: "JSON pointer (RFC 6901) into the result, such as `/units/12` or `/obligations`; empty or omitted for the whole result."},
				{Name: "match", Kind: Object, Flag: "match",
					Description: "Keep the items of the selected list whose fields equal these values, such as `{\"family\": \"flag\"}`."},
				{Name: "offset", Kind: Integer, Flag: "offset",
					Description: "The first item of the list to give (after `match`); the previous answer's `next_offset`."},
				{Name: "limit", Kind: Integer, Flag: "limit", Min: 1,
					Description: "At most this many items, fewer when the budget is reached first."},
			},
		},
		{
			Name: "obligations", Title: "List what the original offers", Command: []string{"obligations"}, JSON: true,
			Hints:   Hints{ReadOnly: true, Idempotent: true},
			CLIOnly: []string{"write", "check"},
			Description: "List what the original offers, read from its source: exports, commands, flags, routes, environment " +
				"variables and the places where it fails on purpose (schema go-anything/obligations@1). Read-only: nothing " +
				"is written and nothing runs. Do not conclude that the original is listed in full: only exports can be " +
				"`complete`; commands, flags, routes and environment variables are what the detectors recognised (a " +
				"family no detector reads is `unknown`, never `none-found`), and only a person can attest them. Do not " +
				"conclude that a listed obligation is ported, or that one with a case is right: the list says what to " +
				"exercise, not that it was.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "lang", Kind: String, Flag: "lang", Enum: []string{"python", "ts"},
					Description: "Source language; detected from the repository when omitted."},
				{Name: "evidence", Kind: Boolean, Flag: "evidence",
					Description: "Return the evidence (go-anything/evidence@1) instead of the ledger: each obligation linked to the recorded cases that exercise it, and the ones no case exercises with a candidate input."},
				{Name: "package", Kind: Strings, Flag: "package",
					Description: "List only these packages (name or folder), as `analyze` plans them. go/obligations-source.toml gives the scope when omitted; without either everything is listed. The result's `scope` says what was left out."},
				{Name: "include", Kind: Strings, Flag: "include",
					Description: "List only files matching these gitignore-style patterns."},
				{Name: "exclude", Kind: Strings, Flag: "exclude",
					Description: "Leave out files matching these gitignore-style patterns."},
				detailParam(),
			},
		},
		{
			Name: "obligations_check", Title: "Check what blocks the lift", Command: []string{"obligations"}, Fixed: []string{"--check"}, JSON: true,
			Hints:   Hints{ReadOnly: true, Idempotent: true},
			CLIOnly: []string{"lang", "write", "check", "evidence", "package", "include", "exclude"},
			Description: "Say what blocks app_lift in a repository: obligations no recorded case exercises, families that are not " +
				"complete and that nobody attested, expected-output files with a `...` line, and fallbacks no case or registry " +
				"entry explains. Returns the standing (go-anything/standing@1) plus `clear`, `lift_blockers` (one sentence per " +
				"group, with the command that unblocks it) and `closed_by_binding`: the obligations a person closed by hand in " +
				"go/obligations-bindings.toml, with no ADR and whatever case they named (report them next to `waived` and " +
				"`attested`). An open registry is the normal answer, not an error; a decisions or bindings file that cannot be " +
				"read is an error. Read-only. `clear: true` means no listed blocker is left, not that the original was listed " +
				"in full (an attestation is a person's word) nor that the port is right. Waiving an obligation, attesting a " +
				"family and binding cases to an obligation by hand are decisions for a person, so there is no tool for them: " +
				"ask the user, and never run `go-anything obligations waive` or `attest`, or write a binding, on your own to " +
				"make this clear.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				detailParam(),
			},
		},
		{
			Name: "obligations_fallbacks", Title: "Sort the front door's fallbacks", Command: []string{"obligations", "fallbacks"}, JSON: true,
			Description: "Read the fallback journals a generated front door wrote (set GO_ANYTHING_JOURNAL to a file when running " +
				"it) and sort each distinct command line or request: refused by the original, already recorded, explained by the " +
				"registry, or outside the registry (go-anything/fallbacks@1). With `write`, the entries outside the registry are " +
				"stored in go/obligations-fallbacks.jsonl, where app_lift stops on them until a case is recorded; that file holds " +
				"command lines as typed, so the user should review it before committing. With `inputs`, a new file of " +
				"app_record `inputs` lines is created (never overwritten), wherever the caller names it, outside the repository " +
				"included, as the CLI does. Without `write` and `inputs` the tool only reads. A journal with a bad line is " +
				"refused whole. Do not conclude from an empty report that nothing is missing: a journal holds only what the " +
				"runs it came from did, and a stdin or a body is never in it.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Flag: "repo", Description: "Repository root."},
				{Name: "journals", Kind: Strings, Required: true, Pos: 1,
					Description: "Journal files (JSON lines), as the CLI takes them: absolute, or relative to the server's working directory."},
				{Name: "write", Kind: Boolean, Flag: "write",
					Description: "Store the entries outside the registry in go/obligations-fallbacks.jsonl."},
				{Name: "inputs", Kind: String, Flag: "inputs",
					Description: "File to create with the `app_record` inputs lines for the entries outside the registry and the ones a case would cover: absolute, or relative to the server's working directory; the folder must exist and the file must not."},
			},
		},
		{
			Name: "log", Title: "Read the audit log", Command: []string{"log"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "The audit log of a repository (go/audit.jsonl, append-only, committed with the port): every enable and " +
				"disable and each gate result, oldest first, with the UTC time, the command, the unit, what changed, gate " +
				"pass or fail with check counts, the go-anything version and the repository's git commit. Read it to see " +
				"what changed what runs in production, and when; it holds no user names or emails.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1,
					Description: "Repository root, or a port module folder made by `bridge`."},
			},
		},
		{
			Name: "rules", Title: "Port rules", Command: []string{"rules"}, JSON: true,
			Hints: Hints{Idempotent: true},
			Description: "Show the port rules every agent prompt includes (go/RULES.md, committed with the port), or add one: " +
				"behavior the port must keep exactly, learned from a correction. Read them before porting; when the user " +
				"corrects how the port behaves, add the correction as a rule so every later unit and agent keeps it. An " +
				"exact duplicate is skipped.",
			Params: []Param{
				{Name: "root", Kind: String, Required: true, Pos: 1,
					Description: "Repository root, or a port module folder made by `bridge`."},
				{Name: "add", Kind: Strings, Flag: "add", Description: "Rules to append."},
			},
		},
		{
			Name: "package", Title: "Lay out packages", Command: []string{"package"}, JSON: true,
			Hints: Hints{Idempotent: true},
			Description: "Lay out installable packages for a port that passes gate; writes files and builds this machine's wheel, never " +
				"builds other platforms or publishes. TypeScript/JavaScript: an npm package whose loader picks `<name>-<platform>` from " +
				"optionalDependencies and falls back to the original when it is one plain JS file, one package per platform holding " +
				"that platform's library. Python: a wheel importable under the original's module name, built by the package's " +
				"build_wheel.py. Both also get a GitHub Actions workflow that builds each platform on its own runner (cgo needs that " +
				"platform's C compiler). The recorded cases are replayed through what it wrote, and a case that differs fails the call.",
			Params: []Param{
				moduleParam(),
				{Name: "name", Kind: String, Flag: "name", Description: "Package name on npm or PyPI; defaults to the module's name."},
				{Name: "version", Kind: String, Flag: "version", Description: "Package version; defaults to the original package's."},
				{Name: "out", Kind: String, Flag: "out", Description: "Output folder; defaults to `<module>/build/package`."},
				{Name: "fallback", Kind: String, Flag: "fallback",
					Description: "npm: the module to load where no library fits; defaults to the original file when it is plain JS that imports nothing."},
				{Name: "dry_run", Kind: Boolean, Flag: "dry-run", Description: "List the files, write nothing."},
			},
		},
		{
			Name: "gate", Title: "Check definition of done", Command: []string{"gate"}, JSON: true,
			Hints:   Hints{Idempotent: true, OpenWorld: true},
			CLIOnly: []string{"json_events", "junit_from", "accept_trust_changes", "summary_file"},
			Description: "Definition of done: gofmt, go vet (and staticcheck when installed), go test, no unsafe/cgo/linkname/" +
				"plugin in the port, no unported function left, a recorded failing case for every error path, no panic or " +
				"dropped error where the original returns one, build, API present, recorded behavior matches, up to 8 recorded " +
				"calls per function replayed with a changed answer are each reported as different (`canary`), held-out " +
				"inputs (fresh ones from a new seed and recorded ones with one change) match the original, no recorded " +
				"values hard-coded in the port, the port neither runs the original nor starts any other program nor reads " +
				"the recording, no tests removed since the last passing gate, the size limit, and a recording that is the " +
				"one `record` wrote (fingerprint present, original unchanged, no case edited, removed or dropped). " +
				"`comparison` and `notes` say what the verdict leaned on. A check with `warning: true` does not fail the " +
				"gate and names what no comparison covers: `error cases` an error path no recorded call reached, " +
				"`side effects` a direct call that changes a file, uses the network or starts a program (TypeScript, " +
				"JavaScript and Python). A recorded result that is a function fails `function results`. " +
				"A Python result that is an instance of a class fails `instance results` (callers would get plain data), and only warns when the unit is on already. A failed gate sets isError and `verdict: \"fail\"`; " +
				"a gate that passed only with known failures (accept_known_failures) is not an error and has " +
				"`verdict: \"passed with N known failures\"`: the port is not done. " +
				"A port written by hand (a Go module at go/, no go-anything.json, recorded cases in go/app-cases) is gated " +
				"by its repository folder and `build`: the Go checks, `app replay` of every case, and its obligations.",
			Params: []Param{
				moduleParam(),
				{Name: "base", Kind: String, Flag: "base",
					Description: "A commit, branch or tag to compare what the gate checks with (read from git, nothing is checked out), usually where the pull request started: fails on fewer cases, tests or exports, a larger tolerance, a new accepted difference or known failure, a changed original, dependency or build setting. Show the user the list it prints; only they can accept it, on the command line."},
				{Name: "accept_missing_baseline", Kind: String, Flag: "accept-missing-baseline",
					Description: "The tests baseline (.go-anything/tests.json) is gone although the last gate here had it, and why. The reason goes into the audit log."},
				{Name: "build", Kind: String, Flag: "build",
					Description: "Only for a port written by hand: the command that runs its build, replayed against every recorded app case. The build of the last full `app replay --build` that passed when omitted."},
				{Name: "accept_known_diffs", Kind: Integer, Flag: "accept-known-diffs",
					Description: "You have read the entries of known-diffs.jsonl (this many): cases they accept count as matches. Without it, entries added since the last passing gate, or more than a tenth of the cases, fail the gate."},
				{Name: "accept_known_failures", Kind: Integer, Flag: "accept-known-failures",
					Description: "You have read known-failures.txt: this many entries were added to it since the last passing gate (all of them when there is none). Listed cases that fail then count as known failures and the verdict reads `passed with N known failures` (`passed` false, `result` says so, `known_failures` has the counts): never a clean pass, and enable and app_lift refuse it. Without it any mismatch fails; a new mismatch outside the list fails; so does a listed case that now passes, until its line is deleted."},
				{Name: "history", Kind: Boolean, Flag: "history",
					Description: "Return the passing, known-failing and failing counts of the last gate runs (.go-anything/progress.jsonl) instead of running the gate."},
				{Name: "accept_smaller_recording", Kind: Boolean, Flag: "accept-smaller-recording",
					Description: "The recording has fewer cases than at the last passing gate, and that is meant."},
				{Name: "accept_dropped", Kind: Integer, Flag: "accept-dropped",
					Description: "record could not record this many generated cases and you have looked at them."},
				nodeArgs(),
				{Name: "held_out_cases", Kind: Integer, Flag: "held-out-cases",
					Description: "Fresh inputs per function (and as many perturbed recorded ones) the held-out check runs after behavior passes (default 50); 0 turns it off."},
				{Name: "held_out_seed", Kind: Integer, Flag: "held-out-seed",
					Description: "Draw the held-out inputs from this seed to replay a failing run (the failure prints it); the clock otherwise, on every run."},
				{Name: "junit", Kind: String, Flag: "junit",
					Description: "Write JUnit XML (check names and outcomes only, no raw inputs) to this file."},
			},
		},
		{
			Name: "selftest", Title: "Check that diff and gate catch planted bugs", Command: []string{"selftest"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Check the checking: bridge and record a tiny built-in original in a scratch folder (Python and " +
				"TypeScript/JavaScript, each when python3 or node is on PATH), then plant deliberately wrong ports and " +
				"tamper with the recording, and require `diff` or `gate` to refuse each one; one correct port must pass. " +
				"Returns one row per planted bug and `passed`; a documented known gap is reported but only fails the run " +
				"with `strict`. Takes minutes: it builds real ports.",
			Params: []Param{
				{Name: "lang", Kind: Strings, Flag: "lang", Enum: languageNames(),
					Description: "Languages to test (`python`, `ts`); every one with a built-in original when omitted."},
				{Name: "keep", Kind: Boolean, Flag: "keep", Description: "Leave the scratch folder in place and return where it is."},
				{Name: "strict", Kind: Boolean, Flag: "strict",
					Description: "Fail on a documented known gap too, not only on a bug that should have been caught."},
				{Name: "only", Kind: Strings, Flag: "only",
					Description: "Run only the planted bugs with these ids (`hard-coded-table`, `delete-cases`, ...); all of them when omitted."},
			},
		},
		{
			Name: "app_record", Title: "Record whole app", Command: []string{"app", "record"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Record a whole CLI or server's behavior: run the original on its own documented examples, an " +
				"inputs file and semantic traps (non-ASCII and emoji, negative division, overflow, float extremes, map " +
				"order), twice each. What differs between runs is reported by kind in `noise`: values (now [..] " +
				"wildcards), order (lines compared in any order) and lines (a ... that matches anything): show every one " +
				"to the user. Cases are trycmd files in `<repo>/go/app-cases/` for CLIs (argv, stdin, env, files in; " +
				"stdout, stderr, exit code, files out) or HTTP cases in `<repo>/go/app-cases/http/` for servers " +
				"(request; status, headers, body).",
			Params: append([]Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "run", Kind: Strings, Rest: true,
					Description: `Command that runs the original, paths relative to repo: ["python3", "cli.py"]. Optional after the first record.`},
				{Name: "inputs", Kind: String, Flag: "inputs",
					Description: `JSONL of extra cases: {"name", "args": [...], "stdin", "env": {...}, "files": {path: text}, "remove": [paths]}; ` +
						"`remove` deletes paths from the `fresh` copy before the case runs. For a server: " +
						`{"name", "method", "path", "headers", "body" | "body_base64" | "body_file"}.`},
				{Name: "normalize", Kind: Strings, Flag: "normalize",
					Description: "Normalizers: timestamps, uuids, key-order, or name=regex; saved with the cases."},
				{Name: "name", Kind: String, Flag: "name", Description: "Name the app is invoked by in its docs."},
				{Name: "timeout", Kind: Integer, Flag: "timeout", Min: 1, Unit: "second", Description: "Seconds before a run is killed (default 30)."},
				{Name: "traps", Kind: Boolean, Flag: "traps", Negatable: true, Description: "Add semantic-trap cases (default true)."},
				{Name: "http", Kind: Boolean, Flag: "http", Negatable: true,
					Description: "The app is a server: `run` starts it (it takes its port from PORT or {port}); cases are requests " +
						"from curl lines in its docs, `inputs` and traps. Pass `false` to drop a saved server recording and " +
						"record as a CLI again."},
				{Name: "port", Kind: Integer, Flag: "port",
					Description: "A port the server always listens on (implies http); 0 removes a saved fixed port."},
				{Name: "args", Kind: Strings, Flag: "arg",
					Description: `Servers: arguments every start gets after its command, the original's and every build's (["db.json"]). ` +
						"Implies http; saved. `app record --no-args` on the command line clears them."},
				{Name: "fresh", Kind: Strings, Flag: "fresh",
					Description: "Repository files or folders the app reads or writes (a project tree, a database file), snapshotted " +
						"and copied into a fresh working directory before every case (CLIs) or start (servers); a CLI's removed " +
						"files are compared too. Saved. `app record --no-fresh` on the command line clears them."},
				{Name: "pace", Kind: Integer, Flag: "pace",
					Description: "Servers: milliseconds to wait after each response, for work the server does after answering " +
						"(a file watcher). Implies http; saved and used by replay; 0 removes it."},
				{Name: "ready_timeout", Kind: Integer, Flag: "ready-timeout",
					Description: "Servers: seconds to wait for the port before giving up (default 60). Implies http; saved with " +
						"the cases and used by replay; 0 restores the default."},
				{Name: "ready", Kind: String, Flag: "ready",
					Description: `Servers: a request that says the app is ready once it answers 2xx, e.g. "GET /health", for a ` +
						"framework that opens its port before its routes work. Implies http; saved with the cases and used by replay."},
				{Name: "effects", Kind: Strings, Flag: "effects",
					Description: `Record what leaves the process: "http" (a local sink set as HTTP_PROXY, http_proxy and ` +
						`GO_ANYTHING_HTTP_SINK), "smtp" (a local mail server, SMTP_HOST and SMTP_PORT, recording decoded headers ` +
						`and MIME parts) and "smtp-raw" (raw MIME DATA). Each case stores what reached them, in order, in ` +
						"`<case>.effects`, and replay compares it. Saved with the cases."},
				{Name: "effect_env", Kind: Strings, Flag: "effect-env",
					Description: "Point the app's own settings at a sink: VAR=http-url, VAR=smtp-host, VAR=smtp-port or VAR=smtp-url."},
				{Name: "effect_response", Kind: Strings, Flag: "effect-response",
					Description: `Canned responses for the HTTP effect sink: "METHOD /path=STATUS [BODY|@FILE]" (e.g. ` +
						`"POST /v1/charges=201 @fixtures/charge.json", "POST /hooks/*=500"). Matched in order with ` + "`*`" +
						` wildcards, falling back to ` + "`200 {}`" + `. Enables the outbound HTTP effect; saved for replay.`},
				{Name: "db_reset", Kind: String, Flag: "db-reset",
					Description: "Shell command that resets the database before each case (each start for servers), run in the " +
						"folder the case runs in; a script it names by a relative path with a script extension (.py, .sh, .js, " +
						".ts, .rb, .php, .pl, .ps1, .bat, .cmd, .sql and similar) is the repository's, other relative paths " +
						"are the case folder's. Cases then run one at a time."},
				{Name: "db_dump", Kind: String, Flag: "db-dump",
					Description: "Shell command that prints the database's state (e.g. `sqlite3 app.db .dump`), run after each " +
						"case or request in the folder the case runs in, and recorded with the effects."},
				{Name: "dumped", Kind: Strings, Flag: "dumped", Negatable: true,
					Description: "CLIs: SQLite files the cases write (`data/app.db`, relative to the folder the case runs in), " +
						"compared by what `db_dump` prints instead of byte for byte, since another SQLite version writes " +
						"another header for the same rows. It drops a comparison: ask the user before setting it. Needs " +
						"`db_dump`; refused when that does not show what the cases changed in the file. `dumped` in the " +
						"result lists the files, and in `dump_unchanged` the cases whose write the dump did not show. " +
						"Saved. Pass `[]` to compare the bytes again."},
			}, append(withTolerance(
				"Numeric output: numbers match when they differ by at most this times the larger magnitude (absolute below 1), "+
					"e.g. 1e-9. Saved with the cases; 0 removes it. Above 1e-6 needs allow_large_tolerance: it forgives "+
					"differences that are not rounding.",
			),
				Param{Name: "stderr", Kind: String, Flag: "stderr", Enum: []string{"exact", "status-only"},
					Description: "CLIs: how standard error is compared when a case fails with the exit code the original failed with. `exact` (the default) compares it byte for byte; `status-only` only asks that the build prints some error text where the original did (and none where it did not). Replaces the saved mode when passed. The result's `saved` says what was saved."},
				Param{Name: "error_bodies", Kind: String, Flag: "error-bodies", Enum: []string{"exact", "status-only"},
					Description: "Servers: how the body of an answer with status 400 or above is compared when the build answers with the same status. `exact` (the default) compares it byte for byte; `status-only` only asks for a body where the original sent one. Replaces the saved mode when passed."},
				Param{Name: "float_file", Kind: Strings, Flag: "float-file",
					Description: "Written files of raw floats, compared value by value within float_tolerance: `PATH=f32le` or `PATH=f64le`. Saved with the cases."},
				Param{Name: "sandbox", Kind: Boolean, Flag: "sandbox",
					Description: "Run the original with no network, the repository read-only and a CPU limit and, on Linux only, a memory limit: " +
						"bubblewrap on Linux, sandbox-exec on macOS. Fails when the tool is missing rather than recording unsandboxed. " +
						"On macOS loopback stays open for http and effects; on Linux they do not combine with it."},
			)...),
		},
		{
			Name: "app_replay", Title: "Replay app cases", Command: []string{"app", "replay"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Replay `<repo>/go/app-cases/` against a build (the original, the final binary): passed/total, " +
				"fallback rate when the build reports it, and a report with a diff per failing case " +
				"(go/app-cases/replay-report.md). For a server, each difference is named by status, header and body; " +
				"a case that differs sets isError and `verdict: \"fail\"`.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "command", Kind: Strings, Rest: true,
					Description: `The build as words, instead of build: ["python3", "server.py"].`},
				{Name: "build", Kind: String, Flag: "build", Description: "Command line of the build to test; the original when omitted."},
				{Name: "http", Kind: Boolean, Flag: "http",
					Description: "The recording must be a server's: fails instead of replaying a CLI recording."},
				{Name: "port", Kind: Integer, Flag: "port",
					Description: "Servers: the port the build always listens on; otherwise it gets a free one through PORT and {port}."},
				{Name: "timeout", Kind: Integer, Flag: "timeout", Min: 1, Unit: "second",
					Description: "Seconds before a run is killed (default: the one saved by `app record`, 30 seconds unless it was changed)."},
				{Name: "case", Kind: String, Flag: "case",
					Description: "Replay only this case, by the name the report gives it: the fast loop for fixing one mismatch."},
				{Name: "redact", Kind: Boolean, Flag: "redact",
					Description: "Write the report and return mismatches as shapes only (no outputs, arguments or request paths)."},
			},
		},
		{
			Name: "app_lift", Title: "Lift to pure Go app", Command: []string{"app", "lift"}, JSON: true,
			Hints: Hints{Destructive: true, OpenWorld: true},
			Description: "Make go/app a pure Go app. Refuses (and lists the blockers it found) unless replay passes with " +
				"fallback rate 0, every unit's glue is written and answers without the original, every unit passes gate and " +
				"the obligations are settled; `obligations_check` says what to do about each obligation blocker. Then, on a " +
				"copy first: removes the fallback and the kill switches, turns each port module into a plain Go module (no " +
				"bindings or generated wrappers), runs gofmt, go vet and go test, checks that nothing starts the original, " +
				"builds the targets named in go/DECISIONS.md, and replays the pure binary with the original's files moved " +
				"away. Never touches the original.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
			},
		},
		{
			Name: "app_drift", Title: "Check app drift", Command: []string{"app", "drift"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Check that the recording still describes the original and the port still matches: replays the " +
				"original against go/app-cases (cases it no longer matches changed upstream, listed in `changed`), lists " +
				"examples in its docs that no case records (`new`), and replays the build (`failing`, each with a verdict: " +
				"\"original changed, port still old\" or \"port regression\"). Writes go/app-cases/drift-report.md and leaves " +
				"replay-report.md as it was. For CLIs and servers; any drift sets isError (`drifted: true`).",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "command", Kind: Strings, Rest: true,
					Description: `The build as words, instead of build: ["./greet"].`},
				{Name: "build", Kind: String, Flag: "build",
					Description: "Build to check; defaults to go/app, built with go build, when it has a go.mod."},
				{Name: "timeout", Kind: Integer, Flag: "timeout", Min: 1, Unit: "second",
					Description: "Seconds before a run is killed (default: the one saved by `app record`, 30 seconds unless it was changed)."},
			},
		},
		{
			Name: "app_front_door", Title: "Scaffold Go front door", Command: []string{"app", "front-door"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Scaffold `<repo>/go/app`, the Go entry point for a CLI, server or library: for a CLI, a parser for " +
				"the recorded commands and flags, every command running the original with the same argv, stdin and env; for " +
				"a server, a net/http server that starts the original on a port of its own and proxies every route no unit " +
				"answers; for a library, a Go module for its public API, unit by unit. Each fallback is counted and " +
				"journaled (GO_ANYTHING_FALLBACK_JOURNAL). Builds it and replays the cases: 100% passed at 100% fallback. " +
				"Needs app_record first (a library does not); never overwrites go/app.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "check", Kind: Boolean, Flag: "check", Negatable: true, Description: "Build and replay (default true)."},
				{Name: "library", Kind: Boolean, Flag: "library",
					Description: "Treat the repository as a library even if it has a main: the front door is a Go module with the " +
						"public API. Found by default when nothing is recorded and there is no main and no server."},
				{Name: "commands", Kind: Strings, Flag: "command",
					Description: "Explicit CLI subcommands (skips command inference from recorded cases)."},
				{Name: "laravel_go", Kind: Boolean, Flag: "laravel-go",
					Description: "For a recorded server: make go/app a Laravel Go application (go.laravel.com) whose router " +
						"answers the ported routes and proxies the rest to the original."},
				{Name: "spring", Kind: Boolean, Flag: "spring",
					Description: "For a recorded Spring Boot server: make go/app a net/http server on the standard library whose " +
						"http.ServeMux answers the ported routes and proxies the rest to the original jar."},
			},
		},
		{
			Name: "app_wire", Title: "Wire unit into app", Command: []string{"app", "wire"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "After a unit passes gate, hand its commands (or a server's routes) to its port: makes go/app require " +
				"the port module, writes a glue stub (`units/<unit>/<unit>.go`, yours to write: read the arguments or the " +
				"request, call `<module>/port`, answer what the original answers), regenerates the routing with a kill " +
				"switch `GO_ANYTHING_UNIT_<NAME>=original`, then builds and replays. Run it again after writing the glue: " +
				"100% passed and a lower fallback rate.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "unit", Kind: String, Required: true, Pos: 2,
					Description: "Port module folder, its name under go/, or the unit id it was bridged from."},
				{Name: "commands", Kind: Strings, Flag: "command",
					Description: "Commands the unit answers; kept from the last wire when omitted."},
				{Name: "routes", Kind: Strings, Flag: "route",
					Description: `Servers: routes the unit answers: "GET /users/{id}", "/path" for any method, "*" for everything else; kept from the last wire when omitted.`},
				{Name: "skip_gate", Kind: Boolean, Flag: "skip-gate", Description: "Do not run gate on the unit first."},
				{Name: "check", Kind: Boolean, Flag: "check", Negatable: true, Description: "Build and replay (default true)."},
			},
		},
		{
			Name: "new", Title: "Start a new app", Command: []string{"new"}, JSON: true,
			Description: "Start a new app in Go, spec first: makes a Go module in an empty or missing folder with spec/SPEC.md " +
				"(what it does, out of scope, open questions), spec/RULES.md, spec/cases/ (cases in the app-cases format: " +
				"<name>.toml with args, stdin and exit code, <name>.stdout and <name>.stderr beside it; `hello` is an example " +
				"to replace) and a main that fails every case until the app is written. Write SPEC.md and the cases with the " +
				"user, then ask the user to approve them in a terminal with `go-anything spec approve <dir>`: there is no tool " +
				"for that step.",
			Params: []Param{
				{Name: "dir", Kind: String, Required: true, Pos: 1, Description: "Folder for the app: empty or not there yet."},
				{Name: "name", Kind: String, Flag: "name", Description: "Module and binary name; defaults to the folder's name."},
			},
		},
		{
			Name: "spec_check", Title: "Check app against spec", Command: []string{"spec", "check"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "The verdict for an app made by `new`: builds it, runs every case in spec/cases against the binary, " +
				"runs gofmt, go vet, go test and a panic(\"TODO\") scan, and says whether it is done (`done`): every case " +
				"approved by the user and passing, none changed or removed since its approval, no open question (`- [ ]`) " +
				"in spec/SPEC.md. Otherwise `next` names the step. A failing approved case means the code is wrong: never " +
				"edit an approved case to make it pass. `trend.stalled` means the last changes to the app's Go files gained " +
				"nothing: stop and ask the user.",
			Params: []Param{
				{Name: "dir", Kind: String, Required: true, Pos: 1, Description: "The app's folder."},
				{Name: "case", Kind: String, Flag: "case", Description: "Run only this case."},
			},
		},
	}
	tools = append(tools, skillsTools()...)
	tools = append(tools, depsTools()...)
	tools = append(tools, securityTools()...)
	tools = append(tools, appHTTPTools()...)
	tools = append(tools, evidenceTools()...)
	tools = append(tools, extrasTools()...)
	tools = append(tools, projectsTools()...)
	tools = append(tools, coverageTools()...)
	tools = append(tools, driftTools()...)
	return withOwnerNotes(tools)
}

func withTolerance(description string) []Param {
	p := toleranceParams()
	p[0].Description = description
	return p
}

// languageNames are the names of every source language, as `--lang` takes them: a name outside
// them is an invalid argument, refused before the command runs (rust-anything's `selftest` tool
// reads `lang` into its language enum first).
func languageNames() []string {
	names := make([]string, len(core.Langs))
	for i, l := range core.Langs {
		names[i] = string(l)
	}
	return names
}
