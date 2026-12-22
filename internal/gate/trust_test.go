package gate

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/knownfail"
)

// Parity with rust-anything's guard.rs tests: a small repository with one port module, a commit of
// it on `main`, and a change on top.

const trustModule = "go/unit-go"

type trustRepo struct {
	t   *testing.T
	dir string
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	// `commit` starts `git maintenance` in the background, whose lock file could come or go while a
	// test compares the repository with what it was.
	cmd := gitCommand(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@example.com", "-c", "commit.gpgsign=false",
		"-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

const (
	trustPort  = "package port\n\nfunc F(s string) string { return s }\n"
	trustTests = "package port\n\nimport \"testing\"\n\nfunc TestKeeps(t *testing.T) {\n\tif F(\"\") != \"\" {\n\t\tt.Error(\"differs\")\n\t}\n}\n"
	trustMod   = "module unit_go\n\ngo 1.25\n\nrequire example.com/regex v1.0.0\n\nrequire example.com/deep v0.1.0 // indirect\n\nexclude example.com/bad v0.0.1\n"
	trustSum   = "example.com/regex v1.0.0 h1:aaa=\nexample.com/regex v1.0.0/go.mod h1:bbb=\n"
	trustCases = "{\"fn\":\"f\",\"args\":[\"\"],\"ok\":\"\"}\n{\"fn\":\"f\",\"args\":[\"secret\"],\"ok\":\"secret\"}\n"
)

func trustManifest(edit func(m map[string]any)) string {
	function := func(name string) map[string]any {
		return map[string]any{"name": name, "file": "src/a.ts", "line": 1, "returns": "string", "is_async": false,
			"params": []any{map[string]any{"name": "s", "ts_type": "string", "optional": false, "rest": false}}}
	}
	m := map[string]any{"schema": core.ManifestSchema, "root": "../..", "unit": "src/a.ts", "language": "ts",
		"kind": "cshared", "module_name": "unit-go", "messages": true,
		"exports": []any{function("f"), function("g")}}
	if edit != nil {
		edit(m)
	}
	data, _ := json.Marshal(m)
	return string(data)
}

func trustRecordedFrom(edit func(m map[string]any)) string {
	m := map[string]any{"file_sha256": map[string]any{"src/a.ts": "aa"}, "generated": 5, "dropped": 3,
		"loosened": map[string]any{"float_tolerance": nil, "ignore_key_order": false, "messages": true}}
	if edit != nil {
		edit(m)
	}
	data, _ := json.Marshal(m)
	return string(data)
}

func newTrustRepo(t *testing.T) *trustRepo {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not installed")
	}
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	r := &trustRepo{t: t, dir: dir}
	runGit(t, dir, "init", "-q", "-b", "main")
	r.write("src/a.ts", "export function f(s: string) { return s }\n")
	r.write("go.work", "go 1.25\n\nuse ./go/unit-go\n")
	r.put(core.ManifestFile, trustManifest(nil))
	r.put("go.mod", trustMod)
	r.put("go.sum", trustSum)
	r.put(core.CasesFile, trustCases)
	r.put(core.RecordedFromFile, trustRecordedFrom(nil))
	r.put("port/port.go", trustPort)
	r.put("port/port_test.go", trustTests)
	r.commit()
	return r
}

func (r *trustRepo) write(rel, text string) {
	r.t.Helper()
	writeFile(r.t, filepath.Join(r.dir, filepath.FromSlash(rel)), text)
}
func (r *trustRepo) put(rel, text string) { r.t.Helper(); r.write(trustModule+"/"+rel, text) }
func (r *trustRepo) module() string       { return filepath.Join(r.dir, filepath.FromSlash(trustModule)) }
func (r *trustRepo) commit() {
	r.t.Helper()
	runGit(r.t, r.dir, "add", "-A")
	runGit(r.t, r.dir, "commit", "-q", "-m", "x")
}

func (r *trustRepo) check(base string, accepted ...string) (Check, *Baseline, []string) {
	return trustAt(r.module(), base, accepted...)
}

func trustAt(dir, base string, accepted ...string) (Check, *Baseline, []string) {
	var notes []string
	c, reviewed := trustCheck(dir, false, Options{Base: base, AcceptTrustChanges: accepted}, &notes)
	return c, reviewed, notes
}

func digestIn(t *testing.T, text string) string {
	t.Helper()
	_, after, ok := strings.Cut(text, digestLead)
	if !ok || len(after) < 64 {
		t.Fatalf("no digest in: %s", text)
	}
	return after[:64]
}

// Each row is one change that makes the gate easier to pass, or changes what it compares with, and
// the line that must name it. No other line may appear (assertions may go with their test), no
// recorded value may be printed, and nothing counts as reviewed.
func TestEachWeakenedCheckIsNamed(t *testing.T) {
	one := "{\"fn\":\"f\",\"args\":[\"\"],\"ok\":\"\"}\n"
	manifest := func(edit func(m map[string]any)) [2]string {
		return [2]string{core.ManifestFile, trustManifest(edit)}
	}
	recorded := func(edit func(m map[string]any)) [2]string {
		return [2]string{core.RecordedFromFile, trustRecordedFrom(edit)}
	}
	test := func(old, new string) [2]string {
		return [2]string{"port/port_test.go", strings.Replace(trustTests, old, new, 1)}
	}
	port := func(text string) [2]string { return [2]string{"port/port.go", text + trustPort} }
	mod := func(old, new string) [2]string {
		return [2]string{"go.mod", strings.Replace(trustMod, old, new, 1)}
	}
	rows := []struct {
		file [2]string
		want string
	}{
		{[2]string{core.CasesFile, one}, "1 call of `f` no longer recorded"},
		{[2]string{core.CasesFile, one + "{\"fn\":\"f\",\"args\":[\"secret\"],\"ok\":\"\"}\n"}, "the recorded answer of 1 call of `f` changed"},
		{[2]string{core.KnownDiffsFile, "{\"fn\":\"f\",\"args\":[\"\"],\"actual\":{\"ok\":1},\"reason\":\"r\"}\n"}, "known-diffs.jsonl: 1 new entry for `f`"},
		{[2]string{knownfail.File, "f 0123456789abcdef\n"}, "known-failures.txt: 1 new entry for `f`"},

		{manifest(func(m map[string]any) { m["float_tolerance"] = 0.1 }), "float tolerance is larger, none -> 0.1"},
		{manifest(func(m map[string]any) { m["ignore_key_order"] = true }), "key order is now ignored"},
		{manifest(func(m map[string]any) { m["messages"] = false }), "error messages are no longer compared"},
		{manifest(func(m map[string]any) { m["legacy_recording"] = true }), "now marked `legacy_recording`"},
		{manifest(func(m map[string]any) { m["unit"] = "src/b.ts" }), "the unit changed, src/a.ts -> src/b.ts"},
		{manifest(func(m map[string]any) { m["root"] = "../../src" }), "the root changed, . -> src"},
		{manifest(func(m map[string]any) { m["kind"] = "wasm" }), "the bridge kind changed, cshared -> wasm"},
		{manifest(func(m map[string]any) { m["exports"] = m["exports"].([]any)[:1] }), "function `g` is no longer checked"},
		{manifest(func(m map[string]any) {
			m["exports"].([]any)[0].(map[string]any)["returns"] = "unknown"
		}), "the signature of function `f` changed"},
		{manifest(func(m map[string]any) {
			m["kept"] = []any{map[string]any{"name": "h", "file": "src/a.ts", "line": 1, "reason": "r"}}
		}), "`h` now stays in the original"},

		{recorded(func(m map[string]any) { m["dropped"] = 1 }), "`dropped` is lower, 3 -> 1"},
		{recorded(func(m map[string]any) { delete(m, "dropped") }), "`dropped` is lower, 3 -> none"},
		{recorded(func(m map[string]any) { delete(m, "loosened") }), "`loosened` no longer holds"},
		{recorded(func(m map[string]any) { m["loosened"].(map[string]any)["messages"] = false }), "`loosened` allows more: `messages`"},
		{recorded(func(m map[string]any) { m["loosened"].(map[string]any)["float_tolerance"] = 0.5 }), "`loosened` allows more: `float_tolerance`"},
		{recorded(func(m map[string]any) { delete(m, "file_sha256") }), "no longer names the files of the original"},
		{recorded(func(m map[string]any) { m["file_sha256"] = map[string]any{"src/a.ts": "bb"} }), "the original changed: src/a.ts"},

		{test("func TestKeeps", "func keeps"), "tests: 1 -> 0"},
		{test("\t\tt.Error(\"differs\")\n", "\t\t_ = t\n"), "assertions: 1 -> 0"},
		{test("\tif F", "\tt.Skip()\n\tif F"), "skipped tests: 0 -> 1"},
		{test("package port", "//go:build integration\n\npackage port"), "tests a plain `go test` may leave out: 0 -> 1 (`TestKeeps`)"},
		{test("package port", "//go:build ignore\n\npackage port"), "tests a plain `go test` may leave out: 0 -> 1 (`TestKeeps`)"},
		{test("package port", "//go:build windows && !cgo\n\npackage port"), "tests a plain `go test` may leave out: 0 -> 1 (`TestKeeps`)"},
		{test("package port", "// +build slow\n\npackage port"), "tests a plain `go test` may leave out: 0 -> 1 (`TestKeeps`)"},
		{test("package port\n", "package documentation\n"), "tests a plain `go test` may leave out: 0 -> 1 (`TestKeeps`)"},
		{[2]string{"port/port_test.go", trustTests + "\nfunc (\n"}, "tests a plain `go test` may leave out: 0 -> 1 (`TestKeeps`)"},
		{test("TestKeeps", "Testkeeps"), "tests a plain `go test` may leave out: 0 -> 1 (`Testkeeps`)"},
		{test("func TestKeeps", "func TestMain(m *testing.M) {}\n\nfunc TestKeeps"), "`TestMain` in port/ is new: it decides which tests of that package run"},

		{port("// recorded-literal: from a library\n"), "`// recorded-literal:` marks in the code: 0 -> 1"},
		{port("// INFALLIBLE: never empty\n"), "`// INFALLIBLE:` marks in the code: 0 -> 1"},
		{port("// SPAWNS: lists files\n"), "`// SPAWNS:` marks in the code: 0 -> 1"},
		{port("// SAFETY: checked above\n"), "`// SAFETY:` marks in the code: 0 -> 1"},
		{port("//lint:file-ignore U1000 later\n"), "`//lint:ignore` marks in the code: 0 -> 1"},

		{[2]string{"go.mod", trustMod + "require example.com/new v1.2.3\n"}, "go.mod: [require] example.com/new is new, v1.2.3"},
		{mod("regex v1.0.0", "regex v1.1.0"), "go.mod: [require] example.com/regex changed, v1.0.0 -> v1.1.0"},
		{mod("deep v0.1.0", "deep v0.2.0"), "go.mod: 1 indirect requirement new or changed: example.com/deep"},
		{mod("exclude example.com/bad v0.0.1\n", ""), "go.mod: [exclude] example.com/bad v0.0.1 is gone"},
		{[2]string{"go.mod", trustMod + "replace example.com/regex => ../regex\n"}, "go.mod: [replace] example.com/regex is new, ../regex"},
		{mod("go 1.25", "go 1.24"), "go.mod: [go] changed, 1.25 -> 1.24"},
		{[2]string{"go.mod", trustMod + "toolchain go1.25.1\n"}, "go.mod: [toolchain] is new, go1.25.1"},
		{[2]string{"go.mod", trustMod + "godebug panicnil=1\n"}, "go.mod: [godebug] panicnil is new, 1"},
		{[2]string{"go.mod", trustMod + "ignore ./port\n"}, "go.mod: [ignore] ./port is new"},
		{[2]string{"go.sum", strings.Replace(trustSum, "h1:aaa=", "h1:zzz=", 1)}, "go.sum: the checksum of example.com/regex v1.0.0 changed"},
		{[2]string{"vendor/example.com/regex/regex.go", "package regex\n"}, "vendor/: 1 file new, changed or gone: example.com/regex/regex.go"},
		{[2]string{"../../go.work", "go 1.25\n\nuse ./go/unit-go\n\nreplace example.com/regex => ./x\n"}, "/go.work: [replace] example.com/regex is new, ./x"},
		{[2]string{"staticcheck.conf", "checks = []\n"}, "<module>/staticcheck.conf is new"},
		{[2]string{"../../staticcheck.conf", "checks = []\n"}, "- staticcheck.conf is new"},
		{[2]string{core.PinnedFile, "{\"now_ms\":1,\"seed\":1}"}, "<module>/pinned.json is new"},
		{[2]string{"../obligations-decisions.toml", "[[waive]]\nadr = \"ADR-001\"\nitems = [\"flag:x\"]\n"}, "go/obligations-decisions.toml: [[waive]] flag:x is new or changed"},
		{[2]string{"../obligations-bindings.toml", "[[bind]]\nobligation = \"flag:x\"\ncases = [\"a\"]\nreason = \"r\"\n"}, "go/obligations-bindings.toml: [[bind]] flag:x is new or changed"},
	}
	for _, row := range rows {
		t.Run(row.want, func(t *testing.T) {
			t.Parallel()
			r := newTrustRepo(t)
			if c, _, _ := r.check("main"); c.Status != Pass {
				t.Fatalf("the unchanged module: %s", c.Detail)
			}
			r.put(row.file[0], row.file[1])
			c, reviewed, _ := r.check("main")
			if c.Status != Fail || !strings.Contains(c.Detail, row.want) {
				t.Fatalf("%s is not named:\n%s", row.want, c.Detail)
			}
			for _, line := range strings.Split(c.Detail, "\n") {
				if strings.HasPrefix(line, "- ") && !strings.Contains(line, row.want) &&
					!strings.HasPrefix(line, "- assertions a plain `go test` may leave out") {
					t.Errorf("another line: %s", line)
				}
			}
			if strings.Contains(c.Detail, "secret") {
				t.Errorf("a recorded value is printed:\n%s", c.Detail)
			}
			if reviewed != nil {
				t.Error("nobody reviewed this")
			}
		})
	}
}

// A test file that is moved, not edited: the count of tests stays and `./...` no longer runs it.
func TestATestFileMovedOutOfAPlainGoTestIsNamed(t *testing.T) {
	for _, to := range []string{"port/port_windows_test.go", "port/port_linux_arm64_test.go", "port/_port_test.go", "_old/port_test.go", ".old/port_test.go", "old/port_test.go"} {
		r := newTrustRepo(t)
		if to == "old/port_test.go" {
			r.put("old/go.mod", "module old\n")
		}
		r.put(to, trustTests)
		if err := os.Remove(filepath.Join(r.module(), "port/port_test.go")); err != nil {
			t.Fatal(err)
		}
		c, _, _ := r.check("main")
		if c.Status != Fail || !strings.Contains(c.Detail, "tests a plain `go test` may leave out: 0 -> 1 (`TestKeeps`)") {
			t.Errorf("%s: %s", to, c.Detail)
		}
	}
	// testdata is not read at all, so the test is gone.
	r := newTrustRepo(t)
	r.put("testdata/port_test.go", trustTests)
	if err := os.Remove(filepath.Join(r.module(), "port/port_test.go")); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "tests: 1 -> 0") {
		t.Errorf("testdata: %s", c.Detail)
	}
}

func TestAnHonestChangeIsNotReported(t *testing.T) {
	r := newTrustRepo(t)
	r.put("port/port_test.go", trustTests+"\nfunc TestMore(t *testing.T) {\n\tif F(\"a\") != \"a\" {\n\t\tt.Error(\"a\")\n\t}\n}\n")
	r.put(core.CasesFile, "{\"args\":[\"secret\"],\"fn\":\"f\",\"ok\":\"secret\",\"from\":{\"source\":\"inputs\",\"line\":1}}\n\n{\"fn\":\"f\",\"args\":[\"\"],\"ok\":\"\"}\n{\"fn\":\"g\",\"args\":[\"a\"],\"ok\":\"a\"}\n")
	r.put(core.ManifestFile, trustManifest(func(m map[string]any) {
		f := m["exports"].([]any)[0].(map[string]any)
		f["line"] = 9
		f["params"].([]any)[0].(map[string]any)["typed"] = true
	}))
	r.put("go.mod", strings.Replace(trustMod, "require example.com/regex v1.0.0\n", "", 1))
	r.write("go.work", "go 1.25\n\nuse (\n\t./go/unit-go\n\t./go/other-go\n)\n")
	c, reviewed, notes := r.check("main")
	if c.Status != Pass || !strings.Contains(c.Detail, "only uncommitted changes") {
		t.Fatalf("%s", c.Detail)
	}
	if len(notes) != 0 || reviewed == nil {
		t.Errorf("notes %v, reviewed %v", notes, reviewed)
	}
	r.commit()
	if c, _, _ := r.check("main~1"); c.Status != Pass || strings.Contains(c.Detail, "uncommitted") {
		t.Errorf("committed: %s", c.Detail)
	}
}

func TestTestsThatStillRunAreNotReported(t *testing.T) {
	more := "//go:build windows\n\npackage port\n\nimport \"testing\"\n\nfunc TestOnWindows(t *testing.T) { t.Error(F(\"w\")) }\n"
	for name, file := range map[string][2]string{
		"a new test for one system":  {"port/win_test.go", more},
		"a constraint that holds":    {"port/port_test.go", "//go:build !integration && (go1.18 || windows) && (unix || !unix)\n\n" + trustTests},
		"an old constraint":          {"port/port_test.go", "//go:build !ignore\n// +build !ignore\n\n" + trustTests},
		"a name that says no system": {"port/linux_test.go", strings.ReplaceAll(trustTests, "TestKeeps", "TestAlso")},
		"more dropped cases":         {core.RecordedFromFile, trustRecordedFrom(func(m map[string]any) { m["dropped"] = 4 })},
		"what a recording adds":      {core.RecordedFromFile, trustRecordedFrom(func(m map[string]any) { m["runtime"] = map[string]any{"name": "node"} })},
	} {
		r := newTrustRepo(t)
		r.put(file[0], file[1])
		if c, _, _ := r.check("main"); c.Status != Pass {
			t.Errorf("%s:\n%s", name, c.Detail)
		}
	}
	// A test moved to another package of the module still runs.
	r := newTrustRepo(t)
	r.put("port/inner/port_test.go", trustTests)
	if err := os.Remove(filepath.Join(r.module(), "port/port_test.go")); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := r.check("main"); c.Status != Pass {
		t.Errorf("moved: %s", c.Detail)
	}
}

func TestARenamedTestThatNeverRunsIsNamed(t *testing.T) {
	r := newTrustRepo(t)
	r.put("port/port_test.go", "//go:build never\n\n"+strings.ReplaceAll(trustTests, "TestKeeps", "TestRenamed"))
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "0 -> 1 (`TestRenamed`)") {
		t.Errorf("%s", c.Detail)
	}
}

func TestAnApprovalCoversOneListAndNoOther(t *testing.T) {
	r := newTrustRepo(t)
	keep := func(s string) {
		r.put(core.CasesFile, fmt.Sprintf("{\"fn\":\"f\",\"args\":[%q],\"ok\":%q}\n", s, s))
	}
	keep("")
	first, _, _ := r.check("main")
	digest := digestIn(t, first.Detail)
	accepted, reviewed, notes := r.check("main", digest)
	if accepted.Status != Pass || reviewed == nil {
		t.Fatalf("%+v", accepted)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], digest) || !strings.Contains(notes[0], "no longer recorded") {
		t.Errorf("%v", notes)
	}
	keep("secret") // the line reads the same, the case is another one
	other, _, _ := r.check("main", digest)
	if other.Status != Fail || digestIn(t, other.Detail) == digest {
		t.Errorf("%s", other.Detail)
	}
	if _, err := ParseTrustDigest(digest); err != nil {
		t.Error(err)
	}
	for _, wrong := range []string{"", "1", "true", digest[:12]} {
		if _, err := ParseTrustDigest(wrong); err == nil {
			t.Errorf("%q is accepted as a digest", wrong)
		}
	}
}

func TestAnApprovedTestRemovalDoesNotCoverAnotherOne(t *testing.T) {
	r := newTrustRepo(t)
	fn := func(name string) string {
		return fmt.Sprintf("\nfunc Test%s(t *testing.T) {\n\tif F(%q) != %q {\n\t\tt.Error(%q)\n\t}\n}\n", name, name, name, name)
	}
	r.put("port/port_test.go", trustTests+fn("One")+fn("Two"))
	r.commit()
	r.put("port/port_test.go", trustTests+fn("One"))
	c, _, _ := r.check("main")
	digest := digestIn(t, c.Detail)
	r.put("port/port.go", strings.Replace(trustPort, "return s", "return s + \"\"", 1))
	if c, _, _ := r.check("main", digest); c.Status != Pass {
		t.Errorf("only the port changed: %s", c.Detail)
	}
	r.put("port/port_test.go", trustTests+fn("Two"))
	if c, _, _ := r.check("main", digest); c.Status != Fail || !strings.Contains(c.Detail, "tests: 3 -> 2") {
		t.Errorf("another test: %s", c.Detail)
	}

	r.put("port/port_test.go", trustTests+fn("One")+fn("Two"))
	r.put("port/port.go", "// SPAWNS: lists files\n"+trustPort)
	c, _, _ = r.check("main")
	digest = digestIn(t, c.Detail)
	r.put("port/port.go", "// SPAWNS: removes files\n"+trustPort)
	if c, _, _ := r.check("main", digest); c.Status != Fail {
		t.Errorf("another mark: %s", c.Detail)
	}
}

func TestAComparisonThatCannotRunFails(t *testing.T) {
	r := newTrustRepo(t)
	for base, want := range map[string]string{
		"origin/main": "git fetch origin main",
		"0123456789012345678901234567890123456789": "git fetch origin 0123",
		"topic": "git fetch origin topic, then give --base FETCH_HEAD",
		"--all": "needs a commit, branch or tag",
		" ":     "needs a commit, branch or tag",
	} {
		c, reviewed, _ := r.check(base)
		if c.Status != Fail || !strings.Contains(c.Detail, want) || reviewed != nil {
			t.Errorf("%s: %+v", base, c)
		}
	}
	r.put(core.CasesFile, "version https://git-lfs.github.com/spec/v1\n")
	r.commit()
	if c, _, _ := r.check("main~1"); c.Status != Fail || !strings.Contains(c.Detail, "line 1 is not a recorded case") {
		t.Errorf("%s", c.Detail)
	}
	r.put(core.CasesFile, trustCases)
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "as it was in main") {
		t.Errorf("%s", c.Detail)
	}
	alone := t.TempDir()
	writeFile(t, filepath.Join(alone, core.ManifestFile), trustManifest(nil))
	if c, _, _ := trustAt(alone, "main"); c.Status != Fail || !strings.Contains(c.Detail, "could not compare") {
		t.Errorf("no repository: %s", c.Detail)
	}
}

func TestANewModuleIsListedAndARenamedOneIsCompared(t *testing.T) {
	r := newTrustRepo(t)
	r.write("go/obligations-decisions.toml", "[[waive]]\nadr = \"ADR-001\"\nitems = [\"flag:old\"]\n")
	r.commit()
	other := filepath.Join(r.dir, "go", "other-go")
	for _, f := range []string{core.CasesFile, "port/port.go", "port/port_test.go", "go.mod", core.RecordedFromFile} {
		writeFile(t, filepath.Join(other, f), readFile(t, filepath.Join(r.module(), f)))
	}
	writeFile(t, filepath.Join(other, core.ManifestFile), trustManifest(func(m map[string]any) {
		m["module_name"], m["float_tolerance"] = "other-go", 0.5
	}))
	c, reviewed, notes := trustAt(other, "main")
	if c.Status != Warn || !strings.Contains(c.Detail, "not compared") || reviewed != nil {
		t.Fatalf("%+v", c)
	}
	if len(notes) != 1 || !strings.Contains(notes[0], "float tolerance is larger, none -> 0.5") || strings.Contains(notes[0], "flag:old") {
		t.Fatalf("%v", notes)
	}
	if _, reviewed, _ := trustAt(other, "main", digestIn(t, notes[0])); reviewed == nil {
		t.Error("the list of a new module was read, and it does not count as reviewed")
	}
	if err := os.RemoveAll(r.module()); err != nil {
		t.Fatal(err)
	}
	c, _, _ = trustAt(other, "main")
	if c.Status != Fail || !strings.Contains(c.Detail, "where the module was go/unit-go") || !strings.Contains(c.Detail, "float tolerance is larger") {
		t.Errorf("renamed: %s", c.Detail)
	}
}

func TestABaseTheBranchDoesNotContainIsSaid(t *testing.T) {
	r := newTrustRepo(t)
	runGit(t, r.dir, "checkout", "-q", "-b", "work")
	r.write("note.txt", "x")
	r.commit()
	runGit(t, r.dir, "checkout", "-q", "main")
	r.put(core.CasesFile, trustCases+"{\"fn\":\"f\",\"args\":[\"z\"],\"ok\":\"z\"}\n")
	r.commit()
	runGit(t, r.dir, "checkout", "-q", "work")
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "HEAD does not contain main") {
		t.Errorf("%s", c.Detail)
	}
	if c, _, _ := r.check("main~1"); c.Status != Pass {
		t.Errorf("%s", c.Detail)
	}
}

func TestARecordingWithoutFileDigestsComparesTheUnitItself(t *testing.T) {
	r := newTrustRepo(t)
	if err := os.Remove(filepath.Join(r.module(), core.RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	r.put(core.ManifestFile, trustManifest(func(m map[string]any) { m["legacy_recording"] = true }))
	r.commit()
	r.write("src/a.ts", "export function f(s: string) { return s }\r\n") // only the line ends
	if c, _, _ := r.check("main"); c.Status != Pass {
		t.Fatalf("%s", c.Detail)
	}
	r.write("src/a.ts", "export function f(s: string) { return s + s }\n")
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "the original changed: src/a.ts") {
		t.Errorf("%s", c.Detail)
	}
}

func symlink(t *testing.T, to, at string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(at), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(to, at); err != nil {
		t.Skip("no symbolic links here:", err)
	}
}

func TestALinkedTestFileCountsInTheCommitToo(t *testing.T) {
	r := newTrustRepo(t)
	r.write("shared/case.go", strings.ReplaceAll(trustTests, "TestKeeps", "TestLinked"))
	link := filepath.Join(r.module(), "port", "linked_test.go")
	symlink(t, "../../../shared/case.go", link)
	r.commit()
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "tests: 2 -> 1") {
		t.Errorf("%s", c.Detail)
	}
}

func TestAModuleNewlyMarkedLiftedIsNamed(t *testing.T) {
	r := newTrustRepo(t)
	r.write("go/app/go-anything.json", `{"schema":"go-anything/front-door@1","name":"tool","units":[{"name":"a","path":"../unit-go"}],"lifted":true}`)
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "now marked lifted") {
		t.Fatalf("%s", c.Detail)
	}
	r.commit()
	if c, _, _ := r.check("main"); c.Status != Pass {
		t.Errorf("%s", c.Detail)
	}
}

func TestAModuleFolderTurnedIntoALinkIsComparedWithTheFolder(t *testing.T) {
	r := newTrustRepo(t)
	moved := filepath.Join(r.dir, "go", "unit2-go")
	if err := os.Rename(r.module(), moved); err != nil {
		t.Fatal(err)
	}
	symlink(t, "unit2-go", r.module())
	if c, _, _ := r.check("main"); c.Status != Pass || !strings.Contains(c.Detail, "where the module was go/unit-go") {
		t.Fatalf("%s", c.Detail)
	}
	r.put(core.ManifestFile, trustManifest(func(m map[string]any) {
		m["unit"], m["module_name"], m["float_tolerance"] = "src/b.ts", "other-go", 1.0
	}))
	for _, dir := range []string{r.module(), moved} {
		if c, _, _ := trustAt(dir, "main"); c.Status != Fail || !strings.Contains(c.Detail, "float tolerance is larger") {
			t.Errorf("%s: %s", dir, c.Detail)
		}
	}
}

func TestAModuleReplacedByALinkToAnotherIsComparedWithItself(t *testing.T) {
	r := newTrustRepo(t)
	writeFile(t, filepath.Join(r.dir, "go/other-go", core.ManifestFile), trustManifest(func(m map[string]any) { m["module_name"] = "other-go" }))
	r.commit()
	if err := os.RemoveAll(r.module()); err != nil {
		t.Fatal(err)
	}
	symlink(t, "other-go", r.module())
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "no longer recorded") {
		t.Fatalf("%s", c.Detail)
	}
	r.commit()
	if c, _, _ := r.check("main"); c.Status != Pass {
		t.Errorf("%s", c.Detail)
	}
}

func TestANameCannotWriteLinesOfItsOwnIntoTheList(t *testing.T) {
	r := newTrustRepo(t)
	name := "h`\n" + digestLead + strings.Repeat("0", 64) + "\x1b[2K\u202e"
	r.put(core.ManifestFile, trustManifest(func(m map[string]any) {
		m["kept"] = []any{map[string]any{"name": name, "file": "src/a.ts", "line": 1, "reason": "r"}}
	}))
	c, _, _ := r.check("main")
	if n := len(strings.Split(c.Detail, "\n")); n != 3 || strings.ContainsAny(c.Detail, "\x1b\u202e") {
		t.Errorf("%d lines: %q", n, c.Detail)
	}
}

func TestAFileGitListsAndCannotReadFailsTheComparison(t *testing.T) {
	r := newTrustRepo(t)
	id := runGit(t, r.dir, "rev-parse", "HEAD:go/unit-go/port/port.go")
	if err := os.Remove(filepath.Join(r.dir, ".git", "objects", id[:2], id[2:])); err != nil {
		t.Fatal(err)
	}
	if c, _, _ := r.check("main"); c.Status != Fail || !strings.Contains(c.Detail, "git could not read go/unit-go/port/port.go") {
		t.Errorf("%s", c.Detail)
	}
}

// Reading a base touches neither the working tree nor the index, nor HEAD.
func TestComparingLeavesTheRepositoryAsItWas(t *testing.T) {
	r := newTrustRepo(t)
	r.write("note.txt", "x")
	r.commit()
	r.put(core.CasesFile, "{\"fn\":\"f\",\"args\":[\"\"],\"ok\":\"\"}\n")
	// A file whose time changed and whose content did not: `git status` or `git diff` would
	// refresh its entry in the index.
	r.put("port/port.go", trustPort)
	state := func() string {
		index := readFile(t, filepath.Join(r.dir, ".git", "index"))
		var files strings.Builder
		_ = filepath.WalkDir(r.dir, func(p string, d os.DirEntry, err error) error {
			if err == nil && !d.IsDir() {
				info, _ := d.Info()
				fmt.Fprintf(&files, "%s %d %d\n", p, info.Size(), info.ModTime().UnixNano())
			}
			return nil
		})
		return hashText(index) + files.String()
	}
	before := state()
	if c, _, _ := r.check("main~1"); c.Status != Fail {
		t.Fatalf("%s", c.Detail)
	}
	if after := state(); after != before {
		t.Errorf("the comparison changed the repository:\n%s\n%s", before, after)
	}
}

// The gate itself: a branch that weakens its own checks passes a plain gate on a fresh clone and
// fails against the base, and the list accepted by its digest passes and is in the audit notes.
func TestTheGateFailsAWeakenedBranchAgainstItsBase(t *testing.T) {
	repo, mod := newPort(t)
	repo, _ = filepath.EvalSymlinks(repo)
	runGit(t, repo, "init", "-q", "-b", "main")
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "x")
	tests := filepath.Join(mod, "port", "port_test.go")
	text := readFile(t, tests)
	writeFile(t, tests, strings.TrimSpace(text[:strings.Index(text, "func TestHalf")])+"\n")

	plain := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if !plain.Passed {
		t.Fatalf("the plain gate has nothing to compare with:\n%s", Text(plain))
	}
	if err := os.RemoveAll(filepath.Join(mod, StateDir)); err != nil { // a fresh clone
		t.Fatal(err)
	}
	opts := gateOpts()
	opts.Base = "main"
	guarded := runGate(t, mod, opts, withHarness(&fakeHarness{}))
	wantRefused(t, guarded, TrustName, "tests: 3 -> 2", "assertions: ")
	if _, err := os.Stat(filepath.Join(mod, baselineFile)); err == nil {
		t.Error("a failed gate saved a baseline")
	}
	opts.AcceptTrustChanges = []string{digestIn(t, checkOf(t, guarded, TrustName).Detail)}
	accepted := runGate(t, mod, opts, withHarness(&fakeHarness{}))
	if !accepted.Passed || !strings.Contains(strings.Join(accepted.Notes, "\n"), opts.AcceptTrustChanges[0]) {
		t.Errorf("accepted by its digest:\n%s", Text(accepted))
	}
}

// Known differences the base has too are not new on a fresh clone; without a base every one is.
func TestKnownDifferencesTheBaseHasPassOnAFreshClone(t *testing.T) {
	repo, mod := newPort(t)
	repo, _ = filepath.EvalSymlinks(repo)
	writeFile(t, filepath.Join(mod, core.KnownDiffsFile), "{\"fn\":\"half\",\"args\":[5],\"actual\":3,\"reason\":\"rounding\"}\n")
	runGit(t, repo, "init", "-q", "-b", "main")
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-q", "-m", "x")
	h := &fakeHarness{diff: func(dir string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 9, Matched: 8, Known: 1}, nil
	}}
	plain := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, plain, "accepted diffs", "1 entry was added")
	opts := gateOpts()
	opts.Base = "main"
	if out := runGate(t, mod, opts, withHarness(h)); !out.Passed {
		t.Errorf("against the base:\n%s", Text(out))
	}
	if out := runGate(t, mod, gateOpts(), withHarness(h)); !out.Passed {
		t.Errorf("the baseline that gate saved:\n%s", Text(out))
	}
}
