package recording

import (
	"math/big"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// Python's int has no size, and a port's int64 has. The generators draw int64 values, so nothing
// they made told a port that refuses 2^63 from one that takes it: `record` also tries the three
// integers below in every `int` parameter, one at a time.

// wideInts are the integers outside int64: the first one on each side, and 2^64, which does not
// fit a uint64 either.
var wideInts = []string{"9223372036854775808", "-9223372036854775809", "18446744073709551616"}

// wideIntValues are wideInts as the record codec writes them.
func wideIntValues() []jsonv.Value {
	out := make([]jsonv.Value, len(wideInts))
	for i, digits := range wideInts {
		out[i] = marker("$int", jsonv.StringValue(digits))
	}
	return out
}

// wideIntTraps puts each wide integer in each int parameter of a Python function, one at a time
// (rust-anything's `python_wide_int_traps`). The other arguments are those of the first drawn
// argument list that reaches the parameter, since the first list of all may leave out a parameter
// with a default.
func wideIntTraps(params []core.Param, drawn [][]jsonv.Value) [][]jsonv.Value {
	var out [][]jsonv.Value
	for i, p := range params {
		t := paramType(p)
		if t.Kind == codegen.Opt {
			t = *t.Elem
		}
		if p.Rest || t.Kind != codegen.Int && t.Kind != codegen.Big {
			continue
		}
		for _, base := range drawn {
			if len(base) <= i {
				continue
			}
			for _, v := range wideIntValues() {
				args := append([]jsonv.Value(nil), base...)
				args[i] = v
				out = append(out, args)
			}
			break
		}
	}
	return out
}

// NegateInt is an integer with its sign changed, one outside int64 included; false for a value
// that is no integer, and for 0.
func NegateInt(v jsonv.Value) (jsonv.Value, bool) {
	text := v.Literal()
	if inner, ok := v.Get("$int"); ok && len(v.Members()) == 1 {
		text = inner.Str()
	}
	n, ok := new(big.Int).SetString(text, 10)
	if !ok || n.Sign() == 0 {
		return v, false
	}
	n.Neg(n)
	if n.IsInt64() {
		return jsonv.IntValue(n.Int64()), true
	}
	return marker("$int", jsonv.StringValue(n.String())), true
}

// IntBeyondInt64 is the one `when` a known-diffs entry may name: the mismatches of `fn` that come
// from an int64 port meeting an integer outside int64 (harness.explains says which those are).
// IntBeyondI64 is rust-anything's name for it, read as the same.
const (
	IntBeyondInt64 = "int-beyond-int64"
	IntBeyondI64   = "int-beyond-i64"
)

// IsIntBeyondInt64 reports either spelling.
func IsIntBeyondInt64(when string) bool { return when == IntBeyondInt64 || when == IntBeyondI64 }

// IntsBeyondInt64 are the digits of every integer outside int64 anywhere in v, in order: a
// {"$int": digits}, or a bare number a person wrote in --inputs. The keys of a literal
// {"$object": {..}} are data, so one named "$int" is no marker.
func IntsBeyondInt64(v jsonv.Value) []string {
	switch v.Kind() {
	case jsonv.Number:
		if wideDigits(v.Literal()) {
			return []string{v.Literal()}
		}
	case jsonv.Array:
		var out []string
		for _, x := range v.Items() {
			out = append(out, IntsBeyondInt64(x)...)
		}
		return out
	case jsonv.Object:
		m := v.Members()
		if len(m) == 1 && m[0].Key == "$int" {
			if m[0].Value.Kind() == jsonv.String && wideDigits(m[0].Value.Str()) {
				return []string{m[0].Value.Str()}
			}
			return nil
		}
		if len(m) == 1 && m[0].Key == "$object" && m[0].Value.Kind() == jsonv.Object {
			m = m[0].Value.Members()
		}
		var out []string
		for _, x := range m {
			out = append(out, IntsBeyondInt64(x.Value)...)
		}
		return out
	}
	return nil
}

// HoldsIntBeyondInt64 reports an integer outside int64 anywhere in v.
func HoldsIntBeyondInt64(v jsonv.Value) bool { return len(IntsBeyondInt64(v)) > 0 }

// wideDigits reports the decimal digits of an integer outside int64.
func wideDigits(digits string) bool {
	d := strings.TrimPrefix(digits, "-")
	if d == "" || strings.Trim(d, "0123456789") != "" {
		return false
	}
	_, err := strconv.ParseInt(digits, 10, 64)
	return err != nil
}
