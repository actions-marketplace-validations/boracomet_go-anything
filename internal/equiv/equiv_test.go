package equiv

import (
	"context"
	"fmt"
	"math/big"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/shrink"
)

func parse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return v
}

// unit is a TypeScript module with f(n: number) and g(s: string).
func unit() *core.Manifest {
	return &core.Manifest{Language: core.LangTS, Exports: []core.Export{
		{Name: "f", File: "none", Params: []core.Param{{Name: "n", TSType: "number"}}},
		{Name: "g", File: "none", Params: []core.Param{{Name: "s", TSType: "string"}}},
	}}
}

// side answers each input with the JSON text says gives for it; "" ends the process.
func side(t *testing.T, m *core.Manifest, says func(in recording.Input) string) Side {
	return Side{M: m, Ask: func(_ context.Context, inputs []recording.Input) ([]harness.Answer, error) {
		out := make([]harness.Answer, len(inputs))
		for i, in := range inputs {
			if text := says(in); text == "" {
				out[i].Left = "the process ended"
			} else {
				out[i].Result = parse(t, text)
			}
		}
		return out, nil
	}}
}

func calls(t *testing.T, fn string, args ...string) []recording.Input {
	out := make([]recording.Input, len(args))
	for i, a := range args {
		out[i] = recording.Input{Fn: fn, Args: parse(t, a).Items()}
	}
	return out
}

func compare(t *testing.T, reference, port Side, inputs []recording.Input) (*Answered, *Compared) {
	t.Helper()
	asked, err := reference.Answered(context.Background(), inputs)
	if err != nil {
		t.Fatal(err)
	}
	found, err := port.Compare(context.Background(), asked)
	if err != nil {
		t.Fatal(err)
	}
	return asked, found
}

func same(recording.Input) string { return `{"ok":1}` }

func TestADifferenceIsSeenAndAMatchIsNot(t *testing.T) {
	m := unit()
	inputs := calls(t, "f", "[1]", "[2]", "[3]")
	if _, found := compare(t, side(t, m, same), side(t, m, same), inputs); len(found.Differ) != 0 || found.WithinRules != 0 {
		t.Fatalf("two equal ports: %+v", found)
	}
	planted := side(t, m, func(in recording.Input) string {
		if in.Args[0].Literal() == "2" {
			return `{"ok":2}`
		}
		return `{"ok":1}`
	})
	asked, found := compare(t, side(t, m, same), planted, inputs)
	if len(found.Differ) != 1 || asked.Cases[found.Differ[0].Index].Args[0].Literal() != "2" {
		t.Fatalf("the planted difference: %+v", found)
	}
}

func TestAPortThatEndsItsProcessDiffers(t *testing.T) {
	m := unit()
	_, found := compare(t, side(t, m, same), side(t, m, func(recording.Input) string { return "" }), calls(t, "f", "[1]"))
	if len(found.Differ) != 1 || found.Differ[0].Answer.Left == "" {
		t.Fatalf("%+v", found)
	}
}

func TestWhatTheReferenceIsNotSteadyOnIsLeftOutAndCounted(t *testing.T) {
	m := unit()
	n := 0
	reference := side(t, m, func(in recording.Input) string {
		switch in.Args[0].Literal() {
		case "1":
			return ""
		case "2":
			n++
			return fmt.Sprintf(`{"ok":%d}`, n)
		}
		return `{"ok":1}`
	})
	asked, found := compare(t, reference, side(t, m, same), calls(t, "f", "[1]", "[2]", "[3]"))
	if asked.Unanswered != 1 || asked.Unsteady != 1 || len(asked.Cases) != 1 || len(found.Differ) != 0 {
		t.Fatalf("%+v %+v", asked, found)
	}
	r := &Report{Generated: 3}
	r.fill(map[string]bool{"f": true}, asked, found, 0)
	if r.Passed {
		t.Error("a reference that answers at random cannot pass")
	}
	if !strings.Contains(r.Say, "Not known: 1 input the reference answered differently twice, 1 input the reference did not answer.") {
		t.Error(r.Say)
	}
}

func TestAnswersWithinTheRulesAreCountedApartAndLuckIsNotOne(t *testing.T) {
	m := unit()
	m.FloatTolerance = 0.1
	reference := side(t, m, func(recording.Input) string { return `{"ok":1.0}` })
	close := side(t, m, func(recording.Input) string { return `{"ok":1.05}` })
	_, found := compare(t, reference, close, calls(t, "f", "[1]"))
	if found.WithinRules != 1 || len(found.Differ) != 0 {
		t.Fatalf("a steady answer within the tolerance: %+v", found)
	}
	n := 0
	lucky := side(t, m, func(recording.Input) string { n++; return fmt.Sprintf(`{"ok":1.0%d}`, n) })
	_, found = compare(t, reference, lucky, calls(t, "f", "[1]"))
	if found.WithinRules != 0 || len(found.Differ) != 1 {
		t.Fatalf("an answer that changes from one run to the next: %+v", found)
	}
}

func TestAMissingFunctionIsAnErrorNotADifference(t *testing.T) {
	m := unit()
	missing := side(t, m, func(recording.Input) string { return `{"missing":true}` })
	if _, err := missing.Answered(context.Background(), calls(t, "f", "[1]")); err == nil || !strings.Contains(err.Error(), "does not provide f") {
		t.Fatal(err)
	}
}

func TestTheSmallestInputKeepsTheSameDifference(t *testing.T) {
	m := unit()
	// Two things differ in g: long texts give null, and any text with an x gives an error.
	port := side(t, m, func(in recording.Input) string {
		s := in.Args[0].Str()
		if strings.Contains(s, "x") {
			return `{"err":{"name":"Error","message":"no"}}`
		}
		if len(s) > 8 {
			return `{"ok":null}`
		}
		return `{"ok":1}`
	})
	reference := side(t, m, same)
	asked, found := compare(t, reference, port, calls(t, "g", `["aaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"]`))
	small := Smaller(context.Background(), reference, port, shrink.Of(m, t.TempDir()), asked, found.Differ[0], nil)
	if s := small.Args[0].Str(); len(s) != 9 || strings.Contains(s, "x") {
		t.Errorf("smallest: %q", s)
	}
	none := func(core.Case, harness.Answer) bool { return false }
	if kept := Smaller(context.Background(), reference, port, shrink.Of(m, t.TempDir()), asked, found.Differ[0], none); len(kept.Args[0].Str()) != 30 {
		t.Errorf("no input is one the caller is after, so the given one stays: %q", kept.Args[0].Str())
	}
}

func constantsOf(t *testing.T, code, fn string) []string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "port.go"), []byte("package port\n"+code), 0o644); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, c := range readPort(dir).constants(fn) {
		switch {
		case c.IsString():
			out = append(out, fmt.Sprintf("%q", c.Text))
		case c.Length:
			out = append(out, "len "+c.Number.RatString())
		default:
			out = append(out, c.Number.RatString())
		}
	}
	return out
}

func TestConstantsAreWhatTheCodeComparesWith(t *testing.T) {
	code := `
const limit = 1 << 6
const kilo = 2 * (limit - 14)
func F(s string, n int) (int, error) {
	x := 7
	if len(s) > limit { return helper(n), nil }
	if n == -kilo || float64(n) < 0.25 { return x, errors.New("not an input") }
	switch s { case "fast": return 1, nil }
	if s[0] == 'q' { panic("nor this") }
	return 0, fmt.Errorf("nor %d", 99)
}
func helper(n int) int { if n >= 4096 { return 3 }; return n }
func other() bool { return 12345 > 1 }
`
	got := constantsOf(t, code, "F")
	for _, want := range []string{"len 64", "-100", "1/4", `"fast"`, `"q"`, "4096", "7"} {
		if !slices.Contains(got, want) {
			t.Errorf("no %s in %v", want, got)
		}
	}
	for _, no := range []string{`"not an input"`, `"nor this"`, `"nor %d"`, "99", "12345"} {
		if slices.Contains(got, no) {
			t.Errorf("%s in %v", no, got)
		}
	}
	if i, j := slices.Index(got, "4096"), slices.Index(got, "7"); i > j {
		t.Errorf("a compared constant comes first: %v", got)
	}
}

func TestConstantsReachValuesInsideAnArgument(t *testing.T) {
	e := core.Export{Name: "f", Params: []core.Param{{Name: "o", TSType: "{ a: number, b: string[] }"}}}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte("package port\nfunc F(n int, s []string) bool { return n > 41 && len(s) == 3 }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, args := range around(e, readPort(dir).constants("F"), [][]jsonv.Value{parse(t, `[{"a":1,"b":["z"]}]`).Items()}, true) {
		got = append(got, jsonv.ArrayValue(args...).String())
	}
	for _, want := range []string{`[{"a":42,"b":["z"]}]`, `[{"a":1,"b":["z","z","z"]}]`} {
		if !slices.Contains(got, want) {
			t.Errorf("no %s in %v", want, got)
		}
	}
}

func TestTextConstantsAreNotTriedWhenAPortReachesOut(t *testing.T) {
	dir := t.TempDir()
	code := "package port\nimport \"os/exec\"\nfunc F(s string) bool { return s == \"rm\" && exec.ErrDot != nil }\n"
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte(code), 0o644); err != nil {
		t.Fatal(err)
	}
	p := readPort(dir)
	if !p.outside {
		t.Fatal("os/exec reaches out of the process")
	}
	e := core.Export{Name: "f", Params: []core.Param{{Name: "s", TSType: "string"}}}
	bases := [][]jsonv.Value{parse(t, `["a"]`).Items()}
	if got := around(e, p.constants("F"), bases, false); len(got) != 0 {
		t.Errorf("%v", got)
	}
	if got := around(e, p.constants("F"), bases, true); len(got) == 0 {
		t.Error("the constant itself is found")
	}
}

func TestLastDigit(t *testing.T) {
	c := func(s string) string {
		x := parse(t, s)
		f := x.Literal()
		r, _ := new(big.Rat).SetString(f)
		return lastDigit(r).RatString()
	}
	for in, want := range map[string]string{"7350": "1", "0.25": "1/100", "0.5": "1/10"} {
		if got := c(in); got != want {
			t.Errorf("%s: %s, not %s", in, got, want)
		}
	}
}

func TestNewInputsAreNotTheRecordedOnesAndRepeatWithTheSeed(t *testing.T) {
	m := unit()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "p.go"), []byte("package port\nfunc F(n float64) bool { return n > 41 }\nfunc G(s string) int { return len(s) }\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	texts := func(seed uint64, recorded []core.Case) []string {
		in, err := NewInputs(m, t.TempDir(), []string{dir}, 20, seed, recorded)
		if err != nil {
			t.Fatal(err)
		}
		out := make([]string, len(in))
		for i := range in {
			out[i] = in[i].Value().String()
		}
		return out
	}
	one := texts(1, nil)
	if !slices.Equal(one, texts(1, nil)) {
		t.Error("the same seed draws the same inputs")
	}
	if slices.Equal(one, texts(2, nil)) {
		t.Error("another seed draws others")
	}
	if !slices.Contains(one, `{"fn":"f","args":[42.0]}`) {
		t.Errorf("no input past the port's own constant: %v", one)
	}
	ok := parse(t, "true")
	if again := texts(1, []core.Case{{Fn: "f", Args: parse(t, "[42.0]").Items(), OK: &ok}}); slices.Contains(again, `{"fn":"f","args":[42.0]}`) {
		t.Error("a recorded input is not a new one")
	}
	if _, err := NewInputs(m, dir, nil, 0, 1, nil); err == nil {
		t.Error("no new inputs is refused")
	}
}

func TestOnlyTheLanguagesThatAreComparedAreAccepted(t *testing.T) {
	for _, l := range []core.Lang{core.LangTS, core.LangPython} {
		if err := Supported("equiv", &core.Manifest{Language: l}); err != nil {
			t.Error(err)
		}
	}
	if err := Supported("equiv", &core.Manifest{Language: core.LangRuby}); err == nil || !strings.Contains(err.Error(), "equiv supports TypeScript/JavaScript and Python ports") {
		t.Error(err)
	}
}
