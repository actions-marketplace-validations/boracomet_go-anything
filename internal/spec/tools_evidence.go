package spec

func evidenceTools() []Tool {
	return []Tool{
		{
			Name: "mutate", Title: "Mutation-test a port against its recording", Command: []string{"mutate"}, JSON: true,
			Hints: Hints{Idempotent: true, OpenWorld: true},
			Description: "Plant small deliberate AST changes in a temporary copy of the Go port (comparison operators, " +
				"+/-1, negation, constants, dropped early returns), build each mutant, and replay the recording against it. " +
				"Refuses to start unless the unchanged port builds and passes diff. Bounded by limit and timeout, " +
				"deterministic by seed, and never modifies the user's port files.",
			Params: []Param{
				moduleParam(),
				{Name: "limit", Kind: Integer, Flag: "limit", Min: 1,
					Description: "Maximum number of mutations to test (1 to 64, default 20)."},
				{Name: "seed", Kind: Integer, Flag: "seed",
					Description: "Seed for deterministic selection of mutation sites (default 1)."},
				{Name: "timeout", Kind: Number, Flag: "timeout",
					Description: "Wall-clock time limit in seconds across all mutations (default 60)."},
				nodeArgs(),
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
