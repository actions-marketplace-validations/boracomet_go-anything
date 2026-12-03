// Package port is the Go port of npm `ms` 2.1.3 (`index.js`, MIT, see license.md beside it).
//
// `ms` turns `"2 days"` into milliseconds and a number of milliseconds back. It is plain
// JavaScript, so the port carries the JavaScript the Go standard library does not give for free:
//
//   - `typeof` and JavaScript's truthiness, over the values JSON can carry;
//   - `Math.round`, which rounds a half toward +∞ and keeps -0, where math.Round goes away from
//     zero;
//   - `String(number)`, written by ECMAScript's rule: `1e+21`, `1e-7`, `0` for -0, and fixed
//     notation between them, where strconv.FormatFloat picks different boundaries;
//   - `JSON.stringify` for the error message, with the string's escapes, `null` for NaN and the
//     infinities, and object keys in JavaScript's order (array indices first, ascending);
//   - the regular expression's ASCII-only `/i` and the 100 UTF-16-unit limit.
package port

import (
	"errors"
	"fmt"
	"math"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"

	"ms_go/goany"
)

// The unit lengths, as `index.js` computes them at load.
const (
	second = 1000.0
	minute = second * 60
	hour   = minute * 60
	day    = hour * 24
	week   = day * 7
	year   = day * 365.25
)

// msRE is `^(...)...$/i` from index.js, matched against the ASCII-lowercased text: JavaScript's
// `/i` without `u` folds only A-Z, while Go's (?i) folds every letter it knows.
var msRE = regexp.MustCompile(`^(-?[0-9]*\.?[0-9]+) *(milliseconds?|msecs?|ms|seconds?|secs?|s|minutes?|mins?|m|hours?|hrs?|h|days?|d|weeks?|w|years?|yrs?|y)?$`)

func asciiLower(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'A' && c <= 'Z' {
			c += 'a' - 'A'
		}
		b.WriteByte(c)
	}
	return b.String()
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

// jkind is a JavaScript typeof class.
type jkind uint8

const (
	jUndefined jkind = iota
	jNull
	jBool
	jNumber
	jString
	jArray
	jObject
)

type member struct {
	key string
	val jval
}

// jval is a value as JavaScript sees the JSON that carries it.
type jval struct {
	k   jkind
	b   bool
	f   float64
	s   string
	arr []jval
	obj []member
	raw goany.Value
}

func decode(v goany.Value) jval {
	switch v.Kind() {
	case goany.KindNull:
		return jval{k: jNull, raw: v}
	case goany.KindBool:
		b, _ := v.AsBool()
		return jval{k: jBool, b: b}
	case goany.KindString:
		s, _ := v.AsString()
		return jval{k: jString, s: s}
	case goany.KindNumber:
		f, err := strconv.ParseFloat(v.Literal(), 64)
		if err != nil {
			f = math.NaN()
		}
		return jval{k: jNumber, f: f}
	case goany.KindArray:
		items := v.Items()
		out := make([]jval, len(items))
		for i, item := range items {
			out[i] = decode(item)
		}
		return jval{k: jArray, arr: out, raw: v}
	}
	if v.IsUndefined() {
		return jval{k: jUndefined, raw: v}
	}
	if members := v.Members(); len(members) == 1 {
		switch members[0].Key {
		case "$num":
			if f, err := goany.Float64(v); err == nil {
				return jval{k: jNumber, f: f}
			}
		case "$float":
			if lit, ok := members[0].Value.AsString(); ok {
				if f, err := strconv.ParseFloat(lit, 64); err == nil {
					return jval{k: jNumber, f: f}
				}
			}
		case "$int":
			if lit, ok := members[0].Value.AsString(); ok {
				if f, err := strconv.ParseFloat(lit, 64); err == nil {
					return jval{k: jNumber, f: f}
				}
			}
		case "$utf16":
			if s, err := goany.String(v); err == nil {
				return jval{k: jString, s: s}
			}
		}
	}
	out := make([]member, 0, len(v.Members()))
	for _, m := range v.Members() {
		out = append(out, member{key: m.Key, val: decode(m.Value)})
	}
	return jval{k: jObject, obj: out, raw: v}
}

// typeof is JavaScript's `typeof x` for these values. Every non-null object is "object".
func (v jval) typeof() string {
	switch v.k {
	case jUndefined:
		return "undefined"
	case jBool:
		return "boolean"
	case jNumber:
		return "number"
	case jString:
		return "string"
	}
	return "object"
}

// truthy is JavaScript's ToBoolean.
func (v jval) truthy() bool {
	switch v.k {
	case jUndefined, jNull:
		return false
	case jBool:
		return v.b
	case jNumber:
		return v.f != 0 && !math.IsNaN(v.f)
	case jString:
		return v.s != ""
	}
	return true
}

// jsRound is `Math.round`: the nearest integer, a tie toward +∞, and -0 kept.
func jsRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) || x == 0 {
		return x
	}
	floor := math.Floor(x)
	var r float64
	if x-floor < 0.5 {
		r = floor
	} else {
		r = floor + 1
	}
	if r == 0 && math.Signbit(x) {
		return math.Copysign(0, -1)
	}
	return r
}

// jsNumber is `String(x)` for a double: ECMAScript's Number::toString.
func jsNumber(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	}
	neg := f < 0
	if neg {
		f = -f
	}
	mantissa, expText, _ := strings.Cut(strconv.FormatFloat(f, 'e', -1, 64), "e")
	digits := strings.Replace(mantissa, ".", "", 1)
	e, err := strconv.Atoi(expText)
	if err != nil {
		// FormatFloat's 'e' form always carries an exponent.
		return "0"
	}
	k := len(digits)
	n := e + 1 // the value is 0.digits × 10^n
	var out string
	switch {
	case k <= n && n <= 21:
		out = digits + strings.Repeat("0", n-k)
	case 0 < n && n <= 21:
		out = digits[:n] + "." + digits[n:]
	case -6 < n && n <= 0:
		out = "0." + strings.Repeat("0", -n) + digits
	default:
		sign := "+"
		if n-1 < 0 {
			sign = "-"
		}
		exponent := "e" + sign + strconv.Itoa(abs(n-1))
		if k == 1 {
			out = digits + exponent
		} else {
			out = digits[:1] + "." + digits[1:] + exponent
		}
	}
	if neg {
		out = "-" + out
	}
	return out
}

func abs(n int) int {
	if n < 0 {
		return -n
	}
	return n
}

// quoteJS is a string as JSON.stringify writes it.
func quoteJS(s string) string {
	var b strings.Builder
	b.Grow(len(s) + 2)
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\b':
			b.WriteString(`\b`)
		case '\t':
			b.WriteString(`\t`)
		case '\n':
			b.WriteString(`\n`)
		case '\f':
			b.WriteString(`\f`)
		case '\r':
			b.WriteString(`\r`)
		default:
			if r < 0x20 {
				fmt.Fprintf(&b, `\u%04x`, r)
			} else {
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// arrayIndex is `x` as a property key: a canonical array index sorts first, ascending.
func arrayIndex(key string) (uint64, bool) {
	if key == "" || len(key) > 10 || (len(key) > 1 && key[0] == '0') {
		return 0, false
	}
	var n uint64
	for i := 0; i < len(key); i++ {
		if key[i] < '0' || key[i] > '9' {
			return 0, false
		}
		n = n*10 + uint64(key[i]-'0')
	}
	return n, n < 4294967295
}

// ordered returns an object's members in JavaScript's own-property order.
func ordered(members []member) []member {
	var indices, rest []member
	for _, m := range members {
		if _, ok := arrayIndex(m.key); ok {
			indices = append(indices, m)
		} else {
			rest = append(rest, m)
		}
	}
	sort.SliceStable(indices, func(i, j int) bool {
		a, _ := arrayIndex(indices[i].key)
		b, _ := arrayIndex(indices[j].key)
		return a < b
	})
	return append(indices, rest...)
}

// stringify is `JSON.stringify(v)`; ok is false for undefined, which has no JSON text.
func stringify(v jval) (string, bool) {
	switch v.k {
	case jUndefined:
		return "", false
	case jNull:
		return "null", true
	case jBool:
		if v.b {
			return "true", true
		}
		return "false", true
	case jNumber:
		if math.IsNaN(v.f) || math.IsInf(v.f, 0) {
			return "null", true
		}
		return jsNumber(v.f), true
	case jString:
		return quoteJS(v.s), true
	case jArray:
		parts := make([]string, len(v.arr))
		for i, item := range v.arr {
			if text, ok := stringify(item); ok {
				parts[i] = text
			} else {
				parts[i] = "null"
			}
		}
		return "[" + strings.Join(parts, ",") + "]", true
	}
	var b strings.Builder
	b.WriteByte('{')
	first := true
	for _, m := range ordered(v.obj) {
		text, ok := stringify(m.val)
		if !ok {
			continue
		}
		if !first {
			b.WriteByte(',')
		}
		first = false
		b.WriteString(quoteJS(m.key))
		b.WriteByte(':')
		b.WriteString(text)
	}
	b.WriteByte('}')
	return b.String(), true
}

func stringifyOrUndefined(v jval) string {
	if text, ok := stringify(v); ok {
		return text
	}
	return "undefined"
}

func parseMs(s string) goany.Value {
	if utf16Len(s) > 100 {
		return goany.Undefined()
	}
	match := msRE.FindStringSubmatch(asciiLower(s))
	if match == nil {
		return goany.Undefined()
	}
	n, err := strconv.ParseFloat(match[1], 64)
	if err != nil {
		n = math.NaN()
	}
	switch match[2] {
	case "years", "year", "yrs", "yr", "y":
		return goany.Float(n * year)
	case "weeks", "week", "w":
		return goany.Float(n * week)
	case "days", "day", "d":
		return goany.Float(n * day)
	case "hours", "hour", "hrs", "hr", "h":
		return goany.Float(n * hour)
	case "minutes", "minute", "mins", "min", "m":
		return goany.Float(n * minute)
	case "seconds", "second", "secs", "sec", "s":
		return goany.Float(n * second)
	}
	return goany.Float(n)
}

func fmtShort(ms float64) string {
	msAbs := math.Abs(ms)
	switch {
	case msAbs >= day:
		return jsNumber(jsRound(ms/day)) + "d"
	case msAbs >= hour:
		return jsNumber(jsRound(ms/hour)) + "h"
	case msAbs >= minute:
		return jsNumber(jsRound(ms/minute)) + "m"
	case msAbs >= second:
		return jsNumber(jsRound(ms/second)) + "s"
	}
	return jsNumber(ms) + "ms"
}

func plural(ms, msAbs, n float64, name string) string {
	out := jsNumber(jsRound(ms/n)) + " " + name
	if msAbs >= n*1.5 {
		out += "s"
	}
	return out
}

func fmtLong(ms float64) string {
	msAbs := math.Abs(ms)
	switch {
	case msAbs >= day:
		return plural(ms, msAbs, day, "day")
	case msAbs >= hour:
		return plural(ms, msAbs, hour, "hour")
	case msAbs >= minute:
		return plural(ms, msAbs, minute, "minute")
	case msAbs >= second:
		return plural(ms, msAbs, second, "second")
	}
	return jsNumber(ms) + " ms"
}

// long reports `(options || {}).long` as JavaScript reads it.
func long(options jval) bool {
	if !options.truthy() || options.k != jObject {
		return false
	}
	for _, m := range options.obj {
		if m.key == "long" {
			return m.val.truthy()
		}
	}
	return false
}

// Ms is the port of the default export (index.js:26).
func Ms(val goany.Value, options goany.Value) (goany.Value, error) {
	v := decode(val)
	switch v.k {
	case jString:
		if v.s != "" {
			return parseMs(v.s), nil
		}
	case jNumber:
		if !math.IsNaN(v.f) && !math.IsInf(v.f, 0) {
			if long(decode(options)) {
				return goany.Str(fmtLong(v.f)), nil
			}
			return goany.Str(fmtShort(v.f)), nil
		}
	}
	message := "val is not a non-empty string or a valid number. val=" + stringifyOrUndefined(v)
	return goany.Null(), errors.New("Error: " + message)
}
