package recording

import (
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

func parsed(t *testing.T, text string) jsonv.Value {
	t.Helper()
	v, err := jsonv.Parse([]byte(text))
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// recording.rs `python_int_parameters_get_wide_values_in_their_own_slot`.
func TestPythonIntParametersGetWideValuesInTheirOwnSlot(t *testing.T) {
	params := []core.Param{{Name: "s", TSType: "string"}, {Name: "n", TSType: "int"},
		{Name: "m", TSType: "int | undefined", Optional: true}, {Name: "x", TSType: "number"},
		{Name: "xs", TSType: "int[]", Rest: true}}
	// The first list leaves the defaulted parameter out: the next one that has it is used.
	drawn := [][]jsonv.Value{parsed(t, `["a",1]`).Items(), parsed(t, `["b",2,3,4.5]`).Items()}
	var got []string
	for _, args := range wideIntTraps(params, drawn) {
		got = append(got, jsonv.ArrayValue(args...).String())
	}
	want := []string{
		`["a",{"$int":"9223372036854775808"}]`, `["a",{"$int":"-9223372036854775809"}]`, `["a",{"$int":"18446744073709551616"}]`,
		`["b",2,{"$int":"9223372036854775808"},4.5]`, `["b",2,{"$int":"-9223372036854775809"},4.5]`, `["b",2,{"$int":"18446744073709551616"},4.5]`,
	}
	if !slices.Equal(got, want) {
		t.Errorf("got\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
	if drawn[0][1].String() != "1" {
		t.Error("a drawn argument list was changed")
	}
}

// Only Python's int has no size: another language's recording gets no such value.
func TestOnlyPythonIntsAreTriedOutsideInt64(t *testing.T) {
	for lang, want := range map[core.Lang]int{core.LangPython: 3, core.LangRust: 0, core.LangJava: 0} {
		m := &core.Manifest{Language: lang, Exports: []core.Export{{Name: "f", Params: []core.Param{{Name: "n", TSType: "int"}}, Returns: "int"}}}
		n := 0
		g, err := Plan(m, t.TempDir(), 40, "")
		if err != nil {
			t.Fatal(err)
		}
		for _, in := range g.Inputs {
			if HoldsIntBeyondInt64(jsonv.ArrayValue(in.Args...)) {
				n++
			}
		}
		if n != want {
			t.Errorf("%s: %d inputs outside int64, want %d", lang, n, want)
		}
	}
}

func TestIntsBeyondInt64ReadsMarkersAndBareNumbers(t *testing.T) {
	for text, want := range map[string]string{
		`[1,{"$int":"9223372036854775808"},{"a":-9223372036854775809}]`: "9223372036854775808 -9223372036854775809",
		`9223372036854775807`:             "",
		`{"$int":"-9223372036854775808"}`: "",
		`1e30`:                            "",
		`"9223372036854775808"`:           "",
		`{"$object":{"$int":"9223372036854775808"}}`: "",
		`{"$object":{"$int":9223372036854775808}}`:   "9223372036854775808",
	} {
		if got := strings.Join(IntsBeyondInt64(parsed(t, text)), " "); got != want {
			t.Errorf("%s: %q, want %q", text, got, want)
		}
	}
}

func TestNegateInt(t *testing.T) {
	for in, want := range map[string]string{
		`5`: `-5`, `-9223372036854775808`: `{"$int":"9223372036854775808"}`,
		`{"$int":"9223372036854775808"}`: `-9223372036854775808`, `{"$int":"18446744073709551616"}`: `{"$int":"-18446744073709551616"}`,
	} {
		if got, ok := NegateInt(parsed(t, in)); !ok || got.String() != want {
			t.Errorf("%s: %s, want %s", in, got, want)
		}
	}
	for _, in := range []string{`0`, `"5"`, `1.5`, `null`} {
		if _, ok := NegateInt(parsed(t, in)); ok {
			t.Errorf("%s was negated", in)
		}
	}
}

func TestBothSpellingsOfTheWideIntEntryAreRead(t *testing.T) {
	for when, want := range map[string]bool{"int-beyond-int64": true, "int-beyond-i64": true, "int-beyond-i32": false, "": false} {
		if IsIntBeyondInt64(when) != want {
			t.Errorf("%q: %v", when, !want)
		}
	}
}
