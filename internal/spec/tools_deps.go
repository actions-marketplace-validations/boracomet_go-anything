package spec

func depsTools() []Tool {
	return []Tool{
		{
			Name: "deps", Title: "Look up Go equivalents for dependencies", Command: []string{"deps"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "Offline lookup of Go equivalents (standard library first) and concrete porting behavior differences for " +
				"npm and PyPI packages. Give a package name (e.g. \"axios\", \"requests\"), a repository folder (e.g. \".\") to read " +
				"direct dependencies from package.json, requirements.txt and pyproject.toml (marking dev dependencies and listing " +
				"unknown ones), or set list=true to list every cataloged package. Each behavior difference states whether its " +
				"evidence is \"run\" (demonstrated by a Go test in this repository) or \"unverified\".",
			Params: []Param{
				{Name: "target", Kind: String, Pos: 1, Description: "Package name (e.g. \"axios\") or repository folder (e.g. \".\"); omit when list is true."},
				{Name: "ecosystem", Kind: String, Flag: "ecosystem", Enum: []string{"npm", "pypi"},
					Description: "Filter lookup, scan, or list to one ecosystem (\"npm\" or \"pypi\")."},
				{Name: "list", Kind: Boolean, Flag: "list", Description: "List every package in the offline catalog."},
			},
		},
	}
}
