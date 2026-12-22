package shrink

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/recording"
)

func param(name, ty string) core.Param {
	return core.Param{Name: strings.TrimSuffix(name, "?"), TSType: ty, Optional: strings.HasSuffix(name, "?")}
}

// function is an export with parameters given as name, type, name, type ("name?" is optional).
func function(name string, params ...string) core.Export {
	e := core.Export{Name: name, File: "none"}
	for i := 0; i < len(params); i += 2 {
		e.Params = append(e.Params, param(params[i], params[i+1]))
	}
	return e
}

func unit(lang core.Lang, exports ...core.Export) *core.Manifest {
	return &core.Manifest{Language: lang, Exports: exports}
}

func parse(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatalf("%s: %v", text, err)
	}
	return v
}

func input(t *testing.T, text string) recording.Input {
	t.Helper()
	return inputOf(parse(t, text))
}

func call(t *testing.T, fn string, args string) recording.Input {
	t.Helper()
	return recording.Input{Fn: fn, Args: items(parse(t, args))}
}

type side func(recording.Input) jsonv.Value

func ok(v jsonv.Value) jsonv.Value   { return jsonv.ObjectValue(jsonv.Member{Key: "ok", Value: v}) }
func okBool(b bool) jsonv.Value      { return ok(jsonv.BoolValue(b)) }
func okInt(n int) jsonv.Value        { return ok(jsonv.IntValue(int64(n))) }
func always(v jsonv.Value) side      { return func(recording.Input) jsonv.Value { return v } }
func textLen(in recording.Input) int { return len(in.Args[0].Str()) }

func never() bool { return false }

func group(in recording.Input, original, port side) string {
	expected, actual := original(in), port(in)
	if jsonv.Equal(expected, actual) {
		return ""
	}
	at := mismatch.LocateValue(expected, actual, mismatch.Options{})
	return mismatch.Groups([]mismatch.Located{{Fn: in.Name(), At: at}})[0].ID
}

func shrink(t *testing.T, m *core.Manifest, start recording.Input, original, port side) *Shrunk {
	t.Helper()
	wanted := group(start, original, port)
	s, err := Search(Of(m, t.TempDir()), start, DefaultLimits(), never, func(batch []recording.Input) ([]bool, error) {
		out := make([]bool, len(batch))
		for i, in := range batch {
			out[i] = wanted != "" && group(in, original, port) == wanted
		}
		return out, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func args(in recording.Input) string { return jsonv.ArrayValue(in.Args...).String() }

func want(t *testing.T, what, got, want string) {
	t.Helper()
	if got != want {
		t.Errorf("%s: got %s, want %s", what, got, want)
	}
}

func TestATextWrongFrom36BytesShrinksTo36(t *testing.T) {
	m := unit(core.LangTS, function("shout", "text", "string"))
	original := func(in recording.Input) jsonv.Value { return ok(jsonv.StringValue(in.Args[0].Str() + "!")) }
	port := func(in recording.Input) jsonv.Value {
		if textLen(in) >= 36 {
			return ok(jsonv.StringValue(in.Args[0].Str() + "?"))
		}
		return original(in)
	}
	for _, n := range []int{36, 37, 60, 200, 1500} {
		start := recording.Input{Fn: "shout", Args: []jsonv.Value{jsonv.StringValue(strings.Repeat("The quick fox! ", 100)[:n])}}
		s := shrink(t, m, start, original, port)
		want(t, fmt.Sprint(n), args(s.Input), `["`+strings.Repeat("a", 36)+`"]`)
		if !s.Complete || s.Rounds > 20 || s.ToChars != 40 {
			t.Errorf("%d: %+v", n, s)
		}
	}
}

func TestANumberShrinksToTheThresholdAndTheOtherArgumentsGoPlain(t *testing.T) {
	m := unit(core.LangTS, function("f", "n", "number", "name", "string", "list?", "number[]"))
	number := func(in recording.Input) float64 { f, _ := in.Args[0].Float(); return f }
	port := func(in recording.Input) jsonv.Value { return okBool(number(in) < 90) }
	for _, n := range []string{"90.0", "91.0", "1000.0", "123456.75", "9007199254740992.0"} {
		s := shrink(t, m, call(t, "f", "["+n+`,"noise",[1.0,2.0]]`), always(okBool(true)), port)
		want(t, n, args(s.Input), `[90.0,""]`)
		if s.Stopped != Smallest {
			t.Errorf("%s: %+v", n, s)
		}
	}
	below := func(in recording.Input) jsonv.Value { return okBool(number(in) > -90) }
	want(t, "negative", args(shrink(t, m, call(t, "f", `[-4000.0,""]`), always(okBool(true)), below).Input), `[-90.0,""]`)
	// A number written as an integer stays one.
	want(t, "integer", args(shrink(t, m, call(t, "f", `[4000,""]`), always(okBool(true)), port).Input), `[90,""]`)
}

func TestTwoBugsGiveTwoInputsAndNeitherSlipsIntoTheOther(t *testing.T) {
	m := unit(core.LangTS, function("f", "text", "string"))
	original := func(in recording.Input) jsonv.Value { return okInt(textLen(in)) }
	port := func(in recording.Input) jsonv.Value {
		switch n := textLen(in); {
		case n < 8:
			return okInt(n)
		case n < 20:
			return ok(jsonv.StringValue("text"))
		}
		return parse(t, `{"error":"Error: long"}`)
	}
	for n, least := range map[int]int{50: 20, 15: 8} {
		s := shrink(t, m, call(t, "f", `["`+strings.Repeat("b", n)+`"]`), original, port)
		want(t, fmt.Sprint(n), args(s.Input), `["`+strings.Repeat("a", least)+`"]`)
	}
}

func TestAnHonestPortAndARandomOriginalGiveNoSmallerInput(t *testing.T) {
	m := unit(core.LangTS, function("f", "text", "string"))
	start := call(t, "f", `["some text"]`)
	same := func(in recording.Input) jsonv.Value { return okInt(textLen(in)) }
	s := shrink(t, m, start, same, same)
	if s.Stopped != NotReproduced || s.Changed || s.Complete || s.Rounds != 1 || args(s.Input) != args(start) {
		t.Errorf("%+v", s)
	}
}

func TestAMismatchThatNeedsTheInputsBeforeItIsNotMadeSmaller(t *testing.T) {
	m := unit(core.LangTS, function("f", "text", "string"))
	start := call(t, "f", `["some text"]`)
	s, err := Search(Of(m, ""), start, DefaultLimits(), never, func(batch []recording.Input) ([]bool, error) {
		out := make([]bool, len(batch))
		for i := range out {
			out[i] = len(batch) > 1
		}
		return out, nil
	})
	if err != nil || s.Stopped != DependsOnOrder || s.Changed || s.Complete || args(s.Input) != args(start) {
		t.Errorf("%+v %v", s, err)
	}
}

func TestAClassScenarioKeepsOnlyTheCallsItNeeds(t *testing.T) {
	m := unit(core.LangTS)
	m.Classes = []core.Class{{Name: "Stack", File: "none", Constructor: []core.Param{param("size", "number"), param("label?", "string")},
		Methods: []core.Export{function("push", "x", "string"), function("pop")}}}
	start := input(t, `{"class":"Stack","ctor":[8.0,"name"],"calls":[{"args":[],"method":"pop"},{"args":["one"],"method":"push"},
		{"args":[],"method":"pop"},{"args":["two"],"method":"push"},{"args":["three"],"method":"push"},{"args":[],"method":"pop"},{"args":["four"],"method":"push"}]}`)
	s, err := Search(Of(m, ""), start, DefaultLimits(), never, func(batch []recording.Input) ([]bool, error) {
		out := make([]bool, len(batch))
		for i, in := range batch {
			var names []string
			for _, c := range in.Calls {
				name, _ := c.Get("method")
				names = append(names, name.Str())
			}
			out[i] = strings.Contains(strings.Join(names, " "), "push push pop")
		}
		return out, nil
	})
	if err != nil || !s.Complete {
		t.Fatalf("%+v %v", s, err)
	}
	want(t, "scenario", s.Input.Value().String(),
		`{"class":"Stack","ctor":[0.0],"calls":[{"args":[""],"method":"push"},{"args":[""],"method":"push"},{"args":[],"method":"pop"}]}`)
}

func TestCandidatesAreSmallerDistinctAndWithinTheSignature(t *testing.T) {
	types := []recording.LocalType{{Name: "Entry", Text: "interface Entry { key: string; size?: number; kind: 'a' | 'b' }"}}
	m := unit(core.LangTS, function("f", "entries", "readonly Entry[]", "limit", "number", "deep?", "boolean"))
	sig := &Signatures{m: m, types: map[string][]recording.LocalType{"none": types}}
	in := call(t, "f", `[[{"key":"k1","size":-2.5,"kind":"b"},{"key":"","kind":"a"}],7.0,true]`).Value()
	found, err := sig.candidates(in)
	if err != nil || found.truncated || len(found.cases) <= 10 {
		t.Fatalf("%d candidates, truncated %v, %v", len(found.cases), found.truncated, err)
	}
	texts := map[string]bool{}
	for _, c := range found.cases {
		got := inputOf(c)
		if texts[args(got)] || !sizeOf(c).less(sizeOf(in)) || len(got.Args) < 2 || !recording.Fits(m.Exports[0].Params, got.Args, types) {
			t.Errorf("not a smaller, new input within the signature: %s", c)
		}
		texts[args(got)] = true
	}
	for _, has := range []string{`[[{"key":"k1","size":-2.5,"kind":"b"}],7.0,true]`, `[[],7.0,true]`} {
		if !texts[has] {
			t.Errorf("%s is not proposed", has)
		}
	}
}

func TestAWholeSearchEndsAtTheSmallestCallTheSignatureAllows(t *testing.T) {
	m := unit(core.LangTS, function("f", "entries", "{ key: string, n?: number }[]", "rest", "number"))
	m.Exports[0].Params[1].Rest = true
	start := call(t, "f", `[[{"key":"abc","n":5.0}],1.0,2.0,3.0]`)
	s := shrink(t, m, start, always(okInt(1)), always(okInt(2)))
	if want(t, "any", args(s.Input), "[[]]"); !s.Complete {
		t.Errorf("%+v", s)
	}
	needs := func(in recording.Input) jsonv.Value {
		if len(in.Args[0].Items()) > 0 && len(in.Args) > 2 {
			return okInt(1)
		}
		return okInt(0)
	}
	want(t, "needs an entry and two more", args(shrink(t, m, start, always(okInt(0)), needs).Input), `[[{"key":""}],0.0,0.0]`)
}

func TestPythonValuesKeepTheirTypeAndKeywordArgumentsShrink(t *testing.T) {
	m := unit(core.LangPython, function("f", "n", "int", "x", "number", "sep?", "string", "end?", "string"))
	start := input(t, `{"fn":"f","args":[500,8.0],"kwargs":{"sep":"--","end":"!!"}}`)
	found, err := Of(m, "").candidates(start.Value())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range found.cases {
		a := inputOf(c).Args
		if strings.Contains(a[0].Literal(), ".") || !strings.Contains(a[1].Literal(), ".") {
			t.Errorf("a value changed its type: %s", c)
		}
	}
	port := func(in recording.Input) jsonv.Value {
		n, _ := in.Args[0].Int()
		_, has := in.Kwargs.Get("end")
		return okBool(n < 13 || !has)
	}
	want(t, "keyword arguments", shrink(t, m, start, always(okBool(true)), port).Input.Value().String(),
		`{"fn":"f","args":[13,0.0],"kwargs":{"end":""}}`)
}

func TestCodecValuesShrinkToCodecValues(t *testing.T) {
	m := unit(core.LangTS, function("f", "v", "unknown"))
	has := func(marker string) func(jsonv.Value) bool {
		return func(v jsonv.Value) bool { _, ok := v.Get(marker); return ok }
	}
	for _, c := range []struct {
		from string
		keep func(jsonv.Value) bool
		to   string
	}{
		{`{"$bytes":[9,200,7]}`, func(v jsonv.Value) bool {
			b, _ := v.Get("$bytes")
			for _, x := range b.Items() {
				if n, _ := x.Int(); n > 99 {
					return true
				}
			}
			return false
		}, `{"$bytes":[100]}`},
		{`{"$set":["x","y"]}`, has("$set"), `{"$set":[]}`},
		{`{"$map":[["k","long"],["j",2.0]]}`, func(v jsonv.Value) bool {
			first, ok := lookup(v, []step{key("$map"), at(0), at(0)})
			return ok && first.Str() == "k"
		}, `{"$map":[["k",""]]}`},
		{`{"$bigint":"-9007199254740993"}`, func(v jsonv.Value) bool {
			d, _ := v.Get("$bigint")
			n, ok := integer(d.Str())
			return ok && n.Int64() < -5
		}, `{"$bigint":"-6"}`},
		{`{"$utf16":[97,55357,98]}`, has("$utf16"), `{"$utf16":[55357]}`},
		{`{"$codepoints":[97,55357,98]}`, has("$codepoints"), `{"$codepoints":[55357]}`},
		{`{"$utf16":[97,55357,98]}`, func(jsonv.Value) bool { return true }, `""`},
		{`{"$num":"NaN"}`, has("$num"), `{"$num":"NaN"}`},
		{`{"$object":"m.Point","attrs":{"x":5}}`, func(v jsonv.Value) bool { return v.Kind() == jsonv.Object }, `{"$object":"m.Point","attrs":{"x":5}}`},
	} {
		port := func(in recording.Input) jsonv.Value { return okBool(c.keep(in.Args[0])) }
		want(t, c.from, args(shrink(t, m, call(t, "f", "["+c.from+"]"), always(okBool(false)), port).Input), "["+c.to+"]")
	}
}

func TestAListedTypeIsKeptAndUnsupportedUnitsSaySo(t *testing.T) {
	m := unit(core.LangTS, function("f", "size", "100 | 500 | 1000", "n", "number"))
	port := func(in recording.Input) jsonv.Value { n, _ := in.Args[0].Int(); return okBool(n != 100) }
	want(t, "listed", args(shrink(t, m, call(t, "f", "[1000,5.0]"), always(okBool(false)), port).Input), "[500,0.0]")

	for _, c := range []struct {
		lang core.Lang
		fn   string
		say  string
	}{{core.LangJava, "f", "not made smaller for Java"}, {core.LangTS, "g", "`g` is not a function"}} {
		s := shrink(t, unit(c.lang, function("f", "n", "number")), call(t, c.fn, "[5.0]"), always(okInt(1)), always(okInt(2)))
		if s.Stopped != Unsupported || s.Rounds != 0 || s.Changed || s.Complete || !strings.Contains(s.Note, c.say) {
			t.Errorf("%s: %+v", c.say, s)
		}
	}
}

func TestBudgetsEndTheSearchWithWhatWasFound(t *testing.T) {
	sig := Of(unit(core.LangTS, function("f", "text", "string")), "")
	start := call(t, "f", `["`+strings.Repeat("The quick brown fox jumps ", 8)+`"]`)
	wrong := func(batch []recording.Input) ([]bool, error) {
		out := make([]bool, len(batch))
		for i, in := range batch {
			out[i] = textLen(in) >= 36
		}
		return out, nil
	}
	s, err := Search(sig, start, Limits{Rounds: 2, Batch: 64}, never, wrong)
	if err != nil || s.Stopped != Rounds || s.Rounds != 2 || s.Complete || !s.Changed || s.ToChars >= s.FromChars || textLen(s.Input) < 36 {
		t.Errorf("%+v %v", s, err)
	}
	s, err = Search(sig, start, DefaultLimits(), func() bool { return true }, wrong)
	if err != nil || s.Stopped != Time || s.Rounds != 0 || s.Changed {
		t.Errorf("%+v %v", s, err)
	}
	if _, err = Search(sig, start, Limits{Rounds: 1, Batch: 1}, never, wrong); err == nil {
		t.Error("a batch of one has no room for a smaller input and must be refused")
	}
}

func TestACheckerThatFailsOrMiscountsIsAnError(t *testing.T) {
	sig := Of(unit(core.LangTS, function("f", "text", "string")), "")
	for _, c := range []struct {
		same func([]recording.Input) ([]bool, error)
		say  string
	}{
		{func([]recording.Input) ([]bool, error) { return nil, errors.New("node is missing") }, "node is missing"},
		{func([]recording.Input) ([]bool, error) { return []bool{true}, nil }, "answered 1 of"},
	} {
		if _, err := Search(sig, call(t, "f", `["text"]`), DefaultLimits(), never, c.same); err == nil || !strings.Contains(err.Error(), c.say) {
			t.Errorf("got %v, want %q", err, c.say)
		}
	}
}

func TestAHugeInputIsBoundedAndNotCalledComplete(t *testing.T) {
	m := unit(core.LangTS, function("f", "text", "string"))
	start := call(t, "f", `["`+strings.Repeat("b", 100_000)+`"]`)
	found, err := Of(m, "").candidates(start.Value())
	if err != nil || !found.truncated || len(found.cases)*100_000 > maxBytes {
		t.Fatalf("%d candidates, truncated %v, %v", len(found.cases), found.truncated, err)
	}
	s := shrink(t, m, start, always(okBool(false)), func(in recording.Input) jsonv.Value { return okBool(textLen(in) >= 300) })
	if textLen(s.Input) != 300 || s.Complete {
		t.Errorf("%d characters, %+v", textLen(s.Input), s.Stopped)
	}
}

func TestALongListWithNothingToShrinkInsideIsBounded(t *testing.T) {
	for ty, item := range map[string]string{"number[]": "0.0", "('on' | 'off')[]": `"off"`} {
		in := call(t, "f", "[["+strings.TrimSuffix(strings.Repeat(item+",", 20_000), ",")+"]]")
		started := time.Now()
		found, err := Of(unit(core.LangTS, function("f", "list", ty)), "").candidates(in.Value())
		if err != nil || len(found.cases) == 0 {
			t.Fatalf("%s: %d candidates, %v", ty, len(found.cases), err)
		}
		if took := time.Since(started); took > 30*time.Second {
			t.Errorf("%s: %s", ty, took)
		}
	}
}

func TestAnOptionalArgumentBeforeAKeywordOnlyOneCanGo(t *testing.T) {
	m := unit(core.LangPython, function("f", "a", "int", "b?", "int", "c", "int"))
	m.Exports[0].Params[2].KeywordOnly = true
	s := shrink(t, m, input(t, `{"fn":"f","args":[5,6],"kwargs":{"c":7}}`), always(okInt(1)), always(okInt(2)))
	want(t, "keyword only", s.Input.Value().String(), `{"fn":"f","args":[0],"kwargs":{"c":0}}`)
}

func TestAMalformedLineDoesNotStopTheProgram(t *testing.T) {
	sig := Of(unit(core.LangPython, function("f", "v", "unknown")), "")
	for _, v := range []string{`{"$int":"é"}`, `{"$int":"-"}`, `{"$int":5}`, `{"$bytes":"AA=="}`, `{"$map":[1,[2]]}`, `{"$utf16":[70000,"x"]}`, `{"$num":[]}`, `{"":1}`} {
		if _, err := sig.candidates(call(t, "f", "["+v+"]").Value()); err != nil {
			t.Errorf("%s: %v", v, err)
		}
	}
	for _, v := range []string{`{"fn":"f"}`, `{"fn":"f","args":1,"kwargs":[]}`} {
		if found, err := sig.candidates(parse(t, v)); err != nil || len(found.cases) != 0 {
			t.Errorf("%s: %d candidates, %v", v, len(found.cases), err)
		}
	}
	if _, err := sig.candidates(parse(t, "[]")); err == nil {
		t.Error("a line that is no object has no function and must be refused")
	}
}
