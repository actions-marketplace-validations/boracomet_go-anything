package app

import (
	"fmt"
	"strings"
	"testing"
)

func TestADirectionThatDifferedOnlyOnceIsNotCountedAsAMatch(t *testing.T) {
	problems := func(differs bool) []Problem {
		if differs {
			return []Problem{{Field: "stdout", Detail: "differs\n"}}
		}
		return nil
	}
	pair := func(reader string, build, original, buildAgain, originalAgain bool) handedPair {
		return handedPair{writer: "sell", reader: reader, stable: true, buildWrote: true,
			buildReads: problems(build), originalReads: problems(original), buildAgain: buildAgain, originalAgain: originalAgain}
	}
	out := &HandoffOutcome{}
	out.add(pair("list", true, false, false, true))
	if out.BuildPairs != 0 || out.RollbackPairs != 1 || !out.Passed() {
		t.Errorf("%+v", out)
	}
	if said := strings.Join(out.Lines(), "\n"); !strings.Contains(said, "the build's answer changed from one run to the next: 1 pair") {
		t.Errorf("not said:\n%s", said)
	}
	out.add(pair("last", true, true, false, false))
	if out.Pairs != 1 || out.Unstable != 1 {
		t.Errorf("%+v", out)
	}
	out.add(pair("names", true, false, true, false))
	if out.BuildPairs != 1 || out.RollbackPairs != 2 || len(out.BuildReadsOriginal) != 1 || out.Passed() {
		t.Errorf("%+v", out)
	}
	// A build that did not write leaves no rollback, which is said once, as the failed write.
	out.add(handedPair{writer: "sell", reader: "sum", stable: true})
	if out.Pairs != 3 || out.RollbackPairs != 2 || strings.Contains(strings.Join(out.Lines(), "\n"), "the rollback changed") {
		t.Errorf("%+v\n%s", out, strings.Join(out.Lines(), "\n"))
	}
}

func TestEveryStateIsReadBeforeOneIsReadTwice(t *testing.T) {
	byState := [][]string{{"a", "b", "c"}, nil, {"a", "b", "c"}, {"a"}}
	states, readers := spreadPairs(byState, 100)
	if len(states) != 7 || states[0] != 0 || states[1] != 2 || states[2] != 3 || readers[0] == readers[1] {
		t.Errorf("%v %v", states, readers)
	}
	seen := map[string]bool{}
	for i := range states {
		seen[fmt.Sprint(states[i], readers[i])] = true
	}
	if len(seen) != 7 {
		t.Errorf("a pair came twice: %v %v", states, readers)
	}
	if states, _ := spreadPairs(byState, 2); len(states) != 2 {
		t.Errorf("the limit is 2: %v", states)
	}
}
