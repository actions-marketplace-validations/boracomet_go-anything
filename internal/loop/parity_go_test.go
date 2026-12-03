package loop

import (
	"fmt"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// Ports of go.rs unit tests the older unit_test.go did not carry. The table is in
// docs/parity/plan-loop.md.

func parityJSON(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// go.rs `the_retry_prompt_shows_each_difference_once_with_where_it_starts`.
func TestParityTheRetryPromptShowsEachDifferenceOnceWithWhereItStarts(t *testing.T) {
	d := &harness.Outcome{Total: 10, Passed: 6, Failed: 4}
	var located []mismatch.Located
	for i := 0; i < 4; i++ {
		expected, actual := parityJSON(t, `{"ok":1}`), parityJSON(t, `{"ok":2}`)
		s := harness.Shown{Index: i, Fn: "count", Args: parityJSON(t, fmt.Sprintf(`["a\t%d"]`, i)), Expected: expected, Actual: actual,
			At: mismatch.LocateValue(expected, actual, mismatch.Options{})}
		d.Mismatches = append(d.Mismatches, s)
		located = append(located, mismatch.Located{Fn: s.Fn, At: s.At, Example: s.Value()})
	}
	d.Groups = mismatch.Groups(located)
	text := differences(d)
	if !strings.HasPrefix(text, "4 of 10 recorded cases differ. 1 distinct difference,") {
		t.Errorf("%s", text)
	}
	if !strings.Contains(text, "- count: return $ (value) (4 cases, id ") {
		t.Errorf("%s", text)
	}
	if n := strings.Count(text, "example:"); n != 1 {
		t.Errorf("%d examples:\n%s", n, text)
	}
	if !strings.Contains(text, "at return $ (value): expected 1, got 2") {
		t.Errorf("%s", text)
	}
}

// go.rs `a_loop_the_profile_batches_is_bridged_with_its_batch`, the task's half: the task names
// the batch class and the index a port may define.
func TestParityTheTaskNamesTheBatchAndItsIndex(t *testing.T) {
	p := mustPick(t, report(hot("main", 99, true, nil, nil), hot("levenshtein", 85, true, []string{"a", "b"}, strp("levenshtein:b"))), "")
	task := Task(t.TempDir(), "go/levenshtein-go", p, []string{"python3", "app.py"})
	for _, want := range []string{"batch class for `levenshtein:b`", "`LevenshteinIndex`", "refresh` before building"} {
		if !strings.Contains(task, want) {
			t.Errorf("%q not in:\n%s", want, task)
		}
	}
}
