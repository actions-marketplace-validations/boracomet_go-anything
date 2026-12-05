package app_test

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/doctor"
)

// End-to-end tests with real programs: rust-anything's tests/app.rs, app_fresh.rs,
// app_stale.rs and float_files.rs, the parts about CLIs, ported.

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs real programs")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	// macOS ships `javac` and `java` that only ask for a JDK to be installed; kotlinc runs on java.
	var jdk []string
	for _, tool := range tools {
		switch tool {
		case "javac", "java":
			jdk = append(jdk, tool)
		case "kotlinc":
			jdk = append(jdk, "java")
		}
	}
	if len(jdk) > 0 {
		if why := doctor.JDKTooOld(jdk...); why != "" {
			t.Skip(why)
		}
	}
}

func copyDir(t *testing.T, from, to string) {
	t.Helper()
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o755)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// fixture copies testdata/fixtures/app/<name> into a temporary repository.
func fixture(t *testing.T, name string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	copyDir(t, filepath.Join("..", "..", "testdata", "fixtures", "app", name), repo)
	return repo
}

// oneOff is a repository holding the given files.
func oneOff(t *testing.T, files map[string]string) string {
	t.Helper()
	repo := filepath.Join(t.TempDir(), "repo")
	for path, text := range files {
		full := filepath.Join(repo, path)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func read(t *testing.T, repo, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(app.Dir(repo), name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func record(t *testing.T, opts app.RecordOptions) *app.RecordOutcome {
	t.Helper()
	out, err := app.Record(opts)
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	return out
}

func replay(t *testing.T, repo, build string) *app.ReplayOutcome {
	t.Helper()
	out, err := app.Replay(app.ReplayOptions{Repo: repo, Build: build})
	if err != nil {
		t.Fatalf("replay: %v", err)
	}
	return out
}

func report(t *testing.T, out *app.ReplayOutcome) string {
	t.Helper()
	data, err := os.ReadFile(out.Report)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func addBug(t *testing.T, repo, source, copyTo string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, source))
	if err != nil || !strings.Contains(string(data), "division by zero") {
		t.Fatalf("%s: %v", source, err)
	}
	os.WriteFile(filepath.Join(repo, copyTo), []byte(strings.ReplaceAll(string(data), "division by zero", "divide by zero")), 0o755)
}

// recordThenReplay is rust-anything's `record_then_replay` for one language's tcli.
func recordThenReplay(t *testing.T, repo string, run []string, buggy string) {
	out := record(t, app.RecordOptions{Repo: repo, Run: run, Traps: true})
	if out.Examples != 7 || out.Traps <= 30 || len(out.Unstable) > 0 || len(out.TimedOut) > 0 || !slices.Equal(out.Noisy, []string{"example-006-now"}) {
		t.Fatalf("%+v", out)
	}
	if got := strings.TrimRight(read(t, repo, "example-006-now.stdout"), "\n"); got != "now: [..]" {
		t.Error(got)
	}
	div := read(t, repo, "example-003-div.toml")
	if !strings.Contains(div, `args = ["div", "7", "2"]`) || !strings.Contains(div, "status.code = 0") {
		t.Error(div)
	}
	if got := read(t, repo, "example-003-div.stdout"); got != "7 / 2 = 3 remainder 1\n" {
		t.Error(got)
	}
	if got := read(t, repo, "example-004-words.stdin"); got != "one two three\n" {
		t.Error(got)
	}
	if got := read(t, repo, "example-004-words.stdout"); got != "3\n" {
		t.Error(got)
	}
	if _, err := os.Stat(filepath.Join(app.Dir(repo), "example-005-copy.in", "input.txt")); err != nil {
		t.Error(err)
	}
	if !strings.HasPrefix(read(t, repo, "example-005-copy.out/out.txt"), "GR") {
		t.Error("the copy did not write its output file")
	}
	if !strings.Contains(read(t, repo, "example-007-nope.toml"), "status.code = 1") || !strings.HasPrefix(read(t, repo, "example-007-nope.stderr"), "usage: tcli") {
		t.Error("nope")
	}

	original := replay(t, repo, "")
	if original.Total != out.Cases || original.Passed != original.Total || original.Fallback != nil {
		t.Fatalf("%d/%d:\n%s", original.Passed, original.Total, report(t, original))
	}
	bug := replay(t, repo, buggy)
	if len(bug.Failures) == 0 || bug.Passed+len(bug.Failures) != bug.Total {
		t.Fatalf("%+v", bug)
	}
	for _, f := range bug.Failures {
		if f.Args[0] != "div" {
			t.Errorf("%+v", f)
		}
		for _, p := range f.Problems {
			if p.Field != "stderr" {
				t.Errorf("%+v", p)
			}
		}
	}
	text := report(t, bug)
	if !strings.Contains(text, "- error: division by zero") || !strings.Contains(text, "+ error: divide by zero") {
		t.Error(text)
	}
	one, err := app.Replay(app.ReplayOptions{Repo: repo, Build: buggy, Case: bug.Failures[0].Case})
	if err != nil || one.Total != 1 || len(one.Failures) != 1 {
		t.Fatalf("%v %+v", err, one)
	}
	if _, err := app.Replay(app.ReplayOptions{Repo: repo, Case: "no-such-case"}); err == nil || !strings.Contains(err.Error(), "no case named") {
		t.Error(err)
	}
}

func TestPythonCLIRecordsAndReplays(t *testing.T) {
	need(t, "python3")
	repo := fixture(t, "python")
	addBug(t, repo, "tcli.py", "tcli_bug.py")
	recordThenReplay(t, repo, []string{"python3", "tcli.py"}, "python3 tcli_bug.py")
}

func TestTSCLIRecordsAndReplays(t *testing.T) {
	need(t, "node")
	repo := fixture(t, "ts")
	addBug(t, repo, "tcli.js", "tcli_bug.js")
	recordThenReplay(t, repo, []string{"node", "tcli.js"}, "node tcli_bug.js")
}

// A copy of the original that differs in one thing at a time is refused, naming what differs.
func TestReplayNamesEachDifferenceOfACopy(t *testing.T) {
	need(t, "python3")
	original := "import os, sys\nprint('hello', sys.argv[1:])\nopen('out.txt', 'w').write('written\\n')\nos.remove('gone.txt')\nsys.exit(3)\n"
	repo := oneOff(t, map[string]string{
		"cli.py":         original,
		"stdout.py":      strings.Replace(original, "'hello'", "'hullo'", 1),
		"exit.py":        strings.Replace(original, "sys.exit(3)", "sys.exit(4)", 1),
		"file.py":        strings.Replace(original, "'written\\n'", "'wrote\\n'", 1),
		"keep.py":        strings.Replace(original, "os.remove('gone.txt')\n", "", 1),
		"inputs.jsonl":   `{"name": "one", "args": ["a"], "files": {"gone.txt": "bye\n"}}` + "\n",
		"same/README.md": "",
	})
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "inputs.jsonl")})
	if got := read(t, repo, "one.removed"); got != "gone.txt\n" {
		t.Fatal(got)
	}
	if got := replay(t, repo, "python3 cli.py"); got.Passed != 1 {
		t.Fatalf("%+v", got)
	}
	for build, want := range map[string]string{
		"python3 stdout.py": "stdout",
		"python3 exit.py":   "status",
		"python3 file.py":   "file out.txt",
		"python3 keep.py":   "removed files",
	} {
		out := replay(t, repo, build)
		if out.Passed != 0 || len(out.Failures) != 1 {
			t.Errorf("%s passed", build)
			continue
		}
		var fields []string
		for _, p := range out.Failures[0].Problems {
			fields = append(fields, p.Field)
		}
		if !slices.Equal(fields, []string{want}) {
			t.Errorf("%s: refused at %q, want %q", build, fields, want)
		}
	}
	out := replay(t, repo, "python3 exit.py")
	if at := out.Failures[0].Problems[0].At; at == nil || at.Kind != "3→4" {
		t.Errorf("%+v", at)
	}
}

// An output with a timestamp: without the normalizer the two runs' difference becomes [..];
// with it the line is the same in both runs, and either way the original replays.
func TestATimestampWithAndWithoutTheNormalizer(t *testing.T) {
	need(t, "python3")
	files := map[string]string{
		"stamp.py":     "import datetime, time\ntime.sleep(1.1)\nprint('built at', datetime.datetime.now().isoformat())\nprint('done')\n",
		"inputs.jsonl": `{"name": "stamp", "args": []}` + "\n",
	}
	repo := oneOff(t, files)
	// Without the normalizer the recording keeps what both runs printed, the minute included, so a
	// replay in the next minute differs. Record and replay take a few seconds: start well inside a
	// minute.
	if s := time.Now().Second(); s > 45 {
		time.Sleep(time.Duration(61-s) * time.Second)
	}
	out := record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "stamp.py"}, Inputs: filepath.Join(repo, "inputs.jsonl")})
	if !slices.Equal(out.Noisy, []string{"stamp"}) {
		t.Errorf("without the normalizer the runs differ: %+v", out.Noise)
	}
	if got := read(t, repo, "stamp.stdout"); !strings.HasPrefix(got, "built at 20") || !strings.Contains(got, "[..]") || !strings.HasSuffix(got, "\ndone\n") {
		t.Error(got)
	}
	if r := replay(t, repo, ""); r.Passed != 1 {
		t.Errorf("%s", report(t, r))
	}

	repo = oneOff(t, files)
	out = record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "stamp.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Normalize: []string{"timestamps"}})
	if len(out.Noisy) != 0 {
		t.Errorf("with the normalizer the runs agree: %+v", out.Noise)
	}
	if got := read(t, repo, "stamp.stdout"); got != "built at [..]\ndone\n" {
		t.Error(got)
	}
	if !strings.Contains(read(t, repo, app.ConfigFile), `"timestamps"`) {
		t.Error("the normalizer is not saved")
	}
	if r := replay(t, repo, ""); r.Passed != 1 {
		t.Errorf("%s", report(t, r))
	}
}

// app_fresh.rs: every case starts from a snapshot of a project folder.
func TestCLICasesStartFromTheFreshSnapshot(t *testing.T) {
	need(t, "sh")
	repo := fixture(t, "sh")
	os.WriteFile(filepath.Join(repo, "buggy.sh"), []byte(strings.Replace(readFile(t, repo, "tool.sh"), "rm -rf stale\n", "", 1)), 0o755)
	opts := app.RecordOptions{Repo: repo, Run: []string{"sh", "tool.sh"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "tool", Fresh: []string{"fixtures/project/"}}
	out := record(t, opts)
	if out.Cases != 2 || len(out.Unstable) > 0 {
		t.Fatalf("%+v", out)
	}
	if read(t, repo, "files/config.txt") != "name = demo\n" || read(t, repo, "build.stdout") != "name = demo\n" || read(t, repo, "build.out/out.txt") != "built\n" {
		t.Error("snapshot or outputs")
	}
	if _, err := os.Stat(filepath.Join(app.Dir(repo), "build.out", "keep.txt")); err == nil {
		t.Error("a file rewritten with the same bytes is not a written file")
	}
	if read(t, repo, "build.removed") != "stale/old.txt\n" {
		t.Error(read(t, repo, "build.removed"))
	}
	config := read(t, repo, app.ConfigFile)
	if !strings.Contains(config, `"fixtures/project/"`) || strings.Contains(config, `"http"`) {
		t.Error(config)
	}
	noConfig := read(t, repo, "no-config.toml")
	if !strings.Contains(noConfig, `remove = ["config.txt"]`) || !strings.Contains(noConfig, "status.code = 3") || read(t, repo, "no-config.in/extra.txt") != "x\n" {
		t.Error(noConfig)
	}
	if good := replay(t, repo, "sh tool.sh"); good.Passed != 2 || good.Total != 2 {
		t.Fatalf("%s", report(t, good))
	}
	bad := replay(t, repo, "sh buggy.sh")
	if bad.Passed != 1 || bad.Total != 2 {
		t.Fatalf("%+v", bad)
	}
	if text := report(t, bad); !strings.Contains(text, "removed files") || !strings.Contains(text, "stale/old.txt") {
		t.Error(text)
	}

	// A case that needs the snapshot does not pass without it.
	noFresh := replayCopyWithoutFresh(t, repo)
	if noFresh.Passed == 2 {
		t.Error("the cases pass without their project folder")
	}

	// A failed record keeps the last snapshot.
	os.WriteFile(filepath.Join(repo, "fixtures/project/config.txt"), []byte("name = changed\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "wild.sh"), []byte("cat config.txt\necho \"[..] $$\"\n"), 0o755)
	_, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"sh", "wild.sh"}, Name: "tool", Fresh: []string{"fixtures/project/"}})
	if err == nil || !strings.Contains(err.Error(), "prints `[..]`") {
		t.Fatal(err)
	}
	if read(t, repo, "files/config.txt") != "name = demo\n" {
		t.Error("the failed record replaced the snapshot")
	}
	if _, err := os.Stat(filepath.Join(app.Dir(repo), "files.pending")); err == nil {
		t.Error("the failed record left its snapshot behind")
	}
	os.WriteFile(filepath.Join(repo, "fixtures/project/config.txt"), []byte("name = demo\n"), 0o644)
	if good := replay(t, repo, "sh tool.sh"); good.Passed != 2 {
		t.Errorf("%s", report(t, good))
	}

	// Replay needs the snapshot.
	os.RemoveAll(filepath.Join(app.Dir(repo), "files"))
	if _, err := app.Replay(app.ReplayOptions{Repo: repo, Build: "sh tool.sh"}); err == nil || !strings.Contains(err.Error(), "record again") {
		t.Error(err)
	}
}

func readFile(t *testing.T, repo, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(repo, name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// replayCopyWithoutFresh replays a copy of the recording with the fresh list and its snapshot
// removed, so the cases run in an empty folder.
func replayCopyWithoutFresh(t *testing.T, repo string) *app.ReplayOutcome {
	t.Helper()
	other := filepath.Join(t.TempDir(), "repo")
	copyDir(t, repo, other)
	c, err := app.LoadConfig(other)
	if err != nil {
		t.Fatal(err)
	}
	c.Fresh = nil
	if err := c.Save(other); err != nil {
		t.Fatal(err)
	}
	return replay(t, other, "sh tool.sh")
}

// tests/app.rs `replay_fails_on_every_planted_difference`.
func TestReplayFailsOnEveryPlantedDifference(t *testing.T) {
	need(t, "python3")
	body := func(stdout, stderr, extra string) string {
		q := func(s string) string {
			return "'" + strings.NewReplacer(`\`, `\\`, "'", `\'`, "\n", `\n`, "\r", `\r`).Replace(s) + "'"
		}
		return "import sys\nsys.stdout.buffer.write(" + q(stdout) + ".encode())\nsys.stderr.buffer.write(" + q(stderr) + ".encode())\n" + extra + "\n"
	}
	text := "Loading\n...\nDone\npattern: src/[..]/x\n"
	repo := oneOff(t, map[string]string{
		"orig.py":       body(text, "\n", ""),
		"same.py":       body(text, "\n", ""),
		"no_newline.py": body(strings.TrimRight(text, "\n"), "\n", ""),
		"crlf.py":       body(strings.ReplaceAll(text, "\n", "\r\n"), "\n", ""),
		"no_blank.py":   body(text, "", ""),
		"garbage.py":    body("Loading\nGARBAGE\nMORE GARBAGE\nDone\npattern: src/WHATEVER/x\n", "\n", ""),
		"extra_file.py": body(text, "\n", "open('evil.txt', 'w').write('x')"),
	})
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "orig.py"}})
	passes := func(build string) {
		t.Helper()
		if out := replay(t, repo, build); out.Passed != 1 || out.Total != 1 {
			t.Errorf("%s: %d/%d\n%s", build, out.Passed, out.Total, report(t, out))
		}
	}
	fails := func(build string) *app.ReplayOutcome {
		t.Helper()
		out := replay(t, repo, build)
		if out.Passed != 0 || out.Total != 1 {
			t.Errorf("%s should fail: %d/%d", build, out.Passed, out.Total)
		}
		return out
	}
	labels := func(out *app.ReplayOutcome) string {
		var b strings.Builder
		for _, f := range out.Failures {
			for _, p := range f.Problems {
				b.WriteString(p.At.Channel + " (" + p.At.Kind + ") ")
			}
		}
		return b.String()
	}
	passes("python3 same.py")
	fails("python3 no_newline.py")
	fails("python3 crlf.py")
	fails("python3 no_blank.py")
	fails("python3 garbage.py")
	if extra := fails("python3 extra_file.py"); !strings.Contains(report(t, extra), "evil.txt") {
		t.Error("the extra file is not named")
	}

	dir := app.Dir(repo)
	toml := filepath.Join(dir, "no-args.toml")
	saved := readFile(t, dir, "no-args.toml")
	os.WriteFile(toml, []byte(strings.Replace(saved, "status.code = 0", `status = "skipped"`, 1)), 0o644)
	if skipped := fails("python3 garbage.py"); !strings.Contains(labels(skipped), "recording (skipped)") {
		t.Error(labels(skipped))
	}
	fails("python3 same.py")
	os.WriteFile(toml, []byte(saved), 0o644)
	passes("python3 same.py")
	stdout := readFile(t, dir, "no-args.stdout")
	os.WriteFile(filepath.Join(dir, "no-args.stdout"), []byte(strings.Replace(stdout, "Done", "Gone", 1)), 0o644)
	if edited := fails("python3 same.py"); !strings.Contains(labels(edited), "recording (edited)") {
		t.Error(labels(edited))
	}
	os.Remove(filepath.Join(dir, "no-args.stdout"))
	if missing := replay(t, repo, "python3 same.py"); !strings.Contains(labels(missing), "recording (edited)") {
		t.Error(labels(missing))
	}
	os.WriteFile(filepath.Join(dir, "no-args.stdout"), []byte(stdout), 0o644)
	passes("python3 same.py")

	// A recording from before the case list is read as it always was, with a note.
	os.Remove(filepath.Join(dir, app.MetaFile))
	legacy := replay(t, repo, "python3 garbage.py")
	if legacy.Passed != 1 || len(legacy.Notes) == 0 || !strings.Contains(legacy.Notes[0], "legacy recording") {
		t.Errorf("%+v", legacy)
	}
	fails("python3 no_newline.py")
}

func TestRecordRefusesToWriteASecretFromTheEnvironment(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{"cli.py": "import os\nprint(os.environ.get('API_TOKEN', 'unset'))\n"})
	t.Setenv("API_TOKEN", "sk-live-0123456789abcdef")
	_, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}})
	if err == nil || !strings.Contains(err.Error(), "$API_TOKEN") || strings.Contains(err.Error(), "sk-live") {
		t.Fatal(err)
	}
	if entries, _ := os.ReadDir(app.Dir(repo)); len(entries) > 0 {
		t.Error("something was written")
	}
	os.Unsetenv("API_TOKEN")
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}}); err != nil {
		t.Error(err)
	}
}

func TestRecordWithoutExamplesNamesTheNoArgumentsRunAndATimeoutWritesNoCase(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{"cli.py": "import sys\nprint('args:', sys.argv[1:])\n"})
	out := record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Traps: true})
	if out.Cases != 1 || out.NoArgs != 1 {
		t.Fatalf("%+v", out)
	}
	if _, err := os.Stat(filepath.Join(app.Dir(repo), "no-args.toml")); err != nil {
		t.Error(err)
	}

	slow := oneOff(t, map[string]string{"cli.py": "import time\ntime.sleep(30)\n"})
	one := uint64(1)
	_, err := app.Record(app.RecordOptions{Repo: slow, Run: []string{"python3", "cli.py"}, TimeoutSecs: &one})
	if err == nil || !strings.Contains(err.Error(), "recorded 0 cases") || !strings.Contains(err.Error(), "no-args") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app.Dir(slow), "no-args.toml")); err == nil {
		t.Error("a case that did not answer was written")
	}
}

func TestReplayCountsACaseWithTwoDifferencesOnce(t *testing.T) {
	need(t, "python3", "false")
	repo := oneOff(t, map[string]string{"cli.py": "import sys\nprint('args:', sys.argv[1:])\n"})
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}})
	out := replay(t, repo, "false")
	if out.Passed != 0 || len(out.Groups) != 2 || len(out.Failures) != 1 {
		t.Fatalf("%+v", out)
	}
	for _, g := range out.Groups {
		if g.Cases != 1 {
			t.Errorf("%+v", g)
		}
	}
}

func TestAWrittenFileNamedByANormalizedValueReplays(t *testing.T) {
	need(t, "node")
	write := func(text string) string {
		return "require('fs').writeFileSync(`run-${process.hrtime.bigint()}.log`, '" + text + "\\n')\n"
	}
	repo := oneOff(t, map[string]string{
		"save.cjs":     write("saved"),
		"other.cjs":    write("other"),
		"nothing.cjs":  "\n",
		"inputs.jsonl": `{"name": "save", "args": []}` + "\n",
	})
	out := record(t, app.RecordOptions{Repo: repo, Run: []string{"node", "save.cjs"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Normalize: []string{`run=run-\d+`}})
	if len(out.Unstable) > 0 {
		t.Fatalf("%+v", out)
	}
	if same := replay(t, repo, ""); same.Passed != 1 {
		t.Errorf("%s", report(t, same))
	}
	other := replay(t, repo, "node other.cjs")
	if other.Passed != 0 || !strings.HasPrefix(other.Failures[0].Problems[0].Field, "file run-") {
		t.Errorf("%+v", other.Failures)
	}
	nothing := replay(t, repo, "node nothing.cjs")
	if nothing.Passed != 0 || nothing.Failures[0].Problems[0].At.Kind != "not written" {
		t.Errorf("%+v", nothing.Failures)
	}
}

func TestRecordNamesInputLinesThatRepeatAnEarlierCase(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"echo.py":      "import sys\nprint(' '.join(sys.argv[1:]))\n",
		"inputs.jsonl": "{\"name\": \"first\", \"args\": [\"a\"]}\n{\"name\": \"other\", \"args\": [\"b\"]}\n{\"name\": \"again\", \"args\": [\"a\"]}\n",
	})
	out := record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "echo.py"}, Inputs: filepath.Join(repo, "inputs.jsonl")})
	if out.Inputs != 2 || !slices.Equal(out.DuplicateInputs, []string{"again (first)"}) {
		t.Errorf("%+v", out)
	}
}

func TestRecordWarnsWhenEveryCaseFailsTheSameWay(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"broken.py":    "import no_such_module_go_anything_test\nprint('never')\n",
		"picky.py":     "import sys\nsys.exit('bad input: ' + sys.argv[1]) if sys.argv[1] != 'ok' else print('fine')\n",
		"inputs.jsonl": "{\"name\": \"one\", \"args\": [\"a\"]}\n{\"name\": \"two\", \"args\": [\"b\"]}\n{\"name\": \"three\", \"args\": [\"ok\"]}\n",
	})
	inputs := filepath.Join(repo, "inputs.jsonl")
	broken := record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "broken.py"}, Inputs: inputs})
	picky := record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "picky.py"}, Inputs: inputs})
	if broken.SameFailure != "ModuleNotFoundError: No module named 'no_such_module_go_anything_test'" || picky.SameFailure != "" {
		t.Errorf("%q %q", broken.SameFailure, picky.SameFailure)
	}
}

// float_files.rs.
func TestFloatFilesMatchWithinTheToleranceAndReportRealDifferences(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"wave.py": `import math, struct, sys
n, out = int(sys.argv[1]), sys.argv[2]
shift = float(__import__("os").environ.get("SHIFT", "0"))
xs = [math.exp(-(4.0 * i / (n - 1))) * (1 + shift) for i in range(n)]
open(out, "wb").write(struct.pack(f"<{n}f", *xs))
print("wrote", n)
`,
		"inputs.jsonl": `{"name": "wave", "args": ["1000", "out.f32"]}` + "\n",
	})
	tol := 1e-4
	record(t, app.RecordOptions{Repo: repo, Run: []string{"python3", "wave.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"),
		Tolerance: &tol, AllowLarge: true, FloatFiles: []string{"out.f32=f32le"}})
	t.Setenv("SHIFT", "1e-7")
	if rounded := replay(t, repo, "python3 wave.py"); rounded.Passed != 1 {
		t.Errorf("%s", report(t, rounded))
	}
	t.Setenv("SHIFT", "1e-2")
	broken := replay(t, repo, "python3 wave.py")
	if broken.Passed != 0 || !strings.Contains(report(t, broken), "values differ beyond the tolerance") {
		t.Errorf("%s", report(t, broken))
	}
}

// app_stale.rs: re-recording replaces the case set.
func TestACLICaseDroppedFromTheInputsIsRemovedOnRerecord(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"cli.py":   "import sys\nopen('out.txt', 'w').write(' '.join(sys.argv[1:]))\nprint(sys.argv[1:])\n",
		"in.jsonl": "{\"name\":\"one\",\"args\":[\"a\"]}\n{\"name\":\"two\",\"args\":[\"b\"]}\n",
	})
	opts := app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "in.jsonl")}
	if first := record(t, opts); first.Cases != 2 {
		t.Fatal(first)
	}
	dir := app.Dir(repo)
	for _, ext := range []string{"toml", "stdout", "stderr"} {
		os.WriteFile(filepath.Join(dir, "mine."+ext), []byte(readFile(t, dir, "one."+ext)), 0o644)
	}
	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"args\":[\"a\"]}\n"), 0o644)
	second := record(t, opts)
	if second.Cases != 1 || !slices.Equal(second.Stale, []string{"two"}) || !slices.Equal(second.Kept, []string{"mine"}) {
		t.Fatalf("%+v", second)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), "two.") {
			t.Errorf("two's file %s is left", e.Name())
		}
	}
	if again := replay(t, repo, ""); again.Passed != 2 || again.Total != 2 {
		t.Errorf("%+v", again.Failures)
	}
}

func TestAHandWrittenCaseNamedLikeAnInputThatTimesOutIsKept(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"cli.py":   "import sys, time\nif sys.argv[1:] == ['slow']:\n    time.sleep(30)\nprint(sys.argv[1:])\n",
		"in.jsonl": "{\"name\":\"one\",\"args\":[\"a\"]}\n",
	})
	opts := app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "in.jsonl")}
	record(t, opts)
	dir := app.Dir(repo)
	for _, ext := range []string{"toml", "stdout", "stderr"} {
		os.WriteFile(filepath.Join(dir, "slow."+ext), []byte(readFile(t, dir, "one."+ext)), 0o644)
	}
	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"args\":[\"a\"]}\n{\"name\":\"slow\",\"args\":[\"slow\"]}\n"), 0o644)
	two := uint64(2)
	opts.TimeoutSecs = &two
	_, err := app.Record(opts)
	if err == nil || !strings.Contains(err.Error(), "did not answer") || !strings.Contains(err.Error(), "slow") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "slow.toml")); err != nil {
		t.Error("the hand-written case was removed")
	}
}

func TestFilesAKeptCaseReadsStayWhenTheCaseThatWroteThemGoes(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{
		"cli.py":   "import os\nprint(open('x.txt').read() if os.path.exists('x.txt') else 'none')\n",
		"in.jsonl": "{\"name\":\"one\",\"args\":[]}\n{\"name\":\"two\",\"args\":[],\"files\":{\"x.txt\":\"from two\"}}\n",
	})
	opts := app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "in.jsonl")}
	record(t, opts)
	dir := app.Dir(repo)
	two := readFile(t, dir, "two.toml")
	if !strings.Contains(two, "two.in") {
		t.Fatal(two)
	}
	os.WriteFile(filepath.Join(dir, "mine.toml"), []byte(two), 0o644)
	for _, ext := range []string{"stdout", "stderr"} {
		os.WriteFile(filepath.Join(dir, "mine."+ext), []byte(readFile(t, dir, "two."+ext)), 0o644)
	}
	os.WriteFile(filepath.Join(repo, "in.jsonl"), []byte("{\"name\":\"one\",\"args\":[]}\n"), 0o644)
	second := record(t, opts)
	if !slices.Equal(second.Stale, []string{"two"}) {
		t.Fatalf("%+v", second)
	}
	if _, err := os.Stat(filepath.Join(dir, "two.toml")); err == nil {
		t.Error("two.toml is left")
	}
	if _, err := os.Stat(filepath.Join(dir, "two.in")); err != nil {
		t.Error("the files mine reads were removed")
	}
	if again := replay(t, repo, ""); again.Passed != 2 {
		t.Errorf("%+v", again.Failures)
	}
}

func TestARecordedCaseWhoseInputTimesOutNowFailsTheRecordingAndStays(t *testing.T) {
	need(t, "python3")
	repo := oneOff(t, map[string]string{"in.jsonl": "{\"name\":\"one\",\"args\":[\"a\"]}\n{\"name\":\"slow\",\"args\":[\"slow\"]}\n"})
	flag := filepath.Join(repo, "slow.flag")
	os.WriteFile(filepath.Join(repo, "cli.py"), []byte("import os, sys, time\nif sys.argv[1:] == ['slow'] and os.path.exists("+pyQuote(flag)+"):\n    time.sleep(30)\nprint(sys.argv[1:])\n"), 0o644)
	opts := app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "in.jsonl")}
	if first := record(t, opts); first.Cases != 2 {
		t.Fatal(first)
	}
	os.WriteFile(flag, nil, 0o644)
	two := uint64(2)
	opts.TimeoutSecs = &two
	_, err := app.Record(opts)
	if err == nil || !strings.Contains(err.Error(), "1 of 2 cases did not answer") || !strings.Contains(err.Error(), "slow") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(app.Dir(repo), "slow.stdout")); err != nil {
		t.Error("slow's files were removed")
	}
	os.Remove(flag)
	if again := replay(t, repo, ""); again.Total != 2 {
		t.Errorf("%+v", again.Failures)
	}
}

func pyQuote(s string) string {
	return "'" + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), "'", `\'`) + "'"
}

func TestAServerRecordingSaysServersAreNotBuiltYet(t *testing.T) {
	repo := t.TempDir()
	yes := true
	_, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "server.py"}, HTTP: &yes})
	if err == nil || !strings.Contains(err.Error(), "servers are not built yet") {
		t.Fatal(err)
	}
	port := 8080
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "server.py"}, Port: &port, ServerOnly: true}); err == nil || !strings.Contains(err.Error(), "servers are not built yet") {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app-cases", app.ConfigFile)); err == nil {
		t.Error("a configuration was saved")
	}
}
