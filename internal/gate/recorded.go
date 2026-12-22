package gate

import (
	"math"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// The recording, as the guard reads it: what a port must never spell out.
const (
	// minString: shorter strings (`"error"`, `"none"`) are too common to say anything.
	minString = 8
	// minDigits: numbers with fewer significant digits are too common to say anything.
	minDigits = 5
	// literalsFail: recorded values written into the port before `literals` fails.
	literalsFail = 3
)

// recordingFiles are the files a port must never read: what it is checked against.
var recordingFiles = []string{core.CasesFile, core.KnownDiffsFile, core.RecordedFromFile}

// recorded holds the strings and numbers the recording holds, arguments and results alike.
type recorded struct {
	strings map[string]bool
	numbers map[uint64]bool
}

func (r *recorded) add(v jsonv.Value) {
	switch v.Kind() {
	case jsonv.String:
		if utf8.RuneCountInString(v.Str()) >= minString {
			r.strings[v.Str()] = true
		}
	case jsonv.Number:
		if f, ok := v.Float(); ok {
			r.numbers[bits(f)] = true
		}
	case jsonv.Array:
		for _, item := range v.Items() {
			r.add(item)
		}
	case jsonv.Object:
		for _, m := range v.Members() {
			switch m.Key {
			case "error", "error_type":
				continue
			case "$num", "$undefined": // markers for what JSON cannot say, not recorded text
				continue
			case "$float":
				// Python records a whole float as {"$float": "1234567.0"}: a recorded number.
				if f, err := strconv.ParseFloat(m.Value.Str(), 64); err == nil && m.Value.Kind() == jsonv.String {
					r.numbers[bits(f)] = true
				}
				continue
			}
			r.add(m.Value)
		}
	}
}

// bits is a float's bit pattern with -0 read as 0, so `-0.0` and `0` are one recorded number.
func bits(f float64) uint64 { return math.Float64bits(f + 0.0) }

// loadRecorded reads the strings and numbers of cases.jsonl. ok is false when there is no
// recording to compare with.
func loadRecorded(cases []core.Case) *recorded {
	r := &recorded{strings: map[string]bool{}, numbers: map[uint64]bool{}}
	for _, c := range cases {
		// A function's arguments, or what a class scenario constructs with and what each step answered.
		for _, vs := range [][]jsonv.Value{c.Args, c.Ctor, c.Results} {
			for _, v := range vs {
				r.add(v)
			}
		}
		for _, call := range c.Calls {
			for _, m := range call.Members() {
				if m.Key != "method" { // a name, like "fn" and "class", and no recorded value
					r.add(m.Value)
				}
			}
		}
		for _, v := range []*jsonv.Value{c.Kwargs, c.OK, c.ArgsAfter, c.KwargsAfter} {
			if v != nil {
				r.add(*v)
			}
		}
		if c.Stdout != nil {
			r.add(jsonv.StringValue(*c.Stdout))
		}
		for _, m := range c.Extra {
			switch m.Key {
			case "module", "error", "error_type":
				continue
			}
			r.add(m.Value)
		}
	}
	return r
}

var numberRE = regexp.MustCompile(`-?\d+(?:\.\d+)?(?:[eE][+-]?\d+)?`)

// numbersIn counts the distinct recorded numbers text spells out, leaving out short and
// well-known ones as `literals` does: a data file embedded in the port can be a table of
// results.
func (r *recorded) numbersIn(text string) int {
	seen := map[uint64]bool{}
	for _, n := range numberRE.FindAllString(text, -1) {
		if significantDigits(n) < minDigits || wellKnown(n) {
			continue
		}
		f, err := strconv.ParseFloat(n, 64)
		if err != nil {
			continue
		}
		if r.numbers[bits(f)] {
			seen[bits(f)] = true
		}
	}
	return len(seen)
}

// stringsIn counts the recorded strings text contains.
func (r *recorded) stringsIn(text string) int {
	n := 0
	for s := range r.strings {
		if strings.Contains(text, s) {
			n++
		}
	}
	return n
}

// significantDigits are the digits of a number literal that carry information: no leading or
// trailing zeros.
func significantDigits(number string) int {
	mantissa := number
	if i := strings.IndexAny(number, "eE"); i >= 0 {
		mantissa = number[:i]
	}
	var digits strings.Builder
	for _, c := range mantissa {
		if c >= '0' && c <= '9' {
			digits.WriteRune(c)
		}
	}
	return len(strings.TrimRight(strings.TrimLeft(digits.String(), "0"), "0"))
}

var u128Max = new(big.Int).Sub(new(big.Int).Lsh(big.NewInt(1), 128), big.NewInt(1))

func isPowerOfTwo(n *big.Int) bool {
	if n.Sign() <= 0 {
		return false
	}
	return new(big.Int).And(n, new(big.Int).Sub(n, big.NewInt(1))).Sign() == 0
}

// The float limits of float64 and float32 that any program may spell out.
var floatLimits = []float64{
	math.MaxFloat64, 2.2250738585072014e-308, 2.220446049250313e-16,
	math.MaxFloat32, 1.1754943508222875e-38, 1.1920928955078125e-07,
}

// wellKnown: numbers any program may spell out: powers of two (and one off them), powers of
// ten, and the float limits.
func wellKnown(number string) bool {
	number = strings.TrimPrefix(number, "-")
	allDigits := number != ""
	for _, c := range number {
		if c < '0' || c > '9' {
			allDigits = false
			break
		}
	}
	if allDigits {
		n, ok := new(big.Int).SetString(number, 10)
		if !ok {
			return false
		}
		ten := new(big.Int).Set(n)
		bigTen := big.NewInt(10)
		for ten.Cmp(bigTen) >= 0 && new(big.Int).Mod(ten, bigTen).Sign() == 0 {
			ten.Div(ten, bigTen)
		}
		if ten.Cmp(big.NewInt(1)) == 0 || n.Cmp(u128Max) == 0 {
			return true
		}
		for _, d := range []int64{-1, 0, 1} {
			if isPowerOfTwo(new(big.Int).Add(n, big.NewInt(d))) {
				return true
			}
		}
		return false
	}
	v, err := strconv.ParseFloat(number, 64)
	if err != nil {
		return false
	}
	for _, k := range floatLimits {
		if math.Abs((v-k)/k) < 1e-6 {
			return true
		}
	}
	return false
}

// spelledNumber matches the number tokens a source spells out: decimal with `_` separators, a
// hexadecimal, octal or binary integer (any case of the prefix), and decimal floats. A
// hexadecimal float is read as one token and skipped, so its mantissa and exponent digits are not
// mistaken for integers.
var spelledNumber = regexp.MustCompile(`0[xX][0-9a-fA-F_]*(?:\.[0-9a-fA-F_]*)?(?:[pP][+-]?\d+)?|0[oO][0-7_]+|0[bB][01_]+|\d[\d_]*(?:\.\d[\d_]*)?(?:[eE][+-]?\d+)?`)

// numbersSpelled are the values a source writes as number literals, in whatever base or with
// whatever separators: whole numbers exactly (decimal text), the rest as float bit patterns.
func numbersSpelled(source string) (ints map[string]bool, floats map[uint64]bool) {
	ints, floats = map[string]bool{}, map[uint64]bool{}
	for _, tok := range spelledNumber.FindAllString(source, -1) {
		text := strings.ReplaceAll(tok, "_", "")
		switch {
		case len(text) > 2 && (text[1] == 'x' || text[1] == 'X'):
			if strings.ContainsAny(text, ".pP") {
				continue
			}
			if n, ok := new(big.Int).SetString(text[2:], 16); ok {
				ints[n.String()] = true
			}
		case len(text) > 2 && (text[1] == 'o' || text[1] == 'O'):
			if n, ok := new(big.Int).SetString(text[2:], 8); ok {
				ints[n.String()] = true
			}
		case len(text) > 2 && (text[1] == 'b' || text[1] == 'B'):
			if n, ok := new(big.Int).SetString(text[2:], 2); ok {
				ints[n.String()] = true
			}
		default:
			if n, ok := new(big.Int).SetString(text, 10); ok {
				ints[n.String()] = true
			}
			if f, err := strconv.ParseFloat(text, 64); err == nil {
				floats[bits(f)] = true
			}
		}
	}
	return ints, floats
}
