package fuzz_test

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/fuzz"
	"github.com/boracomet/go-anything/internal/gate"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func seedOf(n uint64) *uint64 { return &n }

func run(t *testing.T, opts fuzz.Options) *fuzz.Outcome {
	t.Helper()
	out, err := fuzz.Run(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func readCasesFile(t *testing.T, mod string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(mod, core.CasesFile))
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// On a correct port, fuzz finds nothing; the same seed gives the same inputs.
func TestFuzzOnACorrectPortFindsNothing(t *testing.T) {
	_, mod := bridged(t)
	before := readCasesFile(t, mod)
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 100, Seed: seedOf(5)})
	if out.Cases == 0 || out.Failed != 0 || out.Passed != out.Cases || len(out.Mismatches) != 0 {
		t.Fatalf("a correct port: %+v", out)
	}
	if out.Seed != 5 || out.Rounds != 1 || out.Kept != 0 {
		t.Errorf("outcome %+v", out)
	}
	if !bytes.Equal(before, readCasesFile(t, mod)) {
		t.Error("fuzz without --keep changed the recording")
	}
	// A seed that is not given is random, and printed so the run can be replayed.
	if o := run(t, fuzz.Options{ModuleDir: mod, Cases: 5}); !strings.Contains(o.Text(), "replay with --seed") {
		t.Errorf("the seed is not printed:\n%s", o.Text())
	}
	again := run(t, fuzz.Options{ModuleDir: mod, Cases: 100, Seed: seedOf(5)})
	if again.Cases != out.Cases {
		t.Errorf("the same seed ran %d cases, then %d", out.Cases, again.Cases)
	}
	other := run(t, fuzz.Options{ModuleDir: mod, Cases: 100, Seed: seedOf(6)})
	if other.Seed != 6 {
		t.Errorf("seed %d", other.Seed)
	}
}

// A planted wrong port passes diff (the recording missed what it gets wrong) and fuzz finds it.
func TestFuzzFindsWhatTheRecordingMissed(t *testing.T) {
	_, mod := bridged(t)
	poison := poisonFor(t, mod)
	setPort(t, mod, poison)
	d, err := harness.Diff(context.Background(), mod, core.DiffOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if d.Failed != 0 {
		t.Fatalf("the recording already holds a case the wrong port gets wrong: %d of %d differ", d.Failed, d.Total)
	}
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(7)})
	if out.Failed == 0 || len(out.Mismatches) == 0 {
		t.Fatalf("fuzz did not find the planted bug on %q: %+v", poison, out)
	}
	m := out.Mismatches[0]
	fn, _ := m.Get("fn")
	args, _ := m.Get("args")
	expected, _ := m.Get("expected")
	actual, _ := m.Get("actual")
	wantOK, _ := expected.Get("ok")
	gotOK, _ := actual.Get("ok")
	if fn.Str() != "shout" || !strings.Contains(args.Items()[0].Str(), poison) || !strings.HasSuffix(wantOK.Str(), "!") || !strings.HasSuffix(gotOK.Str(), "?") {
		t.Errorf("the mismatch: %s", m)
	}
	text := out.Text()
	for _, want := range []string{"Seed 7 (replay with --seed 7)", "fresh cases match", "- shout(", "expected", "got"} {
		if !strings.Contains(text, want) {
			t.Errorf("%q missing:\n%s", want, text)
		}
	}
	// The first failing input is made as small as the bug allows: the poison alone.
	if s := out.Smaller; s == nil {
		if got := args.Items()[0].Str(); got != poison {
			t.Errorf("%q was not made smaller", got)
		}
	} else {
		given, _ := s.Mismatch.Get("args")
		if got := given.Items()[0].Str(); got != poison || s.ToChars >= s.FromChars || !strings.Contains(text, "made smaller from") {
			t.Errorf("made smaller to %q, not %q: %+v\n%s", got, poison, s, text)
		}
	}
	// The same seed gives the same inputs, so the same mismatches.
	again := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(7)})
	if again.Cases != out.Cases || again.Failed != out.Failed || jsonv.ArrayValue(again.Mismatches...).String() != jsonv.ArrayValue(out.Mismatches...).String() {
		t.Errorf("seed 7 twice: %d/%d then %d/%d", out.Failed, out.Cases, again.Failed, again.Cases)
	}
	// Another seed is another set of inputs.
	if other := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(8)}); other.Cases == out.Cases && other.Failed == out.Failed && jsonv.ArrayValue(other.Mismatches...).String() == jsonv.ArrayValue(out.Mismatches...).String() {
		t.Error("seeds 7 and 8 gave the same run")
	}
}

// --keep appends to cases.jsonl in a way gate accepts as appended, not altered.
func TestKeepAppendsCasesAndGateStillAcceptsTheRecording(t *testing.T) {
	_, mod := bridged(t)
	before := readCasesFile(t, mod)
	oldLines := bytes.Count(before, []byte("\n"))
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 100, Seed: seedOf(9), Keep: fuzz.KeepAll})
	if out.Kept == 0 || out.Kept != out.Cases {
		t.Fatalf("--keep=all kept %d of %d", out.Kept, out.Cases)
	}
	after := readCasesFile(t, mod)
	if !bytes.HasPrefix(after, before) || bytes.Count(after, []byte("\n")) != oldLines+out.Kept {
		t.Fatalf("the recording's own lines were not left as they were, or %d lines were not appended", out.Kept)
	}
	if why := recording.CasesTampered(mod); why != "" {
		t.Errorf("appended cases read as tampering: %s", why)
	}
	// Every kept line is a real recorded case that diff replays and matches.
	d, err := harness.Diff(context.Background(), mod, core.DiffOptions{})
	if err != nil || d.Failed != 0 || d.Total != oldLines+out.Kept || len(d.Problems) != 0 {
		t.Fatalf("diff after --keep: %+v, %v", d, err)
	}
	// The whole gate, with the real harness, accepts it: appended is not altered or shrunk.
	opts := gate.DefaultOptions()
	opts.Version = "test"
	opts.HeldOutCases = 20
	one := 1 // acceptWideInts in bridged
	opts.AcceptKnownDiffs = &one
	g, err := gate.Run(context.Background(), mod, opts, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	if !g.Passed {
		t.Fatalf("gate after --keep=all:\n%s", gate.Text(g))
	}
	if c, _ := g.Find("recording"); c.Status == gate.Fail {
		t.Errorf("recording: %s", c.Detail)
	}
}

// --keep (mismatches only) keeps exactly the cases the port got wrong, and gate then fails them.
func TestKeepMismatchesKeepsTheCasesThePortGotWrong(t *testing.T) {
	_, mod := bridged(t)
	poison := poisonFor(t, mod)
	setPort(t, mod, poison)
	before := readCasesFile(t, mod)
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 200, Seed: seedOf(7), Keep: fuzz.KeepMismatches})
	if out.Failed == 0 || out.Kept != out.Failed {
		t.Fatalf("kept %d, failed %d", out.Kept, out.Failed)
	}
	after := readCasesFile(t, mod)
	if !bytes.HasPrefix(after, before) {
		t.Fatal("the recording's own lines changed")
	}
	for _, line := range strings.Split(strings.TrimSpace(string(after[len(before):])), "\n") {
		c, err := core.ParseCase([]byte(line))
		if err != nil || c.Fn != "shout" || !strings.Contains(c.Args[0].Str(), poison) || !strings.HasSuffix(c.OK.Str(), "!") {
			t.Errorf("a kept line is not a mismatching shout case with the original's answer: %s (%v)", line, err)
		}
	}
	// The next diff fails on what was kept, and the recording is not what is refused.
	d, err := harness.Diff(context.Background(), mod, core.DiffOptions{})
	if err != nil || d.Failed != out.Kept || len(d.Problems) != 0 {
		t.Fatalf("diff: %+v, %v", d, err)
	}
	opts := gate.DefaultOptions()
	opts.Version = "test"
	opts.HeldOutCases = 0
	one := 1 // acceptWideInts in bridged: the gate fails for the kept cases alone
	opts.AcceptKnownDiffs = &one
	g, err := gate.Run(context.Background(), mod, opts, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	if g.Passed {
		t.Fatal("gate passed with the kept mismatches in the recording")
	}
	if c, _ := g.Find("behavior"); c.Status != gate.Fail {
		t.Errorf("behavior should fail on the kept cases: %+v", c)
	}
	if c, _ := g.Find("recording"); c.Status == gate.Fail {
		t.Errorf("appending was read as altering: %s", c.Detail)
	}
}

func writeGenerator(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "gen.py")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return "python3 " + path
}

// --generator: your own inputs per round, with the seed and the count in the environment.
func TestGeneratorFindsAMismatchAndASeedReplaysIt(t *testing.T) {
	_, mod := bridged(t)
	poison := poisonFor(t, mod)
	setPort(t, mod, poison)
	gen := writeGenerator(t, `import json, os
seed = int(os.environ["GO_ANYTHING_SEED"])
n = int(os.environ["GO_ANYTHING_CASES"])
for i in range(n):
    print(json.dumps({"fn": "shout", "args": ["s%d-%d %s" % (seed, i, `+pyQuote(poison)+`)]}, ensure_ascii=False))
`)
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 6, Seed: seedOf(42), Generator: gen})
	if out.Cases != 6 || out.Failed != 6 {
		t.Fatalf("the generator's 6 inputs all hit the planted bug: %+v", out)
	}
	args, _ := out.Mismatches[0].Get("args")
	if !strings.HasPrefix(args.Items()[0].Str(), "s42-0 ") {
		t.Errorf("the generator was not given the seed: %s", args)
	}
	// Rounds count the seed up from --seed, so a time budget gives new inputs each round.
	// Long enough for two rounds on a busy machine, where one round can take seconds.
	rounds := 6 * time.Second
	multi := run(t, fuzz.Options{ModuleDir: mod, Cases: 2, Seed: seedOf(100), Generator: gen, Time: &rounds})
	if multi.Rounds < 2 || multi.Cases != 2*multi.Rounds {
		t.Errorf("--time ran %d rounds and %d cases", multi.Rounds, multi.Cases)
	}
	// The same seed replays it.
	again := run(t, fuzz.Options{ModuleDir: mod, Cases: 6, Seed: seedOf(42), Generator: gen})
	if jsonv.ArrayValue(again.Mismatches...).String() != jsonv.ArrayValue(out.Mismatches...).String() {
		t.Error("seed 42 twice gave other mismatches")
	}
	// A generator's cases are left out when the recording holds them: ask for the same twice.
	_, mod2 := bridged(t)
	fixed := writeGenerator(t, `import json
print(json.dumps({"fn": "shout", "args": ["same every round"]}))
`)
	o := run(t, fuzz.Options{ModuleDir: mod2, Cases: 1, Seed: seedOf(1), Generator: fixed, Keep: fuzz.KeepAll})
	if o.Cases != 1 || o.Kept != 1 {
		t.Fatalf("%+v", o)
	}
	o = run(t, fuzz.Options{ModuleDir: mod2, Cases: 1, Seed: seedOf(1), Generator: fixed})
	if o.Cases != 0 || !strings.Contains(o.Text(), "No fresh cases") {
		t.Errorf("a case the recording holds ran again: %+v\n%s", o, o.Text())
	}
}

func pyQuote(s string) string {
	out, _ := jsonv.StringValue(s).MarshalJSON()
	return string(out)
}

func TestABadGeneratorFailsTheRunAndNamesTheLine(t *testing.T) {
	_, mod := bridged(t)
	before := readCasesFile(t, mod)
	for name, c := range map[string]struct {
		script string
		want   []string
	}{
		"exit":             {"import sys\nprint('boom: no data', file=sys.stderr)\nsys.exit(3)\n", []string{"failed", "seed 11", "boom: no data", "gen.py"}},
		"bad line":         {"print('{\"fn\": \"shout\", \"args\": [\"ok\"]}')\nprint('not json')\n", []string{"line 2 of the generator", "seed 11"}},
		"unknown function": {"print('{\"fn\": \"nope\", \"args\": []}')\n", []string{"line 1 of the generator", "nope", "is not an export of this unit"}},
		"no args":          {"print('{\"fn\": \"shout\"}')\n", []string{"line 1 of the generator", `"args" must be an array`}},
		"nothing":          {"pass\n", []string{"printed no inputs", "seed 11"}},
	} {
		_, err := fuzz.Run(context.Background(), fuzz.Options{ModuleDir: mod, Cases: 3, Seed: seedOf(11), Generator: writeGenerator(t, c.script), Keep: fuzz.KeepAll})
		if err == nil {
			t.Errorf("%s: the run passed", name)
			continue
		}
		for _, w := range c.want {
			if !strings.Contains(err.Error(), w) {
				t.Errorf("%s: %q missing from %v", name, w, err)
			}
		}
	}
	if _, err := fuzz.Run(context.Background(), fuzz.Options{ModuleDir: mod, Cases: 3, Generator: "   "}); err == nil || !strings.Contains(err.Error(), "`--generator` is empty") {
		t.Errorf("an empty generator: %v", err)
	}
	if _, err := fuzz.Run(context.Background(), fuzz.Options{ModuleDir: mod, Cases: 3, Generator: "no-such-program-x"}); err == nil || !strings.Contains(err.Error(), "no-such-program-x") {
		t.Errorf("a missing program: %v", err)
	}
	if !bytes.Equal(before, readCasesFile(t, mod)) {
		t.Error("a failed run changed the recording")
	}
}

func TestCasesMustBeAtLeastOne(t *testing.T) {
	if _, err := fuzz.Run(context.Background(), fuzz.Options{ModuleDir: ".", Cases: 0}); err == nil || !strings.Contains(err.Error(), "--cases") {
		t.Errorf("%v", err)
	}
}

// --keep refuses a case that holds the value of a secret-looking environment variable.
func TestKeepRefusesACaseHoldingASecret(t *testing.T) {
	_, mod := bridged(t)
	before := readCasesFile(t, mod)
	canary := "example-secret-canary"
	gen := writeGenerator(t, `import json
print(json.dumps({"fn": "shout", "args": ["`+canary+`"]}))
`)
	_, err := fuzz.Run(context.Background(), fuzz.Options{ModuleDir: mod, Cases: 1, Seed: seedOf(3), Generator: gen, Keep: fuzz.KeepAll,
		Environ: []string{"MY_API_TOKEN=" + canary, "SHORT_TOKEN=abc", "PLAIN=" + canary}})
	if err == nil {
		t.Fatal("a kept case holding a secret was appended")
	}
	if !strings.Contains(err.Error(), "MY_API_TOKEN (in shout)") || strings.Contains(err.Error(), canary) || strings.Contains(err.Error(), "PLAIN") || strings.Contains(err.Error(), "SHORT_TOKEN") {
		t.Errorf("the refusal: %v", err)
	}
	if !bytes.Equal(before, readCasesFile(t, mod)) {
		t.Error("the recording changed")
	}
	// Without the variable, the same case is kept.
	o := run(t, fuzz.Options{ModuleDir: mod, Cases: 1, Seed: seedOf(3), Generator: gen, Keep: fuzz.KeepAll, Environ: []string{"HOME=/x"}})
	if o.Kept != 1 {
		t.Errorf("%+v", o)
	}
}

// --time keeps starting rounds, seeds counting up.
func TestTimeStartsNewRoundsWithCountingSeeds(t *testing.T) {
	_, mod := bridged(t)
	// Long enough for two rounds on a busy machine, where one round can take seconds.
	d := 6 * time.Second
	out := run(t, fuzz.Options{ModuleDir: mod, Cases: 20, Seed: seedOf(50), Time: &d})
	if out.Rounds < 2 {
		t.Errorf("%d rounds in %s", out.Rounds, d)
	}
	zero := time.Duration(0)
	if one := run(t, fuzz.Options{ModuleDir: mod, Cases: 20, Seed: seedOf(50), Time: &zero}); one.Rounds != 1 {
		t.Errorf("--time 0 ran %d rounds", one.Rounds)
	}
}

func TestAMissingModuleIsNamed(t *testing.T) {
	_, err := fuzz.Run(context.Background(), fuzz.Options{ModuleDir: t.TempDir(), Cases: 1})
	if err == nil || !strings.Contains(err.Error(), "bridge") {
		t.Errorf("%v", err)
	}
}
