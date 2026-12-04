// Ports eslint/lib/rules/no-loss-of-precision.js (ESLint 10.15.0), with private copies of
// V8's Number.prototype.toPrecision and Number.prototype.toString(radix) for the integer
// values of non-decimal literals (exact: digits come from the double's exact value).

package regexrules

import (
	"math"
	"math/big"
	"strconv"
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
)

// scientificNotation is ScientificNotation. The magnitude is a JavaScript number.
type scientificNotation struct {
	coefficient string
	magnitude   float64
}

func getRaw(node *ast.Node) string { return strings.ReplaceAll(node.Raw, "_", "") }

func isBaseTen(node *ast.Node) bool {
	for _, prefix := range []string{"0x", "0X", "0b", "0B", "0o", "0O"} {
		if strings.HasPrefix(node.Raw, prefix) {
			return false
		}
	}
	// !/^0[0-7]+$/u.test(node.raw)
	r := node.Raw
	if len(r) >= 2 && r[0] == '0' {
		legacyOctal := true
		for i := 1; i < len(r); i++ {
			if r[i] < '0' || r[i] > '7' {
				legacyOctal = false
				break
			}
		}
		if legacyOctal {
			return false
		}
	}
	return true
}

func notBaseTenLosesPrecision(node *ast.Node) bool {
	rawString := strings.ToUpper(getRaw(node))
	base := 8
	if strings.HasPrefix(rawString, "0B") {
		base = 2
	} else if strings.HasPrefix(rawString, "0X") {
		base = 16
	}
	return !strings.HasSuffix(rawString, strings.ToUpper(numberToStringRadixPow2(node.Num, base)))
}

// numberToStringRadixPow2 is Number.prototype.toString(radix) for radix 2, 8 or 16 and a
// non-negative integer value (what a non-decimal literal holds). V8's DoubleToRadixCString
// is exact for these radixes: dividing by a power of two is exact, and the digits it fills
// with '0' for large values are zero bits.
func numberToStringRadixPow2(x float64, radix int) string {
	if math.IsInf(x, 0) || math.IsNaN(x) {
		return jsval.NumberToString(x)
	}
	if x < 0 || x != math.Trunc(x) {
		rule.Bail("no-loss-of-precision: toString(%d) of %v", radix, x)
	}
	i, _ := new(big.Float).SetFloat64(x).Int(nil)
	return i.Text(radix)
}

func removeLeadingZeros(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return s[i:]
		}
	}
	return s
}

func removeTrailingZeros(s string) string {
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] != '0' {
			return s[:i+1]
		}
	}
	return s
}

func normalizeInteger(stringInteger string) scientificNotation {
	trimmedInteger := removeLeadingZeros(stringInteger)
	significantDigits := removeTrailingZeros(trimmedInteger)
	return scientificNotation{significantDigits, float64(len(trimmedInteger) - 1)}
}

func normalizeFloat(stringFloat string) scientificNotation {
	trimmedFloat := removeLeadingZeros(stringFloat)
	indexOfDecimalPoint := strings.IndexByte(trimmedFloat, '.')
	switch indexOfDecimalPoint {
	case 0:
		significantDigits := removeLeadingZeros(trimmedFloat[1:])
		return scientificNotation{significantDigits, float64(len(significantDigits) - len(trimmedFloat))}
	case -1:
		return scientificNotation{trimmedFloat, float64(len(trimmedFloat) - 1)}
	}
	return scientificNotation{strings.Replace(trimmedFloat, ".", "", 1), float64(indexOfDecimalPoint - 1)}
}

// parseIntBase10 is parseInt(s, 10) for the exponent part of a number's text.
func parseIntBase10(s string) float64 {
	return jsParseInt10(s)
}

func convertNumberToScientificNotation(stringNumber string, parseAsFloat bool) scientificNotation {
	splitNumber := strings.Split(stringNumber, "e")
	originalCoefficient := splitNumber[0]
	var normalizedNumber scientificNotation
	if parseAsFloat || strings.Contains(stringNumber, ".") {
		normalizedNumber = normalizeFloat(originalCoefficient)
	} else {
		normalizedNumber = normalizeInteger(originalCoefficient)
	}
	if len(splitNumber) > 1 {
		normalizedNumber.magnitude += parseIntBase10(splitNumber[1])
	}
	return normalizedNumber
}

func baseTenLosesPrecision(node *ast.Node) bool {
	rawNumber := strings.ToLower(getRaw(node))
	// .replace(/\.(?=e|$)/u, "")
	if i := strings.IndexByte(rawNumber, '.'); i >= 0 {
		for j := i; j < len(rawNumber); j++ {
			if rawNumber[j] == '.' && (j+1 == len(rawNumber) || rawNumber[j+1] == 'e') {
				rawNumber = rawNumber[:j] + rawNumber[j+1:]
				break
			}
		}
	}
	normalizedRawNumber := convertNumberToScientificNotation(rawNumber, false)

	if node.Num == 0 {
		return !isAllZeros(normalizedRawNumber.coefficient)
	}
	requestedPrecision := len(normalizedRawNumber.coefficient)
	if requestedPrecision > 100 {
		return true
	}
	storedNumber := toPrecision(node.Num, requestedPrecision)
	normalizedStoredNumber := convertNumberToScientificNotation(storedNumber, true)

	return normalizedRawNumber.magnitude != normalizedStoredNumber.magnitude ||
		normalizedRawNumber.coefficient != normalizedStoredNumber.coefficient
}

// isAllZeros is /^0+$/u.test(s).
func isAllZeros(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] != '0' {
			return false
		}
	}
	return true
}

func losesPrecision(node *ast.Node) bool {
	if isBaseTen(node) {
		return baseTenLosesPrecision(node)
	}
	return notBaseTenLosesPrecision(node)
}

func init() {
	rules.Register("no-loss-of-precision", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow literal numbers that lose precision",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-loss-of-precision",
			},
			Schema: `[]`,
			Messages: map[string]string{
				"noLossOfPrecision": "This number literal will lose precision at runtime.",
			},
		},
		Create: func(ctx *rule.Context) rule.Listeners {
			return rule.Listeners{
				"Literal": func(node *ast.Node) {
					if node.LitKind == ast.LitNumber && losesPrecision(node) {
						ctx.Report(rule.Descriptor{MessageID: "noLossOfPrecision", Node: node})
					}
				},
			}
		},
	})
}

// --- Number.prototype.toPrecision (private copy; eslintutils keeps its own unexported) ---

func lopPow10(e int) *big.Int {
	return new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(e)), nil)
}

func lopScaled(x float64, k int) *big.Rat {
	r := new(big.Rat).SetFloat64(x)
	if k >= 0 {
		return r.Mul(r, new(big.Rat).SetInt(lopPow10(k)))
	}
	return r.Quo(r, new(big.Rat).SetInt(lopPow10(-k)))
}

func lopScaledPow(e int) *big.Rat {
	if e >= 0 {
		return new(big.Rat).SetInt(lopPow10(e))
	}
	return new(big.Rat).SetFrac(big.NewInt(1), lopPow10(-e))
}

// roundHalfUp is floor(r + 1/2) for r >= 0.
func roundHalfUp(r *big.Rat) *big.Int {
	t := new(big.Rat).Add(r, big.NewRat(1, 2))
	return new(big.Int).Quo(t.Num(), t.Denom())
}

// floorLog10 is floor(log10(x)) for a finite x > 0, exactly.
func floorLog10(x float64) int {
	e := int(math.Floor(math.Log10(x)))
	r := new(big.Rat).SetFloat64(x)
	for lopScaledPow(e).Cmp(r) > 0 {
		e--
	}
	for lopScaledPow(e+1).Cmp(r) <= 0 {
		e++
	}
	return e
}

// digitsAndExponent returns n (p digits) and e such that n * 10^(e-p+1) - x is as close to
// zero as possible (the larger n on a tie), for a finite x > 0.
func digitsAndExponent(x float64, p int) (string, int) {
	e := floorLog10(x)
	n := roundHalfUp(lopScaled(x, p-1-e))
	if n.Cmp(lopPow10(p)) >= 0 {
		e++
		n = roundHalfUp(lopScaled(x, p-1-e))
	}
	return n.String(), e
}

// toPrecision is Number.prototype.toPrecision(p) for 1 <= p <= 100.
func toPrecision(x float64, p int) string {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return jsval.NumberToString(x)
	}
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

// jsParseInt10 is parseInt(s, 10): leading white space, a sign, then the longest run of
// decimal digits (NaN when there is none).
func jsParseInt10(s string) float64 {
	s = strings.TrimLeftFunc(s, jsval.IsJSSpace)
	sign := 1.0
	if s != "" && (s[0] == '+' || s[0] == '-') {
		if s[0] == '-' {
			sign = -1
		}
		s = s[1:]
	}
	n := 0
	for n < len(s) && s[n] >= '0' && s[n] <= '9' {
		n++
	}
	if n == 0 {
		return math.NaN()
	}
	f, err := strconv.ParseFloat(s[:n], 64)
	if err != nil && !math.IsInf(f, 0) {
		return math.NaN()
	}
	return sign * f
}
