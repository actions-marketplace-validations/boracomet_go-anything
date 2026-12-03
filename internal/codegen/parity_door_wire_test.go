package codegen

// rust-anything's wire.rs tests, for the Go generator of the binary wire (wirego.go): the
// reader and writer it generates for a port type, and what they do through goany. A Go port's
// types are generated from the same declaration (GoType), so a port type never mismatches its
// wire type; reference cases about a mismatch have no Go counterpart.

import (
	"math"
	"testing"

	"github.com/boracomet/go-anything/internal/codegen/goany"
	"github.com/boracomet/go-anything/internal/core"
)

func TestParityDoorReadsFitThePortTypes(t *testing.T) {
	strs := elem(Slice, Type{Kind: Str})
	boxed := elem(Opt, Type{Kind: Int})
	for _, c := range []struct {
		t    Type
		want string
	}{
		{strs, "goany.ReadSlice(r, func(r *goany.Reader) string { return r.String() })"},
		{boxed, "goany.ReadPtr(r, func(r *goany.Reader) int64 { return r.Int() })"},
		{Type{Kind: JSON}, "r.Value()"},
		{elem(Opt, Type{Kind: JSON}), "r.Value()"},
	} {
		if got := goRead(core.LangPython, c.t); got != c.want {
			t.Errorf("%s: %s, want %s", c.t, got, c.want)
		}
	}
	// What those expressions call reads what the writer wrote.
	w := &goany.Writer{}
	goany.WriteSlice(w, []string{"a", "é"}, func(w *goany.Writer, x string) { w.String(x) })
	n := int64(7)
	goany.WritePtr(w, &n, func(w *goany.Writer, x int64) { w.Int(x) })
	goany.WritePtr(w, (*int64)(nil), func(w *goany.Writer, x int64) { w.Int(x) })
	r := goany.NewReader(w.Bytes())
	got := goany.ReadSlice(r, func(r *goany.Reader) string { return r.String() })
	some := goany.ReadPtr(r, func(r *goany.Reader) int64 { return r.Int() })
	none := goany.ReadPtr(r, func(r *goany.Reader) int64 { return r.Int() })
	if err := r.Finish(); err != nil || len(got) != 2 || got[1] != "é" || some == nil || *some != 7 || none != nil {
		t.Fatalf("%q %v %v %v", got, some, none, err)
	}
}

// TestParityDoorAFloatUnderAnUntypedDeclarationKeepsNaNAndInfinities: an untyped declaration is
// goany.Value in the port, written with w.Value; NaN and the infinities cross as their markers
// and read back as the same floats, never as null.
func TestParityDoorAFloatUnderAnUntypedDeclarationKeepsNaNAndInfinities(t *testing.T) {
	if got := goWrite(core.LangTS, Type{Kind: JSON}, "out"); got != "w.Value(out)" {
		t.Fatalf("%s", got)
	}
	if got := goWrite(core.LangPython, Type{Kind: Float}, "out"); got != "w.Float(out)" {
		t.Fatalf("%s", got)
	}
	for _, f := range []float64{math.NaN(), math.Inf(1), math.Inf(-1)} {
		w := &goany.Writer{}
		w.Value(goany.Float(f))
		v := goany.NewReader(w.Bytes()).Value()
		back, ok := v.AsFloat()
		if v.IsNull() || !ok || !(back == f || math.IsNaN(f) && math.IsNaN(back)) {
			t.Errorf("%v came back as %s", f, v)
		}
	}
}

func TestParityDoorWritesFitThePortTypes(t *testing.T) {
	floats := elem(Slice, Type{Kind: Float})
	if got, want := goWrite(core.LangPython, floats, "out"), "goany.WriteSlice(w, out, func(w *goany.Writer, x float64) { w.Float(x) })"; got != want {
		t.Fatalf("%s, want %s", got, want)
	}
	w := &goany.Writer{}
	goany.WriteSlice(w, []float64{1.5, math.Inf(-1)}, func(w *goany.Writer, x float64) { w.Float(x) })
	r := goany.NewReader(w.Bytes())
	if got := goany.ReadSlice(r, func(r *goany.Reader) float64 { return r.Float() }); r.Finish() != nil || len(got) != 2 || got[0] != 1.5 || !math.IsInf(got[1], -1) {
		t.Fatalf("%v", got)
	}
}
