package apphttp_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// `--error-bodies status-only`: a build that answers an error (status 400 or above) with the
// original's status and some other body passes; the same other body on a 200 still fails, and so
// does an error answer with no body at all. The mode is saved and kept by the next record.
func TestErrorBodiesStatusOnlyAcceptsAnotherErrorBodyOnly(t *testing.T) {
	need(t, "python3")
	repo := fixture(t, filepath.Join("http", "python"))
	text, err := os.ReadFile(filepath.Join(repo, "server.py"))
	if err != nil {
		t.Fatal(err)
	}
	write := func(name, from, to string) {
		t.Helper()
		changed := strings.ReplaceAll(string(text), from, to)
		if changed == string(text) {
			t.Fatalf("%s: nothing to change", name)
		}
		os.WriteFile(filepath.Join(repo, name), []byte(changed), 0o644)
	}
	write("reworded.py", "error: division by zero", "cannot divide by zero")
	write("bodyless.py", `self.send(400, TEXT, "error: division by zero\n")`, `self.send(400, TEXT, "")`)
	write("ok_reworded.py", "remainder", "rest")

	o := options(repo, "python3", "server.py")
	recorded := record(t, o)
	if len(recorded.Saved) != 0 {
		t.Errorf("saved without a flag: %v", recorded.Saved)
	}
	if r := replay(t, repo, "python3 reworded.py"); len(r.Failures) == 0 {
		t.Fatal("exact: the reworded error body must fail")
	}

	mode := "status-only"
	o.ErrorBodies = &mode
	recorded = record(t, o)
	if len(recorded.Saved) != 1 || !strings.Contains(recorded.Saved[0], "its body only has to be there") {
		t.Fatalf("saved: %v", recorded.Saved)
	}
	if r := replay(t, repo, "python3 reworded.py"); len(r.Failures) != 0 {
		t.Errorf("status-only: another error body must pass: %+v", r.Failures)
	}
	if r := replay(t, repo, "python3 bodyless.py"); len(r.Failures) == 0 {
		t.Error("an error answer with no body passed where the original sent one")
	}
	if r := replay(t, repo, "python3 ok_reworded.py"); len(r.Failures) == 0 {
		t.Error("a reworded 200 body passed")
	}
	// Recording again without the flag keeps the mode.
	o.ErrorBodies = nil
	record(t, o)
	if r := replay(t, repo, "python3 reworded.py"); len(r.Failures) != 0 {
		t.Errorf("the saved mode was lost: %+v", r.Failures)
	}
	// --stderr on a server is not saved, and says why.
	o.Stderr = &mode
	if out := record(t, o); len(out.Saved) != 1 || !strings.Contains(out.Saved[0], "applies to a CLI") {
		t.Errorf("%v", out.Saved)
	}
}
