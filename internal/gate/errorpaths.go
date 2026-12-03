package gate

import (
	"errors"
	"fmt"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// recordedErrors are the names of the functions with at least one recorded case that failed.
func recordedErrors(cases []core.Case) map[string]bool {
	out := map[string]bool{}
	for _, c := range cases {
		failed := c.Error != nil
		for _, m := range c.Extra {
			if m.Key == "panic" {
				failed = true
			}
		}
		if failed {
			out[c.Fn] = true
		}
	}
	return out
}

// firstRaises keeps the first place each export fails at, in export order.
func firstRaises(sites []RaiseSite) []RaiseSite {
	seen := map[string]bool{}
	var out []RaiseSite
	for _, s := range sites {
		if !seen[s.Export] {
			seen[s.Export] = true
			out = append(out, s)
		}
	}
	return out
}

// errorCasesCheck: every export that fails on purpose in the original has a recorded failing
// case. A recording of only the happy path says nothing about the error half of the contract.
// When the original's error paths cannot be read (a language without a reader yet) the check
// fails and says so: it never reads as "the original fails nowhere".
func errorCasesCheck(raised []RaiseSite, readErr error, lang core.Lang, cases []core.Case) Check {
	if readErr != nil {
		detail := "the error paths of the original could not be read: " + readErr.Error()
		if errors.Is(readErr, ErrUnsupported) {
			detail = fmt.Sprintf("the error paths of a %s original cannot be read yet (the language plugin has no reader for them), so no recorded failing case can be required: %v", lang.DisplayName(), readErr)
		}
		return fail("error cases", detail)
	}
	first := firstRaises(raised)
	failed := recordedErrors(cases)
	var unreached []string
	for _, r := range first {
		if !failed[r.Export] {
			unreached = append(unreached, fmt.Sprintf("%s fails at %s:%d", r.Export, r.File, r.Line))
		}
	}
	switch {
	case len(first) == 0:
		return pass("error cases", "the original fails on purpose nowhere")
	case len(unreached) == 0 && len(first) == 1:
		return pass("error cases", "the 1 function that fails in the original has a recorded failing case")
	case len(unreached) == 0:
		return pass("error cases", fmt.Sprintf("each of the %d functions that fail in the original has a recorded failing case", len(first)))
	}
	return Check{Name: "error cases", Status: Fail,
		Detail: "no recorded case reaches these error paths: add inputs that fail (record --inputs)\n" + strings.Join(unreached, "\n"),
		Fix:    "record inputs that make these functions fail (`go-anything record <module> --inputs <file>`); a port is only checked on the errors it was shown"}
}

// failingExports are the Go names of the exports that fail in the original: a recorded case
// threw, or the source raises. The `panics` check looks at everything they reach.
func failingExports(m *core.Manifest, raised []RaiseSite, cases []core.Case) map[string]bool {
	failed := recordedErrors(cases)
	raises := map[string]bool{}
	for _, r := range raised {
		raises[r.Export] = true
	}
	out := map[string]bool{}
	for _, e := range m.Exports {
		if failed[e.Name] || raises[e.Name] {
			out[codegen.ExportGoName(m, e.Name)] = true
		}
	}
	return out
}

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
