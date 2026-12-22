// Package explain provides offline guidance on common Go mistakes made when porting code from
// other languages, together with concrete inputs and tests that catch each mistake.
package explain

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/state"
)

// Topic is one offline Go porting pitfall entry.
type Topic struct {
	ID         string   `json:"id"`
	Aliases    []string `json:"aliases,omitempty"`
	Title      string   `json:"title"`
	Summary    string   `json:"summary"`
	Mistake    string   `json:"mistake"`
	Fix        string   `json:"fix"`
	WhatToTest []string `json:"what_to_test"`
}

// ListResult is the JSON payload for `explain --json` (no topic).
type ListResult struct {
	Schema string  `json:"schema"`
	Topics []Topic `json:"topics"`
}

// TopicResult is the JSON payload for `explain <topic> --json`.
type TopicResult struct {
	Schema string `json:"schema"`
	Topic  Topic  `json:"topic"`
}

var topics = []Topic{
	{
		ID:      "shadowed-err",
		Aliases: []string{"shadow-err", "shadowed-error", "err-shadow"},
		Title:   "Shadowed err in inner scopes",
		Summary: "Using := inside an if/for/switch block declares a new inner err, leaving the outer or named-return err nil.",
		Mistake: "In Go, `v, err := fn()` inside an `if`, `for`, or `switch` block shadows an outer `err` variable " +
			"(including a named return `(res T, err error)`). Returning `err` after the block, or using a naked `return`, " +
			"silently returns `nil` or a stale error instead of the failure the original language threw.",
		Fix: "Avoid naked returns. Declare `var v T` before the block and assign with `=` when reusing an outer `err`, " +
			"or handle and return the inner `err` immediately inside the block. Run `go vet -shadow` (or staticcheck) to catch inner shadowing.",
		WhatToTest: []string{
			"Record failing inputs that exercise every branch inside nested if/for blocks so a silently dropped error fails diff and gate's error-cases check.",
			"Add a unit test that triggers an error in an inner branch and asserts the returned error is non-nil with the expected source error class.",
			"Run `go-anything mutate` to confirm dropping an early error return is killed by the recording.",
		},
	},
	{
		ID:      "typed-nil",
		Aliases: []string{"nil-interface", "nil-error", "nil-map"},
		Title:   "Typed nil inside an interface (and nil maps)",
		Summary: "Returning a typed nil pointer as an interface produces a non-nil interface (`err != nil` is true).",
		Mistake: "An interface value in Go holds a (type, value) pair. If a function declares `var p *MyErr` and returns `p` " +
			"as `error`, the caller receives a non-nil `error` whose concrete pointer is nil, causing `err != nil` to trigger " +
			"on success paths (and panicking if `.Error()` dereferences `p`). Separately, writing to a `nil` map panics at runtime.",
		Fix: "Return untyped `nil` explicitly on success paths (`if !ok { return nil }`) instead of returning a typed nil pointer variable. " +
			"Always initialize maps with `make(map[K]V)` before the first write.",
		WhatToTest: []string{
			"Test success paths with `if err != nil { t.Fatalf(...) }` when custom error structs are used.",
			"Test empty-input and zero-item paths where a map might never be initialized before a write.",
			"Check both return value and error class in `go-anything diff` for functions with custom error types.",
		},
	},
	{
		ID:      "map-order",
		Aliases: []string{"map-iteration", "random-map-order"},
		Title:   "Randomized map iteration order",
		Summary: "Go randomizes map iteration order, whereas Python dicts, JS objects/Maps, PHP arrays, and Ruby hashes preserve insertion order.",
		Mistake: "Ranging over a Go `map` to build slices, formatted strings, JSON objects, or deterministic tie-breaking " +
			"produces different outputs across runs. A port can pass one run by luck and fail the next run or fail held-out diff.",
		Fix: "Maintain insertion order with a parallel `keys []K` slice alongside `map[K]V`, or sort keys explicitly with " +
			"`slices.Sort` / `sort.Strings` whenever the original sorts or orders keys.",
		WhatToTest: []string{
			"Record cases with 5+ distinct keys inserted in non-alphabetical order (e.g. z, a, m, b, k).",
			"Run unit tests repeatedly with `go test -count=20` to catch non-deterministic map iteration.",
			"Keep `--ignore-key-order` off unless the original explicitly does not guarantee key order.",
		},
	},
	{
		ID:      "integer-wrap",
		Aliases: []string{"int-wrap", "overflow", "int-overflow"},
		Title:   "Silent integer wrap-around",
		Summary: "Go int64/uint64 arithmetic wraps silently on overflow, unlike Python's unbounded int or explicit overflow errors.",
		Mistake: "Adding, multiplying, shifting, or negating `math.MinInt64` in Go wraps silently in two's complement " +
			"without panicking or returning an error. Bit shifts by a negative count panic, and shifts >= bit width yield 0.",
		Fix: "Use `math/big.Int` when the original accepts arbitrary-precision integers (in a port of Python, `*big.Int` " +
			"parameters and results cross the bridge after `refresh`), or guard arithmetic with explicit " +
			"bounds checks (or `math/bits` overflow helpers) that return the original's error class. Document any deliberate " +
			"64-bit boundary in `known-diffs.jsonl` with `int-beyond-int64` only when reviewed.",
		WhatToTest: []string{
			"Test boundary values: 0, -1, 1, `math.MaxInt32`, `math.MinInt32`, `math.MaxInt64`, `math.MinInt64`, and values just past them.",
			"Test negation of `math.MinInt64` and multiplication of large operands near `math.MaxInt64`.",
			"Run `go-anything fuzz` to probe large integer combinations outside recorded cases.",
		},
	},
	{
		ID:      "goroutine-races",
		Aliases: []string{"races", "data-race", "concurrency", "goroutines"},
		Title:   "Goroutine data races and shared mutable state",
		Summary: "Concurrent reads/writes to shared maps, slices, or package globals without synchronization cause data races or fatal map crashes.",
		Mistake: "Porting single-threaded scripts with package-level caches, shared slices, or parallel worker goroutines " +
			"introduces data races when callers invoke the Go port concurrently (especially across FFI or HTTP handlers). " +
			"Concurrent map read/write triggers an unrecoverable runtime fatal error.",
		Fix: "Keep port functions pure and stateless when possible. Protect any shared cache or state with `sync.Mutex` / " +
			"`sync.RWMutex` or `sync.Once`, pass per-call state as parameters, and ensure every spawned goroutine has a clear " +
			"cancellation/WaitGroup lifecycle so none leak.",
		WhatToTest: []string{
			"Run `go test -race ./...` with a test that calls every exported port function concurrently from multiple goroutines.",
			"Test concurrent calls with distinct inputs to catch shared package-level buffers or caches cross-contaminating results.",
			"Verify goroutine count does not grow across repeated calls (no leaked background goroutines).",
		},
	},
	{
		ID:      "slice-aliasing",
		Aliases: []string{"slice-append", "append-aliasing", "aliasing"},
		Title:   "Slice aliasing after append or sub-slicing",
		Summary: "Sub-slices share the backing array; `append` mutates the original slice silently whenever spare capacity exists.",
		Mistake: "Slicing `b := a[:n]` and then calling `append(b, x)` overwrites `a[n]` in place when `cap(b) > len(b)`. " +
			"Returning a sub-slice of a reusable buffer or mutating a caller's input slice causes subtle action-at-a-distance " +
			"bugs that Python list slices (which copy) do not have.",
		Fix: "Use full slice expressions `a[:n:n]` to cap capacity and force allocation on append, or copy explicitly with " +
			"`slices.Clone(a)` before mutating or returning slices.",
		WhatToTest: []string{
			"Test passing a slice with spare capacity (`make([]T, n, n+4)`) and assert elements beyond `len` and original inputs are unchanged.",
			"Test functions that branch or backtrack (e.g. DFS/path builders) where appending to a shared prefix can corrupt previously saved results.",
			"Record multi-call class scenarios where an earlier returned slice is checked after later mutations.",
		},
	},
	{
		ID:      "defer-in-loops",
		Aliases: []string{"defer-loop", "defer"},
		Title:   "defer inside loops delays cleanup until function return",
		Summary: "`defer` executes when the surrounding function returns, not at the end of each loop iteration.",
		Mistake: "Putting `defer f.Close()` or `defer mu.Unlock()` inside a `for` loop holds every file descriptor, lock, " +
			"or temporary resource open until the entire loop finishes—causing lock self-deadlocks, descriptor exhaustion, " +
			"or out-of-order cleanup compared to Python `with` blocks.",
		Fix: "Extract the loop body into a helper function (or immediately invoked closure) so `defer` runs at the end of " +
			"each iteration, or close/unlock explicitly before continuing.",
		WhatToTest: []string{
			"Test loops over many iterations (e.g. hundreds of items or repeated lock acquisitions) so a held mutex deadlocks immediately.",
			"Test cleanup when an iteration fails midway to confirm resources are released on both error and success paths.",
			"Check LIFO execution order and named-return interactions whenever `defer` modifies state.",
		},
	},
	{
		ID:      "bytes-vs-runes",
		Aliases: []string{"runes", "utf8", "strings", "unicode"},
		Title:   "Bytes vs runes (and UTF-16 code units)",
		Summary: "Go `len(s)` and `s[i]` index UTF-8 bytes, while Python indexes Unicode code points and JS indexes UTF-16 code units.",
		Mistake: "Slicing `s[:n]` or checking `len(s)` in Go splits multi-byte UTF-8 characters in half (e.g. `\"café\"` " +
			"has 5 bytes but 4 code points) and produces invalid UTF-8. Similarly, Go `regexp`'s `\\d`, `\\w`, `\\b` are ASCII-only " +
			"unless Unicode classes like `\\p{L}` / `\\p{Nd}` are used.",
		Fix: "Use `utf8.RuneCountInString(s)` and `[]rune(s)` for code-point length and indexing (matching Python `str`). " +
			"When porting JS/TS offsets on characters above U+FFFF (emoji, astral scripts), convert with `unicode/utf16`. " +
			"Use explicit Unicode property classes in Go `regexp` when the original uses Unicode regexes.",
		WhatToTest: []string{
			"Record inputs with ASCII, accented Latin (`café`), CJK (`東京`), combining marks, and astral emoji (`🚀`, 4 UTF-8 bytes / 2 UTF-16 units / 1 rune).",
			"Test slicing, truncation, substring indices, length limits, and regex matching on multi-byte inputs.",
			"Test empty strings and non-ASCII digits (`٣٤`) if regexes use `\\d` or `\\w`.",
		},
	},
	{
		ID:      "time-zones",
		Aliases: []string{"timezone", "tz", "time", "dst"},
		Title:   "Time zones, DST transitions, and monotonic clocks",
		Summary: "Go's `time.Parse` defaults to UTC while `time.Now` uses `time.Local` with a monotonic reading attached.",
		Mistake: "Comparing `time.Time` with `==` fails when one value carries a monotonic clock reading or a different `*time.Location` " +
			"for the same instant. Formatting or parsing without an explicit timezone silently depends on the host's `TZ`, and " +
			"calendar arithmetic across DST transitions differs from fixed 24-hour durations.",
		Fix: "Compare instants with `t1.Equal(t2)`, strip monotonic readings with `.Round(0)` when needed, normalize to " +
			"explicit locations (`time.UTC` or `time.LoadLocation`), and match the original's naive-vs-aware timestamp rules. " +
			"Use `AddDate` for calendar days vs `Add(24 * time.Hour)` for elapsed seconds.",
		WhatToTest: []string{
			"Run tests under multiple `TZ` values (e.g. `TZ=UTC`, `TZ=America/New_York`, `TZ=Asia/Tokyo`).",
			"Record timestamps across DST spring-forward gaps, fall-back ambiguous hours, leap day (`2024-02-29`), and negative/fractional UTC offsets (`+05:30`, `-03:30`).",
			"Pin the clock when recording (`record --pin-clock`) for code that reads the current time.",
		},
	},
	{
		ID:      "float-formatting",
		Aliases: []string{"floats", "float", "fma", "rounding"},
		Title:   "Float formatting, rounding ties, and FMA differences",
		Summary: "Go's `fmt`/`strconv` formatting, tie-to-even rounding, and arm64 fused multiply-add can diverge from Python/JS.",
		Mistake: "`fmt.Println(100.0)` prints `100` (no `.0`) and switches to `1e+06` at one million, whereas Python `repr` prints " +
			"`100.0` and `1000000.0` up to `1e+16`. `strconv.FormatFloat(..., 'f', 0, 64)` rounds ties to even (`2.5` -> `2`), " +
			"while JS `toFixed` rounds half away from zero (`2.5` -> `3`). On arm64, Go may fuse `a*b + c` into one FMA instruction, " +
			"changing the last ulp. Also, Go `float64` cannot distinguish Python `int` `1234567` from `float` `1234567.0`.",
		Fix: "Implement the source language's exact float formatter and tie-breaking rule where string output matters. " +
			"Wrap intermediate products in `float64(a*b) + c` to disable FMA contraction when bit-exact parity is needed. " +
			"Preserve int-vs-float distinction via typed inputs or JSON values when the original formats them differently.",
		WhatToTest: []string{
			"Record whole-number floats (`0.0`, `-0.0`, `100.0`, `1000000.0`), exponent threshold values (`1e-4`, `1e-5`, `1e15`, `1e16`), `NaN`, `+Inf`, `-Inf`.",
			"Test exact halfway ties (`0.5`, `1.5`, `2.5`, `-0.5`, `-2.5`) for rounding and fixed-precision formatting.",
			"Run `gate` on arm64 and amd64 (or inspect `float64(...)` conversions) for numerical expressions combining multiply and add.",
		},
	},
}

// All returns a copy of all offline Go porting pitfall topics in canonical order.
func All() []Topic {
	out := make([]Topic, len(topics))
	copy(out, topics)
	return out
}

// Lookup finds a topic by ID or alias (case-insensitive, spaces and underscores treated as hyphens).
func Lookup(query string) (Topic, error) {
	norm := normalize(query)
	if norm == "" {
		return Topic{}, fmt.Errorf("empty topic name; available topics: %s", strings.Join(IDs(), ", "))
	}
	for _, t := range topics {
		if t.ID == norm {
			return t, nil
		}
		for _, a := range t.Aliases {
			if normalize(a) == norm {
				return t, nil
			}
		}
	}
	return Topic{}, fmt.Errorf("unknown topic %q; available topics: %s", query, strings.Join(IDs(), ", "))
}

// IDs returns the canonical IDs of all topics.
func IDs() []string {
	ids := make([]string, len(topics))
	for i, t := range topics {
		ids[i] = t.ID
	}
	return ids
}

func normalize(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	s = strings.ReplaceAll(s, "_", "-")
	s = strings.ReplaceAll(s, " ", "-")
	for strings.Contains(s, "--") {
		s = strings.ReplaceAll(s, "--", "-")
	}
	return s
}

// ListJSON returns the JSON-serializable topic list.
func ListJSON() ListResult {
	return ListResult{Schema: state.Schema("explain"), Topics: All()}
}

// TopicJSON returns the JSON-serializable detail for one topic.
func TopicJSON(t Topic) TopicResult {
	return TopicResult{Schema: state.Schema("explain"), Topic: t}
}

// FormatList formats the topic index for terminal display.
func FormatList() string {
	var b strings.Builder
	fmt.Fprintln(&b, "Go porting pitfall topics (run `go-anything explain <topic>` for details):")
	width := 0
	for _, t := range topics {
		if len(t.ID) > width {
			width = len(t.ID)
		}
	}
	for _, t := range topics {
		fmt.Fprintf(&b, "  %-*s  %s\n", width, t.ID, t.Summary)
	}
	return b.String()
}

// FormatTopic formats one topic with its mistake, fix, and testing checklist.
func FormatTopic(t Topic) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s (%s)\n\n", t.Title, t.ID)
	fmt.Fprintf(&b, "Mistake:\n  %s\n\n", t.Mistake)
	fmt.Fprintf(&b, "Fix:\n  %s\n\n", t.Fix)
	fmt.Fprintln(&b, "What to test:")
	for _, item := range t.WhatToTest {
		fmt.Fprintf(&b, "  - %s\n", item)
	}
	return b.String()
}
