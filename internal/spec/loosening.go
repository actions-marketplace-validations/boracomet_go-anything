package spec

import "strings"

// OwnerNote ends the description of an argument that Loosens.
const OwnerNote = "Only the user decides this: refused unless they started the server with `--allow-loosening`."

// Loosens reports whether an argument goes past a check (`force`, `accept_*`) or takes a file out
// of the byte comparison (`dumped`): what it lets through is for the user to accept, not for an
// agent.
func Loosens(param string) bool {
	return param == "force" || param == "dumped" || strings.HasPrefix(param, "accept_")
}

// withOwnerNotes adds OwnerNote to each argument that Loosens.
func withOwnerNotes(tools []Tool) []Tool {
	for _, t := range tools {
		for i, p := range t.Params {
			if Loosens(p.Name) {
				t.Params[i].Description = p.Description + " " + OwnerNote
			}
		}
	}
	return tools
}
