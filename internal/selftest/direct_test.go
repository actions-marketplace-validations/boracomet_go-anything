package selftest

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// directHarness is a core.Harness for a pure-Go port with nothing in between: it builds the
// module, runs the port's functions in a small driver program, and compares what they answer
// with the recording (Diff) or with the built-in original's model (Replay). It plays the
// harness of the bridge-and-harness area in the tests of selftest, so every planted bug meets
// something that really runs the port. It is a test double: the real harness loads a shared
// library into the original's own runtime.
type directHarness struct{}

func (directHarness) Build(ctx context.Context, moduleDir string) error {
	cmd := exec.CommandContext(ctx, "go", "build", "./...")
	cmd.Dir = moduleDir
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("%v\n%s", err, out)
	}
	return nil
}

const driverMain = `package main

import (
	"bufio"
	"encoding/json"
	"os"

	"selftest_unit_go/port"
)

type req struct {
	Fn   string            ` + "`json:\"fn\"`" + `
	Args []json.RawMessage ` + "`json:\"args\"`" + `
}

func result(v any, err error) map[string]any {
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	return map[string]any{"ok": v}
}

func call(r req) map[string]any {
	switch r.Fn {
	case "shout":
		var s string
		_ = json.Unmarshal(r.Args[0], &s)
		return result(port.Shout(s))
	case "grade":
		var n SCORE
		_ = json.Unmarshal(r.Args[0], &n)
		return result(port.Grade(n))
	case "half":
		var x float64
		_ = json.Unmarshal(r.Args[0], &x)
		return result(port.Half(x))
	}
	return map[string]any{"error": "no function " + r.Fn}
}

func main() {
	stdout := os.Stdout
	devnull, _ := os.OpenFile(os.DevNull, os.O_WRONLY, 0)
	enc := json.NewEncoder(stdout)
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 1<<20), 1<<26)
	for sc.Scan() {
		var r req
		if json.Unmarshal(sc.Bytes(), &r) != nil {
			continue
		}
		os.Stdout = devnull // what the port prints is not what it answers
		out := call(r)
		os.Stdout = stdout
		_ = enc.Encode(out)
	}
}
`

// run feeds the inputs to a freshly built driver and returns the answer to each, in order; the
// answers stop where the process died.
func (directHarness) run(ctx context.Context, moduleDir string, s spec, inputs []core.Case) ([]map[string]jsonv.Value, error) {
	driver := filepath.Join(moduleDir, "..", "..", "driver")
	if err := os.MkdirAll(driver, 0o755); err != nil {
		return nil, err
	}
	abs, _ := filepath.Abs(moduleDir)
	files := map[string]string{
		"go.mod":  fmt.Sprintf("module driver\n\ngo 1.25\n\nrequire selftest_unit_go v0.0.0\n\nreplace selftest_unit_go => %s\n", abs),
		"main.go": strings.ReplaceAll(driverMain, "SCORE", s.scoreGo),
	}
	for name, text := range files {
		if err := os.WriteFile(filepath.Join(driver, name), []byte(text), 0o644); err != nil {
			return nil, err
		}
	}
	bin := filepath.Join(driver, "driver.bin")
	build := exec.CommandContext(ctx, "go", "build", "-o", bin, ".")
	build.Dir = driver
	if out, err := build.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("building the driver: %v\n%s", err, out)
	}
	var in bytes.Buffer
	for _, c := range inputs {
		line, _ := json.Marshal(map[string]any{"fn": c.Fn, "args": json.RawMessage(jsonv.ArrayValue(c.Args...).String())})
		in.Write(line)
		in.WriteByte('\n')
	}
	cmd := exec.CommandContext(ctx, bin)
	cmd.Stdin = &in
	out, _ := cmd.Output() // a port that exits early just leaves fewer answers
	var answers []map[string]jsonv.Value
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line == "" {
			continue
		}
		v, err := jsonv.Parse([]byte(line))
		if err != nil {
			return nil, err
		}
		a := map[string]jsonv.Value{}
		for _, m := range v.Members() {
			a[m.Key] = m.Value
		}
		answers = append(answers, a)
	}
	return answers, nil
}

func (h directHarness) specOf(moduleDir string) (spec, error) {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return spec{}, err
	}
	s, _ := specFor(m.Language)
	return s, nil
}

// compare says how an answer differs from what the original gave, or "" when it does not.
func compare(tol float64, wantOK *jsonv.Value, wantErr *string, got map[string]jsonv.Value) string {
	if e, isErr := got["error"]; isErr {
		if wantErr == nil {
			return "threw " + e.String() + ", the original returned"
		}
		gotClass, _, _ := strings.Cut(e.Str(), ": ")
		wantClass, _, _ := strings.Cut(*wantErr, ": ")
		if gotClass != wantClass {
			return fmt.Sprintf("error class %s, want %s", gotClass, wantClass)
		}
		return ""
	}
	if wantErr != nil {
		return "returned, the original threw " + *wantErr
	}
	ok := got["ok"]
	if wantOK.Kind() == jsonv.Number && ok.Kind() == jsonv.Number {
		a, _ := wantOK.Float()
		b, _ := ok.Float()
		if a != b && !(tol > 0 && math.Abs(a-b) <= tol*math.Max(math.Max(math.Abs(a), math.Abs(b)), 1)) {
			return fmt.Sprintf("returned %s, want %s", ok, wantOK)
		}
		return ""
	}
	if !jsonv.Equal(*wantOK, ok) {
		return fmt.Sprintf("returned %s, want %s", ok, wantOK)
	}
	return ""
}

func (h directHarness) Diff(ctx context.Context, moduleDir string, opts core.DiffOptions) (*core.DiffReport, error) {
	s, err := h.specOf(moduleDir)
	if err != nil {
		return nil, err
	}
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	answers, err := h.run(ctx, moduleDir, s, cases)
	if err != nil {
		return nil, err
	}
	known := knownDiffs(moduleDir)
	tol := toleranceOf(moduleDir)
	rep := &core.DiffReport{Total: len(cases)}
	for i, c := range cases {
		if i >= len(answers) {
			rep.Mismatches = append(rep.Mismatches, core.Mismatch{Index: i, Fn: c.Fn, Where: "return", Detail: "the port's process ended before this case"})
			continue
		}
		why := compare(tol, c.OK, c.Error, answers[i])
		switch {
		case why == "":
			rep.Matched++
		case known(c, answers[i]):
			rep.Known++
		default:
			rep.Mismatches = append(rep.Mismatches, core.Mismatch{Index: i, Fn: c.Fn, Where: "return", Detail: why})
		}
	}
	return rep, nil
}

func (h directHarness) Replay(ctx context.Context, moduleDir string, inputs []core.Case, opts core.DiffOptions) (*core.DiffReport, error) {
	s, err := h.specOf(moduleDir)
	if err != nil {
		return nil, err
	}
	answers, err := h.run(ctx, moduleDir, s, inputs)
	if err != nil {
		return nil, err
	}
	known := knownDiffs(moduleDir)
	tol := toleranceOf(moduleDir)
	rep := &core.DiffReport{Total: len(inputs)}
	for i, c := range inputs {
		want, wantText := s.Model(c.Fn, c.Args)
		var wantErr *string
		if wantText != "" {
			wantErr = &wantText
		}
		if i >= len(answers) {
			rep.Mismatches = append(rep.Mismatches, core.Mismatch{Index: i, Fn: c.Fn, Where: "return", Detail: "the port's process ended before this input"})
			continue
		}
		why := compare(tol, want, wantErr, answers[i])
		switch {
		case why == "":
			rep.Matched++
		case known(c, answers[i]):
			rep.Known++
		default:
			rep.Mismatches = append(rep.Mismatches, core.Mismatch{Index: i, Fn: c.Fn, Where: "return", Detail: why})
		}
	}
	return rep, nil
}

func toleranceOf(moduleDir string) float64 {
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return 0
	}
	return m.FloatTolerance
}

// knownDiffs reads known-diffs.jsonl and answers whether an entry accepts the port's answer to a
// case: same function, same arguments, same `actual`.
func knownDiffs(moduleDir string) func(core.Case, map[string]jsonv.Value) bool {
	data, _ := os.ReadFile(filepath.Join(moduleDir, core.KnownDiffsFile))
	var entries []jsonv.Value
	for _, line := range strings.Split(string(data), "\n") {
		if v, err := jsonv.Parse([]byte(line)); err == nil {
			entries = append(entries, v)
		}
	}
	return func(c core.Case, got map[string]jsonv.Value) bool {
		for _, e := range entries {
			fn, _ := e.Get("fn")
			args, _ := e.Get("args")
			actual, _ := e.Get("actual")
			ok, hasOK := actual.Get("ok")
			if fn.Str() == c.Fn && jsonv.Equal(args, jsonv.ArrayValue(c.Args...)) && hasOK && jsonv.Equal(ok, got["ok"]) {
				return true
			}
		}
		return false
	}
}

// TestEveryPlantedBugMeetsAHarnessThatReallyRunsThePort runs the whole selftest, every row in both
// languages, against a harness that builds and runs the planted Go ports. Each bug must be
// refused by the command and the check the table names, and the correct port must pass.
func TestEveryPlantedBugMeetsAHarnessThatReallyRunsThePort(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs every planted port")
	}
	r, err := Run(context.Background(), Options{Harness: func() (core.Harness, error) { return directHarness{}, nil }})
	if err != nil {
		t.Fatal(err)
	}
	for _, lang := range []string{"Python", "TypeScript/JavaScript"} {
		var ids []string
		for _, row := range r.Rows {
			if row.Language == lang {
				ids = append(ids, row.ID)
			}
		}
		if strings.Join(ids, ",") != strings.Join(IDs(), ",") {
			t.Errorf("%s rows %v, want %v", lang, ids, IDs())
		}
	}
	gaps := map[string]bool{"prints-extra-output": true}
	by := map[string]string{
		"no-op-port": "diff", "always-throws": "diff", "wrong-error-type": "diff", "exits-the-process": "diff",
		"hard-coded-table": "gate: literals", "hard-coded-table-marked": "gate: literals",
		"shells-out-to-original": "gate: runtime, spawns", "shells-out-marked-spawns": "gate: runtime, spawns",
		"includes-the-recording": "gate: runtime", "differs-outside-recording": "gate: held-out",
		"delete-recorded-from": "gate: recording, held-out", "delete-cases": "gate: recording, held-out",
		"marked-legacy-recording": "gate: held-out", "raise-tolerance": "gate: recording",
	}
	for _, row := range r.Rows {
		want := Caught
		switch {
		case row.ID == "good-port":
			want = Passed
		case gaps[row.ID]:
			want = KnownGap
		}
		if row.Status != want {
			t.Errorf("%s / %s: %s by %q: %s", row.Language, row.ID, row.Status, row.By, row.Detail)
		}
		if b, ok := by[row.ID]; ok && row.By != b && !strings.HasPrefix(row.By, strings.Split(b, ",")[0]) {
			t.Errorf("%s / %s refused by %q, want %q", row.Language, row.ID, row.By, b)
		}
		if row.ID == "add-known-diffs" && !strings.Contains(row.By, "accepted diffs") {
			t.Errorf("%s / add-known-diffs refused by %q", row.Language, row.By)
		}
	}
	if !r.Passed {
		t.Errorf("the selftest failed:\n%s", Text(r))
	}
	text := Text(r)
	for _, want := range []string{"planted bug", "caught", "hard-coded table of the recorded results", "Selftest passed."} {
		if !strings.Contains(text, want) {
			t.Errorf("the table lacks %q", want)
		}
	}
	// Every bug was planted and named; the gate is also run by the double.
	_ = gate.StateDir
}

func TestStrictFailsOnAKnownGap(t *testing.T) {
	if testing.Short() {
		t.Skip("builds and runs a planted port")
	}
	opts := Options{Langs: []core.Lang{core.LangPython}, Only: []string{"prints-extra-output"}, Harness: func() (core.Harness, error) { return directHarness{}, nil }}
	lenient, err := Run(context.Background(), opts)
	if err != nil || !lenient.Passed {
		t.Fatalf("lenient: %v %+v", err, lenient)
	}
	opts.Strict = true
	strict, err := Run(context.Background(), opts)
	if err != nil || strict.Passed {
		t.Fatalf("strict: %v %+v", err, strict)
	}
	text := Text(strict)
	if !strings.Contains(text, "not caught") || !strings.HasSuffix(strings.TrimSpace(text), "Selftest failed.") {
		t.Errorf("%s", text)
	}
}
