package spec

func extrasTools() []Tool {
	return []Tool{
		{
			Name: "cases", Title: "What the recording holds", Command: []string{"cases"}, JSON: true,
			Hints: Hints{Idempotent: true},
			Description: "Read a port module's recording (cases.jsonl): per function or class, its cases, how many threw, the errors " +
				"thrown most and where the cases came from. Prints kinds and counts, never argument or result values. `stats` adds the " +
				"kinds of each argument and result, error classes and codec markers. `minimize` lists the cases that repeat an earlier " +
				"one exactly; with `write` it drops them from cases.jsonl and refreshes recorded-from.json (the only way this tool changes anything).",
			Params: []Param{
				{Name: "module", Kind: String, Pos: 1, Description: "Port module folder; the current folder when omitted."},
				{Name: "stats", Kind: Boolean, Flag: "stats", Description: "Also count kinds of arguments and results, error classes and codec markers."},
				{Name: "minimize", Kind: Boolean, Flag: "minimize", Description: "List the cases that repeat an earlier one exactly."},
				{Name: "write", Kind: Boolean, Flag: "write", Description: "With `minimize`: drop those cases from cases.jsonl."},
			},
		},
	}
}
