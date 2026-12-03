package harness

import (
	"context"
	"fmt"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// BatchDiff is how one custom batch index (the port's own `<Fn>Index`) answered the recorded
// cases of its function (rust-anything's `batch_check::BatchDiff`): `diff` runs it after the
// cases, and fails when an index answers something else than calling the function once per
// item. A batch over the default index is not checked here: it runs the port once per item,
// which the cases already checked.
type BatchDiff struct {
	Function   string
	Index      string
	Groups     int
	Cases      int
	Passed     int
	Failed     int
	RankChecks int
	RankPassed int
	RankFailed int
	// Mismatches are objects with "fn", "index", "kind" ("rank" for a rank), "group" or
	// "error_case", and the strings "item", "other_args", "min", "expected" and "actual".
	Mismatches []jsonv.Value
	// Error is why the check could not run, "" when it ran. Function "*" is the whole check.
	Error string
}

// OK is whether the index answered every case and rank as the function does.
func (b BatchDiff) OK() bool { return b.Error == "" && b.Failed == 0 && b.RankFailed == 0 }

// Line is the batch's line in `diff`'s output (rust-anything's `diff_line`).
func (b BatchDiff) Line() string {
	if b.Error != "" {
		if b.Function == "*" {
			return "Batch check failed: " + b.Error
		}
		return fmt.Sprintf("Batch %s (%s): failed to run: %s", b.Index, b.Function, b.Error)
	}
	word := "groups"
	if b.Groups == 1 {
		word = "group"
	}
	line := fmt.Sprintf("Batch %s (%s): %d/%d cases match across %d %s", b.Index, b.Function, b.Passed, b.Cases, b.Groups, word)
	if b.Failed > 0 {
		line += fmt.Sprintf(" (%d failed)", b.Failed)
	}
	if b.RankChecks > 0 {
		line += fmt.Sprintf(", %d/%d rank checks match", b.RankPassed, b.RankChecks)
		if b.RankFailed > 0 {
			line += fmt.Sprintf(" (%d failed)", b.RankFailed)
		}
	}
	return line
}

// BatchMismatchLine is one mismatch of a batch, as `diff` prints it (rust-anything's
// `mismatch_line`).
func BatchMismatchLine(m jsonv.Value) string {
	str := func(key, or string) string {
		if v, ok := m.Get(key); ok && v.Kind() == jsonv.String {
			return v.Str()
		}
		return or
	}
	index, other, expected, actual := str("index", "Index"), str("other_args", ""), str("expected", "?"), str("actual", "?")
	if str("kind", "") == "rank" {
		min := str("min", "?")
		if other == "" {
			return fmt.Sprintf("%s.Rank(min=%s): expected %s, got %s", index, min, expected, actual)
		}
		return fmt.Sprintf("%s.Rank(%s | min=%s): expected %s, got %s", index, other, min, expected, actual)
	}
	if item, ok := m.Get("item"); ok && item.Kind() == jsonv.String {
		return fmt.Sprintf("%s(%s | %s): expected %s, got %s", index, item.Str(), other, expected, actual)
	}
	if g, ok := m.Get("group"); ok && g.Kind() != jsonv.Null {
		return fmt.Sprintf("%s(group %s | %s): expected %s, got %s", index, g.String(), other, expected, actual)
	}
	return fmt.Sprintf("%s: expected %s, got %s", index, expected, actual)
}

// Value is the batch as `diff --json` writes it; redact hides the error text and every value
// of a mismatch behind its hash, as rust-anything's `redact_diff` does.
func (b BatchDiff) Value(redact bool) jsonv.Value {
	members := []jsonv.Member{
		{Key: "function", Value: jsonv.StringValue(b.Function)},
		{Key: "index", Value: jsonv.StringValue(b.Index)},
		{Key: "groups", Value: jsonv.IntValue(int64(b.Groups))},
		{Key: "cases", Value: jsonv.IntValue(int64(b.Cases))},
		{Key: "passed", Value: jsonv.IntValue(int64(b.Passed))},
		{Key: "failed", Value: jsonv.IntValue(int64(b.Failed))},
	}
	for _, n := range []struct {
		key string
		n   int
	}{{"rank_checks", b.RankChecks}, {"rank_passed", b.RankPassed}, {"rank_failed", b.RankFailed}} {
		if n.n != 0 {
			members = append(members, jsonv.Member{Key: n.key, Value: jsonv.IntValue(int64(n.n))})
		}
	}
	if len(b.Mismatches) > 0 {
		shown := make([]jsonv.Value, 0, len(b.Mismatches))
		for i, m := range b.Mismatches {
			if i == ShownMismatches {
				break
			}
			if redact {
				m = RedactBatchMismatch(m)
			}
			shown = append(shown, m)
		}
		members = append(members, jsonv.Member{Key: "mismatches", Value: jsonv.ArrayValue(shown...)})
	}
	if b.Error != "" {
		e := b.Error
		if redact {
			e = "redacted (" + mismatch.Hash(jsonv.StringValue(e)) + ")"
		}
		members = append(members, jsonv.Member{Key: "error", Value: jsonv.StringValue(e)})
	}
	return jsonv.ObjectValue(members...)
}

// RedactBatchMismatch is a batch's mismatch with its values (item, other arguments, min,
// expected, actual) replaced by their hashes.
func RedactBatchMismatch(m jsonv.Value) jsonv.Value {
	var out []jsonv.Member
	for _, key := range []string{"fn", "index", "kind", "group", "error_case"} {
		if v, ok := m.Get(key); ok {
			out = append(out, jsonv.Member{Key: key, Value: v})
		}
	}
	for _, key := range []string{"item", "other_args", "min", "expected", "actual"} {
		if v, ok := m.Get(key); ok {
			out = append(out, jsonv.Member{Key: key, Value: jsonv.StringValue(mismatch.Hash(v))})
		}
	}
	return jsonv.ObjectValue(out...)
}

// BatchFailureSuffix says what kind of batch failure there was, for a verdict (rust-anything's
// `failure_summary_suffix`).
func BatchFailureSuffix(batches []BatchDiff) string {
	var differs, failed bool
	for _, b := range batches {
		switch {
		case b.Error != "":
			failed = true
		case !b.OK():
			differs = true
		}
	}
	switch {
	case differs && failed:
		return " (custom batch index differs and check failed to run)"
	case failed:
		return " (custom batch index check failed to run)"
	case differs:
		return " (custom batch index differs)"
	}
	return ""
}

// BatchChecker checks the custom batch indexes of a port module on its recorded cases.
type BatchChecker func(ctx context.Context, moduleDir string, m *core.Manifest, cases []core.Case, opts mismatch.Options) []BatchDiff

var batchChecker BatchChecker

// SetBatchChecker installs the batch check `diff` runs. internal/gate, where the check lives
// (gate's `batch` check runs the same one), calls it from init.
func SetBatchChecker(c BatchChecker) { batchChecker = c }

// batchesFailed is whether a batch failed.
func batchesFailed(batches []BatchDiff) bool {
	for _, b := range batches {
		if !b.OK() {
			return true
		}
	}
	return false
}

// BatchesFailed is whether a custom batch index of the diff failed or could not be checked.
func (o *Outcome) BatchesFailed() bool { return batchesFailed(o.Batches) }
