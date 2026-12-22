package goany

import (
	"fmt"
	"math"
	"math/big"
)

// This file is in a port module whose port takes or returns a *big.Int (the manifest's `pyint`):
// an integer of any size, as Python's int is.

// BigInt reads an integer of any size: a literal with no fraction, or {"$int": digits}.
func BigInt(v Value) (*big.Int, error) {
	text := v.text
	if inner, ok := v.marker("$int"); ok && inner.kind == KindString {
		text = inner.text
	} else if v.kind != KindNumber {
		return nil, fmt.Errorf("expected an integer, got %s", describe(v))
	}
	if n, ok := new(big.Int).SetString(text, 10); ok {
		return n, nil
	}
	// A whole float (`2.0`, `1e3`), as Int64 reads one.
	if f, err := Float64(v); err == nil && f == math.Trunc(f) && !math.IsInf(f, 0) {
		n, _ := big.NewFloat(f).Int(nil)
		return n, nil
	}
	return nil, fmt.Errorf("expected an integer, got %s", text)
}

// OptBigInt reads null or undefined as nil, and an integer as BigInt does.
func OptBigInt(v Value) (*big.Int, error) {
	if v.IsNull() || v.IsUndefined() {
		return nil, nil
	}
	return BigInt(v)
}

// EncBigInt writes an integer: a number when it fits int64, {"$int": digits} when it does not, and
// null for nil, which a port returns for None.
func EncBigInt(n *big.Int) Value {
	switch {
	case n == nil:
		return Null()
	case n.IsInt64():
		return Int(n.Int64())
	}
	return Object(Member{"$int", Str(n.String())})
}
