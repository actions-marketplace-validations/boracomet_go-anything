package spec

func securityTools() []Tool {
	return []Tool{
		{
			Name: "security", Title: "Security parity checks", Command: []string{"security"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Defensive, local security parity checks comparing your original build against your Go port on loopback. " +
				"Supports three actions: `list` (catalog all 11 checks), `demo` (run checks on built-in synthetic original, broken port, and fixed port servers), " +
				"and `run` (execute a TOML plan against `--original` and `--port` loopback URLs only; refuses non-loopback hosts and off-loopback redirects). " +
				"Requests mutate state and require a disposable test database. Reports never include bodies, cookies, or secret tokens.",
			Params: []Param{
				{Name: "action", Kind: String, Flag: "action", Required: true, Enum: []string{"list", "demo", "run"},
					Description: "Action to execute: `list`, `demo`, or `run`."},
				{Name: "check", Kind: String, Flag: "check",
					Description: "Check ID for `demo` (omit or \"all\" to run all 11 checks)."},
				{Name: "plan", Kind: String, Flag: "plan",
					Description: "Path to a TOML security plan (required for `run`)."},
				{Name: "original", Kind: String, Flag: "original",
					Description: "Loopback base URL of the original build (e.g. `http://127.0.0.1:8080`)."},
				{Name: "port", Kind: String, Flag: "port",
					Description: "Loopback base URL of the Go port build (e.g. `http://127.0.0.1:8081`)."},
				{Name: "strict", Kind: Boolean, Flag: "strict",
					Description: "Treat stricter port behavior as a failure instead of an informational difference."},
			},
		},
	}
}
