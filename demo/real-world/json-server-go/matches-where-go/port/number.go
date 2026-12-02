package port

import (
	"math"
	"math/big"
	"strconv"
	"strings"
)

// isJSSpace is JavaScript's WhiteSpace and LineTerminator: what `trim()` and `Number()` strip.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

// jsTrim is `String.prototype.trim`.
func jsTrim(s string) string { return strings.TrimFunc(s, isJSSpace) }

// stringToNumber is `Number(string)`: trimmed, empty is 0, `0x`/`0o`/`0b` integers, `Infinity`
// with an optional sign, and decimal literals; anything else is NaN.
func stringToNumber(s string) float64 {
	s = jsTrim(s)
	switch s {
	case "":
		return 0
	case "Infinity", "+Infinity": // recorded-literal: Number() reads the word Infinity (ECMA-262 StringNumericLiteral)
		return math.Inf(1)
	case "-Infinity":
		return math.Inf(-1)
	}
	if len(s) > 2 && s[0] == '0' {
		if base := strings.IndexByte("xXoObB", s[1]); base >= 0 {
			return radixValue(s[2:], [...]int{16, 16, 8, 8, 2, 2}[base])
		}
	}
	if !decimalLiteral(s) {
		return math.NaN()
	}
	// INFALLIBLE: decimalLiteral checked the syntax, so the only error left is a range error,
	// whose value (±Inf or 0) is JavaScript's too.
	n, _ := strconv.ParseFloat(s, 64)
	return n
}

// radixValue reads the digits of a `0x`, `0o` or `0b` literal, rounded to the nearest float as
// JavaScript does for any length.
func radixValue(digits string, base int) float64 {
	n, ok := new(big.Int).SetString(digits, base)
	if !ok || strings.ContainsAny(digits, "_+-") {
		return math.NaN()
	}
	f, _ := new(big.Float).SetInt(n).Float64()
	return f
}

// decimalLiteral reports a StrDecimalLiteral without `Infinity`: an optional sign, digits with an
// optional fraction (at least one digit in all), and an optional exponent.
func decimalLiteral(s string) bool {
	i := 0
	if i < len(s) && (s[i] == '+' || s[i] == '-') {
		i++
	}
	digits := func() int {
		start := i
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i - start
	}
	n := digits()
	if i < len(s) && s[i] == '.' {
		i++
		n += digits()
	}
	if n == 0 {
		return false
	}
	if i < len(s) && (s[i] == 'e' || s[i] == 'E') {
		i++
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		if digits() == 0 {
			return false
		}
	}
	return i == len(s)
}

// numberToString is `String(n)` for a number: `1e+21`, `1e-7`, `0` for -0, and the shortest
// digits that read back as the same number.
func numberToString(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "Infinity"
	case math.IsInf(x, -1):
		return "-Infinity"
	case x == 0:
		return "0"
	}
	sign := ""
	if x < 0 {
		sign, x = "-", -x
	}
	mantissa, exp, _ := strings.Cut(strconv.FormatFloat(x, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	// INFALLIBLE: FormatFloat's 'e' format always writes a decimal exponent after the "e".
	e, _ := strconv.Atoi(exp)
	k, n := len(digits), e+1
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	out := sign + digits[:1]
	if k > 1 {
		out += "." + digits[1:]
	}
	if e >= 0 {
		return out + "e+" + strconv.Itoa(e)
	}
	return out + "e" + strconv.Itoa(e)
}
