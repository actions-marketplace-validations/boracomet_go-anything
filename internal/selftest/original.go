package selftest

import (
	"fmt"
	"math"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

// The tiny built-in originals: `shout`, `grade` and `half`, once in Python and once in
// JavaScript. They are small enough to be read at a glance and have what the planted bugs need:
// an error path, a branch with three outcomes and a function over numbers.

const jsOriginal = `/**
 * @param {string} text
 * @returns {string}
 */
export function shout(text) {
  if (text.length === 0) {
    throw new RangeError("text must not be empty");
  }
  return text + "!";
}

/**
 * @param {number} score
 * @returns {string}
 */
export function grade(score) {
  if (score < 0) {
    throw new RangeError("score must not be negative");
  }
  if (score >= 90) {
    return "excellent result";
  }
  if (score >= 60) {
    return "passing result";
  }
  return "failing result";
}

/**
 * @param {number} x
 * @returns {number}
 */
export function half(x) {
  return x / 2;
}
`

const pyOriginal = `def shout(text: str) -> str:
    if len(text) == 0:
        raise ValueError("text must not be empty")
    return text + "!"


def grade(score: int) -> str:
    if score < 0:
        raise ValueError("score must not be negative")
    if score >= 90:
        return "excellent result"
    if score >= 60:
        return "passing result"
    return "failing result"


def half(x: float) -> float:
    return x / 2
`

// spec is what differs between the languages of the built-in originals.
type spec struct {
	lang core.Lang
	// dir is the folder's name in the scratch folder.
	dir string
	// unit is the original's file, relative to the repository.
	unit string
	// source is the original.
	source string
	// scoreGo and scoreTS are the Go type of `grade`'s parameter and its type in the manifest.
	scoreGo, scoreTS string
	// errPrefix is the start of an error message: the error's class, which `diff` compares.
	errPrefix string
	// wrongPrefix is a class the original never raises.
	wrongPrefix string
	// long is the length in bytes from which the held-out bug differs: one more than the longest
	// recorded `shout` text (set when the recording is made).
	long int
	// wholeFloats: Python's `x / 2` is always a float (`50.0`), JavaScript's a number (`50`).
	wholeFloats bool
}

var specs = []spec{
	{lang: core.LangPython, dir: "python", unit: "selftest_unit.py", source: pyOriginal, scoreGo: "int64", scoreTS: "int", errPrefix: "ValueError: ", wrongPrefix: "KeyError: ", wholeFloats: true},
	{lang: core.LangTS, dir: "ts", unit: "src/unit.mjs", source: jsOriginal, scoreGo: "float64", scoreTS: "number", errPrefix: "RangeError: ", wrongPrefix: "TypeError: "},
}

func specFor(l core.Lang) (spec, bool) {
	for _, s := range specs {
		if s.lang == l {
			return s, true
		}
	}
	return spec{}, false
}

// Model is the built-in original, written in Go: what `shout`, `grade` and `half` answer. It
// stands in for running the original, which is the harness's job; selftest uses it to write the
// recording of its own original and tests use it as the original a double harness compares
// with. ok is the JSON of the answer, errText the "Class: message" of an error.
func (s spec) Model(fn string, args []jsonv.Value) (ok *jsonv.Value, errText string) {
	val := func(v jsonv.Value) (*jsonv.Value, string) { return &v, "" }
	if len(args) != 1 {
		return nil, s.errPrefix + "wrong number of arguments"
	}
	switch fn {
	case "shout":
		if args[0].Kind() != jsonv.String {
			return nil, s.errPrefix + "text must be a string"
		}
		if len(args[0].Str()) == 0 {
			return nil, s.errPrefix + "text must not be empty"
		}
		return val(jsonv.StringValue(args[0].Str() + "!"))
	case "grade":
		n, isNum := numberArg(args[0])
		if !isNum {
			return nil, s.errPrefix + "score must be a number"
		}
		switch {
		case n < 0:
			return nil, s.errPrefix + "score must not be negative"
		case n >= 90:
			return val(jsonv.StringValue("excellent result"))
		case n >= 60:
			return val(jsonv.StringValue("passing result"))
		}
		return val(jsonv.StringValue("failing result"))
	case "half":
		n, isNum := numberArg(args[0])
		if !isNum {
			return nil, s.errPrefix + "x must be a number"
		}
		return val(s.number(n / 2))
	}
	return nil, s.errPrefix + "no function " + fn
}

// numberArg is a number argument, including the ones JSON cannot write and the wire spells as the
// marker {"$num": "NaN" | "Infinity" | "-Infinity" | "-0"}.
func numberArg(v jsonv.Value) (float64, bool) {
	if v.Kind() == jsonv.Object {
		if m := v.Members(); len(m) == 1 && m[0].Key == "$num" {
			switch m[0].Value.Str() {
			case "NaN":
				return math.NaN(), true
			case "Infinity":
				return math.Inf(1), true
			case "-Infinity":
				return math.Inf(-1), true
			case "-0":
				return math.Copysign(0, -1), true
			}
		}
		return 0, false
	}
	return v.Float()
}

// number is a float as the original writes it.
func (s spec) number(f float64) jsonv.Value {
	switch {
	case math.IsNaN(f):
		return jsonv.ObjectValue(jsonv.Member{Key: "$num", Value: jsonv.StringValue("NaN")})
	case math.IsInf(f, 1):
		return jsonv.ObjectValue(jsonv.Member{Key: "$num", Value: jsonv.StringValue("Infinity")})
	case math.IsInf(f, -1):
		return jsonv.ObjectValue(jsonv.Member{Key: "$num", Value: jsonv.StringValue("-Infinity")})
	case f == 0 && math.Signbit(f):
		return jsonv.ObjectValue(jsonv.Member{Key: "$num", Value: jsonv.StringValue("-0")})
	}
	if f == float64(int64(f)) && !s.wholeFloats {
		return jsonv.IntValue(int64(f))
	}
	lit := fmt.Sprintf("%v", f)
	if s.wholeFloats && !strings.ContainsAny(lit, ".eE") {
		lit += ".0"
	}
	v, err := jsonv.NumberLiteral(lit)
	if err != nil {
		return jsonv.NullValue()
	}
	return v
}

// The recorded inputs: edge cases of each function, none of `shout` as long as longText.
var recordedInputs = []struct {
	fn   string
	args string
}{
	{"shout", `["hello"]`}, {"shout", `["hello there"]`}, {"shout", `["quiet please"]`}, {"shout", `["a"]`},
	{"shout", `["ünïcödé"]`}, {"shout", `["UPPER lower"]`}, {"shout", `[""]`},
	{"grade", `[100]`}, {"grade", `[95]`}, {"grade", `[90]`}, {"grade", `[89]`}, {"grade", `[75]`},
	{"grade", `[60]`}, {"grade", `[59]`}, {"grade", `[10]`}, {"grade", `[0]`}, {"grade", `[-1]`}, {"grade", `[-50]`},
	{"half", `[5]`}, {"half", `[0]`}, {"half", `[-3]`}, {"half", `[100]`}, {"half", `[1234.5]`}, {"half", `[0.5]`}, {"half", `[-2.5]`},
}

// recording writes cases.jsonl for the built-in original: one line per recorded input, as `record`
// writes them (with post-call state).
func (s spec) recording() (string, error) {
	var b strings.Builder
	for _, in := range recordedInputs {
		args, err := jsonv.Parse([]byte(in.args))
		if err != nil {
			return "", err
		}
		ok, errText := s.Model(in.fn, args.Items())
		c := core.Case{Fn: in.fn, Args: args.Items(), Post: true}
		if errText != "" {
			// TS/JS recordings keep the message alone and the class in error_type, as `record`
			// writes them; Python's keep "Class: message".
			if class, msg, ok := strings.Cut(errText, ": "); ok && s.lang == core.LangTS {
				c.ErrorType = &class
				errText = msg
			}
			c.Error = &errText
		} else {
			c.OK = ok
		}
		b.Write(c.Line())
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// manifest is go-anything.json for the built-in original, as `bridge` writes it.
func (s spec) manifest() *core.Manifest {
	line := func(needle string) int {
		for i, l := range strings.Split(s.source, "\n") {
			if strings.Contains(l, needle) {
				return i + 1
			}
		}
		return 1
	}
	export := func(name, def, param, ty, returns string) core.Export {
		return core.Export{Name: name, File: s.unit, Line: line(def), Params: []core.Param{{Name: param, TSType: ty}}, Returns: returns}
	}
	return &core.Manifest{
		Root: "../..", Unit: s.unit, Language: s.lang, Kind: core.BridgeCShared, ModuleName: "selftest-" + s.dir + "-go",
		Exports: []core.Export{
			export("shout", " shout(", "text", "string", "string"),
			export("grade", " grade(", "score", s.scoreTS, "string"),
			export("half", " half(", "x", "number", "number"),
		},
	}
}

// exports is what the language plugin should read from the built-in original, given by hand: the
// fallback when the plugin cannot read it.
func (s spec) exports() *core.UnitExports {
	m := s.manifest()
	return &core.UnitExports{Files: []string{s.unit}, Exports: m.Exports}
}
