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
