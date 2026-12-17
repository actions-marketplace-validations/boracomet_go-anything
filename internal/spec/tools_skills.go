package spec

// skillsTools describes the `skills` MCP tool (list and get free migration skills).
func skillsTools() []Tool {
	return []Tool{
		{
			Name:    "skills",
			Title:   "Migration skills",
			Command: []string{"skills"},
			JSON:    true,
			Hints:   Hints{ReadOnly: true, Idempotent: true},
			Description: "Browse go-anything's free embedded migration skills (original task guides for porting HTTP services, " +
				"partial updates, databases, CLIs, Python extensions, protobuf, scheduled jobs, streams, queue workers, and " +
				"verifying JSON IDs, fallbacks, benchmarks, child processes, file state, concurrency and migrations). " +
				"Use action `list` (the default) to list all skills with descriptions, or `get` with `name` to read the full SKILL.md.",
			Params: []Param{
				{
					Name:        "action",
					Kind:        String,
					Flag:        "action",
					Enum:        []string{"list", "get"},
					Description: "What to do: `list` (default) lists every migration skill; `get` returns the full SKILL.md for `name`.",
				},
				{
					Name:        "name",
					Kind:        String,
					Flag:        "name",
					Description: "Skill name to fetch when `action` is `get` (for example `port-partial-updates`).",
				},
			},
		},
	}
}
