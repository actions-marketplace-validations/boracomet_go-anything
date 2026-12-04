package harness_test

import (
	"context"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/doctor"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// The end-to-end tests run the real loop on the fixtures in testdata/fixtures/port: bridge from
// a hand-written core.UnitExports (the language plugins are another area's), record with the
// real python3 or node, write a correct port.go, build it with `go build -buildmode=c-shared`,
// and expect diff to match every case; then plant wrong ports and expect diff to refuse each
// one where it goes wrong.

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
		// macOS ships `java` and `javac` that only ask for a JDK to be installed.
		if tool == "java" || tool == "javac" {
			if err := exec.Command(tool, "-version").Run(); err != nil {
				t.Skipf("%s does not run: %v", tool, err)
			}
		}
	}
	// A Java or Kotlin port's wrapper loads the Go library through the FFM API (JDK 22+).
	var jdk []string
	for _, tool := range tools {
		if tool == "java" || tool == "javac" {
			jdk = append(jdk, tool)
		}
	}
	if why := doctor.JDKTooOld(jdk...); why != "" {
		t.Skip(why)
	}
}

// copyFixture copies testdata/fixtures/port/<name> into a temporary repository.
func copyFixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "port", name)
	dst := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func writePort(t *testing.T, moduleDir, src string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(moduleDir, core.PortFile), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func mustBuild(t *testing.T, moduleDir string) {
	t.Helper()
	if _, err := build.Build(context.Background(), moduleDir); err != nil {
		t.Fatalf("build: %v", err)
	}
}

func diff(t *testing.T, moduleDir string) *harness.Outcome {
	t.Helper()
	d, err := harness.Diff(context.Background(), moduleDir, core.DiffOptions{})
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	return d
}

func describe(d *harness.Outcome) string {
	var b strings.Builder
	for i, m := range d.Mismatches {
		if i == 12 {
			break
		}
		b.WriteString("\n  " + m.Fn + m.Args.String() + ": expected " + m.Expected.String() + ", got " + m.Actual.String() + "\n    " + m.At.Describe())
	}
	return b.String()
}

// expectAllMatch fails unless every case matched (known differences allowed).
func expectAllMatch(t *testing.T, d *harness.Outcome) {
	t.Helper()
	if d.Failed > 0 || d.Passed != d.Total || len(d.Problems) > 0 || len(d.StaleKnown) > 0 {
		t.Fatalf("diff: %d/%d match, %d failed, problems %v, stale %d:%s", d.Passed, d.Total, d.Failed, d.Problems, len(d.StaleKnown), describe(d))
	}
}

// expectRefused fails unless diff refused fn, every refusal of it being at channel with one of
// the kinds (`value|type`), and nothing else failed.
func expectRefused(t *testing.T, d *harness.Outcome, fn, channel, kind string) {
	t.Helper()
	if d.Failed == 0 {
		t.Fatalf("diff passed a wrong port of %s", fn)
	}
	for _, m := range d.Mismatches {
		if m.Fn != fn {
			t.Fatalf("a wrong port of %s also failed %s:%s", fn, m.Fn, describe(d))
		}
		if m.At.Channel != channel || !strings.Contains("|"+kind+"|", "|"+m.At.Kind+"|") {
			t.Fatalf("%s refused at %s (%s), want %s (%s):%s", fn, m.At.Channel, m.At.Kind, channel, kind, describe(d))
		}
	}
	if len(d.Groups) == 0 || len(d.Groups[0].ID) != 8 {
		t.Fatalf("groups: %+v", d.Groups)
	}
}

// plant writes a wrong port, builds it, and expects diff to refuse fn at channel/kind.
func plant(t *testing.T, moduleDir, src, fn, channel, kind string) {
	t.Helper()
	writePort(t, moduleDir, src)
	mustBuild(t, moduleDir)
	expectRefused(t, diff(t, moduleDir), fn, channel, kind)
}

// readFixture reads a file of testdata/fixtures/port.
func readFixture(name string) string {
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "port", name))
	if err != nil {
		panic(err)
	}
	return string(data)
}

// callerView runs a caller script in the repository and compares what it prints with the
// expectation stored next to the fixtures (`<name>.caller.txt`).
func callerView(t *testing.T, repo, name string, args ...string) {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = repo
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	want := readFixture(strings.TrimSuffix(name, "3") + ".caller.txt")
	if string(out) != want {
		t.Fatalf("a caller of the port saw\n%s\nwant\n%s", out, want)
	}
}

// A case the original runs too long on, or ends the process on, is left out with the reason,
// and the cases after it are recorded.
func TestACaseThatHangsOrExitsIsLeftOut(t *testing.T) {
	need(t, "python3")
	t.Setenv(harness.EnvCaseTimeout, "2")
	repo := t.TempDir()
	src := "import os, time\n\n\ndef f(n: int) -> int:\n    if n == 7:\n        time.sleep(30)\n    if n == 42:\n        os._exit(3)\n    return n * 2\n"
	if err := os.WriteFile(filepath.Join(repo, "m.py"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	ux := &core.UnitExports{Files: []string{"m.py"}, Exports: []core.Export{{Name: "f", File: "m.py", Line: 4, Returns: "int", Params: []core.Param{{Name: "n", TSType: "int"}}}}}
	out, err := bridge.Scaffold(bridge.Options{Root: repo, Unit: "m.py"}, ux)
	if err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(repo, "in.jsonl")
	os.WriteFile(inputs, []byte("{\"fn\":\"f\",\"args\":[1]}\n{\"fn\":\"f\",\"args\":[7]}\n{\"fn\":\"f\",\"args\":[2]}\n{\"fn\":\"f\",\"args\":[42]}\n{\"fn\":\"f\",\"args\":[3]}\n"), 0o644)
	// rust-anything's `record_fails_and_keeps_the_old_recording_when_the_original_ends_the_run_early`:
	// without --allow-dropped a recording that lost an input fails, and the previous one stays.
	previous := []byte("{\"fn\":\"f\",\"args\":[5],\"ok\":10,\"post\":true}\n")
	if err := os.WriteFile(filepath.Join(out.ModuleDir, core.CasesFile), previous, 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Inputs: inputs})
	if err == nil || !strings.Contains(err.Error(), "1 of 5 generated inputs are not in the recording") || !strings.Contains(err.Error(), "f (input "+harness.InputHash(recording.Input{Fn: "f", Args: []jsonv.Value{jsonv.IntValue(42)}})+")") || strings.Contains(err.Error(), "[42]") || !strings.Contains(err.Error(), "--allow-dropped N") {
		t.Fatalf("record that dropped an input: %v", err)
	}
	if kept, _ := os.ReadFile(filepath.Join(out.ModuleDir, core.CasesFile)); string(kept) != string(previous) {
		t.Fatalf("a failed record changed cases.jsonl:\n%s", kept)
	}
	t.Setenv(harness.EnvAllowDropped, "1")
	rec, err := harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if rec.Cases != 3 || len(rec.TimedOut) != 1 || len(rec.Dropped) != 1 || rec.TimedOut[0].Args.String() != "[7]" || rec.Dropped[0].Input != harness.InputHash(recording.Input{Fn: "f", Args: []jsonv.Value{jsonv.IntValue(42)}}) {
		t.Fatalf("%+v", rec)
	}
	cases, _ := core.ReadCases(out.ModuleDir)
	var got []string
	for _, c := range cases {
		got = append(got, c.OK.String())
	}
	if strings.Join(got, ",") != "2,4,6" {
		t.Fatalf("recorded %v", got)
	}
	// Nothing is built yet: diff says so instead of failing every case.
	if _, err := harness.Diff(context.Background(), out.ModuleDir, core.DiffOptions{}); err == nil || !strings.Contains(err.Error(), "build") {
		t.Fatalf("diff before build: %v", err)
	}
	// A port that hangs on a case is stopped there, and the case is a mismatch.
	writePort(t, out.ModuleDir, "package port\n\nimport \"time\"\n\nfunc F(n int64) (int64, error) {\n\tif n == 2 {\n\t\ttime.Sleep(time.Minute)\n\t}\n\treturn n * 2, nil\n}\n")
	mustBuild(t, out.ModuleDir)
	d := diff(t, out.ModuleDir)
	if d.Passed != 2 || d.Failed != 1 || d.Mismatches[0].At.Kind != "no response" {
		t.Fatalf("%d passed:%s", d.Passed, describe(d))
	}
	// Replay names a mismatch by its position among the inputs it was given, past the inputs
	// the original itself could not answer.
	var ins []core.Case
	for _, n := range []string{"7", "42", "2", "3"} {
		v, _ := jsonv.Parse([]byte(n))
		ins = append(ins, core.Case{Fn: "f", Args: []jsonv.Value{v}})
	}
	h, _ := core.TheHarness()
	r, err := h.Replay(context.Background(), out.ModuleDir, ins, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if r.Total != 2 || r.Matched != 1 || len(r.Mismatches) != 1 || r.Mismatches[0].Index != 2 || r.Mismatches[0].Kind != "no response" {
		t.Fatalf("%+v", r)
	}
	left, err := os.ReadFile(filepath.Join(out.ModuleDir, recording.LeftOutFile))
	if err != nil || !strings.Contains(string(left), `"timed_out"`) {
		t.Fatalf("%v %s", err, left)
	}
	saved, err := recording.ReadRecordedFrom(out.ModuleDir)
	if err != nil || saved.Generated != 5 || saved.Dropped != 1 || saved.Cases != 3 {
		t.Fatalf("%v %+v", err, saved)
	}
}
