package goany

import (
	"math"
	"strings"
	"testing"
)

func TestDecodersInferAndRead(t *testing.T) {
	v, err := Parse([]byte(`[["a","b"],{"x":1,"y":2},{"$undefined":true},1.5,{"$num":"-0"},{"$int":"12"},{"$utf16":[104,105]},{"$bytes":[0,255]},{"$path":"a/b"}]`))
	if err != nil {
		t.Fatal(err)
	}
	a := &Args{Positional: v.Items()}
	xs, err := Arg(a, 0, "xs", Slice(String))
	if err != nil || strings.Join(xs, ",") != "a,b" {
		t.Fatalf("xs = %v, %v", xs, err)
	}
	m, err := Arg(a, 1, "m", MapOf(Int64))
	if err != nil || strings.Join(m.Keys(), ",") != "x,y" {
		t.Fatalf("m = %v, %v", m, err)
	}
	p, err := Arg(a, 2, "p", Ptr(Float64))
	if err != nil || p != nil {
		t.Fatalf("p = %v, %v", p, err)
	}
	if f, _ := Arg(a, 3, "f", Float64); f != 1.5 {
		t.Fatal(f)
	}
	if f, _ := Arg(a, 4, "f", Float64); f != 0 || !math.Signbit(f) {
		t.Fatal(f)
	}
	if n, _ := Arg(a, 5, "n", Int64); n != 12 {
		t.Fatal(n)
	}
	if s, _ := Arg(a, 6, "s", String); s != "hi" {
		t.Fatal(s)
	}
	if b, _ := Arg(a, 7, "b", Bytes); len(b) != 2 || b[1] != 255 {
		t.Fatal(b)
	}
	if s, _ := Arg(a, 8, "s", Path); s != "a/b" {
		t.Fatal(s)
	}
	if _, err := Arg(a, 9, "gone", String); err == nil || err.Error() != "TypeError: missing argument 'gone'" {
		t.Fatal(err)
	}
	if _, err := Arg(a, 3, "s", String); err == nil || !strings.HasPrefix(err.Error(), "TypeError: argument 's': expected a string") {
		t.Fatal(err)
	}
	lone, _ := Parse([]byte(`{"$utf16":[55357]}`))
	if _, err := String(lone); err == nil {
		t.Fatal("a lone surrogate decoded")
	}
	// {"$codepoints": ..} (rust-anything #1504): without a surrogate it is a string; with one, a Go
	// string cannot hold it.
	if plain, _ := Parse([]byte(`{"$codepoints":[104,105,128512]}`)); true {
		if s, err := String(plain); err != nil || s != "hi😀" {
			t.Fatalf("%q, %v", s, err)
		}
	}
	for _, bad := range []string{`{"$codepoints":[56320,55296,56320]}`, `{"$codepoints":[1114112]}`, `{"$codepoints":["a"]}`} {
		v, _ := Parse([]byte(bad))
		if _, err := String(v); err == nil {
			t.Errorf("%s decoded", bad)
		}
	}
}

func TestEncodersKeepFloatsAndOrder(t *testing.T) {
	for f, want := range map[float64]string{1: "1.0", 0.5: "0.5", 1e21: "1e+21", math.NaN(): `{"$num":"NaN"}`, math.Inf(-1): `{"$num":"-Infinity"}`, math.Copysign(0, -1): `{"$num":"-0"}`} {
		if got := Float(f).String(); got != want {
			t.Errorf("Float(%v) = %s, want %s", f, got, want)
		}
	}
	m := NewMap[int64]()
	m.Set("b", 1)
	m.Set("a", 2)
	m.Set("b", 3)
	m.Delete("zz")
	if got := EncMap(EncInt)(m).String(); got != `{"b":3,"a":2}` {
		t.Errorf("map = %s", got)
	}
	m.Delete("b")
	if got := EncMap(EncInt)(m).String(); got != `{"a":2}` {
		t.Errorf("map after delete = %s", got)
	}
	if got := EncPtr(EncString, Undefined())(nil).String(); got != `{"$undefined":true}` {
		t.Error(got)
	}
}

func TestServe(t *testing.T) {
	funcs := map[string]Func{
		"twice": func(a *Args) Answer {
			n, err := Arg(a, 0, "n", Int64)
			if err != nil {
				return Fail(err)
			}
			ans := Return(Int(n*2), nil)
			ans.After("n", Int(n))
			ans.Print("hi\n")
			return ans
		},
		"boom": func(a *Args) Answer { panic("go-anything: not ported: boom") },
	}
	if got := string(Serve([]byte(`{"fn":"twice","args":[],"kwargs":{"n":4}}`), funcs)); got != `{"ok":8,"args_after":{"n":4},"stdout":"hi\n"}` {
		t.Error(got)
	}
	if got := string(Serve([]byte(`{"fn":"twice","args":["x"]}`), funcs)); !strings.HasPrefix(got, `{"error":"TypeError: argument 'n'`) {
		t.Error(got)
	}
	if got := string(Serve([]byte(`{"fn":"boom","args":[]}`), funcs)); got != `{"panic":"go-anything: not ported: boom"}` {
		t.Error(got)
	}
	if got := string(Serve([]byte(`{"fn":"nope","args":[]}`), funcs)); !strings.HasPrefix(got, `{"panic":"go-anything: no function`) {
		t.Error(got)
	}
}

// matches_js_indexing (rust-anything's utf16.rs).
func TestUTF16HelpersMatchJSIndexing(t *testing.T) {
	s := Units("a👍b")
	if len(s) != 4 || IndexOf(s, Units("b"), 0) != 3 || LastIndexOf(s, Units("a")) != 0 || SliceText(s, 3, 4) != "b" {
		t.Fatal(s)
	}
	if IndexOf(s, Units("z"), 0) != -1 || IndexOf(s, nil, 9) != 4 || LastIndexOf(s, nil) != 4 {
		t.Fatal("not found or empty needle")
	}
	// A cut surrogate pair: JS keeps the half, SliceUnits too, SliceText cannot.
	if half := SliceUnits(Units("😀"), 0, 1); len(half) != 1 || half[0] != 0xD83D {
		t.Fatal(half)
	}
	if SliceText(Units("😀"), 0, 1) != "�" || ByteOffset("a👍b", 3) != 5 || UTF16Offset("a👍b", 5) != 3 {
		t.Fatal("slice or offsets")
	}
	if got := UTF16String(SliceUnits(Units("😀"), 0, 1)).String(); got != `{"$utf16":[55357]}` {
		t.Fatal(got)
	}
	if got := UTF16String(Units("a😀")).String(); got != `"a😀"` {
		t.Fatal(got)
	}
	if u, ok := StringUnits(UTF16String([]uint16{97, 0xDC00})); !ok || len(u) != 2 || u[1] != 0xDC00 {
		t.Fatal(u, ok)
	}
}

func TestUnsignedIntegersKeepTheirRange(t *testing.T) {
	for text, want := range map[string]uint64{"0": 0, "18446744073709551615": math.MaxUint64, `{"$int":"11400714819323198485"}`: 11400714819323198485, "3.0": 3} {
		v, _ := Parse([]byte(text))
		if n, err := Uint64(v); err != nil || n != want {
			t.Errorf("%s: %d %v", text, n, err)
		}
	}
	for _, text := range []string{"-1", "18446744073709551616", "1.5", `"1"`} {
		v, _ := Parse([]byte(text))
		if n, err := Uint64(v); err == nil {
			t.Errorf("%s read as %d", text, n)
		}
	}
	if got := EncUint(math.MaxUint64).String(); got != "18446744073709551615" {
		t.Fatal(got)
	}
}

func TestPathsAndDictsThatJSONCannotHold(t *testing.T) {
	odd := "bad-\xff.txt"
	enc := EncPath(odd)
	if enc.String() != `{"$path":{"$bytes":[98,97,100,45,255,46,116,120,116]}}` {
		t.Fatal(enc)
	}
	if p, err := Path(enc); err != nil || p != odd {
		t.Fatal(p, err)
	}
	if EncPath("a/b").String() != `{"$path":"a/b"}` {
		t.Fatal(EncPath("a/b"))
	}
	v, _ := Parse([]byte(`{"$dict":[["a",1],["b",2]]}`))
	m, err := MapOf(Int64)(v)
	if err != nil || strings.Join(m.Keys(), ",") != "a,b" {
		t.Fatal(m, err)
	}
	v, _ = Parse([]byte(`{"$dict":[[{"$utf16":[56553]},1]]}`))
	if _, err := MapOf(Int64)(v); err == nil || !strings.HasSuffix(err.Error(), "the string holds a lone surrogate, which a Go string cannot hold") {
		t.Fatal(err)
	}
}
