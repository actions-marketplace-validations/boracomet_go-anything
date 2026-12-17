package spec

// appHTTPTools describes the MCP tools for whole-app HTTP capture, inspection,
// shadowing, shadow replay, and client verification.
func appHTTPTools() []Tool {
	return []Tool{
		{
			Name: "app_capture", Title: "Capture loopback HTTP traffic", Command: []string{"app", "capture"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Proxy local HTTP/1 traffic to one running loopback server without a second build. " +
				"By default trace.jsonl records only fixed metadata (method category, status, sizes, timing, result) " +
				"with no URLs, headers or bodies. Pass `save_cases: true` on synthetic data only to write plaintext " +
				"replay cases to `<out>/go/app-cases/http/` in `app replay` format.",
			Params: []Param{
				{Name: "upstream", Kind: String, Required: true, Flag: "upstream",
					Description: "Loopback IP:PORT of the running server, e.g. 127.0.0.1:3000."},
				{Name: "out", Kind: String, Required: true, Flag: "out",
					Description: "New private output directory; existing paths are never overwritten."},
				{Name: "listen", Kind: Integer, Flag: "listen",
					Description: "Port on 127.0.0.1 to listen on (0 picks a free port)."},
				{Name: "requests", Kind: Integer, Flag: "requests", Min: 1,
					Description: "Stop after N parsed requests."},
				{Name: "timeout", Kind: Integer, Flag: "timeout", Min: 1, Unit: "second",
					Description: "Seconds allowed for each client request and upstream exchange (default 30)."},
				{Name: "save_cases", Kind: Boolean, Flag: "save-cases",
					Description: "Write plaintext replay cases (paths, headers, bodies); synthetic test data only."},
			},
		},
		{
			Name: "app_inspect", Title: "Inspect HTTP capture offline", Command: []string{"app", "inspect"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "Inspect a capture directory written by `app capture` without contacting any server. " +
				"Returns counts, status/outcome histograms, slowest latency, and metadata rows only unless `show_case` " +
				"is explicitly given to read one saved plaintext fixture and response body.",
			Params: []Param{
				{Name: "dir", Kind: String, Required: true, Pos: 1, Description: "Directory written by `app capture`."},
				{Name: "method", Kind: String, Flag: "method", Description: "Filter by method category, e.g. GET or OTHER."},
				{Name: "status", Kind: Integer, Flag: "status", Description: "Filter by exact HTTP status."},
				{Name: "min_ms", Kind: Integer, Flag: "min-ms", Description: "Include exchanges taking at least this many milliseconds."},
				{Name: "limit", Kind: Integer, Flag: "limit", Description: "Show the first N rows (0 for totals only); default 20."},
				{Name: "show_case", Kind: Integer, Flag: "show-case", Min: 1,
					Description: "Print the saved plaintext fixture and response body for this 1-based exchange number (exclusive with filters)."},
			},
		},
		{
			Name: "app_shadow", Title: "Shadow-compare a server build", Command: []string{"app", "shadow"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Put a shadow proxy in front of the original server and a candidate build. Clients always " +
				"receive the original's response; selected requests are forwarded to the build (with local HTTP/SMTP sinks " +
				"and fresh files) and compared as shapes only. Setting `path_prefix` or `sample_every` restricts sampling " +
				"to GET, HEAD and OPTIONS and reports separate counters (`requests`, `eligible`, `selected`, `compared`, " +
				"`matched`, `original_errors`, `build_errors`).",
			Params: []Param{
				{Name: "repo", Kind: String, Required: true, Pos: 1, Description: "Repository root."},
				{Name: "build", Kind: String, Required: true, Flag: "build",
					Description: "Command line of the build to compare."},
				{Name: "listen", Kind: Integer, Flag: "listen",
					Description: "Port the proxy listens on (0 picks a free port)."},
				{Name: "upstream", Kind: String, Flag: "upstream",
					Description: "HOST:PORT of an already running original server; otherwise the saved command starts it."},
				{Name: "path_prefix", Kind: String, Flag: "path-prefix",
					Description: "Compare only this path and its subpaths (raw path, excluding query); restricts sampling to GET, HEAD and OPTIONS."},
				{Name: "sample_every", Kind: Integer, Flag: "sample-every", Min: 1,
					Description: "Compare every Nth eligible request, starting with N; never samples writes."},
				{Name: "requests", Kind: Integer, Flag: "requests", Min: 1,
					Description: "Stop after this many requests."},
				{Name: "timeout", Kind: Integer, Flag: "timeout", Min: 1, Unit: "second",
					Description: "Seconds to wait for each answer (default: saved timeout_secs, 30 unless changed)."},
				{Name: "keep", Kind: Boolean, Flag: "keep",
					Description: "Append each mismatching request (credentials stripped) to go/app-cases/shadow/inputs.jsonl."},
			},
		},
		{
			Name: "app_shadow_replay", Title: "Replay sampled dependency traces", Command: []string{"app", "shadow-replay"}, JSON: true,
			Hints: Hints{OpenWorld: true},
			Description: "Replay sampled JSONL dependency traces through an isolated line-oriented adapter. " +
				"Checks each checkpoint and dependency request produced by the port before sending the recorded " +
				"dependency reply, stopping on the first divergence or error without disclosing recorded values.",
			Params: []Param{
				{Name: "build", Kind: String, Required: true, Flag: "build",
					Description: "Adapter command line; the default sandbox blocks network access."},
				{Name: "inputs", Kind: String, Required: true, Flag: "inputs",
					Description: "Path to the JSONL trace file."},
				{Name: "expected", Kind: Integer, Flag: "expected", Min: 1,
					Description: "Require exactly this many completed requests."},
				{Name: "timeout", Kind: Integer, Flag: "timeout", Min: 1, Unit: "second",
					Description: "Deadline per adapter process in seconds (1..3600, default 10)."},
				{Name: "externally_isolated", Kind: Boolean, Flag: "externally-isolated",
					Description: "Disable the built-in sandbox only when the adapter is already isolated."},
			},
		},
		{
			Name: "app_client_check", Title: "Check HTTP client conformance", Command: []string{"app", "client-check"}, JSON: true,
			Hints: Hints{ReadOnly: true, Idempotent: true},
			Description: "Emit an offline conformance test plan for HTTP/SDK client ports (sse, retry, cancel, " +
				"schema, credentials, memory, transport), probe the built-in loopback transport on this OS (`local: true` " +
				"with `transport`), or validate separate `original` and `candidate` observation JSON files independently " +
				"against each suite's oracle.",
			Params: []Param{
				{Name: "suite", Kind: String, Required: true, Pos: 1,
					Enum:        []string{"sse", "retry", "cancel", "schema", "credentials", "memory", "transport"},
					Description: "Conformance suite: sse, retry, cancel, schema, credentials, memory, or transport."},
				{Name: "local", Kind: Boolean, Flag: "local",
					Description: "Probe the built-in HTTP transport on this OS using loopback fixtures (transport suite only)."},
				{Name: "original", Kind: String, Flag: "original",
					Description: "Path to the original client's observations JSON file (must be separate from candidate)."},
				{Name: "candidate", Kind: String, Flag: "candidate",
					Description: "Path to the candidate client's observations JSON file (must be separate from original)."},
			},
		},
	}
}
