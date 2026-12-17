package newapp

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Upstream 5.3.0 `spec check`: a question written `* [ ]` or `+ [ ]` is open (#1764); one case is
// spoken of in the singular (#1722, #1498); all approved cases removed reads `none yet` (#1490);
// an approved case edited since its approval that still passes counts as passing (#1671).
func TestGapSpecCheckSingularWordsOpenQuestionsAndNoneYet(t *testing.T) {
	need(t)
	dir := filepath.Join(t.TempDir(), "greet")
	if _, err := New(dir, ""); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "main.go"), greeter)
	approve(t, dir)
	for _, bullet := range []string{"*", "+"} {
		specMD := filepath.Join(dir, Spec)
		write(t, specMD, "# greet\n\n## Open questions\n\n"+bullet+" [ ] Quote names?\n")
		if o := check(t, dir); o.Done || !slices.Equal(o.OpenQuestions, []string{"Quote names?"}) {
			t.Errorf("%s: %s", bullet, Text(o))
		}
	}
	write(t, filepath.Join(dir, Spec), "# greet\n")

	// An approved case edited since: still passing counts, and the next step is singular.
	write(t, filepath.Join(dir, Cases, "hello.stdout"), "Hello, world!\n\n")
	edited := check(t, dir)
	if s, _ := standing(t, edited, "hello"); s != StandingChanged {
		t.Fatalf("%s", Text(edited))
	}
	if edited.Next == nil || !strings.HasPrefix(*edited.Next, "the approved case `hello` changed since the user approved it") {
		t.Errorf("%v", edited.Next)
	}
	write(t, filepath.Join(dir, Cases, "hello.stdout"), "Hello, world!\n")

	// Every approved case removed.
	os.Remove(filepath.Join(dir, Cases, "hello.toml"))
	os.Remove(filepath.Join(dir, Cases, "hello.stdout"))
	gone := check(t, dir)
	if !strings.Contains(Text(gone), "approved cases: none yet") || gone.Next == nil ||
		!strings.HasPrefix(*gone.Next, "the approved case `hello` was removed: put it back, or write new cases") {
		t.Errorf("%s", Text(gone))
	}
}

// Upstream 5.3.0 #1875: `spec check` names SPEC.md when it cannot be read, invalid UTF-8 included.
func TestGapSpecCheckNamesAnUnreadableSpec(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "greet")
	if _, err := New(dir, ""); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, Spec), "caf\xc3")
	_, err := Check(dir, "")
	if err == nil || !strings.Contains(err.Error(), Spec) {
		t.Errorf("%v", err)
	}
}
