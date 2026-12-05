package python

import (
	"encoding/json"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
)

// asMap turns a value into its JSON object, without the `line` keys (the recorded manifest was
// written from an earlier state of the fixture, so its line numbers moved).
func asMap(t *testing.T, v any) map[string]any {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(data, &m); err != nil {
		t.Fatal(err)
	}
	stripLines(m)
	return m
}

func stripLines(v any) {
	switch x := v.(type) {
	case map[string]any:
		delete(x, "line")
		for _, c := range x {
			stripLines(c)
		}
	case []any:
		for _, c := range x {
			stripLines(c)
		}
	}
}

func TestTheFixtureUnitMatchesTheRealManifestFieldForField(t *testing.T) {
	data, err := os.ReadFile(fixture("python-textkit-manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	var manifest struct {
		Exports []map[string]any `json:"exports"`
		Classes []map[string]any `json:"classes"`
		JSOnly  []map[string]any `json:"js_only"`
	}
	if err := json.Unmarshal(data, &manifest); err != nil {
		t.Fatal(err)
	}
	ue, err := Plugin{}.Exports(fixture("python"), "src/textkit/")
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"src/textkit/__init__.py", "src/textkit/stack.py", "src/textkit/words.py"}; !reflect.DeepEqual(ue.Files, want) {
		t.Errorf("files %v", ue.Files)
	}
	mine := map[string]map[string]any{}
	for _, e := range ue.Exports {
		mine[e.Name] = asMap(t, e)
	}
	// Every export the manifest recorded is read back with the same fields.
	for _, want := range manifest.Exports {
		stripLines(want)
		got, ok := mine[want["name"].(string)]
		if !ok {
			t.Errorf("export %v is missing", want["name"])
			continue
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("export %v:\n got %v\nwant %v", want["name"], got, want)
		}
	}
	// The class, field for field (its `blocker` is null).
	if len(ue.Classes) != 1 {
		t.Fatalf("classes: %+v", ue.Classes)
	}
	gotClass := asMap(t, ue.Classes[0])
	wantClass := manifest.Classes[0]
	stripLines(wantClass)
	if !reflect.DeepEqual(gotClass, wantClass) {
		t.Errorf("class:\n got %v\nwant %v", gotClass, wantClass)
	}
	// What stays in Python, with the reference's reasons.
	keptReason := map[string]string{}
	for _, k := range ue.Kept {
		keptReason[k.Name] = k.Reason
	}
	for _, want := range manifest.JSOnly {
		name := want["name"].(string)
		if keptReason[name] != want["reason"] {
			t.Errorf("kept %s: %q, want %q", name, keptReason[name], want["reason"])
		}
	}
	// Since the manifest was written, the fixture gained a dataclass and a function taking an
	// optional object.
	if r := keptReason["Limits"]; !strings.HasPrefix(r, "class: decorated with `@dataclasses.dataclass`") {
		t.Errorf("Limits: %q", r)
	}
	if clipped, ok := mine["clipped"]; !ok || clipped["params"].([]any)[1].(map[string]any)["ts_type"] != "Limits | undefined" {
		t.Errorf("clipped: %v", mine["clipped"])
	}
	if _, ok := mine["_private_helper"]; ok {
		t.Error("a private helper is exported")
	}
}

func TestAFileOfAUnitCanBeBridgedOnItsOwn(t *testing.T) {
	ue, err := Plugin{}.Exports(fixture("python"), "src/textkit/stack.py")
	if err != nil {
		t.Fatal(err)
	}
	if len(ue.Files) != 1 || len(ue.Exports) != 0 || len(ue.Classes) != 1 || ue.Classes[0].Name != "Stack" {
		t.Errorf("%+v", ue)
	}
	if _, err := (Plugin{}).Exports(fixture("python"), "src/nothing/"); err == nil {
		t.Error("an unknown unit must be an error")
	}
}

func TestThePluginIsRegistered(t *testing.T) {
	p, err := core.PluginFor(core.LangPython)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := p.(lang.Analyzer); !ok {
		t.Error("the registered Python plugin is not an Analyzer")
	}
}

// bridgeOne plans one file the way `bridge` does: the names that cross and `name: reason` of
// what stays.
func bridgeOne(t *testing.T, file, source string) (exports, kept []string) {
	t.Helper()
	root := scratch(t, map[string]string{file: source})
	ue, err := Plugin{}.Exports(root, file)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range ue.Exports {
		exports = append(exports, e.Name)
	}
	for _, c := range ue.Classes {
		exports = append(exports, "class "+c.Name)
	}
	for _, k := range ue.Kept {
		kept = append(kept, k.Name+": "+k.Reason)
	}
	return
}

func keptFor(kept []string, name string) string {
	for _, k := range kept {
		if strings.HasPrefix(k, name+": ") {
			return k
		}
	}
	return ""
}

func TestPythonBridgesMutatorsAndPrintersAndKeepsWhatItCannotSee(t *testing.T) {
	exports, kept := bridgeOne(t, "m.py", "import sys\n\n"+
		"def sort_in_place(xs: list[int]) -> None:\n    xs.sort()\n\n"+
		"def untyped_void(xs):\n    xs.append(1)\n\n"+
		"def shout(s: str) -> str:\n    print(s)\n    return s.upper()\n\n"+
		"def grow(xs: list[int]) -> int:\n    xs[0] = 1\n    return len(xs)\n\n"+
		"def warn(s: str) -> str:\n    print(s, file=sys.stderr)\n    return s\n\n"+
		"def total(xs: list[int]) -> int:\n    return sum(xs)\n")
	for _, name := range []string{"sort_in_place", "untyped_void", "shout", "grow", "total"} {
		if !contains(exports, name) {
			t.Errorf("%s: %v / %v", name, exports, kept)
		}
	}
	if r := keptFor(kept, "warn"); !strings.Contains(r, "prints") {
		t.Errorf("warn: %v", kept)
	}
	ue, _ := Plugin{}.Exports(scratch(t, map[string]string{"m.py": "def sort_in_place(xs: list[int]) -> None:\n    xs.sort()\n\ndef shout(s: str) -> str:\n    print(s)\n    return s\n"}), "m.py")
	if got := ue.Exports[0]; !reflect.DeepEqual(got.Mutates, []string{"xs"}) || got.Prints {
		t.Errorf("sort_in_place: %+v", got)
	}
	if got := ue.Exports[1]; len(got.Mutates) != 0 || !got.Prints {
		t.Errorf("shout: %+v", got)
	}
}

func TestAFunctionThatReturnsNothingIsKeptEvenWhenItDoesNothingVisible(t *testing.T) {
	exports, kept := bridgeOne(t, "v.py", "def noop(n: int) -> None:\n    pass\n\ndef one(n: int) -> int:\n    return n\n")
	if !reflect.DeepEqual(exports, []string{"one"}) {
		t.Errorf("%v", exports)
	}
	if r := keptFor(kept, "noop"); !strings.Contains(r, "returns nothing") {
		t.Errorf("%v", kept)
	}
}

func TestExportsThatReadTheEnvironmentOrSharedStateAreKept(t *testing.T) {
	exports, kept := bridgeOne(t, "e.py", "import os\n\nCOUNT = 0\n\n"+
		"def home() -> str:\n    return os.environ.get('HOME', '')\n\n"+
		"def counter() -> int:\n    global COUNT\n    COUNT += 1\n    return COUNT\n\n"+
		"def twice(n: int) -> int:\n    return n * 2\n")
	if !reflect.DeepEqual(exports, []string{"twice"}) {
		t.Errorf("%v", exports)
	}
	if r := keptFor(kept, "home"); !strings.Contains(r, "reads the environment") {
		t.Errorf("%v", kept)
	}
	if r := keptFor(kept, "counter"); !strings.Contains(r, "state") {
		t.Errorf("%v", kept)
	}
}

func TestPythonKeepsAStringParameterANumberWouldNotCover(t *testing.T) {
	names, _ := bridgeOne(t, "p.py", "def parse(s):\n    return int(s) + 1\n")
	if !reflect.DeepEqual(names, []string{"parse"}) {
		t.Errorf("%v", names)
	}
	fns, _ := exports("p.py", "def parse(s):\n    return int(s) + 1\n")
	if fns[0].Params[0].TSType != "unknown" {
		t.Errorf("%q", fns[0].Params[0].TSType)
	}
}

func exports2(path, source string) ([]lang.Fn, []lang.Class) {
	return fileExports(path, []byte(source))
}

func TestKeptReasonsOfTheSignature(t *testing.T) {
	_, kept := bridgeOne(t, "k.py", "from typing import Callable, Iterator\n\n"+
		"def apply(fn, value):\n    return fn(value)\n\n"+
		"def configure(**options):\n    return options\n\n"+
		"def spread(*args):\n    return args\n\n"+
		"def gen(n: int):\n    yield n\n\n"+
		"def takes(cb: Callable[[int], int]) -> int:\n    return cb(1)\n\n"+
		"import functools\n@functools.wraps(len)\ndef wrapped(x: int) -> int:\n    return x\n\n"+
		"def build_parser() -> argparse.ArgumentParser:\n    return None\n\n"+
		"def main() -> int:\n    return 0\n\nif __name__ == '__main__':\n    main()\n")
	for name, want := range map[string]string{
		"apply":        "calls its parameter `fn`: a callable",
		"configure":    "takes `**kwargs`",
		"spread":       "takes `*args`",
		"gen":          "generator: returns a lazy iterator",
		"takes":        "takes or returns a function",
		"wrapped":      "decorated with `@functools.wraps`",
		"build_parser": "command-line entry point",
		"main":         "command-line entry point",
	} {
		if r := keptFor(kept, name); !strings.Contains(r, want) {
			t.Errorf("%s: want %q, got %q", name, want, r)
		}
	}
}

func TestClassesThatCannotCrossStayWithTheirReason(t *testing.T) {
	exports, kept := bridgeOne(t, "c.py", "class Base:\n    pass\n\n"+
		"class Child(Base):\n    def f(self) -> int:\n        return 1\n\n"+
		"class Bag:\n    items = []\n    def __init__(self, n: int):\n        self.n = n\n\n"+
		"class Ok:\n    def __init__(self, n: int = 1):\n        self._n = n\n    def get(self) -> int:\n        return self._n\n    def clone(self) -> 'Ok':\n        return Ok(self._n)\n\n"+
		"class Good:\n    def get(self, n: int) -> int:\n        return n\n\n"+
		"class Callback:\n    def run(self, fn):\n        return fn(1)\n")
	if !contains(exports, "class Good") || contains(exports, "class Ok") {
		t.Errorf("%v / %v", exports, kept)
	}
	for name, want := range map[string]string{
		"Child":    "class: inherits from Base",
		"Bag":      "class: public attribute `n`, public class attribute `items`",
		"Ok":       "class: method `clone` returns an instance",
		"Callback": "class: `run`: calls its parameter `fn`: a callable",
	} {
		if r := keptFor(kept, name); !strings.Contains(r, want) {
			t.Errorf("%s: want %q, got %q", name, want, r)
		}
	}
}

func TestAsyncFunctionsAndFunctionsThatReturnClosuresStayInPython(t *testing.T) {
	exports, kept := bridgeOne(t, "a.py", "import asyncio\n\n"+
		"async def fetch(n: int) -> int:\n    await asyncio.sleep(0)\n    return n\n\n"+
		"def adder(n: int):\n    return lambda x: x + n\n\n"+
		"def make(n: int):\n    def inner(x):\n        return x * n\n    return inner\n\n"+
		"def pair(n: int):\n    if n:\n        def f():\n            return n\n        return n, f\n    return n, None\n\n"+
		"def uses_lambda(xs: list[int]) -> list[int]:\n    return sorted(xs, key=lambda x: -x)\n\n"+
		"def helper_inside(n: int) -> int:\n    def sq(x):\n        return x * x\n    return sq(n)\n")
	if !reflect.DeepEqual(exports, []string{"uses_lambda", "helper_inside"}) {
		t.Errorf("bridged: %v / kept %v", exports, kept)
	}
	for name, want := range map[string]string{
		"fetch": "async: calling it returns a coroutine",
		"adder": "returns a `lambda`",
		"make":  "returns its inner function `inner`",
		"pair":  "returns its inner function `f`",
	} {
		if r := keptFor(kept, name); !strings.Contains(r, want) {
			t.Errorf("%s: want %q, got %q", name, want, r)
		}
	}
}
