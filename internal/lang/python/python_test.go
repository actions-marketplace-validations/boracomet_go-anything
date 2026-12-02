package python

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/modules"
	"github.com/boracomet/go-anything/internal/risks"
)

// withTable stands in a dependency table that knows these names, so the resolution tests do not
// depend on the contents of modules.toml.
func withTable(t *testing.T, names ...string) {
	t.Helper()
	old := lookup
	lookup = func(name string) (modules.Match, bool) {
		for _, n := range names {
			if n == name {
				return modules.Match{Go: "x", Fit: modules.Good}, true
			}
		}
		return modules.Match{}, false
	}
	t.Cleanup(func() { lookup = old })
}

func exports(path, source string) ([]lang.Fn, []lang.Class) { return fileExports(path, []byte(source)) }

func fnNames(fns []lang.Fn) []string {
	out := []string{}
	for _, f := range fns {
		out = append(out, f.Name)
	}
	return out
}

func TestMapsTypeHints(t *testing.T) {
	for hint, want := range map[string]string{
		"list[str]":                   "string[]",
		"Optional[int]":               "int | undefined",
		"str | None":                  "string | undefined",
		"dict[str, list[float]]":      "Record<string, number[]>",
		"Literal['a', \"b\"]":         "'a' | 'b'",
		"tuple[int, int]":             "tuple",
		"bytes":                       "pybytes",
		"bytearray":                   "pybytes",
		"memoryview":                  "pybytes",
		"Optional[bytes]":             "pybytes | undefined",
		"list[bytes]":                 "pybytes[]",
		"bytes | None":                "pybytes | undefined",
		"PureWindowsPath":             "PureWindowsPath",
		"PosixPath":                   "PosixPath",
		"pathlib.PurePosixPath":       "pathlib.PurePosixPath",
		"os.PathLike[str]":            "pypath",
		"Path | None":                 "pypath | undefined",
		"Optional[Path]":              "pypath | undefined",
		"list[Path]":                  "pypath[]",
		"DataPath":                    "DataPath",
		"Path":                        "pypath",
		"pathlib.Path":                "pypath",
		"PurePath":                    "pypath",
		"os.PathLike":                 "pypath",
		"list[str | int]":             "(string | int)[]",
		"dict[int, str]":              "dict",
		"Any":                         "unknown",
		"Union[int, str]":             "int | string",
		"typing.Optional[str]":        "string | undefined",
		"Callable[[int], str]":        "(...args: unknown[]) => unknown",
		"Mapping[str, Optional[int]]": "Record<string, int | undefined>",
	} {
		if got := ToTSType(hint); got != want {
			t.Errorf("ToTSType(%q) = %q, want %q", hint, got, want)
		}
	}
	if !strings.Contains(ToTSType("Callable[[int], str]"), "=>") {
		t.Error("a Callable must read as a function type")
	}
}

func TestRequirementNameReadsThePackageOfARequirementsLine(t *testing.T) {
	for line, want := range map[string]string{
		"requests":                            "requests",
		"requests>=2.0":                       "requests",
		"requests >= 2":                       "requests",
		"uvicorn[standard]==0.30":             "uvicorn",
		"requests>=2.0; python_version>\"3\"": "requests",
		"requests # pinned":                   "requests",
		"git+https://example.com/repo.git":    "",
		"./local.whl":                         "",
	} {
		got, _ := requirementName(line)
		if got != want {
			t.Errorf("requirementName(%q) = %q, want %q", line, got, want)
		}
	}
}

func TestNormalizedNameIsThePEP503Form(t *testing.T) {
	for in, want := range map[string]string{
		"Core_Lib.x": "core-lib-x", "Requests": "requests", "my_package": "my-package",
		"my.package": "my-package", "a__b..c": "a-b-c",
	} {
		if got := normalizedName(in); got != want {
			t.Errorf("normalizedName(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestUnixStdlibIsNotExternal(t *testing.T) {
	for _, m := range []string{"fcntl", "termios", "resource", "grp", "pwd", "posix", "syslog"} {
		if !stdlib[m] {
			t.Errorf("%s should resolve as stdlib", m)
		}
	}
}

func res(from, spec string, files map[string]int, ws *lang.Workspace) lang.Resolution {
	return resolve(from, spec, files, newPathIndex(files, ws))
}

func TestStandardLibraryImportsResolveWithoutDependencies(t *testing.T) {
	withTable(t)
	ws := &lang.Workspace{}
	for _, m := range []string{"faulthandler", "site", "bdb", "graphlib", "_thread", "telnetlib", "cgi"} {
		if r := res("main.py", m, map[string]int{}, ws); r.Kind != lang.ToPlatform {
			t.Errorf("%s: %+v", m, r)
		}
	}
	if r := res("main.py", "requests", map[string]int{}, ws); r.Kind != lang.ToExternal {
		t.Errorf("requests: %+v", r)
	}
	if r := res("main.py", "site", map[string]int{"site.py": 0}, ws); r.Kind != lang.ToFile || r.File != 0 {
		t.Errorf("a local site.py: %+v", r)
	}
}

func TestAModuleBesideTheScriptOrOnItsOwnSysPathIsLocal(t *testing.T) {
	withTable(t, "yaml", "redis", "json")
	ws := &lang.Workspace{}
	index := map[string]int{
		"hooks/_kit.py": 0, "hooks/stop_guard.py": 1, "bin/gates.py": 2, "a/util.py": 3,
		"b/util.py": 4, "tools/yaml.py": 5, "hooks/sys.py": 6, "hooks/json.py": 7,
		"app/__init__.py": 8, "app/redis.py": 9, "app/core.py": 10, "app/boltons.py": 11,
	}
	ext := func(from, spec, name string) {
		t.Helper()
		if r := res(from, spec, index, ws); r.Kind != lang.ToExternal || r.Name != name {
			t.Errorf("%s from %s: %+v, want external %s", spec, from, r, name)
		}
	}
	ext("app/core.py", "redis", "redis")
	ext("hooks/stop_guard.py", "boltons", "boltons")
	// A module compiled into the interpreter is found before `sys.path` is searched; any other
	// standard-library module is a file, and the script's sibling comes first.
	if r := res("hooks/stop_guard.py", "sys", index, ws); r.Kind != lang.ToPlatform {
		t.Errorf("sys: %+v", r)
	}
	file := func(from, spec string, want int) {
		t.Helper()
		if r := res(from, spec, index, ws); r.Kind != lang.ToFile || r.File != want {
			t.Errorf("%s from %s: %+v, want file %d", spec, from, r, want)
		}
	}
	file("hooks/stop_guard.py", "json", 7)
	// `import _kit` from a script in the same folder: the script's folder is on `sys.path`.
	file("hooks/stop_guard.py", "_kit", 0)
	// `import gates` after `sys.path.insert(0, ".../bin")`: the only `gates.py` there is.
	file("hooks/stop_guard.py", "gates", 2)
	// The sibling wins over a module of the same name elsewhere.
	file("b/main.py", "util", 4)
	// Two candidates and no sibling: local, but not one file.
	if r := res("hooks/stop_guard.py", "util", index, ws); r.Kind != lang.Unresolved {
		t.Errorf("util: %+v", r)
	}
	// A library the table knows is not hidden by a file of its name elsewhere.
	ext("hooks/stop_guard.py", "yaml", "yaml")
}

func TestThePathIndexAnswersLikeTheScansItReplaces(t *testing.T) {
	withTable(t)
	files := map[string]int{
		"pkg/__init__.py": 0, "pkg/core.py": 1, "pkg/sub/leaf.py": 2, "tools/helper.py": 3,
		"scripts/helper.py": 4, "scripts/solo.py": 5, "top.py": 6, "a/top/inner.py": 7,
		"a/file_named_dir": 8, "notes.txt": 9, "pkg/yaml.py": 10,
	}
	pi := newPathIndex(files, &lang.Workspace{})
	folderByScan := func(top string) bool {
		for p := range files {
			if strings.HasPrefix(p, top+"/") || strings.Contains(p, "/"+top+"/") {
				return true
			}
		}
		return false
	}
	moduleByScan := func(top string) string {
		file := top + ".py"
		var found []int
		for p, i := range files {
			if p == file || strings.HasSuffix(p, "/"+file) {
				k := strings.LastIndex(p, "/")
				if !(k >= 0 && inPackage(p[:k], files)) {
					found = append(found, i)
				}
			}
		}
		switch len(found) {
		case 0:
			return "none"
		case 1:
			return fmt.Sprint("file ", found[0])
		}
		return "unresolved"
	}
	shown := func(r lang.Resolution, ok bool) string {
		switch {
		case !ok:
			return "none"
		case r.Kind == lang.ToFile:
			return fmt.Sprint("file ", r.File)
		}
		return "unresolved"
	}
	for _, top := range []string{"pkg", "sub", "tools", "scripts", "top", "a", "inner", "leaf", "core",
		"helper", "solo", "notes", "file_named_dir", "yaml", "nothing", "", "a/b", "pkg/sub"} {
		if got, want := hasFolder(top, files, pi), folderByScan(top); got != want {
			t.Errorf("folder %q: %v, scan says %v", top, got, want)
		}
		r, ok := moduleElsewhere(top, files, pi)
		if got, want := shown(r, ok), moduleByScan(top); got != want {
			t.Errorf("module %q: %s, scan says %s", top, got, want)
		}
	}
}

func TestResolvingManyImportsOfABigWorkspaceStaysFast(t *testing.T) {
	withTable(t)
	files := map[string]int{}
	for i := 0; i < 10_000; i++ {
		files[fmt.Sprintf("src/pkg%d/mod%d.py", i%100, i)] = i
	}
	pi := newPathIndex(files, &lang.Workspace{})
	start := time.Now()
	for i := 0; i < 10_000; i++ {
		r := resolve("src/pkg1/mod1.py", fmt.Sprintf("unknownlib%d.thing", i), files, pi)
		if r.Kind != lang.ToExternal {
			t.Fatalf("%d: %+v", i, r)
		}
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("took %v", d)
	}
}

func TestADottedImportTheTableKnowsKeepsItsDottedName(t *testing.T) {
	withTable(t, "google.protobuf", "yaml")
	ws := &lang.Workspace{}
	for _, spec := range []string{"google.protobuf", "google.protobuf.json_format"} {
		if r := res("main.py", spec, map[string]int{}, ws); r.Kind != lang.ToExternal || r.Name != "google.protobuf" {
			t.Errorf("%s: %+v", spec, r)
		}
	}
	if r := res("main.py", "yaml.loader", map[string]int{}, ws); r.Kind != lang.ToExternal || r.Name != "yaml" {
		// `yaml.loader` is not in the table: the top name is the library, as in the reference.
		t.Errorf("yaml.loader: %+v", r)
	}
}

func TestRelativeImports(t *testing.T) {
	withTable(t)
	files := map[string]int{"pkg/__init__.py": 0, "pkg/a.py": 1, "pkg/sub/b.py": 2, "top.py": 3}
	for _, c := range []struct {
		from, spec string
		file       int
	}{
		{"pkg/a.py", ".", 0}, {"pkg/a.py", ".sub.b", 2}, {"pkg/sub/b.py", "..a", 1}, {"pkg/sub/b.py", "..", 0},
	} {
		if r := res(c.from, c.spec, files, &lang.Workspace{}); r.Kind != lang.ToFile || r.File != c.file {
			t.Errorf("%s %s: %+v, want %d", c.from, c.spec, r, c.file)
		}
	}
	if r := res("pkg/a.py", ".missing", files, &lang.Workspace{}); r.Kind != lang.Unresolved {
		t.Errorf("%+v", r)
	}
}

func TestReadsExports(t *testing.T) {
	source := "__all__ = ['slug', 'Counter']\n\n" +
		"def slug(text: str, sep: str = '-', *, lower=True) -> str:\n    return text\n\n" +
		"def hidden(x): pass\n\n" +
		"@lru_cache\ndef cached(n: int) -> int:\n    return n\n\n" +
		"def gen(n: int):\n    yield n\n\n" +
		"class Counter:\n    def __init__(self, start: int = 0):\n        self._n = start\n    def add(self, k: int) -> int:\n        return k\n    def _p(self): pass\n\n" +
		"class Point:\n    def __init__(self, x):\n        self.x = x\n"
	fns, classes := exports("m.py", source)
	if got := fnNames(fns); !reflect.DeepEqual(got, []string{"slug"}) {
		t.Fatalf("names %v", got)
	}
	slug := fns[0]
	if slug.Params[1].Default != "'-'" {
		t.Errorf("default %q", slug.Params[1].Default)
	}
	if !slug.Params[2].KeywordOnly || slug.Params[2].TSType != "boolean" {
		t.Errorf("param 2: %+v", slug.Params[2])
	}
	if slug.Returns != "string" {
		t.Errorf("returns %q", slug.Returns)
	}
	if len(classes) != 1 || classes[0].Blocker != nil || len(classes[0].Methods) != 1 {
		t.Fatalf("classes: %+v", classes)
	}

	all, classes := exports("n.py", strings.Replace(source, "__all__ = ['slug', 'Counter']\n", "", 1))
	if got := fnNames(all); !reflect.DeepEqual(got, []string{"slug", "hidden", "cached", "gen"}) {
		t.Fatalf("names %v", got)
	}
	if !all[3].IsGenerator {
		t.Error("gen is a generator")
	}
	if classes[1].Blocker == nil || !strings.Contains(*classes[1].Blocker, "public attribute `x`") {
		t.Errorf("Point blocker %v", classes[1].Blocker)
	}
}

func TestReadsAllAfterADocstringAndImports(t *testing.T) {
	source := "\"\"\"Text helpers.\"\"\"\nfrom os import path\nimport re\n\n__all__ = ['slug', '_kept']\n\n" +
		"def slug(text: str) -> str:\n    return text\n\ndef helper(x: int) -> int:\n    return x\n\n" +
		"def _kept(x: int) -> int:\n    return x\n"
	fns, _ := exports("m.py", source)
	if got := fnNames(fns); !reflect.DeepEqual(got, []string{"slug", "_kept"}) {
		t.Errorf("%v", got)
	}
}

func exported(source string) []string {
	defs := "\ndef a(x: int) -> int:\n    return x\n\ndef b(x: int) -> int:\n    return x\n\ndef _c(x: int) -> int:\n    return x\n"
	fns, _ := exports("m.py", source+defs)
	return fnNames(fns)
}

func TestLaterChangesToAllAreFollowed(t *testing.T) {
	if got := exported("__all__ = ['a']\n__all__ += ['_c']\n"); !reflect.DeepEqual(got, []string{"a", "_c"}) {
		t.Errorf("%v", got)
	}
	if got := exported("__all__ = ['a']\n__all__ = ['b']\n"); !reflect.DeepEqual(got, []string{"b"}) {
		t.Errorf("%v", got)
	}
}

func TestAnnotatedPrefixedAndCommentedAllIsRead(t *testing.T) {
	source := "__all__: list[str]\n__all__: list[str] = [\n    r'a',  # first\n    \"_c\",\n]\n"
	if got := exported(source); !reflect.DeepEqual(got, []string{"a", "_c"}) {
		t.Errorf("%v", got)
	}
}

func TestAnAllBuiltAnyOtherWayFallsBackToPublicNames(t *testing.T) {
	for _, source := range []string{
		"import other\n__all__ = ['a'] + other.__all__\n",
		"__all__ = sorted(['a'])\n",
		"__all__ = ['a']\n__all__.extend(['_c'])\n",
		"__all__ = [f'{1}']\n",
		"import sys\n__all__ = ['a']\nif sys.platform == 'win32':\n    __all__ += ['_c']\n",
		"__all__ = ['\\x61']\n",
		"__all__ = [b'a']\n",
	} {
		if got := exported(source); !reflect.DeepEqual(got, []string{"a", "b"}) {
			t.Errorf("%q: %v", source, got)
		}
	}
}

func TestAnotherModulesAllAndReadsInFunctionsKeepTheList(t *testing.T) {
	source := "import other\n__all__ = ['a']\nnames = other.__all__\n\ndef __dir__():\n    return __all__\n"
	if got := exported(source); !reflect.DeepEqual(got, []string{"a"}) {
		t.Errorf("%v", got)
	}
}

func riskLines(f *lang.FileFacts, r risks.Risk) []int { return f.Risks[r] }

func TestScansRisksAndImports(t *testing.T) {
	facts := scanFile("import os\nfrom .util import helper\nimport re\nx = 7 // 2\nx &= 0xff\nx |= 1\nx ^= 2\nx >>= 1\nre.compile(r'(?<=a)b')\nfor i in range(3): pass\n")
	var specs []string
	for _, i := range facts.Imports {
		specs = append(specs, i.Specifier)
	}
	for _, want := range []string{"os", ".util", ".util.helper"} {
		found := false
		for _, s := range specs {
			found = found || s == want
		}
		if !found {
			t.Errorf("import %s missing from %v", want, specs)
		}
	}
	if len(facts.Risks[risks.DivisionSemantics]) == 0 {
		t.Error("division risk missing")
	}
	if got := riskLines(facts, risks.NumberSemantics); !reflect.DeepEqual(got, []int{5, 6, 7, 8}) {
		t.Errorf("number semantics lines %v", got)
	}
	if len(facts.Risks[risks.RegexSyntax]) == 0 {
		t.Error("regex risk missing")
	}
	if facts.Loops != 1 {
		t.Errorf("loops %d", facts.Loops)
	}
	if facts.ParseErrors != 0 {
		t.Error("clean file has a parse error")
	}
}

func TestPercentFormattingOfAStringLiteralIsNotModulo(t *testing.T) {
	facts := scanFile("a = 'x=%s' % x\nb = ('x=%s, '\n     'y=%s' % (x, y))\nc = (\"%d\" \"%d\") % (1, 2)\n" +
		"d = b'%d' % 3\ne = 7 % n\nf = name % n\nt %= 4\ng = ('%s'  # note\n     ) % x\nh = ('%s' \\\n     ) % x\n")
	if got := riskLines(facts, risks.DivisionSemantics); !reflect.DeepEqual(got, []int{6, 7, 8}) {
		t.Errorf("lines %v", got)
	}
}

func TestInfersNumbersFromArithmetic(t *testing.T) {
	src := "def rgb_to_hsv(r, g, b):\n    maxc = max(r, g, b)\n    return maxc - r\n\ndef greet(name):\n    return 'hi ' + name\n"
	fns, _ := exports("colorsys.py", src)
	var types []string
	for _, p := range fns[0].Params {
		types = append(types, p.TSType)
	}
	if !reflect.DeepEqual(types, []string{"number", "number", "number"}) {
		t.Errorf("%v", types)
	}
	if fns[1].Params[0].TSType != "unknown" {
		t.Errorf("greet: %q", fns[1].Params[0].TSType)
	}
}

func TestRisksAreFoundHoweverTheModuleWasImported(t *testing.T) {
	cases := []struct {
		code string
		risk risks.Risk
	}{
		{"import re\ndef f(s):\n    return re.sub(r'(?<=a)b', '', s)\n", risks.RegexSyntax},
		{"import re as regex\ndef f(s):\n    return regex.sub(r'(?<=a)b', '', s)\n", risks.RegexSyntax},
		{"from re import sub\ndef f(s):\n    return sub(r'(?<=a)b', '', s)\n", risks.RegexSyntax},
		{"from re import compile as rc\ndef f(s):\n    return rc(r'(a)\\1')\n", risks.RegexSyntax},
		{"import re\ndef f(s, p):\n    return re.compile(f'{p}x')\n", risks.DynamicRegex},
		{"import random\ndef f():\n    return random.random()\n", risks.ClockAndRandom},
		{"import random as r\ndef f():\n    return r.random()\n", risks.ClockAndRandom},
		{"from random import randint\ndef f():\n    return randint(1, 2)\n", risks.ClockAndRandom},
		{"from time import time\ndef f():\n    return time()\n", risks.ClockAndRandom},
		{"from datetime import datetime\ndef f():\n    return datetime.now()\n", risks.ClockAndRandom},
		{"import datetime as dt\ndef f():\n    return dt.datetime.now()\n", risks.ClockAndRandom},
		{"import os\ndef f():\n    return os.getenv('USER')\n", risks.SharedState},
		{"counter = 0\ndef f():\n    global counter\n    counter += 1\n    return counter\n", risks.SharedState},
		// Go decision: Python 3 patterns are Unicode by default, Go's `\d` is ASCII.
		{"import re\ndef f(s):\n    return re.match(r'\\d+', s)\n", risks.RegexSyntax},
	}
	for _, c := range cases {
		if f := scanFile(c.code); len(f.Risks[c.risk]) == 0 {
			t.Errorf("%q: %v", c.code, f.Risks)
		}
	}
	// `re.escape` and the method on a result are not patterns.
	f := scanFile("import re\ndef f(s, x):\n    return re.sub('a', 'b', s).strip() + re.escape(x)\n")
	if len(f.Risks[risks.DynamicRegex]) != 0 {
		t.Errorf("%v", f.Risks)
	}
}

func TestOtherScannedRisks(t *testing.T) {
	cases := []struct {
		code string
		risk risks.Risk
	}{
		{"x = eval('1')\n", risks.DynamicCode},
		{"def f(a):\n    return isinstance(a, int)\n", risks.DynamicTyping},
		{"s = {1, 2}\n", risks.UnorderedIteration},
		{"def f(s):\n    return s[1:3]\n", risks.StringOffsets},
		{"def f(s):\n    return s.find('a')\n", risks.StringOffsets},
		{"x = 2 ** 8\n", risks.IntegerSemantics},
		{"def f():\n    raise ValueError('x')\n", risks.Exceptions},
		{"def f():\n    yield 1\n", risks.Generators},
		{"async def f():\n    await g()\n", risks.Async},
		{"class A(B):\n    pass\n", risks.ClassInheritance},
		{"Foo.bar = 1\n", risks.Monkeypatching},
		{"import numba\n@numba.njit\ndef f(x):\n    return x\n", risks.AlreadyCompiled},
		{"import numpy as np\ndef f(a: np.ndarray):\n    return a\n", risks.ArrayParameters},
		{"import threading\nthreading.Thread(target=f)\n", risks.Concurrency},
		{"x = vars()\n", risks.Reflection},
	}
	for _, c := range cases {
		if f := scanFile(c.code); len(f.Risks[c.risk]) == 0 {
			t.Errorf("%q: %v", c.code, f.Risks)
		}
	}
	// `self.x = 1` and lower-case modules are not monkeypatching.
	if f := scanFile("class A:\n    def f(self):\n        self.x = 1\n        os.environ = 2\n"); len(f.Risks[risks.Monkeypatching]) != 0 {
		t.Errorf("%v", f.Risks)
	}
}

func TestAFormatStringIsNotTypedAsANumber(t *testing.T) {
	src := "def show(fmt):\n    return fmt % 3\n\ndef rem(n):\n    return 10 % n\n"
	fns, _ := exports("m.py", src)
	if fns[0].Params[0].TSType != "unknown" || fns[1].Params[0].TSType != "number" {
		t.Errorf("%+v %+v", fns[0].Params, fns[1].Params)
	}
}

func TestAParameterThatMayBeAStringIsNotTypedAsANumber(t *testing.T) {
	src := "def parse(s):\n    return int(s) + 1\n\ndef rep(s, n):\n    return s * n\n\ndef halve(x):\n    return x * 0.5\n"
	fns, _ := exports("m.py", src)
	if fns[0].Params[0].TSType != "unknown" || fns[1].Params[0].TSType != "unknown" ||
		fns[1].Params[1].TSType != "unknown" || fns[2].Params[0].TSType != "number" {
		t.Errorf("%+v %+v %+v", fns[0].Params, fns[1].Params, fns[2].Params)
	}
}

func scratch(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		full := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestReadsInstallRequiresFromSetupCfg(t *testing.T) {
	root := scratch(t, map[string]string{"setup.cfg": strings.Join([]string{
		"[metadata]", "name = demo", "", "[options]", "packages = find:", "install_requires =",
		"    requests>=2.28", "    # a comment inside the list", "    ; another comment", "",
		"    PyYAML >= 6.0 ; python_version >= \"3.9\"", "python_requires = >=3.9", "",
		"[options.extras_require]", "dev =", "    pytest>=7", ""}, "\n")})
	pkg := readPackage(root, "")
	if !reflect.DeepEqual(pkg.Deps, []string{"requests", "pyyaml"}) {
		t.Errorf("%v", pkg.Deps)
	}
	if got := setupCfgRequirements("[options]\ninstall_requires = httpx>=0.25\n"); !reflect.DeepEqual(got, []string{"httpx"}) {
		t.Errorf("%v", got)
	}
	if got := setupCfgRequirements("[options]\ninstall_requires = httpx>=0.25\n    click>=8.0\n"); !reflect.DeepEqual(got, []string{"httpx", "click"}) {
		t.Errorf("%v", got)
	}
}

func TestReadsInstallRequiresFromSetupPy(t *testing.T) {
	root := scratch(t, map[string]string{"setup.py": strings.Join([]string{
		"from setuptools import setup", "setup(", "    name=\"demo\",", "    install_requires=[",
		"        \"requests>=2\",", "        # comment inside list", "        'click>=8.0',",
		"        f\"{pkg}\",", "    ],", "    extras_require={\"dev\": [\"pytest\"]},", ")", ""}, "\n")})
	pkg := readPackage(root, "")
	if !reflect.DeepEqual(pkg.Deps, []string{"requests", "click"}) {
		t.Errorf("%v", pkg.Deps)
	}
	got := setupPyRequirements("import setuptools\nsetuptools.setup(install_requires=(\"httpx==0.27\", 'pyyaml'))\n")
	if !reflect.DeepEqual(got, []string{"httpx", "pyyaml"}) {
		t.Errorf("%v", got)
	}
}

func TestReadsDependenciesFromPyprojectAndPoetry(t *testing.T) {
	root := scratch(t, map[string]string{"pyproject.toml": `[project]
name = "My_App"
dependencies = [
  "requests>=2",   # http
  'Flask[async]==3',
]

[tool.poetry.dependencies]
python = "^3.10"
Django = "^5"
"quoted.pkg" = "*"

[tool.poetry.dependencies.extra_lib]
version = "1"
`})
	pkg := readPackage(root, "")
	if pkg.Name != "my-app" {
		t.Errorf("name %q", pkg.Name)
	}
	if !reflect.DeepEqual(pkg.Deps, []string{"requests", "flask", "django", "quoted-pkg", "extra-lib"}) {
		t.Errorf("%v", pkg.Deps)
	}
}

func fixture(name string) string {
	return filepath.Join("..", "..", "..", "testdata", "fixtures", "analyze", name)
}

func TestARequirementsFileNamesPackagesNotURLs(t *testing.T) {
	pkg := readPackage(fixture("python-reqs"), "")
	for _, name := range []string{"requests", "flask", "myapp", "six"} {
		if !contains(pkg.Deps, name) {
			t.Errorf("%s: %v", name, pkg.Deps)
		}
	}
	for _, bogus := range []string{"git", ".", "foo"} {
		if contains(pkg.Deps, bogus) {
			t.Errorf("%s is not a package a registry serves: %v", bogus, pkg.Deps)
		}
	}
}

func TestARequirementsIncludeIsFollowedOnce(t *testing.T) {
	ws, err := discover(fixture("python-includes"))
	if err != nil {
		t.Fatal(err)
	}
	deps := append([]string(nil), ws.Packages[0].Deps...)
	sort.Strings(deps)
	var uniq []string
	for _, d := range deps {
		if len(uniq) == 0 || uniq[len(uniq)-1] != d {
			uniq = append(uniq, d)
		}
	}
	if !reflect.DeepEqual(uniq, []string{"flask", "pytest", "ruff", "six"}) {
		t.Errorf("%v", uniq)
	}
	// `base.txt` and `common.txt` include each other: each is read once.
	if len(deps) != len(uniq) {
		t.Errorf("a file was read twice: %v", deps)
	}
}

func TestPythonPackagesMatchDependenciesByNormalizedName(t *testing.T) {
	root := scratch(t, map[string]string{
		"app/pyproject.toml":    "[project]\nname = \"app\"\ndependencies = [\"core_lib>=1\"]\n",
		"app/app/__init__.py":   "def f():\n    return 1\n",
		"core/pyproject.toml":   "[project]\nname = \"Core_Lib\"\n",
		"core/core/__init__.py": "def f():\n    return 1\n",
	})
	ws, err := Plugin{}.Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	names := map[string][]string{}
	for _, p := range ws.Packages {
		names[p.Name] = p.Deps
	}
	if !reflect.DeepEqual(names["core-lib"], []string(nil)) || !reflect.DeepEqual(names["app"], []string{"core-lib"}) {
		t.Errorf("%v", names)
	}
	// Source roots: `app/` has no `src`, so the package folder is the base.
	for _, p := range ws.Packages {
		if p.Dir != "" && p.SrcRoot != p.Dir {
			t.Errorf("%s: src root %q", p.Name, p.SrcRoot)
		}
	}
}

func TestNumpyArrayParametersAreFlagged(t *testing.T) {
	f := scanFile("import numpy as np\n\ndef scale(a: np.ndarray, k: float) -> np.ndarray:\n    return a * k\n")
	if len(f.Risks[risks.ArrayParameters]) != 1 {
		t.Errorf("%v", f.Risks)
	}
}

func TestScriptsImportingModulesFromTheirOwnFoldersHaveNoDependencies(t *testing.T) {
	withTable(t)
	onPath := "import sys\nfrom pathlib import Path\n\nsys.path.insert(0, str(Path(__file__).resolve().parent))\n"
	root := scratch(t, map[string]string{
		"hooks/_kit.py":       "def now() -> str:\n    return \"now\"\n",
		"hooks/stop_guard.py": onPath + "sys.path.insert(0, str(Path(__file__).resolve().parent.parent / \"bin\"))\nimport _kit\nimport gates\n\nif __name__ == \"__main__\":\n    print(_kit.now(), gates.status())\n",
		"bin/gates.py":        "def status() -> str:\n    return \"ok\"\n",
		"bin/probe.py":        onPath + "import gates\n\nif __name__ == \"__main__\":\n    print(gates.status())\n",
	})
	p := Plugin{}
	ws, err := p.Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	ix := lang.NewIndex(ws)
	for _, f := range ws.Files {
		text, _ := os.ReadFile(filepath.Join(root, f.Path))
		for _, imp := range p.Scan(f.Path, string(text)).Imports {
			r := p.Resolve(f.Path, imp.Specifier, ix)
			if r.Kind == lang.ToExternal && !imp.TypeOnly {
				t.Errorf("%s imports %s as an external dependency %q", f.Path, imp.Specifier, r.Name)
			}
		}
	}
	if r := p.Resolve("hooks/stop_guard.py", "gates", ix); r.Kind != lang.ToFile || ws.Files[r.File].Path != "bin/gates.py" {
		t.Errorf("%+v", r)
	}
}

func TestADependencyImportedAsYamlResolvesToTheLibrary(t *testing.T) {
	withTable(t, "yaml")
	ws := &lang.Workspace{}
	if r := res("conf/load.py", "yaml", map[string]int{"conf/load.py": 0}, ws); r.Kind != lang.ToExternal || r.Name != "yaml" {
		t.Errorf("%+v", r)
	}
	// An unknown library is external under its lower-cased, dash-spelled import name.
	if r := res("conf/load.py", "left_pad_but_new", map[string]int{"conf/load.py": 0}, ws); r.Kind != lang.ToExternal || r.Name != "left-pad-but-new" {
		t.Errorf("%+v", r)
	}
}

func TestDiscoveryClassifiesFilesAndSkipsFolders(t *testing.T) {
	root := scratch(t, map[string]string{
		"pyproject.toml":       "[project]\nname = \"demo\"\n",
		"src/demo/__init__.py": "x = 1\n",
		"src/demo/core.py":     "x = 1\n",
		"tests/test_core.py":   "x = 1\n",
		"src/demo/foo_test.py": "x = 1\n",
		"conftest.py":          "x = 1\n",
		"setup.py":             "from setuptools import setup\nsetup()\n",
		"venv/lib/a.py":        "x = 1\n",
		"docs/conf.py":         "x = 1\n",
		".hidden/a.py":         "x = 1\n",
		".gitignore":           "ignored.py\n",
		"ignored.py":           "x = 1\n",
		"examples/e.py":        "x = 1\n",
	})
	ws, err := Plugin{}.Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]lang.FileKind{}
	for _, f := range ws.Files {
		got[f.Path] = f.Kind
	}
	want := map[string]lang.FileKind{
		"src/demo/__init__.py": lang.Source, "src/demo/core.py": lang.Source,
		"tests/test_core.py": lang.Test, "src/demo/foo_test.py": lang.Test,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].Name != "demo" || ws.Packages[0].SrcRoot != "src" {
		t.Errorf("%+v", ws.Packages)
	}
	if id := lang.UnitID(ws.Packages[0], "src/demo/core.py"); id != "src/demo/" {
		t.Errorf("unit %q", id)
	}
}

func TestDetect(t *testing.T) {
	p := Plugin{}
	if got := p.Detect(scratch(t, map[string]string{"pyproject.toml": "[project]\n"})); got != 1_000_000 {
		t.Errorf("manifest: %d", got)
	}
	if got := p.Detect(scratch(t, map[string]string{"a.py": "", "b/c.py": "", "d.txt": ""})); got != 2 {
		t.Errorf("files: %d", got)
	}
	if got := p.Detect(scratch(t, map[string]string{"a.ts": ""})); got != 0 {
		t.Errorf("none: %d", got)
	}
}

func TestSkipsDir(t *testing.T) {
	p := Plugin{}
	if !p.SkipsDir("/r", "venv") || !p.SkipsDir("/r", "a/b/site-packages") || p.SkipsDir("/r", "src") {
		t.Error("SkipsDir")
	}
}

// The reference types `value` as `number` because the body compares it with a number; it also
// tells an int from a float with `isinstance(value, int)`, which a Go float64 cannot. The type
// stays the reference's, and the scan says the port must take the value as JSON.
func TestAParameterTypedNumberThatTheBodyTestsWithIsinstanceIntGetsANote(t *testing.T) {
	src := "def format_number(value, places=2):\n" +
		"    if isinstance(value, int) and places == 0:\n" +
		"        return str(value)\n" +
		"    return str(value) if value < 0 else \"+\"\n" +
		"\n" +
		"def plain(x):\n    return x - 1\n"
	facts := scanFile(src)
	if len(facts.Notes) != 1 || facts.Notes[0].Line != 2 ||
		!strings.Contains(facts.Notes[0].Text, "format_number: `value` is typed `number`") ||
		!strings.Contains(facts.Notes[0].Text, "must take it as JSON") {
		t.Errorf("notes %+v", facts.Notes)
	}
	fns, _ := FileExports("m.py", []byte(src))
	if fns[0].Params[0].TSType != "number" {
		t.Errorf("the reference's inference is kept: %s", fns[0].Params[0].TSType)
	}
	// A guard that accepts both (`(int, float)`) tells nothing apart.
	if n := scanFile("def g(v):\n    if not isinstance(v, (int, float)):\n        raise TypeError(v)\n    return v < 0\n").Notes; len(n) != 0 {
		t.Errorf("an (int, float) guard: %+v", n)
	}
	// Only a parameter typed from the body is reported: an annotation says what the author meant.
	annotated := "def f(value: float):\n    return isinstance(value, int) or value < 0\n"
	if n := scanFile(annotated).Notes; len(n) != 0 {
		t.Errorf("an annotated parameter: %+v", n)
	}
}
