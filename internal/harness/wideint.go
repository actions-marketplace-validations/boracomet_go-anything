package harness

import (
	"fmt"
	"regexp"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

// Python's int has no size and a port's int64 has. `record` tries integers outside int64, so a
// port that takes int64 differs there; this file says which mismatches that is, for the one line
// in known-diffs.jsonl that accepts them, and names the way out in `diff` and `gate`.

// intRefusal is what the Python wrapper and the Go decoder say of an integer an int64 parameter
// cannot take, alone or as an item of a list.
var intRefusal = regexp.MustCompile(`^TypeError: argument '[^']*': (?:item \d+: )*integer (-?\d+) does not fit int64$`)

// refusedInt reports that the port refused to run on args because of an integer outside int64 in
// them: it raised OverflowError, or its int64 parameter could not take that very integer.
func refusedInt(args, actual jsonv.Value) bool {
	wide := recording.IntsBeyondInt64(args)
	if len(wide) == 0 {
		return false
	}
	if mismatch.ErrorClass(actual) == "OverflowError" {
		return true
	}
	e, _ := actual.Get("error")
	m := intRefusal.FindStringSubmatch(e.Str())
	return m != nil && slices.Contains(wide, m[1])
}

// intBeyondInt64 is whether a mismatch is the one `"when": "int-beyond-int64"` accepts: the
// original's result holds an integer outside int64, or the port refused one in the arguments. A
// port that ran on such an argument and answered wrong differs for another reason, and so does one
// that panicked or gave no answer.
func intBeyondInt64(args, expected, actual jsonv.Value) bool {
	if _, missing := actual.Get("missing"); missing || mismatch.ErrorClass(actual) == "GoPanic" {
		return false
	}
	if ok, has := expected.Get("ok"); has && recording.HoldsIntBeyondInt64(ok) {
		return true
	}
	return refusedInt(args, actual)
}

// stepsBeyondInt64 is intBeyondInt64 for a class scenario: its first call that differs must be
// such a mismatch. What differs after it can follow from it, since the object's state does.
func stepsBeyondInt64(lang core.Lang, c core.Case, expected, actual jsonv.Value, o mismatch.Options) bool {
	if expected.Kind() != jsonv.Array || actual.Kind() != jsonv.Array {
		return false
	}
	a := actual.Items()
	for i, e := range expected.Items() {
		if i >= len(a) {
			return false
		}
		if stepAgrees(lang, e, a[i], o) {
			continue
		}
		args := jsonv.ArrayValue(c.Ctor...)
		if i > 0 && i <= len(c.Calls) {
			args = c.Calls[i-1]
		}
		return intBeyondInt64(args, e, a[i])
	}
	return false
}

// wideIntNote says what to do about the cases whose only difference is an integer outside int64
// the port's parameter refused, "" when there are none.
func wideIntNote(lang core.Lang, moduleDir string, refused map[string]int) string {
	if len(refused) == 0 {
		return ""
	}
	n := 0
	var names []string
	for fn, k := range refused {
		n += k
		names = append(names, "`"+fn+"`")
	}
	slices.Sort(names)
	cases, verb := "cases differ", "their"
	if n == 1 {
		cases, verb = "case differs", "its"
	}
	first := strings.Trim(names[0], "`")
	way := ""
	if lang == core.LangPython {
		way = fmt.Sprintf("If callers can pass such values, write *big.Int (math/big) for the parameter in %s and run `%s refresh %s`. If they cannot, accept",
			core.PortFile, core.Name, moduleDir)
	} else {
		way = "If callers never pass such values, accept"
	}
	return fmt.Sprintf(`%d %s because the port refused an integer outside int64 in %s arguments (%s): the original takes integers of any size. %s the difference with one line per function in %s: {"fn": "%s", "when": "%s", "reason": "<why such values never reach it>"}`,
		n, cases, verb, strings.Join(names, ", "), way, core.KnownDiffsFile, first, recording.IntBeyondInt64)
}
