package fromtests

import (
	_ "embed"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/harness"
)

//go:embed capture.js
var jsCapture string

//go:embed hook_head.py
var pyHookHead string

//go:embed hook_tail.py
var pyHookTail string

// The first and the last line of the capture block appended to a TS/JS file.
const (
	captureHead = "// go-anything record --from-tests: removed when the tests finish.\n"
	captureTail = "/* c8 ignore stop */\n"
)

// notData is what the capture's `enc` does with a value `dec` cannot give back: it throws, and
// the call is left out.
const notData = "throw new Error('not data')"

// jsCaptureEnc is what the capture hook changes in the `enc` of the Node driver: a value `dec`
// cannot give back throws, so the call is left out. That is a function, symbol, cycle, RegExp or
// Error, an object `dec` would rebuild as a plain one although it is not (a URL, an ArrayBuffer,
// a boxed string, anything with toJSON, or a RegExp, Error, Map, Set or Date from another realm),
// and a typed array keeps its built-in kind (a subclass is not a global `dec` can find). Array
// holes stay `undefined`. A class instance is still captured as its own fields.
var jsCaptureEnc = [][2]string{
	{"return { $function: v.name }", notData},
	{"return { $symbol: String(v.description) }", notData},
	{"return { $cycle: true }", notData},
	{"return { $regexp: String(v) }", notData},
	{"return { $error: v.message }", notData},
	{"if (Array.isArray(v)) return v.map(x => enc(x, next))", "if (Array.isArray(v)) return Array.from(v, x => enc(x, next))"},
	{"kind: v.constructor.name,", "kind: __gaTypedName.call(v),"},
	{"const plain = Object.fromEntries(", "if (Object.prototype.toString.call(v) !== '[object Object]' || typeof v.toJSON === 'function') throw new Error('not data')\n  const plain = Object.fromEntries("},
}

// jsGlobals are the built-ins the codec uses.
const jsGlobals = "Array|ArrayBuffer|Buffer|DataView|Date|Error|Map|Number|Object|RegExp|Set|String|Uint8Array"

// jsNames matches the codec's own names and the built-ins it uses outside strings and `//`
// comments (those match whole, without a group).
var jsNames = regexp.MustCompile(`'[^']*'|//[^\n]*|\b(enc|MARKERS|looksLikeMarker|` + jsGlobals + `)\b`)

// jsCodec is the `enc` of the Node driver, which `record` uses, for the capture hook, changed as
// jsCaptureEnc says. It runs inside the user's module: its names take a `__ga` prefix so they
// cannot shadow a wrapped function of the same name, and the built-ins it uses are read from
// globalThis so the module's own names cannot shadow them.
func jsCodec() (string, error) {
	codec, err := harness.NodeCodec()
	if err != nil {
		return "", err
	}
	for _, r := range jsCaptureEnc {
		if strings.Count(codec, r[0]) != 1 {
			return "", fmt.Errorf("the Node driver's enc no longer has %q once: update internal/fromtests", r[0])
		}
		codec = strings.Replace(codec, r[0], r[1], 1)
	}
	return jsNames.ReplaceAllStringFunc(codec, func(m string) string {
		switch {
		case strings.HasPrefix(m, "'") || strings.HasPrefix(m, "//"):
			return m
		case m == "enc":
			return "__gaEnc"
		case m == "MARKERS":
			return "__gaMarkers"
		case m == "looksLikeMarker":
			return "__gaLooksLikeMarker"
		}
		return "globalThis." + m
	}), nil
}

// jsBlock is the capture block for a file whose functions names are wrapped.
func jsBlock(names []string) (string, error) {
	codec, err := jsCodec()
	if err != nil {
		return "", err
	}
	var wraps strings.Builder
	for _, n := range names {
		fmt.Fprintf(&wraps, "  %s = __gaWrap('%s', %s)\n", n, n, n)
	}
	return limits(jsCapture, map[string]string{"__CODEC__": strings.TrimRight(codec, "\n"), "__WRAPS__": wraps.String()}), nil
}

// pythonHook is the sitecustomize.py that wraps the unit's functions when their module loads,
// with the `enc` of the Python driver.
func pythonHook() (string, error) {
	codec, err := harness.PythonCodec()
	if err != nil {
		return "", err
	}
	return pyHookHead + "\n" + codec + "\n" + limits(pyHookTail, nil), nil
}

func limits(text string, more map[string]string) string {
	r := []string{
		"__MAX_SEEN__", strconv.Itoa(maxSeenPerFn),
		"__MAX_SEEN_BYTES__", strconv.Itoa(maxSeenBytes),
		"__DEFAULT_CAP__", strconv.FormatUint(defaultMaxBytes, 10),
	}
	for k, v := range more {
		r = append(r, k, v)
	}
	return strings.NewReplacer(r...).Replace(text)
}
