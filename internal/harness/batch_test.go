package harness

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// mismatch.rs `redact_diff_redacts_batch_errors_and_rank_other_args`, on the batch as `diff
// --json --redact` writes it: the error text and a rank mismatch's values become hashes, its
// kind stays.
func TestBatchDiffValueRedactsErrorsAndRankOtherArgs(t *testing.T) {
	str := func(k, v string) jsonv.Member { return jsonv.Member{Key: k, Value: jsonv.StringValue(v)} }
	b := BatchDiff{
		Function: "scale", Index: "ScaleIndex", Error: "compile failed near secret-input-42",
		Mismatches: []jsonv.Value{jsonv.ObjectValue(
			str("fn", "scale"), str("index", "ScaleIndex"), str("kind", "rank"),
			jsonv.Member{Key: "group", Value: jsonv.IntValue(0)},
			str("other_args", "secret-factor"), str("min", "1.0"), str("expected", "[0]"), str("actual", "[]"),
		)},
	}
	v := b.Value(true)
	e, _ := v.Get("error")
	if strings.Contains(e.Str(), "secret-input-42") || !strings.HasPrefix(e.Str(), "redacted (") {
		t.Errorf("error: %s", e)
	}
	ms, _ := v.Get("mismatches")
	m := ms.Items()[0]
	if other, _ := m.Get("other_args"); other.Str() == "secret-factor" {
		t.Errorf("other_args: %s", m)
	}
	if kind, _ := m.Get("kind"); kind.Str() != "rank" {
		t.Errorf("kind: %s", m)
	}
	if strings.Contains(v.String(), "secret") {
		t.Errorf("%s", v)
	}
	if b.OK() || !strings.HasPrefix(b.Line(), "Batch ScaleIndex (scale): failed to run: ") {
		t.Errorf("%v %s", b.OK(), b.Line())
	}
}

// batch_check.rs `diff_line`: the summary of a batch and of its mismatches.
func TestBatchDiffLines(t *testing.T) {
	ok := BatchDiff{Function: "count", Index: "CountIndex", Groups: 1, Cases: 10, Passed: 10, RankChecks: 3, RankPassed: 3}
	if got := ok.Line(); got != "Batch CountIndex (count): 10/10 cases match across 1 group, 3/3 rank checks match" || !ok.OK() {
		t.Errorf("%q", got)
	}
	bad := BatchDiff{Function: "count", Index: "CountIndex", Groups: 2, Cases: 4, Passed: 2, Failed: 2}
	if got := bad.Line(); got != "Batch CountIndex (count): 2/4 cases match across 2 groups (2 failed)" || bad.OK() {
		t.Errorf("%q", got)
	}
	m := jsonv.ObjectValue(jsonv.Member{Key: "index", Value: jsonv.StringValue("CountIndex")}, jsonv.Member{Key: "item", Value: jsonv.StringValue(`"a b"`)},
		jsonv.Member{Key: "other_args", Value: jsonv.StringValue("")}, jsonv.Member{Key: "expected", Value: jsonv.StringValue("1")}, jsonv.Member{Key: "actual", Value: jsonv.StringValue("2")})
	if got := BatchMismatchLine(m); got != `CountIndex("a b" | ): expected 1, got 2` {
		t.Errorf("%q", got)
	}
	if got := BatchFailureSuffix([]BatchDiff{ok, bad}); got != " (custom batch index differs)" {
		t.Errorf("%q", got)
	}
}
