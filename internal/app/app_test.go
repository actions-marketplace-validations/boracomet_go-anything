package app

import (
	"encoding/binary"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// The tests of rust-anything's app.rs that are about CLIs, ported.

func exact(expected, actual string) bool { return textMatches(expected, actual, nil) }

func plainNorm(t *testing.T, c *Config) *Normalizers {
	t.Helper()
	if c == nil {
		c = NewConfig("app")
	}
	n, err := NewNormalizers(c)
	if err != nil {
		t.Fatal(err)
	}
	return n
}

func TestMatchingFollowsTrycmd(t *testing.T) {
	for _, c := range []struct {
		e, a string
		ok   bool
	}{
		{"a\nb\n", "a\nb\n", true},
		{"now: [..]\n", "now: 1234\n", true},
		{"x [..] y [..] z\n", "x 1 y 2 y 3 z\n", true},
		{"x [..] z\n", "x 1 y\n", false},
		{"head\n...\ntail\n", "head\n1\n2\ntail\n", true},
		{"head\n...\ntail\n", "head\ntail\n", true},
		{"head\ntail\n", "head\nmid\ntail\n", false},
		// The final newline, a `\r` and a blank line are output too.
		{"a\r\nb", "a\nb\n", false},
		{"a\nb\n", "a\nb", false},
		{"a\nb\n", "a\r\nb\n", false},
		{"", "\n", false},
		{"\n", "", false},
		{"a\n\nb\n", "a\n\nb\n", true},
	} {
		if got := exact(c.e, c.a); got != c.ok {
			t.Errorf("textMatches(%q, %q) = %v", c.e, c.a, got)
		}
	}
}

func TestTextTheOriginalPrintedIsNotAWildcard(t *testing.T) {
	n := plainNorm(t, nil)
	original := []byte("Loading\n...\nDone\npattern: src/[..]/x\n")
	wrong := []byte("Loading\nGARBAGE\nMORE GARBAGE\nDone\npattern: src/WHATEVER/x\n")
	if compareWith(n, original, wrong, false, false, true) != "" {
		t.Error("the legacy reading did not read the wildcards")
	}
	detail := compareWith(n, original, wrong, false, false, false)
	if detail == "" {
		t.Fatal("printed text read as a wildcard")
	}
	if compareWith(n, original, original, false, false, false) != "" {
		t.Error("the original does not match itself")
	}
	if at := locateWith(n, original, wrong, false, false, false); at.Line == nil || *at.Line != 2 {
		t.Errorf("%+v", at)
	}
	if !strings.Contains(detail, "- ...") || !strings.Contains(detail, "src/[..]/x") || strings.Contains(detail, "\ue000") {
		t.Error(detail)
	}
	tricky := []byte("[\ue0001\ue000]\n")
	if compareWith(n, tricky, tricky, false, false, false) != "" {
		t.Error("a private-use character mistaken for a code")
	}
	if compareWith(n, []byte("[..]\n"), tricky, false, false, false) == "" {
		t.Error("[..] matched the code it is escaped to")
	}
}

func TestALineWithAnotherNumberOfTokensKeepsWhatItShares(t *testing.T) {
	for _, c := range [][3]string{
		{"result: w w w", "result: w w", "result: w w[..]"},
		{"n=1 total", "n=22 33 total", "n=[..] total"},
		{"one", "two words", "[..]"},
	} {
		if got := mergeLine(c[0], c[1]); got != c[2] {
			t.Errorf("mergeLine(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
	merged := mergeNoise("result: a b c\ndone\n", "result: a b\ndone\n")
	if exact(merged, "COMPLETELY DIFFERENT GARBAGE\ndone\n") || !exact(merged, "result: a b c d\ndone\n") {
		t.Error(merged)
	}
}

func TestNumbersMatchWithinTheTolerance(t *testing.T) {
	e := "step 1\nenergy 0.3\nat [..]\n"
	a := "step 1\nenergy 0.30000000000000004\nat 12:00\n"
	tol := 1e-9
	if textMatches(e, a, nil) || !textMatches(e, a, &tol) || textMatches(e, "step 2\nenergy 0.3\nat 12:00\n", &tol) {
		t.Error("tolerance")
	}
	if strings.Contains(renderDiff(e, a, &tol), "energy") {
		t.Error(renderDiff(e, a, &tol))
	}
}

func TestNoiseIsClassified(t *testing.T) {
	n := plainNorm(t, nil)
	kind := func(a, b string) NoiseKind {
		_, k, _ := settleText(n, []byte(a), []byte(b))
		return k
	}
	for _, c := range []struct {
		a, b string
		want NoiseKind
	}{
		{"a\nb\n", "a\nb\n", ""},
		{"x=1\ny=2\n", "y=2\nx=1\n", NoiseOrder},
		{"at 10:01\n", "at 10:02\n", NoiseValues},
		{"a\nz\n", "a\nb\nc\nz\n", NoiseLines},
	} {
		if got := kind(c.a, c.b); got != c.want {
			t.Errorf("%q vs %q: %q, want %q", c.a, c.b, got, c.want)
		}
	}
	if kept, _, _ := settleText(n, []byte("x=1\ny=2\n"), []byte("y=2\nx=1\n")); string(kept) != "x=1\ny=2\n" {
		t.Error("order noise changed the lines")
	}
}

func TestUnorderedOutputMatchesInAnyOrderButNotOtherLines(t *testing.T) {
	c := NewConfig("app")
	c.Unordered = map[string][]string{"c": {"stdout"}}
	n := plainNorm(t, c)
	if !n.isUnordered("c", "stdout") || n.isUnordered("c", "stderr") {
		t.Fatal("isUnordered")
	}
	e := []byte("x=1\ny=2\n")
	if compareWith(n, e, []byte("y=2\nx=1\n"), false, true, true) != "" ||
		compareWith(n, e, []byte("y=2\nx=2\n"), false, true, true) == "" ||
		compareWith(n, e, []byte("x=1\n"), false, true, true) == "" ||
		compareWith(n, e, []byte("y=2\nx=1\n"), false, false, true) == "" {
		t.Error("unordered")
	}
}

func TestUnorderedLinesPairUpByValueWithinTheToleranceAndAroundAWildcard(t *testing.T) {
	tol := 1e-9
	if !linesMatchInAnyOrder([]string{"10.0", "2.0"}, []string{"2.0", "9.999999999999999"}, &tol) {
		t.Error("tolerance pairing")
	}
	if !linesMatchInAnyOrder([]string{"id [..]", "id 1"}, []string{"id 1", "id 2"}, nil) {
		t.Error("wildcard pairing gives a line up")
	}
	if linesMatchInAnyOrder([]string{"a", "b"}, []string{"a", "c"}, nil) {
		t.Error("other lines matched")
	}
}

func TestTheWildcardDefinitionAgreesWithWhatCompareDoes(t *testing.T) {
	n := plainNorm(t, nil)
	expected := []byte("first\n...\nlast\n")
	actual := []byte("first\nmiddle one\nmiddle two\nlast\n")
	if !hasLineWildcard("first\n...\nlast\n") || compareWith(n, expected, actual, false, false, true) != "" {
		t.Error("a ... line")
	}
	if compareWith(n, expected, actual, true, false, true) == "" || compareWith(n, expected, actual, false, true, true) == "" {
		t.Error("binary and unordered text read the wildcard")
	}
	if hasLineWildcard("a ...\n....\n [..]\n") || hasLineWildcard("a\r\n...\r\n") {
		t.Error("only a line that is exactly ... is one")
	}
	if compareWith(n, []byte("a\r\n...\r\nz\r\n"), []byte("a\r\nb\r\nz\r\n"), false, false, true) == "" {
		t.Error("...\\r read as a wildcard")
	}
}

func TestTimestampsCoverJavaScriptDateStrings(t *testing.T) {
	re := regexp.MustCompile(timestampPattern)
	for in, want := range map[string]string{
		"Generated on Sat Nov 21 2026 01:30:12 GMT+0300 (Türkiye Standard Time) - ok": "Generated on [..] - ok",
		"Mon Jan 05 2026 09:00:00 GMT-0800":                                           "[..]",
		"at 2026-11-16T10:00:00Z":                                                     "at [..]",
		"Saturday 12":                                                                 "Saturday 12",
	} {
		if got := re.ReplaceAllString(in, "[..]"); got != want {
			t.Errorf("%q -> %q, want %q", in, got, want)
		}
	}
}

func TestNoiseBecomesWildcards(t *testing.T) {
	if got := mergeNoise("start\nnow: 2026-11-16 10:00:01\nend\n", "start\nnow: 2026-11-16 10:00:02\nend\n"); got != "start\nnow: 2026-11-16 10:00:[..]\nend\n" {
		t.Error(got)
	}
	if got := mergeNoise("a\nb\nz\n", "a\nc\nd\nz\n"); got != "a\n...\nz\n" {
		t.Error(got)
	}
	for _, c := range [][3]string{
		{"id=ab12 ok", "id=cd34 ok", "id=[..] ok"},
		{"x-id: k2Pq_x9Lm4", "x-id: Zt7w_bR3nV", "x-id: [..]"},
		{"abc_def", "abc_xyz", "abc_[..]"},
		{"k2Pq_x9Lm4", "Zt7w_bR3nV", "[..]"},
	} {
		if got := mergeLine(c[0], c[1]); got != c[2] {
			t.Errorf("mergeLine(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
	if !exact(mergeNoise("x 1\n", "x 2\n"), "x 3\n") {
		t.Error("x [..]")
	}
}

func TestNormalizersByName(t *testing.T) {
	c := NewConfig("app")
	c.Normalize = []string{"timestamps", "uuids", "key-order"}
	c.Normalizers = map[string]string{"req": `req-\d+`}
	n := plainNorm(t, c)
	if got := n.apply("at 2026-11-16T10:00:00.123Z id 123e4567-e89b-12d3-a456-426614174000 req-77"); got != "at [..] id [..] [..]" {
		t.Error(got)
	}
	if got := n.canonical("{\"b\":1,\"a\":{\"d\":2,\"c\":3}}\nplain"); got != "{\"a\":{\"c\":3,\"d\":2},\"b\":1}\nplain" {
		t.Error(got)
	}
	pairs := n.pairFiles([]string{"a.txt", "req-1.log", "req-2.log", "gone.txt"}, []string{"a.txt", "req-8.log", "req-9.log", "new.txt"})
	want := map[string]string{"a.txt": "a.txt", "req-1.log": "req-8.log", "req-2.log": "req-9.log"}
	if len(pairs) != len(want) {
		t.Fatalf("%v", pairs)
	}
	for k, v := range want {
		if pairs[k] != v {
			t.Errorf("%s paired with %s, want %s", k, pairs[k], v)
		}
	}
	c.Normalize = append(c.Normalize, "nope")
	if _, err := NewNormalizers(c); err == nil {
		t.Error("an unknown normalizer was read")
	}
}

func TestRecordRefusesANormalizerThatWouldMatchEverywhere(t *testing.T) {
	refused := func(spec string) string {
		_, _, _, err := customNormalizer(spec)
		if err == nil {
			t.Fatalf("%s accepted", spec)
		}
		return err.Error()
	}
	for _, spec := range []string{"id=", `id=\d*`} {
		if e := refused(spec); !strings.Contains(e, "normalizer `id`") || !strings.Contains(e, "match everywhere") {
			t.Error(e)
		}
	}
	if !strings.Contains(refused("=abc"), "has no name") || !strings.Contains(refused("timestamps=x"), "`timestamps` is a built-in normalizer") {
		t.Error("name checks")
	}
	if name, pattern, ok, err := customNormalizer(`id=\d+`); err != nil || !ok || name != "id" || pattern != `\d+` {
		t.Error("id=\\d+")
	}
	if _, _, ok, err := customNormalizer("uuids"); err != nil || ok {
		t.Error("uuids")
	}
	repo := t.TempDir()
	_, err := Record(RecordOptions{Repo: repo, Run: []string{"no-such-program-go-anything"}, Normalize: []string{"id="}})
	if err == nil || !strings.Contains(err.Error(), "matches the empty string") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "go")); err == nil {
		t.Error("something was written")
	}
}

func TestANormalizerAcrossLines(t *testing.T) {
	for p, want := range map[string]bool{
		`Traceback \(most recent call last\):\n(?:  [^\n]*\n)*`: true,
		`[^x]+`:          true,
		`\s+`:            true,
		timestampPattern: false,
		`id-[0-9]+`:      false,
		`.*`:             false,
	} {
		if got := spansLines(p); got != want {
			t.Errorf("spansLines(%q) = %v", p, got)
		}
	}
	n := plainNorm(t, &Config{Normalizers: map[string]string{"tb": `(?s)begin.*end`}})
	if !n.crossesLines([]byte("begin\nx\nend\n"), []byte("y")) || n.crossesLines([]byte("begin end"), []byte("begin x end")) {
		t.Error("crossesLines")
	}
}

func TestExamplesBecomeCases(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "in.txt"), []byte("hello\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "README.md"), []byte("# tool\n\n```console\n$ tool count in.txt\n3\n$ echo \"a b\" | tool words\n$ git status\n```\n\n```sh\nLANG=C tool upper 'x y'\ntool sort < in.txt\ntool a | grep b\n```\n"), 0o644)
	cases := findExamples(repo, []string{"tool"})
	var args [][]string
	for _, c := range cases {
		args = append(args, c.Args)
	}
	want := [][]string{{"count", "in.txt"}, {"words"}, {"upper", "x y"}, {"sort"}}
	if len(args) != len(want) {
		t.Fatalf("%q", args)
	}
	for i := range want {
		if !slices.Equal(args[i], want[i]) {
			t.Fatalf("%q", args)
		}
	}
	if string(cases[0].Files["in.txt"]) != "hello\n" || string(cases[1].Stdin) != "a b\n" || cases[2].Env["LANG"] != "C" || string(cases[3].Stdin) != "hello\n" {
		t.Errorf("%+v", cases)
	}
}

func TestExamplesContinuedWithABackslashAreJoined(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "README.md"), []byte("```console\n$ tool upper \\\n    --loud \\\n    'x y'\n$ tool path C:\\\\\n$ tool count in.txt\n$ tool upper --mode=lo\\\nud\n$ tool echo a\\ \n$ tool count b.txt\n```\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "demo.sh"), []byte("tool sort \\\n  --reverse\n# tool hidden \\\ntool count c.txt\n"), 0o644)
	var got [][]string
	for _, c := range findExamples(repo, []string{"tool"}) {
		got = append(got, c.Args)
	}
	want := [][]string{{"upper", "--loud", "x y"}, {"path", `C:\`}, {"count", "in.txt"}, {"upper", "--mode=loud"},
		{"echo", "a "}, {"count", "b.txt"}, {"sort", "--reverse"}, {"count", "c.txt"}}
	if len(got) != len(want) {
		t.Fatalf("%q", got)
	}
	for i := range want {
		if !slices.Equal(got[i], want[i]) {
			t.Errorf("%d: %q, want %q", i, got[i], want[i])
		}
	}
}

func TestTrapsKeepTheShapeOfTheCase(t *testing.T) {
	base := newCase([]string{"div", "7", "2"})
	base.Stdin = []byte(`{"a":1}`)
	traps, dropped := trapCases([]*Case{base})
	if dropped != 0 {
		t.Fatal(dropped)
	}
	has := func(pred func(*Case) bool) bool { return slices.ContainsFunc(traps, pred) }
	for _, c := range traps {
		if c.Args[0] != "div" {
			t.Fatal(c.Args)
		}
	}
	if !has(func(c *Case) bool { return slices.Equal(c.Args, []string{"div", "-7", "2"}) }) ||
		!has(func(c *Case) bool { return slices.Equal(c.Args, []string{"div", "7", "0"}) }) ||
		!has(func(c *Case) bool { return string(c.Stdin) == JSONTraps[0] }) {
		t.Error("traps")
	}
	text, dropped := trapCases([]*Case{newCase([]string{"upper", "hi"})})
	if dropped != 0 || !slices.ContainsFunc(text, func(c *Case) bool { return c.Args[1] == "👍🏽 thumbs" }) {
		t.Error("string traps")
	}
}

func TestTrapsSpreadRoundRobinDeduplicateBeforeTruncatingAndCountDropped(t *testing.T) {
	var bases []*Case
	for i := 0; i < 40; i++ {
		bases = append(bases, newCase([]string{"cmd" + twoDigits(i), "7", "hi"}))
	}
	unique, uniqueDropped := trapCases(bases)
	bases = append(bases, bases[0].clone())
	traps, dropped := trapCases(bases)
	if len(unique) != MaxTraps || uniqueDropped == 0 || len(traps) != MaxTraps || dropped != uniqueDropped {
		t.Fatalf("%d %d %d %d", len(unique), uniqueDropped, len(traps), dropped)
	}
	for i := 0; i < 40; i++ {
		count := 0
		for _, c := range unique {
			if c.Args[0] == "cmd"+twoDigits(i) {
				count++
			}
		}
		if count < 7 {
			t.Errorf("cmd%s got %d traps", twoDigits(i), count)
		}
	}
	var dup []*Case
	for i := 1; i <= 40; i++ {
		dup = append(dup, newCase([]string{"dup", itoa(i)}))
	}
	dup = append(dup, newCase([]string{"tail", "hello"}))
	dupTraps, dupDropped := trapCases(dup)
	if dupDropped != 0 || !slices.ContainsFunc(dupTraps, func(c *Case) bool { return c.Args[0] == "tail" }) {
		t.Error("deduplicated before truncating")
	}
	keys := map[string]bool{}
	for _, c := range dupTraps {
		keys[c.key()] = true
	}
	if len(keys) != len(dupTraps) {
		t.Error("a trap twice")
	}
}

func itoa(i int) string { return strconv.Itoa(i) }
func twoDigits(i int) string {
	return string(rune('0'+i/10)) + string(rune('0'+i%10))
}

func TestShellWords(t *testing.T) {
	got, err := ShellSplit(`cargo run -q -- "a b" 'c d' e\ f`)
	if err != nil || !slices.Equal(got, []string{"cargo", "run", "-q", "--", "a b", "c d", "e f"}) {
		t.Errorf("%q %v", got, err)
	}
	if _, err := ShellSplit("a | b"); err == nil {
		t.Error("a pipeline split")
	}
	if _, ok := shellTokens("echo $(date)"); ok {
		t.Error("$(date)")
	}
	if _, ok := shellTokens("echo `date`"); ok {
		t.Error("`date`")
	}
	if got, _ := ShellSplit(`echo \$(date) \` + "`date\\`"); !slices.Equal(got, []string{"echo", "$(date)", "`date`"}) {
		t.Errorf("%q", got)
	}
	if got, _ := ShellSplit(`echo one\\two`); !slices.Equal(got, []string{"echo", `one\two`}) {
		t.Errorf("%q", got)
	}
}

func TestShellQuoteLeavesPlainWordsAndQuotesTheRest(t *testing.T) {
	for in, want := range map[string]string{"plain-word_1.txt": "plain-word_1.txt", "a b": "'a b'", "it's": `'it'\''s'`, "": "''", "x=1:2,3+4@5%": "x=1:2,3+4@5%"} {
		if got := ShellQuote(in); got != want {
			t.Errorf("ShellQuote(%q) = %s, want %s", in, got, want)
		}
	}
}

func TestRemovedPathsAreWrittenWithForwardSlashes(t *testing.T) {
	if got := removedList([]string{filepath.Join("a", "b.txt"), "c"}); got != "a/b.txt\nc\n" {
		t.Error(got)
	}
}

func TestAByteOrderMarkAtTheStartOfAnInputsFileIsSkipped(t *testing.T) {
	path := filepath.Join(t.TempDir(), "in.jsonl")
	os.WriteFile(path, []byte("\uFEFF{\"name\": \"x\", \"args\": [\"a\"]}\n"), 0o644)
	ins, err := readInputs(path)
	if err != nil || len(ins) != 1 || ins[0].name != "x" {
		t.Fatalf("%v %+v", err, ins)
	}
	os.WriteFile(path, []byte(`{"args": [], "nope": 1}`+"\n"), 0o644)
	if _, err := readInputs(path); err == nil || !strings.Contains(err.Error(), ":1:") {
		t.Error(err)
	}
	os.WriteFile(path, []byte(`{"args": [], "files": {"../x": "y"}}`+"\n"), 0o644)
	if _, err := readInputs(path); err == nil || !strings.Contains(err.Error(), "relative path inside the sandbox") {
		t.Error(err)
	}
}

func TestGivenNamesKeepTheirTail(t *testing.T) {
	long := strings.Repeat("abcdefghij", 5)
	if a, b := givenSlug(long+"-one"), givenSlug(long+"-two"); a == b {
		t.Error("names that differ past 24 characters collide")
	}
	if got := slug("Hello, World! ünïcödé"); got != "hello-world-n-c-d" {
		t.Error(got)
	}
	if len(slug(long)) != 24 {
		t.Error(slug(long))
	}
}

func TestTheCaseFolderIsRedactedPlainAndEscaped(t *testing.T) {
	forms := []string{`C:\work\cwd`, `C:\\work\\cwd`}
	if got := string(redactCWD([]byte(`at C:\work\cwd\x and "C:\\work\\cwd\\y"`), forms)); got != `at [CWD]\x and "[CWD]\\y"` {
		t.Error(got)
	}
	if got := cwdForms(`C:\a`); !slices.Contains(got, `C:\\a`) {
		t.Errorf("%q", got)
	}
}

func TestReportsDoNotCarrySandboxPaths(t *testing.T) {
	tmp := strings.TrimRight(os.TempDir(), "/")
	text := stablePaths("at " + tmp + "/go-anything-app-run-123-45/cwd/x\nand go-anything-app-run-9-8\n")
	if strings.Contains(text, tmp) || strings.Contains(text, "-123-45") || !strings.Contains(text, "$TMPDIR/go-anything-app-run/cwd/x") {
		t.Error(text)
	}
}

func TestNamesComeFromTheRunCommandAndManifests(t *testing.T) {
	repo := t.TempDir()
	os.WriteFile(filepath.Join(repo, "package.json"), []byte(`{"name": "pkgname", "bin": {"zz": "x.js", "aa": "y.js"}}`), 0o644)
	os.WriteFile(filepath.Join(repo, "pyproject.toml"), []byte("[project.scripts]\npytool = \"m:main\"\n"), 0o644)
	os.MkdirAll(filepath.Join(repo, "cmd", "gotool"), 0o755)
	os.MkdirAll(filepath.Join(repo, "bin"), 0o755)
	os.WriteFile(filepath.Join(repo, "bin", "shtool.sh"), nil, 0o644)
	got := appNames(repo, []string{"python3", "-u", "src/Tool.py"}, "Given")
	want := []string{"given", "tool", "aa", "zz", "pytool", "gotool", "shtool"}
	if !slices.Equal(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestZeroTimeoutIsRefusedBeforeAnythingRuns(t *testing.T) {
	zero := uint64(0)
	repo := t.TempDir()
	if _, err := Record(RecordOptions{Repo: repo, Run: []string{"missing-command"}, TimeoutSecs: &zero}); err == nil || !strings.Contains(err.Error(), "1 second") {
		t.Error(err)
	}
	if _, err := Replay(ReplayOptions{Repo: repo, TimeoutSecs: &zero}); err == nil || !strings.Contains(err.Error(), "1 second") {
		t.Error(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "go")); err == nil {
		t.Error("something was written")
	}
}

func f32le(xs ...float32) []byte {
	out := make([]byte, 4*len(xs))
	for i, x := range xs {
		binary.LittleEndian.PutUint32(out[4*i:], math.Float32bits(x))
	}
	return out
}

func f64le(xs ...float64) []byte {
	out := make([]byte, 8*len(xs))
	for i, x := range xs {
		binary.LittleEndian.PutUint64(out[8*i:], math.Float64bits(x))
	}
	return out
}

func TestCompareFloats(t *testing.T) {
	if w, err := floatWidth("f32le"); err != nil || w != 4 {
		t.Error(w, err)
	}
	if w, err := floatWidth("f64le"); err != nil || w != 8 {
		t.Error(w, err)
	}
	if _, err := floatWidth("f16"); err == nil {
		t.Error("f16")
	}
	nan := math.NaN()
	if d := compareFloats(f64le(1, nan), f64le(1, nan), 8, nil); d != "" {
		t.Error(d)
	}
	tol := 1e-6
	d := compareFloats(f64le(1, 2, 3), f64le(1, 2.5, 3.0000001), 8, nil)
	if !strings.Contains(d, "2 of 3 values differ") || !strings.Contains(d, "first at index 1") {
		t.Error(d)
	}
	if d := compareFloats(f64le(3), f64le(3.0000001), 8, &tol); d != "" {
		t.Error(d)
	}
	if d := compareFloats(f32le(1.5, 2), f32le(1.5, 2.25), 4, nil); !strings.Contains(d, "2 expected, 2.25 got") {
		t.Error(d)
	}
	if d := compareFloats(f64le(1, 2), f64le(1), 8, nil); !strings.Contains(d, "2 values expected, 8 bytes got") {
		t.Error(d)
	}
}

func TestLocateNamesTheLineColumnAndJSONPath(t *testing.T) {
	n := plainNorm(t, nil)
	at := locateWith(n, []byte("a\nhello world\nz\n"), []byte("a\nhello there\nz\n"), false, false, true)
	if at.Kind != "text" || *at.Line != 2 || *at.Column != 7 || at.Context == nil || !utf8.ValidString(at.Context.Expected) {
		t.Errorf("%+v", at)
	}
	at = locateWith(n, []byte(`{"items":[{"n":1}]}`), []byte(`{"items":[{"n":2}]}`), false, false, true)
	if at.PathText() != "$.items[0].n" {
		t.Errorf("%+v", at)
	}
	at = locateWith(n, []byte("a\n"), []byte("a"), false, false, true)
	if at.Kind != "trailing newline" {
		t.Errorf("%+v", at)
	}
	at = locateWith(n, []byte("a\nb\n"), []byte("a\n"), false, false, true)
	if at.Kind != "lines missing" || *at.Line != 2 {
		t.Errorf("%+v", at)
	}
	at = locateWith(n, []byte("a\n"), []byte("a\nb\n"), false, false, true)
	if at.Kind != "lines added" {
		t.Errorf("%+v", at)
	}
}
