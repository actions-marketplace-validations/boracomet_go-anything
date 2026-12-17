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
	}
}
