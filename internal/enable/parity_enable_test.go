package enable

import (
	"maps"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
)

// The unit tests of rust-anything's src/enable.rs that read this package's unexported parts. The
// block's own tests (insert, remove, find, line starts) are in block/block_test.go.

// enable.rs: a_failed_write_puts_back_the_files_already_written.
func TestParityAFailedWritePutsBackTheFilesAlreadyWritten(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder this user cannot write to (Unix, not root)")
	}
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.py"), filepath.Join(dir, "locked", "b.py")
	if err := os.Mkdir(filepath.Join(dir, "locked"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(a, []byte("a = 1\n"), 0o644)
	os.WriteFile(b, []byte("b = 1\n"), 0o644)
	if err := os.Chmod(filepath.Join(dir, "locked"), 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(filepath.Join(dir, "locked"), 0o755)
	left, err := writeFiles([]edit{{a, "a = 1\n", "a = 2\n"}, {b, "b = 1\n", "b = 2\n"}})
	aNow, _ := os.ReadFile(a)
	bNow, _ := os.ReadFile(b)
	if string(aNow) != "a = 1\n" {
		t.Errorf("the file already written is not put back: %q", aNow)
	}
	if string(bNow) != "b = 1\n" {
		t.Errorf("the file that failed is not left whole: %q", bNow)
	}
	if len(left) != 0 {
		t.Errorf("left = %v", left)
	}
	if err == nil || !strings.Contains(err.Error(), "b.py") {
		t.Errorf("err = %v", err)
	}
}

// enable.rs: a_file_saved_while_the_switch_ran_is_not_overwritten.
func TestParityAFileSavedWhileTheSwitchRanIsNotOverwritten(t *testing.T) {
	dir := t.TempDir()
	a, b := filepath.Join(dir, "a.py"), filepath.Join(dir, "b.py")
	os.WriteFile(a, []byte("a = 1\n"), 0o644)
	os.WriteFile(b, []byte("b = 1  # saved by the user\n"), 0o644)
	left, err := writeFiles([]edit{{a, "a = 1\n", "a = 2\n"}, {b, "b = 1\n", "b = 2\n"}})
	aNow, _ := os.ReadFile(a)
	bNow, _ := os.ReadFile(b)
	if string(bNow) != "b = 1  # saved by the user\n" {
		t.Errorf("b = %q", bNow)
	}
	if string(aNow) != "a = 1\n" {
		t.Errorf("a = %q", aNow)
	}
	if len(left) != 0 {
		t.Errorf("left = %v", left)
	}
	if err == nil || !strings.Contains(err.Error(), "changed while") {
		t.Errorf("err = %v", err)
	}
}

// enable.rs: only_declarations_can_be_rebound.
func TestParityOnlyDeclarationsCanBeRebound(t *testing.T) {
	js := "export function score(a: string): number { return 1 }\nexport const other = () => 2\nexport async function* gen<T>(x: T) {}\n"
	ts := tsSwitch{}
	if !ts.Declared(js, "score") || ts.Declared(js, "other") || !ts.Declared(js, "gen") {
		t.Errorf("TS: score %v, other %v, gen %v", ts.Declared(js, "score"), ts.Declared(js, "other"), ts.Declared(js, "gen"))
	}
	py := "def dedupe(names):\n    pass\n\nclass A:\n    def inner(self):\n        pass\n"
	p := pythonSwitch{}
	if !p.Declared(py, "dedupe") || p.Declared(py, "inner") {
		t.Errorf("Python: dedupe %v, inner %v", p.Declared(py, "dedupe"), p.Declared(py, "inner"))
	}
}

// enable.rs: module_kind_follows_the_syntax.
func TestParityModuleKindFollowsTheSyntax(t *testing.T) {
	for _, c := range []struct {
		file, text string
		want       bool
	}{
		{"a.ts", "import x from 'y'\n", true},
		{"a.mjs", "", true},
		{"a.js", "const x = require('y')\nmodule.exports = {}\n", false},
		{"a.cjs", "export function f() {}\n", false},
	} {
		if got := isESM(c.file, c.text); got != c.want {
			t.Errorf("isESM(%s, %q) = %v", c.file, c.text, got)
		}
	}
}

// enable.rs: select_matching_handles_partial_and_only_modes.
func TestParitySelectMatchingHandlesPartialAndOnlyModes(t *testing.T) {
	m := &core.Manifest{ModuleName: "util-go", Language: core.LangPython, Kind: core.BridgeCShared}
	for _, n := range []string{"slug", "words", "missing_fn"} {
		m.Exports = append(m.Exports, core.Export{Name: n, File: "util.py", Line: 1})
	}
	d := &harness.Outcome{Total: 446, Passed: 223, Failed: 223, Missing: []string{"missing_fn"}}
	counts := Counts{"slug": {223, 223}, "words": {0, 223}, "missing_fn": {0, 10}}

	// --partial picks only `slug` and says why each other one stays.
	selected, skipped, err := SelectMatching(m, d, counts, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(selected, []string{"slug"}) {
		t.Errorf("selected = %v", selected)
	}
	if want := []string{"words: 0/223 match, kept in the original", "missing_fn: missing from the Go module, kept in the original"}; !slices.Equal(skipped, want) {
		t.Errorf("skipped = %q, want %q", skipped, want)
	}

	// --only takes a matching function while others fail.
	selected, skipped, err = SelectMatching(m, d, counts, []string{"slug"})
	if err != nil || !slices.Equal(selected, []string{"slug"}) || len(skipped) != 2 {
		t.Errorf("--only slug: %v %v %v", selected, skipped, err)
	}

	// --only refuses a requested function that fails (singular for 1, plural for 2+).
	_, _, err = SelectMatching(m, d, counts, []string{"words"})
	if err == nil || !strings.Contains(err.Error(), "requested function does not match all recorded cases") || !strings.Contains(err.Error(), "words: 0/223 match") {
		t.Errorf("--only words: %v", err)
	}
	_, _, err = SelectMatching(m, d, counts, []string{"words", "missing_fn"})
	if err == nil || !strings.Contains(err.Error(), "requested functions do not match all recorded cases") {
		t.Errorf("--only words,missing_fn: %v", err)
	}

	// --only refuses an unknown export (singular for 1, plural for 2+).
	_, _, err = SelectMatching(m, d, counts, []string{"nope"})
	if err == nil || !strings.Contains(err.Error(), "unknown export in util-go: nope") || !strings.Contains(err.Error(), "(exports: slug, words, missing_fn)") {
		t.Errorf("--only nope: %v", err)
	}
	_, _, err = SelectMatching(m, d, counts, []string{"nope", "nada"})
	if err == nil || !strings.Contains(err.Error(), "unknown exports in util-go: nope, nada") {
		t.Errorf("--only nope,nada: %v", err)
	}

	// --partial fails clearly when nothing matches.
	none := Counts{"slug": {1, 2}, "words": {0, 223}}
	_, _, err = SelectMatching(m, d, none, nil)
	if err == nil || !strings.Contains(err.Error(), "no functions in util-go have all recorded cases matching") {
		t.Errorf("nothing matches: %v", err)
	}
}

func TestPerFunctionCountsAScenarioForItsClass(t *testing.T) {
	dir := t.TempDir()
	cases := `{"fn":"f","args":[],"ok":1,"post":true}
{"class":"Counter","ctor":[],"calls":[],"results":[{"ok":true}]}
{"class":"Counter","ctor":[1],"calls":[],"results":[{"ok":true}]}
`
	if err := os.WriteFile(filepath.Join(dir, core.CasesFile), []byte(cases), 0o644); err != nil {
		t.Fatal(err)
	}
	counts, err := PerFunction(dir, &harness.Outcome{Total: 3, Passed: 2, Failed: 1, Mismatches: []harness.Shown{{Fn: "Counter"}}})
	if want := (Counts{"f": {1, 1}, "Counter": {1, 2}}); err != nil || !maps.Equal(counts, want) {
		t.Errorf("counts = %v, %v, want %v", counts, err, want)
	}
}
