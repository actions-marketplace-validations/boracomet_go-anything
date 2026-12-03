package drift

import (
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// drift.rs's own tests of the report.

func replay(build []string, passed int, failures []app.Failure) *app.ReplayOutcome {
	return &app.ReplayOutcome{Build: build, Passed: passed, Total: 3, Failures: failures}
}

func outcome(changed, failing []Drifted, newExamples []string) *Outcome {
	return &Outcome{Cases: 3, Changed: changed, Failing: failing, New: newExamples,
		Drifted: len(changed) > 0 || len(failing) > 0 || len(newExamples) > 0}
}

func drifted(name string) Drifted {
	return Drifted{Case: name, Args: []string{"--name", "a b"}, Fields: []string{"stdout"}, Verdict: "changed"}
}

func failure(name, detail string) app.Failure {
	return app.Failure{Case: name, Problems: []app.Problem{{Field: "stdout", Detail: detail}}}
}

func has(t *testing.T, text string, want ...string) {
	t.Helper()
	for _, w := range want {
		if !strings.Contains(text, w) {
			t.Fatalf("no %q in\n%s", w, text)
		}
	}
}

func hasNot(t *testing.T, text string, unwanted ...string) {
	t.Helper()
	for _, w := range unwanted {
		if strings.Contains(text, w) {
			t.Fatalf("%q in\n%s", w, text)
		}
	}
}

func TestNoDriftAndNoBuild(t *testing.T) {
	text := Report(outcome(nil, nil, nil), replay([]string{"node", "cli.js"}, 3, nil), nil)
	if !strings.HasPrefix(text, "# App drift\n\nOriginal: 3/3 cases match\n\n") {
		t.Fatal(text)
	}
	has(t, text, "Build: none (pass --build, or create go/app with `app front-door`)\n", "No drift: the recording still describes the original")
	hasNot(t, text, "## ")
}

func TestABuildReportsItsCommandAndMatches(t *testing.T) {
	port := replay([]string{"target/app", "--flag"}, 2, nil)
	has(t, Report(outcome(nil, nil, nil), replay([]string{"node", "cli.js"}, 3, nil), port), "Build: `target/app --flag`: 2/3 cases match\n")
}

func TestAChangedCaseListsItsArgumentsAndDiff(t *testing.T) {
	original := replay([]string{"node", "cli.js"}, 2, []app.Failure{failure("greet", "-hello\n+hi\n")})
	text := Report(outcome([]Drifted{drifted("greet")}, nil, nil), original, nil)
	has(t, text, "## Changed upstream\n", "\n### greet (changed)\n\nArguments: `--name 'a b'`\n", "\nstdout:\n\n```diff\n-hello\n+hi\n```\n")
	hasNot(t, text, "No drift", "## Port failures", "## New examples")
}

func TestPortFailuresUseTheBuildsReplay(t *testing.T) {
	port := replay([]string{"target/app"}, 2, []app.Failure{failure("greet", "-hello\n+hullo\n")})
	text := Report(outcome(nil, []Drifted{drifted("greet")}, nil), replay([]string{"node", "cli.js"}, 3, nil), port)
	hasNot(t, text, "## Changed upstream")
	has(t, text, "\n## Port failures\n", "+hullo\n```\n")
}

func TestNewExamplesGetOneLineEach(t *testing.T) {
	text := Report(outcome(nil, nil, []string{"cli --help", "cli greet x"}), replay([]string{"node", "cli.js"}, 3, nil), nil)
	has(t, text, "\n## New examples\n", "\n- `cli --help`\n- `cli greet x`\n")
	hasNot(t, text, "No drift")
}

func TestTripleBackticksInADiffCannotCloseTheFence(t *testing.T) {
	original := replay([]string{"node", "cli.js"}, 2, []app.Failure{failure("md", "-```js\n+```ts\n")})
	text := Report(outcome([]Drifted{drifted("md")}, nil, nil), original, nil)
	body := strings.SplitN(text, "```diff\n", 2)[1]
	inside, _, _ := strings.Cut(body, "```\n")
	if inside != "-`​``js\n+`​``ts\n" || strings.Count(text, "```") != 2 {
		t.Fatalf("%q\n%s", inside, text)
	}
}

func TestWhereADifferenceIsIsDescribed(t *testing.T) {
	f := failure("greet", "-a\n+b\n")
	f.Problems[0].At = &mismatch.At{Channel: "stdout", Kind: "text"}
	text := Report(outcome([]Drifted{drifted("greet")}, nil, nil), replay([]string{"x"}, 2, []app.Failure{f}), nil)
	has(t, text, "\n"+f.Problems[0].At.Describe()+"\n")
}
