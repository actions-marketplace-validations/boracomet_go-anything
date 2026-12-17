package app_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

func strp(s string) *string { return &s }

// `--stderr status-only`: a build that fails with the original's exit code and some error text
// passes though its words differ; one that is silent, or exits differently, still fails. The
// mode is saved, kept by the next record, and `exact` takes it back.
func TestStderrStatusOnlyAcceptsOtherWordsButNotNoWordsOrAnotherExit(t *testing.T) {
	need(t, "sh")
	repo := oneOff(t, map[string]string{
		"tool.sh":      "if [ \"$1\" = bad ]; then echo 'error: bad input' >&2; exit 2; fi\necho ok\n",
		"reworded.sh":  "if [ \"$1\" = bad ]; then echo 'invalid argument' >&2; exit 2; fi\necho ok\n",
		"silent.sh":    "if [ \"$1\" = bad ]; then exit 2; fi\necho ok\n",
		"exit3.sh":     "if [ \"$1\" = bad ]; then echo 'error: bad input' >&2; exit 3; fi\necho ok\n",
		"inputs.jsonl": `{"name": "bad", "args": ["bad"]}` + "\n" + `{"name": "good", "args": ["good"]}` + "\n",
	})
	base := app.RecordOptions{Repo: repo, Run: []string{"sh", "tool.sh"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "tool"}
	out := record(t, base)
	if len(out.Saved) != 0 {
		t.Errorf("saved without a flag: %v", out.Saved)
	}
	if r := replay(t, repo, "sh reworded.sh"); r.Passed != r.Total-1 {
		t.Fatalf("exact: the reworded error must fail: %d/%d", r.Passed, r.Total)
	}

	base.Stderr = strp("status-only")
	out = record(t, base)
	if len(out.Saved) != 1 || !strings.Contains(out.Saved[0], "Saved: when a case fails with the original's exit code") {
		t.Fatalf("saved: %v", out.Saved)
	}
	if r := replay(t, repo, "sh reworded.sh"); r.Passed != r.Total {
		t.Errorf("status-only: other words must pass: %d/%d %+v", r.Passed, r.Total, r.Failures)
	}
	for _, build := range []string{"sh silent.sh", "sh exit3.sh"} {
		if r := replay(t, repo, build); r.Passed != r.Total-1 {
			t.Errorf("%s: %d/%d, the case must still fail", build, r.Passed, r.Total)
		}
	}
	// Recording again without the flag keeps the saved mode.
	base.Stderr = nil
	record(t, base)
	if r := replay(t, repo, "sh reworded.sh"); r.Passed != r.Total {
		t.Errorf("the saved mode was lost: %d/%d", r.Passed, r.Total)
	}
	base.Stderr = strp("exact")
	record(t, base)
	if r := replay(t, repo, "sh reworded.sh"); r.Passed != r.Total-1 {
		t.Errorf("exact again: %d/%d", r.Passed, r.Total)
	}
	// A mode that is none is refused, and --error-bodies on a CLI says it was not saved.
	base.Stderr = strp("loose")
	if _, err := app.Record(base); err == nil || !strings.Contains(err.Error(), "`exact` or `status-only`") {
		t.Errorf("%v", err)
	}
	base.Stderr, base.ErrorBodies = nil, strp("status-only")
	if out := record(t, base); len(out.Saved) != 1 || !strings.Contains(out.Saved[0], "applies to a server") {
		t.Errorf("%v", out.Saved)
	}
	data, err := os.ReadFile(filepath.Join(app.Dir(repo), app.ConfigFile))
	if err != nil || strings.Contains(string(data), "error_bodies") {
		t.Errorf("%v: a server setting was saved for a CLI:\n%s", err, data)
	}
}
