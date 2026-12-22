// Package gate is the definition of done for one port: every check here must pass before a port
// ships. It is rust-anything's `gate.rs`, `error_paths.rs` and the recording checks of
// `recording.rs`, with Go as the target.
//
// A check reads the port module's files, or asks the other side through core.Harness. When the
// harness answers core.ErrNotImplemented the checks that need it fail and say so: nothing is
// passed or skipped because a seam is not there.
package gate

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/askagain"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
)

// Status is what one check found.
type Status int

const (
	// Pass: the check ran and found nothing wrong.
	Pass Status = iota
	// Fail: the check ran and refused the port, or could not run and so proves nothing.
	Fail
	// Warn: something to read that does not fail the gate (a missing go.sum, an advisory).
	Warn
)

// Check is one line of the report.
type Check struct {
	// Name is the check's stable id: `literals`, `behavior`, ...
	Name   string
	Status Status
	Detail string
	// Fix is the next command or edit that clears a failed check.
	Fix string
	// differs: held-out inputs were compared and the port's answers differ from the original's.
	differs bool
}

// Passed reports whether the check does not fail the gate.
func (c Check) Passed() bool { return c.Status != Fail }

// MarshalJSON writes the reference's shape: name, passed, detail and fix, with `warning` added
// for a check that passed with something to read.
func (c Check) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Name    string `json:"name"`
		Passed  bool   `json:"passed"`
		Warning bool   `json:"warning,omitempty"`
		Detail  string `json:"detail"`
		Fix     string `json:"fix,omitempty"`
	}{c.Name, c.Passed(), c.Status == Warn, c.Detail, c.Fix})
}

func pass(name, detail string) Check { return Check{Name: name, Status: Pass, Detail: detail} }
func fail(name, detail string) Check { return Check{Name: name, Status: Fail, Detail: detail} }
func warn(name, detail string) Check { return Check{Name: name, Status: Warn, Detail: detail} }

// Schema is the `schema` field of gate's JSON report.
const Schema = "go-anything/gate@1"

// Outcome is what `gate` found.
type Outcome struct {
	Schema  string `json:"schema"`
	Version string `json:"version"`
	Module  string `json:"module"`
	// At, Port and Library say what the verdict is about: when it was reached, the port and its
	// recording (state.PortVersion), and the library that answered.
	At      string `json:"at,omitempty"`
	Port    string `json:"port,omitempty"`
	Library string `json:"library_sha256,omitempty"`
	Passed  bool   `json:"passed"`
	// Result is `failed`, `passed`, or `passed with N known failures`: that last one is not a
	// clean pass (Passed is false), and `enable` and `app lift` refuse it.
	Result string `json:"result"`
	// Failed names the checks that failed.
	Failed []string `json:"failed"`
	// TestsBaseline: the module had a tests baseline when the gate ended, so one missing at the
	// next gate in this folder was deleted.
	TestsBaseline bool `json:"tests_baseline,omitempty"`
	// Behavior is the recorded cases the behavior check matched.
	Behavior *audit.Count `json:"behavior,omitempty"`
	Checks   []Check      `json:"checks"`
	// KnownFailures is what known-failures.txt counted, when `--accept-known-failures` was given
	// and the list names cases.
	KnownFailures *KnownFailures `json:"known_failures,omitempty"`
	// Original is what the original answers now to the recorded inputs, when it was asked again.
	Original *askagain.Now `json:"original,omitempty"`
	// Coverage is how much of the original the recorded cases ran, file by file, when the
	// harness could measure it.
	Coverage *core.Coverage `json:"coverage,omitempty"`
	// Comparison is what the recorded cases were compared under, printed first so a green gate
	// never hides a loosened comparison.
	Comparison Comparison `json:"comparison"`
	// Notes is what the verdict leaned on besides the checks: a legacy recording, an --accept-*
	// flag, the `// recorded-literal:` and `// INFALLIBLE:` marks. They are in the audit log too.
	Notes []string `json:"notes"`
}

// Comparison is the settings a recording is judged under.
type Comparison struct {
	FloatTolerance *float64 `json:"float_tolerance,omitempty"`
	IgnoreKeyOrder bool     `json:"ignore_key_order,omitempty"`
	// Messages: error messages are compared as well as error classes.
	Messages bool `json:"messages,omitempty"`
	// UncheckedMessages counts recorded errors matched on their class only.
	UncheckedMessages int `json:"unchecked_messages,omitempty"`
	KnownDiffs        int `json:"known_diffs,omitempty"`
	// KnownFailures counts listed cases that fail: not matches.
	KnownFailures int `json:"known_failures,omitempty"`
	Dropped       int `json:"dropped,omitempty"`
}

// IsExact reports whether nothing was loosened.
func (c Comparison) IsExact() bool {
	return c.FloatTolerance == nil && !c.IgnoreKeyOrder && c.KnownDiffs == 0 && c.KnownFailures == 0 && c.Dropped == 0
}

// Line is `comparison: exact`, or what was loosened.
func (c Comparison) Line() string {
	if c.IsExact() {
		return "comparison: exact"
	}
	var parts []string
	if c.FloatTolerance != nil {
		parts = append(parts, fmt.Sprintf("float tolerance %v", *c.FloatTolerance))
	}
	if c.IgnoreKeyOrder {
		parts = append(parts, "key order ignored")
	}
	if c.KnownDiffs > 0 {
		parts = append(parts, count(c.KnownDiffs, "known difference")+" in known-diffs.jsonl")
	}
	if c.KnownFailures > 0 {
		parts = append(parts, count(c.KnownFailures, "known failure")+" in known-failures.txt that still fail")
	}
	if c.Dropped > 0 {
		parts = append(parts, count(c.Dropped, "input")+" left out of the recording")
	}
	return "comparison loosened: " + strings.Join(parts, ", ")
}

// MessagesLine is one line when recorded errors were matched on their class only.
func (c Comparison) MessagesLine() string {
	if c.UncheckedMessages == 0 {
		return ""
	}
	return fmt.Sprintf("error messages not compared: %s checked by class only (`record --messages` compares the text too)",
		count(c.UncheckedMessages, "recorded error"))
}

// Text is the report as the CLI prints it: the comparison and the notes first, then one line per
// check with every detail beginning in the same column, then the verdict.
func Text(o *Outcome) string {
	var b strings.Builder
	fmt.Fprintln(&b, o.Comparison.Line())
	if l := o.Comparison.MessagesLine(); l != "" {
		fmt.Fprintln(&b, l)
	}
	for _, n := range o.Notes {
		fmt.Fprintf(&b, "note: %s\n", n)
	}
	width := 0
	for _, c := range o.Checks {
		width = max(width, len(c.Name))
	}
	for _, c := range o.Checks {
		mark := map[Status]string{Pass: "pass", Fail: "FAIL", Warn: "warn"}[c.Status]
		first, rest, _ := strings.Cut(c.Detail, "\n")
		fmt.Fprintf(&b, "%s  %-*s %s\n", mark, width, c.Name, first)
		if c.Status == Pass {
			continue
		}
		indent := strings.Repeat(" ", len(mark)+2+width+1)
		if rest != "" {
			for _, line := range strings.Split(rest, "\n") {
				fmt.Fprintf(&b, "%s%s\n", indent, line)
			}
		}
		if c.Fix != "" && c.Status == Fail {
			fmt.Fprintf(&b, "%sfix: %s\n", indent, c.Fix)
		}
	}
	if o.Passed {
		fmt.Fprintln(&b, "Gate passed.")
	} else if o.KnownFailures != nil && o.Result != "failed" {
		fmt.Fprintf(&b, "Gate %s: not a clean pass, the port is not done and `enable` and `app lift` refuse it until the list is empty.\n", o.Result)
	} else if o.Original != nil && o.Original.Changed > 0 {
		fmt.Fprintf(&b, "Gate failed: %s.\n", o.Original.ChangedLine())
	} else {
		fmt.Fprintln(&b, "Gate failed.")
	}
	return b.String()
}

// Find returns the named check.
func (o *Outcome) Find(name string) (Check, bool) {
	for _, c := range o.Checks {
		if c.Name == name {
			return c, true
		}
	}
	return Check{}, false
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// count is "1 line", "2 lines": a number with its noun.
func count(n int, noun string) string {
	if n == 1 {
		return fmt.Sprintf("1 %s", noun)
	}
	if strings.HasSuffix(noun, "y") && !strings.HasSuffix(noun, "ey") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(noun, "y"))
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// lastLines is the last n non-blank lines of text.
func lastLines(text string, n int) string {
	var lines []string
	for _, l := range strings.Split(text, "\n") {
		if strings.TrimSpace(l) != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, "\n")
}
