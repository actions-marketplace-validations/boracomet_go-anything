// Package port is the Go port of `textkit.ts` (TypeScript/JavaScript).
//
// JavaScript semantics kept on purpose:
//   - a string's length and its slices count UTF-16 code units, so a cut can land inside a
//     surrogate pair;
//   - `\s` and `trimEnd` use JavaScript's whitespace, which has U+FEFF and the Unicode spaces
//     where Go's `\s` is ASCII only;
//   - a number turns into text as `String(x)` does (`1e+21`, `1e-7`, no trailing `.0`);
//   - `toFixed` rounds an exact tie up, where strconv rounds it to even.
package port

import (
	"errors"
	"fmt"
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// jsSpaceClass is what `\s` matches in a JavaScript regular expression: WhiteSpace and
// LineTerminator.
const jsSpaceClass = `[\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}]`

func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// jsNumber is `String(x)` for a number: the shortest digits that read back the same, written
// plainly between 1e-6 and 1e21 and with an exponent outside.
func jsNumber(x float64) string {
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
	mantissa, expText, _ := strings.Cut(strconv.FormatFloat(x, 'e', -1, 64), "e")
	exp, err := strconv.Atoi(expText)
	if err != nil {
		return sign + strconv.FormatFloat(x, 'g', -1, 64)
	}
	digits := strings.Replace(mantissa, ".", "", 1)
	k, n := len(digits), exp+1 // k digits, and the decimal point belongs after the nth
	switch {
	case k <= n && n <= 21:
		return sign + digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		return sign + digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		return sign + "0." + strings.Repeat("0", -n) + digits
	}
	if k > 1 {
		digits = digits[:1] + "." + digits[1:]
	}
	if exp < 0 {
		return sign + digits + "e-" + strconv.Itoa(-exp)
	}
	return sign + digits + "e+" + strconv.Itoa(exp)
}

// toFixed is `x.toFixed(fractionDigits)` for a finite x that is not negative.
func toFixed(x, fractionDigits float64) (string, error) {
	// ToIntegerOrInfinity: NaN is 0, anything else is cut towards zero.
	places := math.Trunc(fractionDigits)
	if math.IsNaN(places) {
		places = 0
	}
	if places < 0 || places > 100 {
		return "", errors.New("RangeError: toFixed() digits argument must be between 0 and 100")
	}
	if x >= 1e21 {
		return jsNumber(x), nil
	}
	// The integer n nearest to x * 10^places, and the larger of the two on a tie. The value of
	// a float is an exact fraction, so this is exact arithmetic.
	scaled := new(big.Rat).SetFloat64(x)
	if scaled == nil {
		return jsNumber(x), nil // not finite: toFixed answers as String does
	}
	pow := new(big.Int).Exp(big.NewInt(10), big.NewInt(int64(places)), nil)
	scaled.Mul(scaled, new(big.Rat).SetInt(pow))
	scaled.Add(scaled, big.NewRat(1, 2))
	n := new(big.Int).Div(scaled.Num(), scaled.Denom()) // floor: both are positive
	digits := n.String()
	p := int(places)
	if p == 0 {
		return digits, nil
	}
	if len(digits) <= p {
		digits = strings.Repeat("0", p-len(digits)+1) + digits
	}
	return digits[:len(digits)-p] + "." + digits[len(digits)-p:], nil
}

// Slugify is the port of `slugify` (textkit.ts:1).
func Slugify(input string) (string, error) {
	// normalize("NFKD"), then drop the combining marks U+0300..U+036F.
	decomposed := strings.Map(func(r rune) rune {
		if r >= 0x300 && r <= 0x36f {
			return -1
		}
		return r
	}, norm.NFKD.String(input))
	lowered := cases.Lower(language.Und).String(decomposed)
	// Every run of anything but a-z and 0-9 becomes one "-", and the ones at the ends go.
	var b strings.Builder
	pending := false
	for _, r := range lowered {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			if pending && b.Len() > 0 {
				b.WriteByte('-')
			}
			pending = false
			b.WriteRune(r)
			continue
		}
		pending = true
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("Error: slugify: nothing left of \"%s\"", input)
	}
	return b.String(), nil
}

// Truncate is the port of `truncate` (textkit.ts:14).
func Truncate(input string, max float64) (string, error) {
	// !Number.isInteger(max) || max < 1
	if math.IsNaN(max) || math.IsInf(max, 0) || max != math.Trunc(max) || max < 1 {
		return "", fmt.Errorf("RangeError: truncate: max must be a positive integer, got %s", jsNumber(max))
	}
	units := utf16.Encode([]rune(input))
	if float64(len(units)) <= max {
		return input, nil
	}
	// max is an integer below the length here, so it fits an int.
	cut := units[:int(max)-1]
	if n := len(cut); n > 0 && cut[n-1] >= 0xd800 && cut[n-1] <= 0xdbff {
		cut = cut[:n-1] // do not leave half of a surrogate pair
	}
	return strings.TrimRightFunc(string(utf16.Decode(cut)), isJSSpace) + "…", nil
}

var units = []string{"B", "KB", "MB", "GB", "TB"}

// FormatBytes is the port of `formatBytes` (textkit.ts:31).
//
// decimals defaults to 1 in the original: nil means that default.
func FormatBytes(bytes float64, decimals *float64) (string, error) {
	places := 1.0
	if decimals != nil {
		places = *decimals
	}
	if math.IsNaN(bytes) || math.IsInf(bytes, 0) || bytes < 0 {
		return "", fmt.Errorf("RangeError: formatBytes: expected a non-negative number, got %s", jsNumber(bytes))
	}
	value, unit := bytes, 0
	for value >= 1024 && unit < len(units)-1 {
		value /= 1024
		unit++
	}
	if unit == 0 {
		return jsNumber(bytes) + " B", nil
	}
	fixed, err := toFixed(value, places)
	if err != nil {
		return "", err
	}
	return fixed + " " + units[unit], nil
}

var durationPattern = regexp.MustCompile(`^` + jsSpaceClass + `*(?:(\d+)h)?` + jsSpaceClass + `*(?:(\d+)m)?` +
	jsSpaceClass + `*(?:(\d+)s)?` + jsSpaceClass + `*$`)

// ParseDuration is the port of `parseDuration` (textkit.ts:47).
func ParseDuration(text string) (float64, error) {
	m := durationPattern.FindStringSubmatch(text)
	if m == nil || (m[1] == "" && m[2] == "" && m[3] == "") {
		return 0, fmt.Errorf("SyntaxError: parseDuration: cannot read \"%s\"", text)
	}
	// Number(part): a run of digits of any length, the nearest float, Infinity when too large.
	var parts [3]float64
	for i, digits := range m[1:] {
		if digits == "" {
			continue
		}
		n, err := strconv.ParseFloat(digits, 64)
		if err != nil && !errors.Is(err, strconv.ErrRange) {
			return 0, fmt.Errorf("SyntaxError: parseDuration: cannot read \"%s\"", text)
		}
		parts[i] = n
	}
	h, min, s := parts[0], parts[1], parts[2]
	if min >= 60 || s >= 60 {
		return 0, fmt.Errorf("RangeError: parseDuration: minutes and seconds must be under 60 in \"%s\"", text)
	}
	return h*3600 + min*60 + s, nil
}
