package spec

func evidenceTools() []Tool {
	return []Tool{
		{
			Name: "mutate", Title: "Mutation-test a port against its recording", Command: []string{"mutate"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Plant small deliberate AST changes in a temporary copy of the Go port (comparison operators, " +
				"+/-1, negation, constants, dropped early returns), build each mutant, and replay the recording against it. " +
				"Refuses to start unless the unchanged port builds and passes diff. A mutant that hangs is stopped and " +
				"counted as inconclusive. Bounded by limit and timeout, " +
				"deterministic by seed, and never modifies the user's port files.",
			Params: []Param{
				moduleParam(),
				{Name: "limit", Kind: Integer, Flag: "limit", Min: 1,
					Description: "Maximum number of mutations to test (1 to 64, default 20)."},
				{Name: "seed", Kind: Integer, Flag: "seed",
					Description: "Seed for deterministic selection of mutation sites (default 1)."},
				{Name: "timeout", Kind: Number, Flag: "timeout",
					Description: "Wall-clock time limit in seconds across all mutations (default 60)."},
				{Name: "hunt", Kind: Boolean, Flag: "hunt",
					Description: "Then look for an input that tells each surviving change from the port (TS/JS and Python ports), for up to `timeout` more seconds. `keep` is the command that records those inputs with the original; the recording is not changed."},
				nodeArgs(),
			},
		},
		{
			Name: "equiv", Title: "Compare a port with a reference port", Command: []string{"equiv"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "After changing a port that already passed, for example to make it faster: build it and a " +
				"reference port in private copies, run the recorded inputs and new ones through both, and show the " +
				"smallest input found on which they differ. The reference is a file, a folder or port/ at a commit; give " +
				"one of `reference` and `base`. TS/JS and Python ports. A match is with the reference only, never with " +
				"the original: run diff and gate for that. A difference, or an export that was not compared, sets isError.",
			Params: []Param{
				moduleParam(),
				{Name: "reference", Kind: String, Flag: "reference",
					Description: "The reference: a Go file (it stands for the file of port/ with its name, else for port/port.go), a folder with a port's Go files, or another port module."},
				{Name: "base", Kind: String, Flag: "base",
					Description: "The reference: port/ in this commit, branch or tag. Not with `reference`."},
				{Name: "cases", Kind: Integer, Flag: "cases", Min: 1,
					Description: "New inputs per function (default 100), besides those around the constants of the original and of both ports."},
				{Name: "seed", Kind: Integer, Flag: "seed", Description: "Seed of the new inputs (default 1)."},
				nodeArgs(),
			},
		},
		{
			Name: "worth_it", Title: "Is a port worth it?", Command: []string{"worth-it"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Before anything is ported: run a real workload once under the language's profiler and say whether " +
				"a port could reach the speed-up the user wants. `verdict` is keep-the-original, worth-a-closer-look, " +
				"only-a-larger-port or not-enough-evidence. A ceiling is how much faster the whole run could get if that " +
				"code took no time at all: a real port lands below it, and the cost of crossing the bridge is not in it. " +
				"`realistic` (whole-run range) and `tokens` (per port) rest on ports that were finished and measured; their " +
				"`status` is not-enough-evidence below five, and then there is no figure to quote. " +
				"Use the user's own workload; ask before running a command you found in the repository.",
			Params: []Param{
				{Name: "root", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "command", Kind: Strings, Required: true, Rest: true,
					Description: `The workload, run in root: ["node", "bench.mjs"] or ["python3", "bench.py"].`},
				{Name: "target", Kind: Number, Flag: "target",
					Description: "The speed-up of the whole run that would be worth a port, above 1 and at most 100 (default 1.3)."},
				{Name: "lang", Kind: String, Flag: "lang", Enum: []string{"ts", "python", "ruby"},
					Description: "Source language; detected from the repository when omitted."},
			},
		},
		{
			Name: "confidence", Title: "Summarize saved evidence for a port", Command: []string{"confidence"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "Read-only summary of saved evidence for one port module: recording freshness, last diff, " +
				"last gate, last mutate, fallback rate, and shadow status, plus one concrete next step. Never runs " +
				"the port and never invents a numeric score.",
			Params: []Param{
				moduleParam(),
			},
		},
		{
			Name: "next", Title: "Diagnose the next migration step", Command: []string{"next"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "Inspect saved evidence for a port module or repository and name one concrete next step " +
				"as an argument vector (or stop-and-review notice). Read-only: never executes the suggested command.",
			Params: []Param{
				{Name: "target", Kind: String, Required: true, Pos: 1,
					Description: "Port module folder (holds go-anything.json) or repository root."},
			},
		},
		{
			Name: "app_report", Title: "Build whole-app evidence report", Command: []string{"app", "report"}, JSON: true,
			Hints:   Hints{ReadOnly: true, Idempotent: true},
			CLIOnly: []string{"out"},
			Description: "Build a whole-app evidence report across all units (internal/portmap): cases, matched, " +
				"accepted differences, dropped cases, stale recordings, gate result and date, fallback rate, unmet " +
				"obligations, what has no evidence, and rollback steps. Read-only, no raw recorded inputs; missing " +
				"evidence is listed as missing, never as a pass.",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
			},
		},
		{
			Name: "explain", Title: "Explain a Go porting pitfall", Command: []string{"explain"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "Offline guidance on common Go mistakes made when porting code (shadowed-err, typed-nil, " +
				"map-order, integer-wrap, goroutine-races, slice-aliasing, defer-in-loops, bytes-vs-runes, time-zones, " +
				"float-formatting), each with what to test. Omit `topic` to list all topics.",
			Params: []Param{
				{Name: "topic", Kind: String, Pos: 1,
					Description: "Topic ID or alias (omit to list all available topics)."},
			},
		},
	}
}
