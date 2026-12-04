package app

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The unit tests of rust-anything's src/app.rs that the older ports in app_test.go cover only in
// part, ported one for one.

func pauNorm(t *testing.T, c *Config) *Normalizers {
	t.Helper()
	n, err := NewNormalizers(c)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func pauTolerance(t *testing.T, tol *float64) *Normalizers {
	t.Helper()
	c := NewConfig("app")
	c.FloatTolerance = tol
	return pauNorm(t, c)
}

func pauF64(xs ...float64) []byte {
	out := make([]byte, 8*len(xs))
	for i, x := range xs {
		binary.LittleEndian.PutUint64(out[8*i:], math.Float64bits(x))
	}
	return out
}

func pauF32(xs ...float32) []byte {
	out := make([]byte, 4*len(xs))
	for i, x := range xs {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(x))
	}
	return out
}

func TestParityRecordingLockRepairsMissingIgnoreRulesOnRetry(t *testing.T) {
	repo := t.TempDir()
	ignore := filepath.Join(repo, core.GoDir, ".app-record", ".gitignore")
	rules := "/.gitignore\n/app-record.lock\n/.gitignore.go-anything.[0-9]*.[0-9]*.tmp\n"
	take := func() {
		t.Helper()
		l, err := takeRecordLock(repo)
		if err != nil {
			t.Fatal(err)
		}
		l.release()
	}
	take()
	if got, _ := os.ReadFile(ignore); string(got) != rules {
		t.Fatalf("%q", got)
	}
	for _, c := range [][2]string{
		{"", rules},
		{"/app-record.lock", "/app-record.lock\n/.gitignore\n/.gitignore.go-anything.[0-9]*.[0-9]*.tmp\n"},
		{
			"# mine\r\n/.gitignore.go-anything.[0-9]*.[0-9]*.tmp\r\n/app-record.lock\r\n/.gitignore",
			"# mine\r\n/.gitignore.go-anything.[0-9]*.[0-9]*.tmp\r\n/app-record.lock\r\n/.gitignore",
		},
	} {
		if err := os.WriteFile(ignore, []byte(c[0]), 0o644); err != nil {
			t.Fatal(err)
		}
		take()
		if got, _ := os.ReadFile(ignore); string(got) != c[1] {
			t.Errorf("%q became %q, want %q", c[0], got, c[1])
		}
	}
}

func TestParityRecordingLockLeavesASymlinkedIgnoreFileAlone(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, core.GoDir, ".app-record")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(repo, "custom")
	os.WriteFile(target, []byte("custom\n"), 0o644)
	if err := os.Symlink(target, filepath.Join(dir, ".gitignore")); err != nil {
		t.Skip("no symbolic links here:", err)
	}
	if l, err := takeRecordLock(repo); err == nil {
		l.release()
		t.Error("a symlinked ignore file was accepted")
	}
	if got, _ := os.ReadFile(target); string(got) != "custom\n" {
		t.Errorf("%q", got)
	}
}

func TestParityASnapshotThatCannotBePutInPlaceKeepsTheLastOne(t *testing.T) {
	dir := t.TempDir()
	dest := filepath.Join(dir, "files")
	os.MkdirAll(dest, 0o755)
	os.WriteFile(filepath.Join(dest, "seed.json"), []byte("{}"), 0o644)
	s := &pendingSnapshot{dir: filepath.Join(dir, "files.pending"), dest: dest}
	if err := s.commit(); err == nil {
		t.Error("a missing snapshot was committed")
	}
	if got, err := os.ReadFile(filepath.Join(dest, "seed.json")); err != nil || string(got) != "{}" {
		t.Errorf("%q %v", got, err)
	}
}

func TestParityShellQuoteLeavesPlainWordsAndQuotesTheRest(t *testing.T) {
	for _, plain := range []string{"go", "./target/release/app", "a=b", "--flag", "user@host:1,2+3%", "--node-arg=--import=tsx"} {
		if got := ShellQuote(plain); got != plain {
			t.Errorf("%q -> %q", plain, got)
		}
	}
	for in, want := range map[string]string{
		"":           "''",
		"my app/bin": "'my app/bin'",
		"it's":       `'it'\''s'`,
		"$HOME":      "'$HOME'",
		"*.go":       "'*.go'",
		"a;b":        "'a;b'",
		"$(x)":       "'$(x)'",
	} {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestParityTheCaseFolderIsRedactedWhereAProgramEscapesItsBackslashes(t *testing.T) {
	work := `C:\Users\me\AppData\Local\Temp\go-anything-app-run-4242-7\cwd`
	doubled := strings.ReplaceAll(work, `\`, `\\`)
	// cwdForms on a folder that does not exist here: the path as given, and doubled.
	forms := cwdForms(work)
	if !slices.Equal(forms, []string{work, doubled}) {
		t.Fatalf("%q", forms)
	}
	stderr := "Error: ENOENT: no such file or directory, open '" + work + "\\notes.txt'\n  path: '" + doubled + "\\\\notes.txt'\n"
	if got := string(redactCWD([]byte(stderr), forms)); got != "Error: ENOENT: no such file or directory, open '[CWD]\\notes.txt'\n  path: '[CWD]\\\\notes.txt'\n" {
		t.Error(got)
	}
	if got := string(redactCWD([]byte(`{"cwd":"`+doubled+`"}`), forms)); got != `{"cwd":"[CWD]"}` {
		t.Error(got)
	}
	other := `C:\Users\me\AppData\Local\Temp\other`
	if got := string(redactCWD([]byte(other), forms)); got != other {
		t.Error(got)
	}
	posix := "/tmp/go-anything-app-run-4242-7/cwd"
	pforms := cwdForms(posix)
	if !slices.Equal(pforms, []string{posix}) {
		t.Fatalf("%q", pforms)
	}
	if got := string(redactCWD([]byte("open '"+posix+"/notes.txt'"), pforms)); got != "open '[CWD]/notes.txt'" {
		t.Error(got)
	}
}

func TestParityACaseFolderWithABackslashIsRedactedPlainAndDoubled(t *testing.T) {
	root := t.TempDir()
	work := filepath.Join(root, `case\cwd`)
	if err := os.MkdirAll(work, 0o755); err != nil {
		t.Fatal(err)
	}
	forms := cwdForms(work)
	shown, err := filepath.EvalSymlinks(work)
	if err != nil {
		t.Fatal(err)
	}
	doubled := strings.ReplaceAll(shown, `\`, `\\`)
	got := string(redactCWD([]byte(shown+"\n{\"cwd\":\""+doubled+"\"}\n"), forms))
	if got != "[CWD]\n{\"cwd\":\"[CWD]\"}\n" {
		t.Error(got)
	}
}

func TestParityGivenNamesKeepTheirTail(t *testing.T) {
	a := givenSlug("tests/format/typescript/conformance/types/never/never.ts")
	b := givenSlug("tests/format/typescript/conformance/types/tuple/tuple.ts")
	if a == b {
		t.Error("collide")
	}
	if a != "tests-format-typescript-conformance-types-never-never-ts" {
		t.Error(a)
	}
	if len(slug(a)) != 23 {
		t.Error(slug(a))
	}
}

// The quoting half of `a_path_in_a_hint_survives_being_pasted` is internal/cli's
// TestMiscCLIWordQuotesForEachShell; this is the other half: the hint, pasted, splits the way
// `app record` splits a command line, for the shell form and the Windows one.
func TestParityAPathInAHintSurvivesBeingPasted(t *testing.T) {
	for _, word := range []string{ShellQuote("/home/me/my project/go/x"), `"/home/me/my project/go/x"`} {
		hint := "go-anything record " + word
		got, err := ShellSplit(hint)
		if err != nil || !slices.Equal(got, []string{"go-anything", "record", "/home/me/my project/go/x"}) {
			t.Errorf("%s: %q %v", hint, got, err)
		}
	}
}

func TestParityReportsDoNotCarrySandboxPaths(t *testing.T) {
	line := "-cwd " + filepath.Join(os.TempDir(), "go-anything-app-run-4242-7", "cwd") + "\n"
	stable := stablePaths(line)
	if strings.Contains(stable, "4242") || !strings.Contains(stable, "$TMPDIR") {
		t.Error(stable)
	}
	if other := stablePaths(strings.ReplaceAll(line, "4242-7", "99-0")); other != stable {
		t.Errorf("%q != %q", other, stable)
	}
}

func TestParityUnorderedLinesPairUpByValueWithinTheTolerance(t *testing.T) {
	tol := 1e-9
	n := pauTolerance(t, &tol)
	expected := []byte("n 2.0\nn 10.0\n")
	actual := []byte("n 2.0\nn 9.999999999999999\n")
	if d := Compare(n, expected, actual, false, false); d != "" {
		t.Error(d)
	}
	if d := Compare(n, expected, actual, false, true); d != "" {
		t.Error(d)
	}
	if Compare(n, expected, []byte("n 2.0\nn 11.0\n"), false, true) == "" {
		t.Error("a changed line matched")
	}
	if d := Compare(n, expected, []byte("n 9.999999999999999\nn 2.0\n"), false, true); d != "" {
		t.Error(d)
	}
}

func TestParityUnorderedLinesPairUpAroundAWildcard(t *testing.T) {
	tol := 1e-9
	n := pauTolerance(t, &tol)
	expected := []byte("n 10.0\nn [..]\n")
	for _, a := range []string{"n 10.0\nn 2.0\n", "n 2.0\nn 10.0\n", "n 2.0\nn 9.999999999999999\n"} {
		if d := Compare(n, expected, []byte(a), false, true); d != "" {
			t.Errorf("%q: %s", a, d)
		}
	}
	if Compare(n, expected, []byte("n 2.0\nn 3.0\n"), false, true) == "" {
		t.Error("nothing takes the 10.0, yet it matched")
	}
}

func TestParityUnorderedLinesKeepAPlainPermutationMatching(t *testing.T) {
	tol := 1e-9
	n := pauTolerance(t, &tol)
	if d := Compare(n, []byte("n 2\nn 2.0\n"), []byte("n 2.0\nn 2\n"), false, true); d != "" {
		t.Error(d)
	}
	if Compare(n, []byte("n 2\nn 2\n"), []byte("n 2.0\nn 2.0\n"), false, true) == "" {
		t.Error("a value written two ways matched")
	}
}

func TestParityUnorderedLinesWithoutAToleranceStillCompareAsText(t *testing.T) {
	n := pauTolerance(t, nil)
	expected := []byte("b\na\n")
	if d := Compare(n, expected, []byte("a\nb\n"), false, true); d != "" {
		t.Error(d)
	}
	if Compare(n, expected, []byte("a\nc\n"), false, true) == "" || Compare(n, expected, []byte("a\n"), false, true) == "" {
		t.Error("other lines matched")
	}
	if Compare(n, []byte("n 10.0\nn 2.0\n"), []byte("n 2.0\nn 9.999999999999999\n"), false, true) == "" {
		t.Error("a number matched by value without a tolerance")
	}
}

func TestParityAMatchThatHoldsALineBreakIsTrackedPerOutput(t *testing.T) {
	config := func(normalizers map[string]string) *Config {
		c := NewConfig("app")
		c.Normalizers = normalizers
		c.Normalize = []string{"timestamps"}
		return c
	}
	n := pauNorm(t, config(map[string]string{"id": "id=[^ ]+"}))
	if got, across := n.applyTracked("id=abc done\n"); got != "[..] done\n" || across {
		t.Errorf("%q %v", got, across)
	}
	if got, across := n.applyTracked("id=abc\nnext x\n"); got != "[..] x\n" || !across {
		t.Errorf("%q %v", got, across)
	}
	if n.crossesLines([]byte("id=a b\n"), []byte("id=c d\n")) || !n.crossesLines([]byte("id=a b\n"), []byte("id=c\nd e\n")) {
		t.Error("crossesLines")
	}
	if n.crossesLines([]byte{0xff, '\n'}, []byte("2024-01-02T03:04:05Z\n")) {
		t.Error("binary bytes crossed lines")
	}
	if pauNorm(t, config(nil)).crossesLines([]byte("at 2024-01-02T03:04:05Z\n"), []byte("x\n")) {
		t.Error("a built-in normalizer crossed lines")
	}
}

func TestParityAWrittenFileThatIsBinaryInOneRunIsNotTrackedAcrossLines(t *testing.T) {
	c := NewConfig("app")
	c.Normalizers = map[string]string{"id": "id=[^ ]+"}
	n := pauNorm(t, c)
	run := func(file []byte) *runResult {
		return &runResult{status: runStatus{kind: exited}, files: map[string][]byte{"out.txt": file}}
	}
	kase := newCase(nil)
	text, other, bin := run([]byte("id=abc\nnext x\n")), run([]byte("id=def\nnext x\n")), run([]byte{0xff, '\n'})
	if got := settle(n, kase, text, other).across; !slices.Equal(got, []string{"file out.txt"}) {
		t.Errorf("%q", got)
	}
	if got := settle(n, kase, text, bin).across; len(got) != 0 {
		t.Errorf("%q", got)
	}
	if got := settle(n, kase, bin, text).across; len(got) != 0 {
		t.Errorf("%q", got)
	}
}

func TestParityAPartialRecordingKeepsTheListOfTheCasesItKept(t *testing.T) {
	spanning := map[string]string{"id": "id=[^ ]+"}
	list := func(names ...string) map[string][]string {
		m := map[string][]string{}
		for _, n := range names {
			m[n] = []string{"stdout"}
		}
		return m
	}
	previous := func(across map[string][]string) *Config {
		c := NewConfig("app")
		c.Normalizers = spanning
		c.Recorded = []string{"old", "gone"}
		c.AcrossLines = across
		return c
	}
	outcome := &RecordOutcome{Cases: 1, Recorded: []string{"new"}}
	found := func() map[string][]string { return map[string][]string{"new": {"stderr"}} }
	keep := func(before *Config, recorded ...string) map[string][]string {
		now := previous(nil)
		now.Recorded = recorded
		keepAcrossLines(now, before, outcome, found())
		return now.AcrossLines
	}
	want := list("old")
	want["new"] = []string{"stderr"}
	if got := keep(previous(list("old")), "new", "old"); !reflect.DeepEqual(got, want) {
		t.Errorf("%v, want %v", got, want)
	}
	if got := keep(previous(nil), "new", "old"); got != nil {
		t.Errorf("%v, want none", got)
	}
	if got := keep(previous(nil), "new"); !reflect.DeepEqual(got, found()) {
		t.Errorf("%v", got)
	}
	outcome.Recorded = nil
	plain := NewConfig("app")
	keepAcrossLines(plain, nil, outcome, found())
	if plain.AcrossLines != nil {
		t.Errorf("%v", plain.AcrossLines)
	}
}

func TestParityNamesComeFromTheRunCommandAndManifestsJava(t *testing.T) {
	repo := t.TempDir()
	os.MkdirAll(filepath.Join(repo, "out"), 0o755)
	os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name":"x","bin":{"mytool":"b.js"}}`), 0o644)
	if got := appNames(repo, []string{"java", "-cp", "out", "Tcli"}, ""); !slices.Equal(got, []string{"tcli", "mytool"}) {
		t.Errorf("%q", got)
	}
}

func TestParityRecordAndReplayRejectZeroTimeoutAndLeaveCasesUntouched(t *testing.T) {
	repo := t.TempDir()
	dir := filepath.Join(repo, filepath.FromSlash(CasesDir))
	os.MkdirAll(dir, 0o755)
	sentinel := `{"schema":"` + Schema + `","name":"app","run":["echo","ok"],"timeout_secs":30,"recorded":["no-args"]}`
	cfgPath, casePath := filepath.Join(dir, ConfigFile), filepath.Join(dir, "no-args.toml")
	os.WriteFile(cfgPath, []byte(sentinel), 0o644)
	os.WriteFile(casePath, []byte("stdout = \"ok\\n\"\n"), 0o644)
	zero := uint64(0)
	refused := func(err error) bool {
		return err != nil && strings.Contains(err.Error(), "--timeout") && strings.Contains(err.Error(), "1 second")
	}
	if _, err := Record(RecordOptions{Repo: repo, Run: []string{"definitely-not-run"}, TimeoutSecs: &zero}); !refused(err) {
		t.Errorf("record: %v", err)
	}
	if _, err := Replay(ReplayOptions{Repo: repo, TimeoutSecs: &zero}); !refused(err) {
		t.Errorf("replay: %v", err)
	}
	if got, _ := os.ReadFile(cfgPath); string(got) != sentinel {
		t.Errorf("config changed: %s", got)
	}
	if got, _ := os.ReadFile(casePath); string(got) != "stdout = \"ok\\n\"\n" {
		t.Errorf("case changed: %s", got)
	}
	os.WriteFile(cfgPath, []byte(strings.Replace(sentinel, `"timeout_secs":30`, `"timeout_secs":0`, 1)), 0o644)
	if _, err := Replay(ReplayOptions{Repo: repo}); !refused(err) {
		t.Errorf("saved zero: %v", err)
	}
}

func TestParityFloatWidthKnowsF32leAndF64le(t *testing.T) {
	if w, err := floatWidth("f32le"); err != nil || w != 4 {
		t.Error(w, err)
	}
	if w, err := floatWidth("f64le"); err != nil || w != 8 {
		t.Error(w, err)
	}
	_, err := floatWidth("f16le")
	if err == nil || !strings.Contains(err.Error(), "`f16le`") || !strings.Contains(err.Error(), "f32le") || !strings.Contains(err.Error(), "f64le") {
		t.Error(err)
	}
}

func TestParityCompareFloatsMatchesEqualValuesAndNaN(t *testing.T) {
	same := pauF64(1, -2.5, 1e300)
	if d := compareFloats(same, same, 8, nil); d != "" {
		t.Error(d)
	}
	nan := pauF64(math.NaN(), 3)
	if d := compareFloats(nan, nan, 8, nil); d != "" {
		t.Error(d)
	}
}

func TestParityCompareFloatsNamesTheFirstDifferenceUnlessTheToleranceCoversIt(t *testing.T) {
	expected, actual := pauF64(1, 2, 3), pauF64(1, 2.5, 3)
	line := compareFloats(expected, actual, 8, nil)
	for _, want := range []string{"first at index 1: 2 expected, 2.5 got", "max abs diff 5e-1", "max rel diff 2e-1"} {
		if !strings.Contains(line, want) {
			t.Errorf("%q lacks %q", line, want)
		}
	}
	if !strings.HasPrefix(line, "1 of 3 values differ") {
		t.Error(line)
	}
	wide, narrow := 0.3, 0.1
	if d := compareFloats(expected, actual, 8, &wide); d != "" {
		t.Error(d)
	}
	if compareFloats(expected, actual, 8, &narrow) == "" {
		t.Error("0.1 covered a 0.5 difference")
	}
}

func TestParityCompareFloatsReadsF32le(t *testing.T) {
	expected := pauF32(1.5, -0.25)
	if d := compareFloats(expected, expected, 4, nil); d != "" {
		t.Error(d)
	}
	line := compareFloats(expected, pauF32(1.5, 0.25), 4, nil)
	if !strings.HasPrefix(line, "1 of 2 values differ") || !strings.Contains(line, "first at index 1: -0.25 expected, 0.25 got") {
		t.Error(line)
	}
}

func TestParityCompareFloatsReportsALengthMismatch(t *testing.T) {
	two := pauF64(1, 2)
	if got := compareFloats(two, two[:8], 8, nil); got != "2 values expected, 8 bytes got (8 bytes per value)\n" {
		t.Errorf("%q", got)
	}
	if compareFloats(two[:12], two[:12], 8, nil) == "" {
		t.Error("a partial value matched itself")
	}
}

// src/tolerance.rs: output_lines_within_tolerance (gate.md 5.x): `app replay`'s line comparison
// with --float-tolerance matches numbers within the tolerance and nothing else of the line.
func TestParityOutputLinesWithinTolerance(t *testing.T) {
	const tol = 1e-9
	for _, c := range []struct {
		expected, actual string
		want             bool
	}{
		{"x=0.3 y=-1.5e-3", "x=0.30000000000000004 y=-1.5000000000001e-3", true},
		{"energy 3", "energy 3.0000000000000004", true},
		{"energy 3", "energy 3.0", false},
		{"count 10", "count 11", false},
		{"v1.2", "v1.3", false},
		{"x=0.3", "y=0.3", false},
		{"a 0.5", "a 0.5 0.5", false},
		{"step-2 at 0.1", "step-2 at 0.10000000000000002", true},
	} {
		if got := lineClose(c.expected, c.actual, tol); got != c.want {
			t.Errorf("lineClose(%q, %q) = %v, want %v", c.expected, c.actual, got, c.want)
		}
	}
}
