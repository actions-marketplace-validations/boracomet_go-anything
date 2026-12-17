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
	}
}
