// Package port is the Go port of `colorsys.py` (CPython 3.14, Lib/colorsys.py, PSF License 2.0).
//
// colorsys has no type hints, and Python callers pass ints as often as floats. An int stays an
// int through `+`, `-`, `*`, `%` and comes back out as one (`hsv_to_rgb(0, 0, 7)` is
// `(7, 7, 7)`), while `/` always gives a float, and the constants in the formulas are floats, so
// most results are floats. The port therefore computes with `pval`, Python's value model as far
// as these six functions meet it (int, float, bool, str, list, dict, None), and answers the
// wrong types the way Python does, because callers see those errors too.
//
// Floats follow CPython's order of operations exactly. `%` on floats is Python's floored
// remainder, not Go's math.Mod: the result takes the sign of the divisor.
package port

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"strconv"
	"strings"

	"colorsys_go/goany"
)

const (
	oneThird = 1.0 / 3.0
	oneSixth = 1.0 / 6.0
	twoThird = 2.0 / 3.0
)

// kind is the Python type of a value.
type kind uint8

const (
	kNone kind = iota
	kBool
	kInt
	kFloat
	kStr
	kList
	kDict
)

// pval is a value as Python sees it. Only the field its kind needs is set; a dict keeps the
// decoded value, since the functions only hand it back unchanged.
type pval struct {
	k    kind
	b    bool
	i    *big.Int
	f    float64
	s    string
	list []pval
	raw  goany.Value
}

func none() pval              { return pval{k: kNone} }
func boolean(b bool) pval     { return pval{k: kBool, b: b} }
func integer(i *big.Int) pval { return pval{k: kInt, i: i} }
func real(f float64) pval     { return pval{k: kFloat, f: f} }
func text(s string) pval      { return pval{k: kStr, s: s} }

// typeName is `type(x).__name__`.
func (v pval) typeName() string {
	switch v.k {
	case kNone:
		return "NoneType"
	case kBool:
		return "bool"
	case kInt:
		return "int"
	case kFloat:
		return "float"
	case kStr:
		return "str"
	case kList:
		return "list"
	}
	return "dict"
}

func (v pval) isNum() bool { return v.k == kBool || v.k == kInt || v.k == kFloat }
func (v pval) isInt() bool { return v.k == kBool || v.k == kInt }

// intValue is an int or a bool as an unbounded integer.
func (v pval) intValue() *big.Int {
	if v.k == kBool {
		if v.b {
			return big.NewInt(1)
		}
		return new(big.Int)
	}
	return v.i
}

// asFloat is `float(x)`, which overflows for an int too large for a double.
func (v pval) asFloat() (float64, error) {
	if v.k == kFloat {
		return v.f, nil
	}
	i := v.intValue()
	if i.IsInt64() {
		return float64(i.Int64()), nil
	}
	f, _ := new(big.Float).SetInt(i).Float64()
	if math.IsInf(f, 0) {
		return 0, errors.New("OverflowError: int too large to convert to float")
	}
	return f, nil
}

// floatLoose is asFloat without the overflow error: an int too large for a double becomes an
// infinity, which is all a comparison against an infinity needs.
func (v pval) floatLoose() float64 {
	if v.k != kFloat {
		f, _ := new(big.Float).SetInt(v.intValue()).Float64()
		return f
	}
	return v.f
}

// decode reads a wire value as Python sees it. A number written without a fraction or an
// exponent is an int; the markers stand for the floats JSON lacks.
func decode(v goany.Value) pval {
	switch v.Kind() {
	case goany.KindNull:
		return pval{k: kNone, raw: v}
	case goany.KindBool:
		b, _ := v.AsBool()
		return boolean(b)
	case goany.KindString:
		s, _ := v.AsString()
		return text(s)
	case goany.KindArray:
		items := v.Items()
		out := make([]pval, len(items))
		for i, item := range items {
			out[i] = decode(item)
		}
		return pval{k: kList, list: out, raw: v}
	case goany.KindNumber:
		lit := v.Literal()
		if !strings.ContainsAny(lit, ".eE") {
			if i, ok := new(big.Int).SetString(lit, 10); ok {
				return integer(i)
			}
		}
		f, err := strconv.ParseFloat(lit, 64)
		if err != nil {
			// The wire writes only number literals; anything else is not one of these functions'
			// numbers, and NaN is what Python's float("...") would not give, but no caller sends it.
			f = math.NaN()
		}
		return real(f)
	}
	if v.IsUndefined() {
		return none()
	}
	if members := v.Members(); len(members) == 1 {
		switch members[0].Key {
		case "$num":
			if f, err := goany.Float64(v); err == nil {
				return real(f)
			}
		case "$float":
			if lit, ok := members[0].Value.AsString(); ok {
				if f, err := strconv.ParseFloat(lit, 64); err == nil {
					return real(f)
				}
			}
		case "$int":
			if lit, ok := members[0].Value.AsString(); ok {
				if i, ok := new(big.Int).SetString(lit, 10); ok {
					return integer(i)
				}
			}
		}
	}
	return pval{k: kDict, raw: v}
}

// encode is the value as the caller's runtime should see it. A float is written with a decimal
// point or an exponent so Python gets a float and not an int; an int beyond 2^53 travels as the
// `$int` marker, as `record` writes one.
func encode(v pval) goany.Value {
	switch v.k {
	case kNone:
		return goany.Null()
	case kBool:
		return goany.Bool(v.b)
	case kInt:
		if v.i.IsInt64() {
			return goany.Int(v.i.Int64())
		}
		return goany.Object(goany.Member{Key: "$int", Value: goany.Str(v.i.String())})
	case kFloat:
		return goany.Float(v.f)
	case kStr:
		return goany.Str(v.s)
	case kList:
		items := make([]goany.Value, len(v.list))
		for i, item := range v.list {
			items[i] = encode(item)
		}
		return goany.Array(items...)
	}
	return v.raw
}

// tuple is the `(a, b, c)` the original returns.
func tuple(a, b, c pval) goany.Value {
	return goany.Object(goany.Member{Key: "$tuple", Value: goany.Array(encode(a), encode(b), encode(c))})
}

// unsupported is Python's message for an operator it has no use for with these types.
func unsupported(op string, a, b pval) error {
	return fmt.Errorf("TypeError: unsupported operand type(s) for %s: '%s' and '%s'", op, a.typeName(), b.typeName())
}

func add(a, b pval) (pval, error) {
	switch {
	case a.isNum() && b.isNum():
		if a.isInt() && b.isInt() {
			return integer(new(big.Int).Add(a.intValue(), b.intValue())), nil
		}
		x, err := a.asFloat()
		if err != nil {
			return pval{}, err
		}
		y, err := b.asFloat()
		if err != nil {
			return pval{}, err
		}
		return real(x + y), nil
	case a.k == kStr && b.k == kStr:
		return text(a.s + b.s), nil
	case a.k == kList && b.k == kList:
		items := make([]pval, 0, len(a.list)+len(b.list))
		items = append(items, a.list...)
		items = append(items, b.list...)
		return pval{k: kList, list: items}, nil
	case a.k == kStr:
		return pval{}, fmt.Errorf("TypeError: can only concatenate str (not \"%s\") to str", b.typeName())
	case a.k == kList:
		return pval{}, fmt.Errorf("TypeError: can only concatenate list (not \"%s\") to list", b.typeName())
	}
	return pval{}, unsupported("+", a, b)
}

func sub(a, b pval) (pval, error) {
	if !a.isNum() || !b.isNum() {
		return pval{}, unsupported("-", a, b)
	}
	if a.isInt() && b.isInt() {
		return integer(new(big.Int).Sub(a.intValue(), b.intValue())), nil
	}
	x, err := a.asFloat()
	if err != nil {
		return pval{}, err
	}
	y, err := b.asFloat()
	if err != nil {
		return pval{}, err
	}
	return real(x - y), nil
}

// repeat is `seq * n`.
func repeat(seq pval, n *big.Int) pval {
	count := int64(0)
	if n.IsInt64() {
		count = n.Int64()
	} else if n.Sign() > 0 {
		// Python would build an enormous value; the recordings never ask for one.
		count = 1 << 20
	}
	if count < 0 {
		count = 0
	}
	if seq.k == kStr {
		return text(strings.Repeat(seq.s, int(count)))
	}
	items := make([]pval, 0, len(seq.list)*int(count))
	for i := int64(0); i < count; i++ {
		items = append(items, seq.list...)
	}
	return pval{k: kList, list: items}
}

func mul(a, b pval) (pval, error) {
	switch {
	case a.isNum() && b.isNum():
		if a.isInt() && b.isInt() {
			return integer(new(big.Int).Mul(a.intValue(), b.intValue())), nil
		}
		x, err := a.asFloat()
		if err != nil {
			return pval{}, err
		}
		y, err := b.asFloat()
		if err != nil {
			return pval{}, err
		}
		return real(x * y), nil
	case (a.k == kStr || a.k == kList) && b.isNum():
		if !b.isInt() {
			return pval{}, fmt.Errorf("TypeError: can't multiply sequence by non-int of type '%s'", b.typeName())
		}
		return repeat(a, b.intValue()), nil
	case a.isNum() && (b.k == kStr || b.k == kList):
		if !a.isInt() {
			return pval{}, fmt.Errorf("TypeError: can't multiply sequence by non-int of type '%s'", a.typeName())
		}
		return repeat(b, a.intValue()), nil
	case (a.k == kStr || a.k == kList) && (b.k == kStr || b.k == kList):
		return pval{}, fmt.Errorf("TypeError: can't multiply sequence by non-int of type '%s'", b.typeName())
	}
	return pval{}, unsupported("*", a, b)
}

func truediv(a, b pval) (pval, error) {
	if !a.isNum() || !b.isNum() {
		return pval{}, unsupported("/", a, b)
	}
	// Python 3.14 says "division by zero" for floats as well as ints.
	if c, ordered := numCmp(b, real(0)); ordered && c == 0 {
		return pval{}, errors.New("ZeroDivisionError: division by zero")
	}
	x, err := a.asFloat()
	if err != nil {
		return pval{}, err
	}
	y, err := b.asFloat()
	if err != nil {
		return pval{}, err
	}
	return real(x / y), nil
}

func modulo(a, b pval) (pval, error) {
	if !a.isNum() || !b.isNum() {
		return pval{}, unsupported("%", a, b)
	}
	if c, ordered := numCmp(b, real(0)); ordered && c == 0 {
		return pval{}, errors.New("ZeroDivisionError: division by zero")
	}
	if a.isInt() && b.isInt() {
		x, y := a.intValue(), b.intValue()
		r := new(big.Int).Rem(x, y)
		if r.Sign() != 0 && (r.Sign() < 0) != (y.Sign() < 0) {
			r.Add(r, y)
		}
		return integer(r), nil
	}
	x, err := a.asFloat()
	if err != nil {
		return pval{}, err
	}
	y, err := b.asFloat()
	if err != nil {
		return pval{}, err
	}
	m := math.Mod(x, y)
	if m != 0 {
		if (m < 0) != (y < 0) {
			m += y
		}
		return real(m), nil
	}
	return real(math.Copysign(0, y)), nil
}

// numCmp orders two numbers as Python does; ordered is false when either is NaN.
func numCmp(a, b pval) (int, bool) {
	if (a.k == kFloat && math.IsNaN(a.f)) || (b.k == kFloat && math.IsNaN(b.f)) {
		return 0, false
	}
	if a.isInt() && b.isInt() {
		return a.intValue().Cmp(b.intValue()), true
	}
	if a.k == kFloat && math.IsInf(a.f, 0) || b.k == kFloat && math.IsInf(b.f, 0) {
		x, y := a.floatLoose(), b.floatLoose()
		switch {
		case x < y:
			return -1, true
		case x > y:
			return 1, true
		}
		return 0, true
	}
	x := new(big.Rat)
	if a.isInt() {
		x.SetInt(a.intValue())
	} else {
		x.SetFloat64(a.f)
	}
	y := new(big.Rat)
	if b.isInt() {
		y.SetInt(b.intValue())
	} else {
		y.SetFloat64(b.f)
	}
	return x.Cmp(y), true
}

// equal is `a == b`, which never raises in Python.
func equal(a, b pval) bool {
	if a.isNum() && b.isNum() {
		c, ordered := numCmp(a, b)
		return ordered && c == 0
	}
	if a.k != b.k {
		return false
	}
	switch a.k {
	case kNone:
		return true
	case kStr:
		return a.s == b.s
	case kList:
		if len(a.list) != len(b.list) {
			return false
		}
		for i := range a.list {
			if !equal(a.list[i], b.list[i]) {
				return false
			}
		}
		return true
	case kDict:
		return goany.Equal(a.raw, b.raw)
	}
	return false
}

// listCmp compares two lists element by element, as CPython does; an element that cannot be
// ordered raises with `<`, whatever the outer operator was.
func listCmp(a, b pval) (int, error) {
	n := len(a.list)
	if len(b.list) < n {
		n = len(b.list)
	}
	for i := 0; i < n; i++ {
		if equal(a.list[i], b.list[i]) {
			continue
		}
		less, err := order("<", a.list[i], b.list[i])
		if err != nil {
			return 0, err
		}
		if less {
			return -1, nil
		}
		return 1, nil
	}
	switch {
	case len(a.list) < len(b.list):
		return -1, nil
	case len(a.list) > len(b.list):
		return 1, nil
	}
	return 0, nil
}

// order is one of Python's `<`, `>` and `<=` comparisons.
func order(op string, a, b pval) (bool, error) {
	switch {
	case a.isNum() && b.isNum():
		c, ordered := numCmp(a, b)
		if !ordered {
			return false, nil
		}
		switch op {
		case "<":
			return c < 0, nil
		case ">":
			return c > 0, nil
		}
		return c <= 0, nil
	case a.k == kStr && b.k == kStr:
		switch op {
		case "<":
			return a.s < b.s, nil
		case ">":
			return a.s > b.s, nil
		}
		return a.s <= b.s, nil
	case a.k == kList && b.k == kList:
		c, err := listCmp(a, b)
		if err != nil {
			return false, err
		}
		switch op {
		case "<":
			return c < 0, nil
		case ">":
			return c > 0, nil
		}
		return c <= 0, nil
	}
	return false, fmt.Errorf("TypeError: '%s' not supported between instances of '%s' and '%s'", op, a.typeName(), b.typeName())
}

// pyMax and pyMin are Python's `max(a, b, c)` and `min(a, b, c)`: the first value no later value
// beats, so a NaN or a wrong type shows up where Python's comparison would raise.
func pyMax(values ...pval) (pval, error) {
	m := values[0]
	for _, v := range values[1:] {
		gt, err := order(">", v, m)
		if err != nil {
			return pval{}, err
		}
		if gt {
			m = v
		}
	}
	return m, nil
}

func pyMin(values ...pval) (pval, error) {
	m := values[0]
	for _, v := range values[1:] {
		lt, err := order("<", v, m)
		if err != nil {
			return pval{}, err
		}
		if lt {
			m = v
		}
	}
	return m, nil
}

// hue is the shared tail of rgb_to_hls and rgb_to_hsv.
func hue(r, g, b, maxc, rangec pval) (pval, error) {
	dr, err := sub(maxc, r)
	if err != nil {
		return pval{}, err
	}
	rc, err := truediv(dr, rangec)
	if err != nil {
		return pval{}, err
	}
	dg, err := sub(maxc, g)
	if err != nil {
		return pval{}, err
	}
	gc, err := truediv(dg, rangec)
	if err != nil {
		return pval{}, err
	}
	db, err := sub(maxc, b)
	if err != nil {
		return pval{}, err
	}
	bc, err := truediv(db, rangec)
	if err != nil {
		return pval{}, err
	}
	var h pval
	switch {
	case equal(r, maxc):
		h, err = sub(bc, gc)
	case equal(g, maxc):
		h, err = func() (pval, error) {
			x, err := add(real(2.0), rc)
			if err != nil {
				return pval{}, err
			}
			return sub(x, bc)
		}()
	default:
		h, err = func() (pval, error) {
			x, err := add(real(4.0), gc)
			if err != nil {
				return pval{}, err
			}
			return sub(x, rc)
		}()
	}
	if err != nil {
		return pval{}, err
	}
	scaled, err := truediv(h, real(6.0))
	if err != nil {
		return pval{}, err
	}
	return modulo(scaled, real(1.0))
}

// RgbToYiq is the port of `rgb_to_yiq` (colorsys.py:40).
func RgbToYiq(r goany.Value, g goany.Value, b goany.Value) (goany.Value, error) {
	rv, gv, bv := decode(r), decode(g), decode(b)
	a, err := mul(real(0.30), rv)
	if err != nil {
		return goany.Null(), err
	}
	c, err := mul(real(0.59), gv)
	if err != nil {
		return goany.Null(), err
	}
	y, err := add(a, c)
	if err != nil {
		return goany.Null(), err
	}
	d, err := mul(real(0.11), bv)
	if err != nil {
		return goany.Null(), err
	}
	y, err = add(y, d)
	if err != nil {
		return goany.Null(), err
	}

	rd, err := sub(rv, y)
	if err != nil {
		return goany.Null(), err
	}
	bd, err := sub(bv, y)
	if err != nil {
		return goany.Null(), err
	}
	e, err := mul(real(0.74), rd)
	if err != nil {
		return goany.Null(), err
	}
	f, err := mul(real(0.27), bd)
	if err != nil {
		return goany.Null(), err
	}
	i, err := sub(e, f)
	if err != nil {
		return goany.Null(), err
	}
	hh, err := mul(real(0.48), rd)
	if err != nil {
		return goany.Null(), err
	}
	k, err := mul(real(0.41), bd)
	if err != nil {
		return goany.Null(), err
	}
	q, err := add(hh, k)
	if err != nil {
		return goany.Null(), err
	}
	return tuple(y, i, q), nil
}

// YiqToRgb is the port of `yiq_to_rgb` (colorsys.py:46). The clamps turn every result into a
// float only when the value crossed one; otherwise an int makes it through, as Python lets it.
func YiqToRgb(y goany.Value, i goany.Value, q goany.Value) (goany.Value, error) {
	yv, iv, qv := decode(y), decode(i), decode(q)
	// y + 0.9468822170900693*i + 0.6235565819861433*q, left to right, so a wrong type shows up
	// where Python's evaluation would reach it.
	a, err := mul(real(0.9468822170900693), iv)
	if err != nil {
		return goany.Null(), err
	}
	r, err := add(yv, a)
	if err != nil {
		return goany.Null(), err
	}
	b, err := mul(real(0.6235565819861433), qv)
	if err != nil {
		return goany.Null(), err
	}
	r, err = add(r, b)
	if err != nil {
		return goany.Null(), err
	}

	c, err := mul(real(0.27478764629897834), iv)
	if err != nil {
		return goany.Null(), err
	}
	g, err := sub(yv, c)
	if err != nil {
		return goany.Null(), err
	}
	d, err := mul(real(0.6356910791873801), qv)
	if err != nil {
		return goany.Null(), err
	}
	g, err = sub(g, d)
	if err != nil {
		return goany.Null(), err
	}

	e, err := mul(real(1.1085450346420322), iv)
	if err != nil {
		return goany.Null(), err
	}
	bb, err := sub(yv, e)
	if err != nil {
		return goany.Null(), err
	}
	f, err := mul(real(1.7090069284064666), qv)
	if err != nil {
		return goany.Null(), err
	}
	bb, err = add(bb, f)
	if err != nil {
		return goany.Null(), err
	}

	if clamp, err := clampLow(r); err != nil {
		return goany.Null(), err
	} else {
		r = clamp
	}
	if clamp, err := clampLow(g); err != nil {
		return goany.Null(), err
	} else {
		g = clamp
	}
	if clamp, err := clampLow(bb); err != nil {
		return goany.Null(), err
	} else {
		bb = clamp
	}
	if clamp, err := clampHigh(r); err != nil {
		return goany.Null(), err
	} else {
		r = clamp
	}
	if clamp, err := clampHigh(g); err != nil {
		return goany.Null(), err
	} else {
		g = clamp
	}
	if clamp, err := clampHigh(bb); err != nil {
		return goany.Null(), err
	} else {
		bb = clamp
	}
	return tuple(r, g, bb), nil
}

// clampLow is Python's `if v < 0.0: v = 0.0`.
func clampLow(v pval) (pval, error) {
	lt, err := order("<", v, real(0.0))
	if err != nil {
		return pval{}, err
	}
	if lt {
		return real(0.0), nil
	}
	return v, nil
}

// clampHigh is Python's `if v > 1.0: v = 1.0`.
func clampHigh(v pval) (pval, error) {
	gt, err := order(">", v, real(1.0))
	if err != nil {
		return pval{}, err
	}
	if gt {
		return real(1.0), nil
	}
	return v, nil
}

// RgbToHls is the port of `rgb_to_hls` (colorsys.py:75).
func RgbToHls(r goany.Value, g goany.Value, b goany.Value) (goany.Value, error) {
	rv, gv, bv := decode(r), decode(g), decode(b)
	maxc, err := pyMax(rv, gv, bv)
	if err != nil {
		return goany.Null(), err
	}
	minc, err := pyMin(rv, gv, bv)
	if err != nil {
		return goany.Null(), err
	}
	sumc, err := add(maxc, minc)
	if err != nil {
		return goany.Null(), err
	}
	rangec, err := sub(maxc, minc)
	if err != nil {
		return goany.Null(), err
	}
	l, err := truediv(sumc, real(2.0))
	if err != nil {
		return goany.Null(), err
	}
	if equal(minc, maxc) {
		return tuple(real(0.0), l, real(0.0)), nil
	}
	var s pval
	if low, err := order("<=", l, real(0.5)); err != nil {
		return goany.Null(), err
	} else if low {
		if s, err = truediv(rangec, sumc); err != nil {
			return goany.Null(), err
		}
	} else {
		// 2.0-maxc-minc, not 2.0-sumc: gh-106498.
		den, err := sub(real(2.0), maxc)
		if err != nil {
			return goany.Null(), err
		}
		den, err = sub(den, minc)
		if err != nil {
			return goany.Null(), err
		}
		if s, err = truediv(rangec, den); err != nil {
			return goany.Null(), err
		}
	}
	h, err := hue(rv, gv, bv, maxc, rangec)
	if err != nil {
		return goany.Null(), err
	}
	return tuple(h, l, s), nil
}

// HlsToRgb is the port of `hls_to_rgb` (colorsys.py:99).
func HlsToRgb(h goany.Value, l goany.Value, s goany.Value) (goany.Value, error) {
	hv, lv, sv := decode(h), decode(l), decode(s)
	if equal(sv, real(0.0)) {
		return tuple(lv, lv, lv), nil
	}
	var m2 pval
	if low, err := order("<=", lv, real(0.5)); err != nil {
		return goany.Null(), err
	} else if low {
		one, err := add(real(1.0), sv)
		if err != nil {
			return goany.Null(), err
		}
		if m2, err = mul(lv, one); err != nil {
			return goany.Null(), err
		}
	} else {
		sum, err := add(lv, sv)
		if err != nil {
			return goany.Null(), err
		}
		prod, err := mul(lv, sv)
		if err != nil {
			return goany.Null(), err
		}
		if m2, err = sub(sum, prod); err != nil {
			return goany.Null(), err
		}
	}
	twoL, err := mul(real(2.0), lv)
	if err != nil {
		return goany.Null(), err
	}
	m1, err := sub(twoL, m2)
	if err != nil {
		return goany.Null(), err
	}
	up, err := add(hv, real(oneThird))
	if err != nil {
		return goany.Null(), err
	}
	r, err := v(m1, m2, up)
	if err != nil {
		return goany.Null(), err
	}
	g, err := v(m1, m2, hv)
	if err != nil {
		return goany.Null(), err
	}
	down, err := sub(hv, real(oneThird))
	if err != nil {
		return goany.Null(), err
	}
	b, err := v(m1, m2, down)
	if err != nil {
		return goany.Null(), err
	}
	return tuple(r, g, b), nil
}

// v is `_v` (colorsys.py:109).
func v(m1, m2, hue pval) (pval, error) {
	hue, err := modulo(hue, real(1.0))
	if err != nil {
		return pval{}, err
	}
	low, err := order("<", hue, real(oneSixth))
	if err != nil {
		return pval{}, err
	}
	if low {
		d, err := sub(m2, m1)
		if err != nil {
			return pval{}, err
		}
		x, err := mul(d, hue)
		if err != nil {
			return pval{}, err
		}
		six, err := mul(x, real(6.0))
		if err != nil {
			return pval{}, err
		}
		return add(m1, six)
	}
	mid, err := order("<", hue, real(0.5))
	if err != nil {
		return pval{}, err
	}
	if mid {
		return m2, nil
	}
	high, err := order("<", hue, real(twoThird))
	if err != nil {
		return pval{}, err
	}
	if high {
		d, err := sub(m2, m1)
		if err != nil {
			return pval{}, err
		}
		left, err := sub(real(twoThird), hue)
		if err != nil {
			return pval{}, err
		}
		x, err := mul(d, left)
		if err != nil {
			return pval{}, err
		}
		six, err := mul(x, real(6.0))
		if err != nil {
			return pval{}, err
		}
		return add(m1, six)
	}
	return m1, nil
}

// RgbToHsv is the port of `rgb_to_hsv` (colorsys.py:125).
func RgbToHsv(r goany.Value, g goany.Value, b goany.Value) (goany.Value, error) {
	rv, gv, bv := decode(r), decode(g), decode(b)
	maxc, err := pyMax(rv, gv, bv)
	if err != nil {
		return goany.Null(), err
	}
	minc, err := pyMin(rv, gv, bv)
	if err != nil {
		return goany.Null(), err
	}
	rangec, err := sub(maxc, minc)
	if err != nil {
		return goany.Null(), err
	}
	if equal(minc, maxc) {
		return tuple(real(0.0), real(0.0), maxc), nil
	}
	s, err := truediv(rangec, maxc)
	if err != nil {
		return goany.Null(), err
	}
	h, err := hue(rv, gv, bv, maxc, rangec)
	if err != nil {
		return goany.Null(), err
	}
	return tuple(h, s, maxc), nil
}

// HsvToRgb is the port of `hsv_to_rgb` (colorsys.py:145).
func HsvToRgb(h goany.Value, s goany.Value, vv goany.Value) (goany.Value, error) {
	hv, sv, vv2 := decode(h), decode(s), decode(vv)
	if equal(sv, real(0.0)) {
		return tuple(vv2, vv2, vv2), nil
	}
	scaled, err := mul(hv, real(6.0))
	if err != nil {
		return goany.Null(), err
	}
	// i = int(h*6.0): truncation toward zero, and Python's own errors.
	fscaled, err := scaled.asFloat()
	if err != nil {
		return goany.Null(), err
	}
	if math.IsNaN(fscaled) {
		return goany.Null(), errors.New("ValueError: cannot convert float NaN to integer")
	}
	if math.IsInf(fscaled, 0) {
		return goany.Null(), errors.New("OverflowError: cannot convert float infinity to integer")
	}
	i, _ := new(big.Float).SetFloat64(fscaled).Int(nil)
	fr, err := sub(scaled, integer(i))
	if err != nil {
		return goany.Null(), err
	}
	oneS, err := sub(real(1.0), sv)
	if err != nil {
		return goany.Null(), err
	}
	p, err := mul(vv2, oneS)
	if err != nil {
		return goany.Null(), err
	}
	sf, err := mul(sv, fr)
	if err != nil {
		return goany.Null(), err
	}
	oneSf, err := sub(real(1.0), sf)
	if err != nil {
		return goany.Null(), err
	}
	q, err := mul(vv2, oneSf)
	if err != nil {
		return goany.Null(), err
	}
	oneF, err := sub(real(1.0), fr)
	if err != nil {
		return goany.Null(), err
	}
	sof, err := mul(sv, oneF)
	if err != nil {
		return goany.Null(), err
	}
	oneSof, err := sub(real(1.0), sof)
	if err != nil {
		return goany.Null(), err
	}
	t, err := mul(vv2, oneSof)
	if err != nil {
		return goany.Null(), err
	}
	// Python's `i % 6` on an int is never negative.
	i.Mod(i, big.NewInt(6))
	switch i.Int64() {
	case 0:
		return tuple(vv2, t, p), nil
	case 1:
		return tuple(q, vv2, p), nil
	case 2:
		return tuple(p, vv2, t), nil
	case 3:
		return tuple(p, q, vv2), nil
	case 4:
		return tuple(t, p, vv2), nil
	}
	return tuple(vv2, p, q), nil
}
