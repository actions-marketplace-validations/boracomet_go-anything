package shadow_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
	"github.com/boracomet/go-anything/internal/shadow"
)

// The shadow tests of rust-anything's src/shadow.rs and tests/switch.rs. As there, a stand-in
// plays the built Go module (a plain Python package, or an index.cjs with an empty library file
// beside it), so nothing is compiled; the original, the bridge and the shadow are real.

// pshUnit bridges one source file of a scratch repository.
func pshUnit(t *testing.T, file, source string) (root, dir string, m *core.Manifest) {
	t.Helper()
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pshWrite(t, filepath.Join(root, file), source)
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: file})
	if err != nil {
		t.Fatal(err)
	}
	return root, out.ModuleDir, out.Manifest
}

func pshWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// pshStandInPython is the built module's package: python/<lib>/__init__.py.
func pshStandInPython(t *testing.T, dir string, m *core.Manifest, body string) {
	t.Helper()
	pshWrite(t, filepath.Join(dir, codegen.PythonPackage(m), "__init__.py"), body)
}

// pshStandInNode is the built module of a TS unit: index.cjs, an empty library file where the
// build puts it, and a koffi package for the wrapper's require to find (the shadow checks both
// are there before it loads the wrapper, as the wrapper loads them on its first call).
func pshStandInNode(t *testing.T, dir string, m *core.Manifest, body string) {
	t.Helper()
	pshWrite(t, filepath.Join(dir, "index.cjs"), body)
	lib := codegen.LibName(m)
	pshWrite(t, filepath.Join(dir, "build", "lib"+lib+".dylib"), "")
	pshWrite(t, filepath.Join(dir, "build", "lib"+lib+".so"), "")
	pshWrite(t, filepath.Join(dir, "node_modules", "koffi", "package.json"), "{\"name\":\"koffi\",\"version\":\"0.0.0\",\"main\":\"index.js\"}\n")
	pshWrite(t, filepath.Join(dir, "node_modules", "koffi", "index.js"), "module.exports = {}\n")
}

// pshRun runs a command in dir without the switches set, and returns the last line it printed.
func pshRun(t *testing.T, dir, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	for _, kv := range os.Environ() {
		if !strings.HasPrefix(kv, core.EnvMode+"=") && !strings.HasPrefix(kv, core.EnvUnitPrefix) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "PYTHONDONTWRITEBYTECODE=1", "NODE_NO_WARNINGS=1")
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	if err := cmd.Run(); err != nil {
		t.Fatalf("%s: %v\n%s%s", name, err, stdout.String(), stderr.String())
	}
	lines := strings.Split(strings.TrimRight(stdout.String(), "\n"), "\n")
	return lines[len(lines)-1]
}

func pshJSON(t *testing.T, line string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(line), &v); err != nil {
		t.Fatalf("%v: %s", err, line)
	}
	return v
}

func pshShadow(t *testing.T, dir string) string {
	t.Helper()
	o, err := shadow.Shadow(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	return o.Path
}

func pshEqual(t *testing.T, what string, got any, wantJSON string) {
	t.Helper()
	var want any
	if err := json.Unmarshal([]byte(wantJSON), &want); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.Marshal(got)
		t.Errorf("%s = %s, want %s", what, g, wantJSON)
	}
}

// shadow.rs: python_shadow_calls_on_two_threads_leave_stdout_to_the_app.
func TestParityPythonShadowCallsOnTwoThreadsLeaveStdoutToTheApp(t *testing.T) {
	enabletest.Need(t, "python3")
	source := "import threading\n\ngates = {}\n\n\ndef shout(x):\n    print(\"orig:\", x)\n    gate = gates.get(x)\n    if gate:\n        gate[0].set()\n        gate[1].wait()\n    return x\n"
	root, dir, m := pshUnit(t, "orig.py", source)
	pshStandInPython(t, dir, m, "import sys\n\n\ndef shout(x):\n    sys.stdout.write(\"orig: %s\\n\" % x)\n    return x\n")
	path := pshShadow(t, dir)
	script := `import io, json, sys, threading
sys.path.insert(0, sys.argv[1])
real = io.StringIO()
sys.stdout = real
import orig_shadow as s
import orig
gates = {x: (threading.Event(), threading.Event()) for x in (1, 2)}
orig.gates.update(gates)
a = threading.Thread(target=s.shout, args=(1,))
a.start()
gates[1][0].wait()
b = threading.Thread(target=s.shout, args=(2,))
b.start()
gates[2][0].wait()
print("app")
gates[1][1].set()
a.join()
gates[2][1].set()
b.join()
restored = sys.stdout is real
print("after")
sys.stdout = sys.__stdout__
print(json.dumps({"restored": restored, "text": real.getvalue(), "stats": s.stats}))
`
	out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	if out["restored"] != true {
		t.Errorf("sys.stdout was not given back: %v", out)
	}
	if out["text"] != "orig: 1\norig: 2\napp\nafter\n" {
		t.Errorf("text = %q", out["text"])
	}
	pshEqual(t, "stats", out["stats"], `{"calls": 2, "mismatches": 0}`)
}

// shadow.rs: python_shadow_returns_a_result_too_deep_to_compare.
func TestParityPythonShadowReturnsAResultTooDeepToCompare(t *testing.T) {
	enabletest.Need(t, "python3")
	source := "def nest(n):\n    v = []\n    for _ in range(n):\n        v = [v]\n    return v\n\n\ndef nest_loud(n):\n    print(\"nest\")\n    return nest(n)\n"
	root, dir, m := pshUnit(t, "orig.py", source)
	pshStandInPython(t, dir, m, "import sys\n\n\ndef nest(n):\n    return []\n\n\ndef nest_loud(n):\n    sys.stdout.write(\"nest\\n\")\n    return []\n")
	path := pshShadow(t, dir)
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import orig_shadow as s
seen = []
s.on_mismatch(seen.append)
out = []
for f in (s.nest, s.nest_loud):
    try:
        v = f(5000)
        out.append(type(v).__name__)
    except BaseException as e:
        out.append(type(e).__name__)
print(json.dumps({"out": out, "stats": s.stats, "seen": len(seen)}))
`
	out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	pshEqual(t, "out", out["out"], `["list", "list"]`)
	pshEqual(t, "stats", out["stats"], `{"calls": 2, "mismatches": 2}`)
	if out["seen"] != float64(2) {
		t.Errorf("seen = %v", out["seen"])
	}
}

// shadow.rs: typescript_shadow_returns_a_result_too_deep_to_compare.
func TestParityTypeScriptShadowReturnsAResultTooDeepToCompare(t *testing.T) {
	enabletest.Need(t, "node")
	source := "export function nest(n: number): unknown[] {\n  let v: unknown[] = []\n  for (let i = 0; i < n; i++) v = [v]\n  return v\n}\n\n" +
		"export async function nestLater(n: number): Promise<unknown[]> {\n  return nest(n)\n}\n\n" +
		"export function nestTwin(n: number): unknown {\n  return nest(n)\n}\n"
	root, dir, m := pshUnit(t, "deep.ts", source)
	pshWrite(t, filepath.Join(root, "package.json"), "{\"name\":\"t\",\"version\":\"1.0.0\",\"type\":\"module\"}\n")
	pshStandInNode(t, dir, m, "exports.nest = () => []\nexports.nestLater = async () => []\nexports.nestTwin = () => ({ $unencodable: 'Array' })\n")
	path := pshShadow(t, dir)
	script := `import { pathToFileURL } from 'node:url'
const s = await import(pathToFileURL(process.argv[1]).href)
s.onMismatch(() => {})
const out = []
for (const f of [s.nest, s.nestLater, s.nestTwin]) {
  try { out.push(Array.isArray(await f(200000))) } catch (e) { out.push(e.constructor.name) }
}
await new Promise(r => setTimeout(r, 0))
console.log(JSON.stringify({ out, stats: s.shadowStats }))`
	out := pshJSON(t, pshRun(t, root, "node", "--no-warnings", "--input-type=module", "-e", script, path))
	pshEqual(t, "out", out["out"], `[true, true, true]`)
	// A port answering what an unencodable result is named as is no match.
	pshEqual(t, "stats", out["stats"], `{"calls": 3, "mismatches": 3}`)
}

// switch.rs: the_python_shadow_reports_keyword_arguments_of_methods_and_constructors_too.
func TestParityPythonShadowReportsKeywordArgumentsOfMethodsAndConstructorsToo(t *testing.T) {
	enabletest.Need(t, "python3")
	source := "class Stack:\n    \"\"\"A bounded stack of strings.\"\"\"\n\n    def __init__(self, capacity: int = 8):\n        if capacity < 1:\n            raise ValueError(\"capacity must be at least 1\")\n        self._items: list[str] = []\n        self._capacity = capacity\n\n" +
		"    def push(self, item: str) -> int:\n        if len(self._items) >= self._capacity:\n            raise OverflowError(\"stack is full\")\n        self._items.append(item)\n        return len(self._items)\n\n" +
		"    def size(self) -> int:\n        return len(self._items)\n"
	root, dir, m := pshUnit(t, "stack.py", source)
	if len(m.Classes) != 1 {
		t.Fatalf("classes = %+v", m.Classes)
	}
	// A port that refuses a capacity of 10 and answers `push` differently.
	pshStandInPython(t, dir, m, "class Stack:\n    def __init__(self, capacity=8):\n        if capacity > 5:\n            raise ValueError('too big')\n\n    def push(self, item):\n        return 99\n\n    def size(self):\n        return 0\n")
	path := pshShadow(t, dir)
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import stack_shadow as s
seen = []
s.on_mismatch(seen.append)
s.Stack(capacity=10)
st = s.Stack(capacity=3)
pushed = st.push(item='x')
print(json.dumps({"seen": seen, "pushed": pushed, "size": st.size()}))
`
	out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	seen, _ := out["seen"].([]any)
	if len(seen) != 3 {
		t.Fatalf("reports: %v", out["seen"])
	}
	first, second := seen[0].(map[string]any), seen[1].(map[string]any)
	if first["fn"] != "Stack constructor" {
		t.Errorf("first report: %v", first)
	}
	pshEqual(t, "kwargs of the constructor", first["kwargs"], `{"capacity": 10}`)
	if second["fn"] != "Stack.push" {
		t.Errorf("second report: %v", second)
	}
	pshEqual(t, "kwargs of push", second["kwargs"], `{"item": "x"}`)
	// Callers get the original's answers.
	if out["pushed"] != float64(1) || out["size"] != float64(1) {
		t.Errorf("the caller got %v and %v", out["pushed"], out["size"])
	}
}

// grow.py is bridged as a function that changes nothing (bridge has the port take a list it
// changes by pointer); the mutating original replaces it afterwards, as the shadow reads it when
// it is called.
func pshGrow(t *testing.T) (root, path string) {
	t.Helper()
	root, dir, m := pshUnit(t, "grow.py", "def grow(items):\n    return len(items) + 1\n")
	pshWrite(t, filepath.Join(root, "grow.py"), "def grow(items):\n    items.append('x')\n    return len(items)\n")
	pshStandInPython(t, dir, m, "def grow(items):\n    return 99\n")
	return root, pshShadow(t, dir)
}

// switch.rs: the_python_shadow_reports_keyword_arguments_as_they_were_before_the_call.
func TestParityPythonShadowReportsKeywordArgumentsAsTheyWereBeforeTheCall(t *testing.T) {
	enabletest.Need(t, "python3")
	root, path := pshGrow(t)
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import grow_shadow as s
seen = []
s.on_mismatch(seen.append)
s.grow(items=[])
print(json.dumps({"seen": seen}))
`
	out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	seen, _ := out["seen"].([]any)
	if len(seen) != 1 {
		t.Fatalf("reports: %v", out["seen"])
	}
	// `[]` as it was passed in, not `["x"]` as the original left it.
	pshEqual(t, "kwargs", seen[0].(map[string]any)["kwargs"], `{"items": []}`)
}

// switch.rs: the_python_shadow_never_fails_a_call_because_a_keyword_cannot_be_encoded.
func TestParityPythonShadowNeverFailsACallBecauseAKeywordCannotBeEncoded(t *testing.T) {
	enabletest.Need(t, "python3")
	root, path := pshGrow(t)
	// The caller's value can be read by the function but not iterated by the shadow's encoder: the
	// shadow must still return the original's answer, and say what it could not show.
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import grow_shadow as s
seen = []
s.on_mismatch(seen.append)
class Items(list):
    def __iter__(self):
        raise RuntimeError('no iteration')
result = s.grow(items=Items())
print(json.dumps({"result": result, "seen": seen}))
`
	out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	if out["result"] != float64(1) {
		t.Errorf("the original's answer: %v", out["result"])
	}
	seen, _ := out["seen"].([]any)
	if len(seen) != 1 {
		t.Fatalf("reports: %v", out["seen"])
	}
	pshEqual(t, "kwargs", seen[0].(map[string]any)["kwargs"], `{"items": {"$unencodable": "Items"}}`)
}

const pshFuzzy = `"""Near-duplicate names: every pair whose edit distance is at most ` + "`limit`" + `."""


def levenshtein(a: str, b: str) -> int:
    previous = list(range(len(b) + 1))
    for i, ca in enumerate(a, 1):
        current = [i]
        for j, cb in enumerate(b, 1):
            current.append(min(previous[j] + 1, current[j - 1] + 1, previous[j - 1] + (ca != cb)))
        previous = current
    return previous[-1]


def dedupe(names: list[str], limit: int) -> list[list[str]]:
    pairs = []
    for i in range(len(names)):
        for j in range(i + 1, len(names)):
            if levenshtein(names[i], names[j]) <= limit:
                pairs.append([names[i], names[j]])
    return pairs
`

// switch.rs: the_python_shadow_compares_the_calls_where_the_original_raises.
func TestParityPythonShadowComparesTheCallsWhereTheOriginalRaises(t *testing.T) {
	enabletest.Need(t, "python3")
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	pshWrite(t, filepath.Join(root, "fuzzy.py"), pshFuzzy)
	o, err := bridge.Bridge(bridge.Options{Root: root, Unit: "fuzzy.py", Name: "dedupe-go", Keep: []string{"levenshtein"}})
	if err != nil {
		t.Fatal(err)
	}
	// `dedupe(None, 1)` raises TypeError in the original. The port raises it the same way for
	// `None`, and returns an empty list for a number.
	pshStandInPython(t, o.ModuleDir, o.Manifest, "def dedupe(names, limit):\n    if names is None:\n        raise TypeError(\"object of type 'NoneType' has no len()\")\n    return []\n")
	path := pshShadow(t, o.ModuleDir)
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import dedupe_shadow as s
seen = []
s.on_mismatch(seen.append)
caught = []
for bad in (None, 5):
    try:
        s.dedupe(bad, 1)
    except TypeError as e:
        caught.append(str(e))
print(json.dumps({'caught': caught, 'seen': seen, 'calls': s.stats['calls']}))
`
	out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	// Callers still get the original's exception both times.
	if caught, _ := out["caught"].([]any); len(caught) != 2 {
		t.Errorf("caught = %v", out["caught"])
	}
	// Both calls were compared: the first agrees, the second is a mismatch (the port returned
	// where the original raised).
	if out["calls"] != float64(2) {
		t.Errorf("calls = %v", out["calls"])
	}
	seen, _ := out["seen"].([]any)
	if len(seen) != 1 {
		t.Fatalf("seen = %v", out["seen"])
	}
	s := seen[0].(map[string]any)
	if _, ok := s["expected"].(map[string]any)["error"].(string); !ok {
		t.Errorf("expected = %v", s["expected"])
	}
	pshEqual(t, "actual", s["actual"], `{"ok": []}`)
}

// switch.rs: the_python_shadow_uses_the_driver_encoder_for_paths_and_decimals.
func TestParityPythonShadowUsesTheDriverEncoderForPathsAndDecimals(t *testing.T) {
	enabletest.Need(t, "python3")
	source := "import decimal\nimport pathlib\n\n\ndef where(name: str) -> pathlib.Path:\n    return pathlib.Path(\"/srv\") / name\n\n\ndef amount(text: str) -> decimal.Decimal:\n    return decimal.Decimal(text)\n"
	root, dir, m := pshUnit(t, "places.py", source)
	// A wrong port: another Path root and another Decimal value. Without the driver's `enc` both
	// would collapse to `{"$repr": "<type>"}` and compare equal.
	pshStandInPython(t, dir, m, "import decimal\nimport pathlib\n\n\ndef where(name):\n    return pathlib.Path(\"/tmp\") / name\n\n\ndef amount(_text):\n    return decimal.Decimal(\"2\")\n")
	path := pshShadow(t, dir)
	script := `import json, sys
sys.path.insert(0, sys.argv[1])
import places_shadow as s
seen = []
s.on_mismatch(seen.append)
got_path = str(s.where('a'))
got_dec = str(s.amount('1.10'))
print(json.dumps({'path': got_path, 'dec': got_dec, 'seen': seen, 'stats': s.stats}))
`
	wrong := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	if wrong["path"] != "/srv/a" || wrong["dec"] != "1.10" {
		t.Errorf("the caller got %v and %v", wrong["path"], wrong["dec"])
	}
	pshEqual(t, "stats", wrong["stats"], `{"calls": 2, "mismatches": 2}`)
	seen, _ := wrong["seen"].([]any)
	if len(seen) != 2 {
		t.Fatalf("seen = %v", wrong["seen"])
	}
	pshEqual(t, "expected of where", seen[0].(map[string]any)["expected"], `{"ok": {"$path": "/srv/a"}}`)
	pshEqual(t, "actual of where", seen[0].(map[string]any)["actual"], `{"ok": {"$path": "/tmp/a"}}`)
	pshEqual(t, "expected of amount", seen[1].(map[string]any)["expected"], `{"ok": {"$decimal": "1.10"}}`)
	pshEqual(t, "actual of amount", seen[1].(map[string]any)["actual"], `{"ok": {"$decimal": "2"}}`)

	// A matching port: no mismatch.
	pshStandInPython(t, dir, m, "import decimal\nimport pathlib\n\n\ndef where(name):\n    return pathlib.Path(\"/srv\") / name\n\n\ndef amount(text):\n    return decimal.Decimal(text)\n")
	right := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	pshEqual(t, "stats", right["stats"], `{"calls": 2, "mismatches": 0}`)
	pshEqual(t, "seen", right["seen"], `[]`)
}

// shadow.rs: python_shadow_reports_a_port_that_returns_an_enum_members_value.
func TestParityPythonShadowReportsAPortThatReturnsAnEnumMembersValue(t *testing.T) {
	enabletest.Need(t, "python3")
	source := "import enum\n\n\nclass Level(enum.IntEnum):\n    LOW = 1\n    HIGH = 2\n\n\ndef level(n, *, at=0):\n    return Level.HIGH if n > at else Level.LOW\n\n\ndef loud_level(n, *, at=0):\n    print(n)\n    return level(n, at=at)\n"
	root, dir, m := pshUnit(t, "levels.py", source)
	pshStandInPython(t, dir, m, "import sys\n\n\ndef level(n, *, at=0):\n    return 2 if n > at else 1\n\n\ndef loud_level(n, *, at=0):\n    sys.stdout.write(f\"{n}\\n\")\n    return level(n, at=at)\n")
	path := pshShadow(t, dir)
	journal := filepath.Join(root, "journal.jsonl")
	t.Setenv("GO_ANYTHING_SHADOW_JOURNAL", journal)
	script := `import enum, json, sys
sys.path.insert(0, sys.argv[1])
import levels_shadow as s
s.on_mismatch(lambda m: None)
class Size(enum.IntEnum):
    BIG = 20
    TEN = 10
v = s.level(Size.BIG, at=Size.TEN)
s.loud_level(Size.BIG, at=Size.TEN)
print(json.dumps({"name": v.name, "stats": s.stats}))
`
	out := pshJSON(t, pshRun(t, root, "python3", "-c", script, filepath.Dir(path)))
	if out["name"] != "HIGH" {
		t.Errorf("the caller got %v", out["name"])
	}
	pshEqual(t, "stats", out["stats"], `{"calls": 2, "mismatches": 2}`)
	// The journal's arguments call the original again, so an enum argument is kept by its value.
	data, err := os.ReadFile(journal)
	if err != nil {
		t.Fatal(err)
	}
	want := `{"fn":"level","args":[20],"kwargs":{"at":10}}` + "\n" + `{"fn":"loud_level","args":[20],"kwargs":{"at":10}}` + "\n"
	if string(data) != want {
		t.Errorf("journal = %s, want %s", data, want)
	}
}

// switch.rs: a_ruby_shadow_written_elsewhere_still_finds_the_built_extension. The Ruby shadow
// loads the module's wrapper by a path relative to its own folder, so a shadow written with --out
// anywhere in the repository finds it as the default one does. The module is built for real (the
// Shellwords demo), as TestRubyShadowComparesAndReturnsTheOriginal does.
func TestParityARubyShadowWrittenElsewhereStillFindsTheBuiltModule(t *testing.T) {
	for _, tool := range []string{"ruby", "go"} {
		if _, err := exec.LookPath(tool); err != nil || testing.Short() {
			t.Skip("needs ruby and go")
		}
	}
	src := filepath.Join("..", "..", "demo", "ruby-shellwords")
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	err = filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == ".go-anything" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, "go", "shellwords-go")
	if _, err := build.Build(context.Background(), dir); err != nil {
		t.Fatal(err)
	}
	loadLine := func(path string) string {
		data, _ := os.ReadFile(path)
		for _, l := range strings.Split(string(data), "\n") {
			if strings.Contains(l, "load File.expand_path(") {
				return strings.TrimSpace(l)
			}
		}
		return ""
	}
	script := filepath.Join(t.TempDir(), "run.rb")
	pshWrite(t, script, "require_relative ARGV[0] + \"/shellwords\"\nrequire ARGV[1]\np Shellwords.shellsplit(\"a 'b c' d\")\nputs \"#{GoAnythingShadow.calls} #{GoAnythingShadow.mismatches}\"\n")
	run := func(path string) string {
		out, err := exec.Command("ruby", "-E", "UTF-8:UTF-8", script, repo, path).CombinedOutput()
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return string(out)
	}

	// The default place, in the module's shadow/ folder.
	def, err := shadow.Shadow(dir, "")
	if err != nil {
		t.Fatal(err)
	}
	if got := loadLine(def.Path); !strings.HasPrefix(got, "load File.expand_path(\"../") || !strings.Contains(got, "__dir__)") {
		t.Errorf("the default shadow loads the wrapper with %q", got)
	}
	if got := run(def.Path); got != "[\"a\", \"b c\", \"d\"]\n1 0\n" {
		t.Errorf("the default shadow:\n%s", got)
	}

	// Anywhere else: where the wrapper is, from the shadow's own folder.
	elsewhere := filepath.Join(repo, "elsewhere", "shellwords_shadow.rb")
	if _, err := shadow.Shadow(dir, elsewhere); err != nil {
		t.Fatal(err)
	}
	if got := loadLine(elsewhere); !strings.HasPrefix(got, "load File.expand_path(\"../go/shellwords-go/") {
		t.Errorf("the shadow written elsewhere loads the wrapper with %q", got)
	}
	if got := run(elsewhere); got != "[\"a\", \"b c\", \"d\"]\n1 0\n" {
		t.Errorf("the shadow written elsewhere:\n%s", got)
	}
}
