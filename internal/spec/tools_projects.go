package spec

func projectsTools() []Tool {
	return []Tool{
		{
			Name: "projects", Title: "List projects", Command: []string{"projects"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "List the projects in one or more folders, to see where to look first. Reads only: it runs no project code, " +
				"writes nothing and sends nothing. A project is a folder with `.git` or a project file (package.json, pyproject.toml, " +
				"pom.xml...); nothing inside one is listed apart, and links are not followed. Each has its language, commit, unit counts " +
				"from `analyze` (without vendor and node_modules), `start_here` (the best first ports), the number of units ported, `commands` found in its files " +
				"(suggestions: ask the user before you run one) and the `next` step. The counts say nothing about speed: only `profile` " +
				"of a real workload does. `skipped` names what was not looked at, and why; `complete` is false when a limit left " +
				"something out. The list holds local paths: keep it on the user's machine.",
			Params: []Param{
				{Name: "folder", Kind: Strings, Required: true, Pos: 1, Description: "Folders to look in."},
				{Name: "depth", Kind: Integer, Flag: "depth", Description: "How many folders deep to look (default 3)."},
			},
		},
	}
}
