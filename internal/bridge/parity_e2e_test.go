package bridge_test

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// End-to-end ports of rust-anything's codegen_py.rs and codegen.rs/wire.rs tests whose promise is
// about what a caller of the original's language gets back: each bridges a small unit with its
// real plugin, writes a port, builds the library with the real go toolchain and calls it from
// python3 or node through the generated wrapper.

// pbrBuilt bridges unit (its files in a new folder), writes port as port/port.go after checking
// the stub declares every signature in want, and builds the module.
func pbrBuilt(t *testing.T, lang core.Lang, unit string, files map[string]string, want []string, port string) (root, dir string) {
	t.Helper()
	root = t.TempDir()
	for path, text := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: unit, Lang: lang})
	if err != nil {
		t.Fatal(err)
	}
	dir = out.ModuleDir
	stub, err := os.ReadFile(filepath.Join(dir, core.PortFile))
	if err != nil {
		t.Fatal(err)
	}
	for _, w := range want {
		if !strings.Contains(string(stub), w) {
			t.Fatalf("port.go lacks %q:\n%s", w, stub)
		}
	}
	if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port), 0o644); err != nil {
		t.Fatal(err)
	}
	// A port may change a stub's types (an `unknown` result made float64): refresh reads them.
	if _, err := bridge.Refresh(dir); err != nil {
		t.Fatal(err)
	}
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	if err := h.Build(context.Background(), dir); err != nil {
		t.Fatalf("build: %v", err)
	}
	return root, dir
}

// pbrRun runs script with tool and reads the JSON object its last line prints.
func pbrRun(t *testing.T, tool, name, script string, args ...string) map[string]any {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command(tool, append([]string{path}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", tool, name, err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var got map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &got); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return got
}

const pbrPySource = `from typing import Optional

DEFAULT_THRESHOLDS = {"hot": 30.0}


def verdict(readings: dict[str, float], thresholds: dict[str, float] = DEFAULT_THRESHOLDS) -> str:
    return "original"


def scan(readings: dict[str, float], thresholds: Optional[dict[str, float]] = None) -> str:
    return "original"


def tally(a: str, tags: list[str], type: Optional[str] = None) -> int:
    return len(a) + len(tags)


def scale(factor: float = -1_000, count: int = 2) -> float:
    return factor * count


def crc(data: bytes) -> bytes:
    return bytes(reversed(data))
`

const pbrPyPort = `package port

import "m_go/goany"

func seen(v goany.Value) string {
	switch {
	case v.IsUndefined():
		return "left out"
	case v.IsNull():
		return "None"
	}
	return "value " + v.String()
}

func Verdict(readings goany.Value, thresholds goany.Value) (string, error) { return seen(thresholds), nil }

func Scan(readings goany.Value, thresholds goany.Value) (string, error) { return seen(thresholds), nil }

func Tally(a string, tags []string, type_ *string) (int64, error) { return int64(len(a) + len(tags)), nil }

func Scale(factor float64, count int64) (float64, error) { return factor * float64(count), nil }

func Crc(data []byte) ([]byte, error) {
	out := make([]byte, len(data))
	for i, b := range data {
		out[len(data)-1-i] = b
	}
	return out, nil
}
`

const pbrPyScript = `
import json, sys
sys.path.insert(0, sys.argv[1])
import m_go as g
out = {}
out["verdict_left_out"] = g.verdict({"a": 1.0})
out["verdict_none"] = g.verdict({"a": 1.0}, None)
out["verdict_value"] = g.verdict({"a": 1.0}, {"hot": 2.0})
out["scan_left_out"] = g.scan({"a": 1.0})
out["scan_none"] = g.scan({"a": 1.0}, None)
out["scale"] = g.scale()
out["scale_type"] = type(g.scale()).__name__
c = g.crc(b"\x01\x02\xff")
out["crc"] = list(c)
out["crc_type"] = type(c).__name__
def refused(f):
    try:
        f()
    except Exception as e:
        return type(e).__name__ + ": " + str(e)
    return "accepted"
out["surrogate_a"] = refused(lambda: g.tally("\ud800", []))
out["surrogate_tags"] = refused(lambda: g.tally("x", ["ok", "\udc00"]))
out["surrogate_type"] = refused(lambda: g.tally("x", [], "\ud800"))
print(json.dumps(out))
`

// optional_object_params_bind_as_option_bound, optional_object_wrapper_accepts_none,
// explicit_none_for_a_non_none_default_is_not_an_argument_left_out, integer_defaults_match_the_rust_parameter_type,
// bytes_params_and_results_convert_directly_without_json and string_params_refuse_a_lone_surrogate_by_name
// (codegen_py.rs), through python3.
func TestParityPythonWrapperPassesNoneDefaultsBytesAndRefusesLoneSurrogates(t *testing.T) {
	needTools(t, "python3", "go")
	_, dir := pbrBuilt(t, core.LangPython, "m.py", map[string]string{"m.py": pbrPySource}, []string{
		"func Verdict(readings goany.Value, thresholds goany.Value) (string, error)",
		"func Scan(readings goany.Value, thresholds goany.Value) (string, error)",
		"func Tally(a string, tags []string, type_ *string) (int64, error)",
		"func Scale(factor float64, count int64) (float64, error)",
		"func Crc(data []byte) ([]byte, error)",
	}, pbrPyPort)
	got := pbrRun(t, "python3", "call.py", pbrPyScript, filepath.Join(dir, "python"))
	for key, want := range map[string]any{
		// An optional structured parameter takes None, and a None given for a default that is not
		// None is an argument, not one left out.
		"verdict_left_out": "left out",
		"verdict_none":     "None",
		"verdict_value":    `value {"hot":2.0}`,
		// A None default is a literal the wrapper fills in: left out or given, the port gets None.
		"scan_left_out": "None",
		"scan_none":     "None",
		// The literal defaults, written into the wrapper, reach the port as its types: -1000.0 * 2.
		"scale":      -2000.0,
		"scale_type": "float",
		"crc_type":   "bytes",
	} {
		if got[key] != want {
			t.Errorf("%s: %v, want %v", key, got[key], want)
		}
	}
	if b, _ := json.Marshal(got["crc"]); string(b) != "[255,2,1]" {
		t.Errorf("crc: %s", b)
	}
	// A lone surrogate is no Go string: the call is refused, and the refusal names the parameter.
	for key, param := range map[string]string{"surrogate_a": "a", "surrogate_tags": "tags", "surrogate_type": "type"} {
		msg, _ := got[key].(string)
		if msg == "accepted" || !strings.Contains(msg, "'"+param+"'") {
			t.Errorf("%s: %q does not refuse the lone surrogate by the parameter's name", key, msg)
		}
	}
}

const pbrTSSource = `export function ratio(a: number, b: number): unknown { return a / b }
export function refusal(raw: string): string | null { return raw ? raw : null }
export function maybe(raw: string): string | undefined { return raw ? raw : undefined }
export function show(v: unknown): string { return JSON.stringify(v) }
`

const pbrTSPort = `package port

import "m_go/goany"

func Ratio(a float64, b float64) (float64, error) { return a / b, nil }

func Refusal(raw string) (*string, error) {
	if raw == "" {
		return nil, nil
	}
	return &raw, nil
}

func Maybe(raw string) (*string, error) {
	if raw == "" {
		return nil, nil
	}
	return &raw, nil
}

func Show(v goany.Value) (string, error) { return v.String(), nil }
`

const pbrTSScript = `
const g = require(process.argv[2])
const out = {}
out.nan = Number.isNaN(g.ratio(0, 0))
out.inf = g.ratio(1, 0) === Infinity
out.neginf = g.ratio(-1, 0) === -Infinity
out.half = g.ratio(1, 2)
out.refusalNull = g.refusal('') === null
out.maybeUndefined = g.maybe('') === undefined
out.refusal = g.refusal('x')
out.url = g.show(new URL('https://example.com/a'))
out.keyed = g.show({ item: [{ toJSON(k) { return 'key ' + k } }] })
console.log(JSON.stringify(out))
`

// a_scalar_float_under_an_untyped_declaration_keeps_nan_and_infinities (wire.rs),
// binds_an_option_by_the_source_return_type and the_cjs_codec_keeps_marker_shaped_data (codegen.rs),
// through node: a float64 port under an \`unknown\` declaration answers NaN and the infinities, a nil
// result is null or undefined as the source's type says, and an argument with toJSON crosses as
// JSON.stringify would write it.
func TestParityNodeWrapperKeepsNaNTellsNullFromUndefinedAndCallsToJSON(t *testing.T) {
	needTools(t, "node", "npm", "go")
	_, dir := pbrBuilt(t, core.LangTS, "m.ts", map[string]string{"m.ts": pbrTSSource, "package.json": `{"name":"m","version":"1.0.0"}`}, []string{
		"func Ratio(a float64, b float64) (goany.Value, error)",
		"func Refusal(raw string) (*string, error)",
		"func Maybe(raw string) (*string, error)",
		"func Show(v goany.Value) (string, error)",
	}, pbrTSPort)
	got := pbrRun(t, "node", "call.cjs", pbrTSScript, filepath.Join(dir, "index.cjs"))
	for key, want := range map[string]any{
		"nan": true, "inf": true, "neginf": true, "half": 0.5,
		"refusalNull": true, "maybeUndefined": true, "refusal": "x",
		"url":   `"https://example.com/a"`,
		"keyed": `{"item":["key 0"]}`,
	} {
		if got[key] != want {
			t.Errorf("%s: %v, want %v", key, got[key], want)
		}
	}
}

// 5.2.0 (#1201, #1226): `bridge --as-json` on a unit of another language says it is for TypeScript or
// JavaScript, instead of "it has none".
func TestParity62PostAsJSONOnAnotherLanguageNamesItsScope(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src", "m.py"), []byte("def first(xs):\n    return xs[0]\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err := bridge.Bridge(bridge.Options{Root: root, Unit: "src/m.py", Lang: core.LangPython, AsJSON: []string{"T"}})
	if err == nil || !strings.Contains(err.Error(), "TypeScript/JavaScript") || strings.Contains(err.Error(), "it has none") {
		t.Errorf("%v", err)
	}
}
