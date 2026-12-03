// Ports what ECMA-262 (as V8 implements it) specifies for Number.prototype.toFixed,
// toExponential, toPrecision and toString(radix), parseInt and parseFloat: the builtins
// getStaticValue of @eslint-community/eslint-utils 4.10.1 may call (its callAllowed set).
// Decimal digits are computed from the double's exact value.

package eslintutils

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"eslintgo/jsval"
)

// thisNumberValue is thisNumberValue(this).
func thisNumberValue(this any) float64 {
	switch x := this.(type) {
	case float64:
		return x
	case *builtinObj:
		if x == numberPrototype {
			return 0
		}
	}
	throwJS("TypeError")
	return 0
}

func pow10(e int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(e)), nil)
}

// scaled returns x * 10^k exactly.
func scaled(x float64, k int) *big.Rat {
	r := new(big.Rat).SetFloat64(x)
	if k >= 0 {
		return r.Mul(r, new(big.Rat).SetInt(pow10(k)))
	}
	return r.Quo(r, new(big.Rat).SetInt(pow10(-k)))
}

// roundHalfUp is floor(r + 1/2): the nearest integer, the larger one on a tie.
func roundHalfUp(r *big.Rat) *big.Int {
	t := new(big.Rat).Add(r, big.NewRat(1, 2))
	q := new(big.Int).Quo(t.Num(), t.Denom()) // t >= 0
	return q
}

// floorLog10 is floor(log10(x)) for a finite x > 0, exactly.
func floorLog10(x float64) int {
	e := int(math.Floor(math.Log10(x)))
	r := new(big.Rat).SetFloat64(x)
	for scaledPow(e).Cmp(r) > 0 {
		e--
	}
	for scaledPow(e+1).Cmp(r) <= 0 {
		e++
	}
	return e
}

func scaledPow(e int) *big.Rat {
	if e >= 0 {
		return new(big.Rat).SetInt(pow10(e))
	}
	return new(big.Rat).SetFrac(big.NewInt(1), pow10(-e))
}

// digitsAndExponent returns n (p digits) and e such that n * 10^(e-p+1) - x is as close to
// zero as possible (the larger n on a tie), for a finite x > 0.
func digitsAndExponent(x float64, p int) (string, int) {
	e := floorLog10(x)
	n := roundHalfUp(scaled(x, p-1-e))
	if n.Cmp(pow10(p)) >= 0 {
		e++
		n = roundHalfUp(scaled(x, p-1-e))
	}
	return n.String(), e
}

// toFixed is Number.prototype.toFixed.
func toFixed(x float64, fractionDigits any) string {
	f := toIntegerOrInfinity(fractionDigits)
	if math.IsInf(f, 0) || f < 0 || f > 100 {
		throwJS("RangeError")
	}
	if math.IsNaN(x) {
		return "NaN"
	}
	if math.Abs(x) >= 1e21 {
		return jsval.NumberToString(x)
	}
	fd := int(f)
	s := ""
	if x < 0 {
		s = "-"
		x = -x
	}
	m := roundHalfUp(scaled(x, fd)).String()
	if fd != 0 {
		k := len(m)
		if k <= fd {
			m = strings.Repeat("0", fd+1-k) + m
			k = fd + 1
		}
		m = m[:k-fd] + "." + m[k-fd:]
	}
	return s + m
}

// toExponential is Number.prototype.toExponential.
func toExponential(x float64, fractionDigits any) string {
	f := toIntegerOrInfinity(fractionDigits)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return jsval.NumberToString(x)
	}
	if math.IsInf(f, 0) || f < 0 || f > 100 {
		throwJS("RangeError")
	}
	fd := int(f)
	s := ""
	if x < 0 {
		s = "-"
		x = -x
	}
	var m string
	e := 0
	if x == 0 {
		m = strings.Repeat("0", fd+1)
	} else if isUndefined(fractionDigits) {
		m, e = shortestDigits(x)
		fd = len(m) - 1
	} else {
		m, e = digitsAndExponent(x, fd+1)
	}
	if fd != 0 {
		m = m[:1] + "." + m[1:]
	}
	c := "+"
	if e < 0 {
		c = "-"
		e = -e
	}
	return s + m + "e" + c + strconv.Itoa(e)
}

// shortestDigits returns the shortest digits that round-trip and the exponent of the first.
func shortestDigits(x float64) (string, int) {
	t := strconv.FormatFloat(x, 'e', -1, 64)
	mant, exp, _ := strings.Cut(t, "e")
	e, _ := strconv.Atoi(exp)
	return strings.Replace(mant, ".", "", 1), e
}

// toPrecision is Number.prototype.toPrecision.
func toPrecision(x float64, precision any) string {
	if isUndefined(precision) {
		return jsval.NumberToString(x)
	}
	pf := toIntegerOrInfinity(precision)
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return jsval.NumberToString(x)
	}
	if math.IsInf(pf, 0) || pf < 1 || pf > 100 {
		throwJS("RangeError")
	}
	p := int(pf)
	s := ""
	if x < 0 {
		s = "-"
		x = -x
	}
	var m string
	e := 0
	if x == 0 {
		m = strings.Repeat("0", p)
	} else {
		m, e = digitsAndExponent(x, p)
		if e < -6 || e >= p {
			if p != 1 {
				m = m[:1] + "." + m[1:]
			}
			c := "+"
			if e < 0 {
				c = "-"
				e = -e
			}
			return s + m + "e" + c + strconv.Itoa(e)
		}
	}
	if e == p-1 {
		return s + m
	}
	if e >= 0 {
		return s + m[:e+1] + "." + m[e+1:]
	}
	return s + "0." + strings.Repeat("0", -(e+1)) + m
}

// numberToStringRadix is Number.prototype.toString(radix).
func numberToStringRadix(x float64, radix any) string {
	r := 10.0
	if !isUndefined(radix) {
		r = toIntegerOrInfinity(radix)
	}
	if r < 2 || r > 36 {
		throwJS("RangeError")
	}
	if r == 10 || math.IsNaN(x) || math.IsInf(x, 0) {
		return jsval.NumberToString(x)
	}
	if x == math.Trunc(x) && math.Abs(x) <= 1<<53 {
		return strconv.FormatInt(int64(x), int(r))
	}
	decline("Number#toString(%v) of a fraction or a large number", r)
	return ""
}

func trimStartJS(s string) string { return strings.TrimLeftFunc(s, jsval.IsJSSpace) }

// parseInt is the global parseInt.
func parseInt(str, radix any) float64 {
	s := trimStartJS(toString(str))
	sign := 1.0
	if s != "" && (s[0] == '-' || s[0] == '+') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	r := int(toInt32(toNumber(radix)))
	stripPrefix := true
	if r != 0 {
		if r < 2 || r > 36 {
			return math.NaN()
		}
		if r != 16 {
			stripPrefix = false
		}
	} else {
		r = 10
	}
	if stripPrefix && len(s) >= 2 && s[0] == '0' && (s[1] == 'x' || s[1] == 'X') {
		s = s[2:]
		r = 16
	}
	end := 0
	for end < len(s) {
		d := digitValue(s[end])
		if d < 0 || d >= r {
			break
		}
		end++
	}
	z := s[:end]
	if z == "" {
		return math.NaN()
	}
	var v float64
	if r == 10 {
		f, err := strconv.ParseFloat(z, 64)
		if err != nil {
			if ne, ok := err.(*strconv.NumError); !ok || ne.Err != strconv.ErrRange {
				decline("parseInt of %q", z)
			}
		}
		v = f
	} else {
		n, _ := new(big.Int).SetString(z, r)
		if n.BitLen() > 53 {
			decline("parseInt beyond 2^53 in radix %d", r)
		}
		v = float64(n.Int64())
	}
	if sign < 0 {
		return -v
	}
	return v
}

// parseFloat is the global parseFloat.
func parseFloat(str any) float64 {
	s := trimStartJS(toString(str))
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	if strings.HasPrefix(s[i:], "Infinity") {
		if s[0] == '-' {
			return math.Inf(-1)
		}
		return math.Inf(1)
	}
	digits := 0
	for i < len(s) && s[i] >= '0' && s[i] <= '9' {
		i++
		digits++
	}
	if i < len(s) && s[i] == '.' {
		j := i + 1
		frac := 0
		for j < len(s) && s[j] >= '0' && s[j] <= '9' {
			j++
			frac++
		}
		if digits+frac > 0 {
			i = j
			digits += frac
		}
	}
	if digits == 0 {
		return math.NaN()
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		j := i + 1
		if j < len(s) && (s[j] == '+' || s[j] == '-') {
			j++
		}
		k := j
		for k < len(s) && s[k] >= '0' && s[k] <= '9' {
			k++
		}
		if k > j {
			i = k
		}
	}
	f, err := strconv.ParseFloat(s[:i], 64)
	if err != nil {
		if ne, ok := err.(*strconv.NumError); !ok || ne.Err != strconv.ErrRange {
			decline("parseFloat of %q", s[:i])
		}
	}
	return f
}
