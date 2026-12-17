package spec

// coverageTools is the input audit of a recording (internal/coverage).
func coverageTools() []Tool {
	return []Tool{{
		Name: "coverage", Title: "Find gaps in recorded inputs", Command: []string{"coverage"}, JSON: true,
		Hints: Hints{ReadOnly: true, Idempotent: true},
		Description: "Inspect the variety and the gaps of the recorded inputs without running anything: the constants the original " +
			"compares a parameter with that no case hits exactly (`untested_boundaries`: a port with `>` for `>=` passes there), " +
			"arguments that never change or are always omitted, repeated calls, functions that only threw, class methods no " +
			"scenario reached. `findings` lists each gap with a code and what to add. Prints no argument values.",
		Params: []Param{
			moduleParam(),
			{Name: "intervals", Kind: Strings, Flag: "interval",
				Description: "Ranges that matter, each `FUNCTION:INDEX:LOWER:UPPER` with the argument's index from 0: counts the recorded values inside by quarters, on the ends and outside."},
		},
	}}
}
