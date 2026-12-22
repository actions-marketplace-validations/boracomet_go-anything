package goany

import (
	"math/big"
	"strings"
	"testing"
)

func TestBigIntReadsAnyIntegerAndWritesItBack(t *testing.T) {
	for in, want := range map[string]string{
		`7`:                               `7`,
		`-9007199254740993`:               `-9007199254740993`,
		`18446744073709551616`:            `{"$int":"18446744073709551616"}`,
		`{"$int":"9223372036854775807"}`:  `9223372036854775807`,
		`{"$int":"-9223372036854775809"}`: `{"$int":"-9223372036854775809"}`,
		`2.0`:                             `2`,
	} {
		v, err := Parse([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		n, err := BigInt(v)
		if err != nil {
			t.Errorf("%s: %v", in, err)
			continue
		}
		if got := EncBigInt(n).String(); got != want {
			t.Errorf("%s came back as %s, want %s", in, got, want)
		}
	}
}

func TestBigIntRefusesWhatIsNoInteger(t *testing.T) {
	for _, in := range []string{`2.5`, `"7"`, `true`, `null`, `[1]`, `{"$int":"x"}`, `{"$num":"NaN"}`, `{"$num":"Infinity"}`} {
		v, err := Parse([]byte(in))
		if err != nil {
			t.Fatal(err)
		}
		if n, err := BigInt(v); err == nil || !strings.Contains(err.Error(), "expected an integer") {
			t.Errorf("%s: %v %v", in, n, err)
		}
	}
}

func TestANilBigIntIsNone(t *testing.T) {
	for _, v := range []Value{Null(), Undefined()} {
		if n, err := OptBigInt(v); n != nil || err != nil {
			t.Errorf("%s: %v %v", v, n, err)
		}
	}
	if n, err := OptBigInt(Int(3)); err != nil || n.Cmp(big.NewInt(3)) != 0 {
		t.Errorf("%v %v", n, err)
	}
	if got := EncBigInt(nil); !got.IsNull() {
		t.Error(got)
	}
}
