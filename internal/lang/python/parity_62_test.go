package python

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func hasRisk(f *lang.FileFacts, r risks.Risk) bool {
	return len(f.Risks[r]) > 0
}

func TestParity62MachineLocalePlatformAndPathlibReads(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want string
	}{
		{"locale_getlocale", "import locale\ndef f(x: int) -> str:\n    return str(locale.getlocale()) + str(x)\n", "environment"},
		{"time_tzname", "import time\ndef f(x: int) -> str:\n    return str(time.tzname) + str(x)\n", "environment"},
		{"time_timezone", "import time\ndef f(x: int) -> int:\n    return time.timezone + x\n", "environment"},
		{"shutil_terminal", "import shutil\ndef f(x: int) -> int:\n    return shutil.get_terminal_size().columns + x\n", "environment"},
		{"shutil_disk", "import shutil\ndef f(p: str) -> int:\n    return shutil.disk_usage(p).free\n", "environment"},
		{"os_loadavg", "import os\ndef f(x: int) -> float:\n    return os.getloadavg()[0] + x\n", "environment"},
		{"os_times", "import os\ndef f(x: int) -> float:\n    return os.times().user + x\n", "environment"},
		{"shutil_which", "import shutil\ndef f(p: str) -> str:\n    return shutil.which(p) or ''\n", "environment"},
		{"platform_system", "import platform\ndef f(x: int) -> str:\n    return platform.system() + str(x)\n", "environment"},
		{"platform_machine", "import platform\ndef f(x: int) -> str:\n    return platform.machine() + str(x)\n", "environment"},
		{"platform_pyver", "import platform\ndef f(x: int) -> str:\n    return platform.python_version() + str(x)\n", "environment"},
		{"pathlib_home", "import pathlib\ndef f(x: str) -> str:\n    return str(pathlib.Path.home() / x)\n", "environment"},
		{"pathlib_cwd", "import pathlib\ndef f(x: str) -> str:\n    return str(pathlib.Path.cwd() / x)\n", "environment"},
		{"sys_argv", "import sys\ndef f(x: int) -> int:\n    return len(sys.argv) + x\n", "environment"},
		{"sys_orig_argv", "import sys\ndef f(x: int) -> int:\n    return len(sys.orig_argv) + x\n", "environment"},
		{"sys_wildcard_argv", "from sys import *\ndef f(x: int) -> int:\n    return len(argv) + x\n", "environment"},
		{"os_expandvars", "import os\ndef f(s: str) -> str:\n    return os.path.expandvars(s)\n", "environment"},
		{"os_getcwdb", "import os\ndef f(x: int) -> int:\n    return len(os.getcwdb()) + x\n", "environment"},
		{"os_realpath", "import os\ndef f(p: str) -> str:\n    return os.path.realpath(p)\n", "environment"},
		{"os_getgroups", "import os\ndef f(x: int) -> int:\n    return len(os.getgroups()) + x\n", "environment"},
		{"tempfile_mkstemp", "import tempfile\ndef f() -> str:\n    return tempfile.mkstemp()[1]\n", "clock or randomness"},
		{"time_thread_time", "import time\ndef f() -> float:\n    return time.thread_time()\n", "clock or randomness"},
		{"time_clock_gettime", "import time\ndef f() -> float:\n    return time.clock_gettime(0)\n", "clock or randomness"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			fns, _ := fileExports("a.py", []byte(tc.src))
			if len(fns) != 1 || !strings.Contains(fns[0].Blocker, tc.want) {
				t.Fatalf("fileExports(%s): got %+v, want blocker containing %q", tc.name, fns, tc.want)
			}
			facts := scanFile(tc.src)
			if tc.want == "environment" && !hasRisk(facts, risks.SharedState) {
				t.Fatalf("scanFile(%s): expected SharedState risk, got %+v", tc.name, facts.Risks)
			}
			if tc.want == "clock or randomness" && !hasRisk(facts, risks.ClockAndRandom) {
				t.Fatalf("scanFile(%s): expected ClockAndRandom risk, got %+v", tc.name, facts.Risks)
			}
		})
	}
	// Whole-name boundary: time.timezone_offset is NOT time.timezone.
	fns, _ := fileExports("a.py", []byte("import time\ndef f(x: int) -> int:\n    return time.timezone_offset + x\n"))
	if len(fns) != 1 || fns[0].Blocker != "" {
		t.Fatalf("unexpected blocker for time.timezone_offset: %+v", fns)
	}
}

func TestParity62BindingOrderCopyAndParens(t *testing.T) {
	// `import datetime` replaces earlier `import time as datetime`, so `datetime.time().hour` is pure.
	replaced := "import time as datetime\nimport datetime\ndef f() -> int:\n    return datetime.time().hour\n"
	fns, _ := fileExports("a.py", []byte(replaced))
	if len(fns) != 1 || fns[0].Blocker != "" {
		t.Fatalf("expected replaced import to be pure, got %+v", fns)
	}
	// Reverse order keeps the clock reader in Python.
	clock := "import datetime\nimport time as datetime\ndef f() -> float:\n    return datetime.time()\n"
	fns, _ = fileExports("a.py", []byte(clock))
	if len(fns) != 1 || !strings.Contains(fns[0].Blocker, "clock") {
		t.Fatalf("expected shadowed datetime->time to be blocked, got %+v", fns)
	}
	// Assignment copy (`p = os`), parenthesized callee (`(os.getenv)(...)`), spaces (`os . getenv(...)`).
	for _, src := range []string{
		"import os\np = os\ndef f(k: str) -> str:\n    return p.getenv(k) or ''\n",
		"import os\ndef f(k: str) -> str:\n    return (os.getenv)(k) or ''\n",
		"import os\ndef f(k: str) -> str:\n    return os . getenv(k) or ''\n",
	} {
		fns, _ := fileExports("a.py", []byte(src))
		if len(fns) != 1 || !strings.Contains(fns[0].Blocker, "environment") {
			t.Fatalf("expected environment blocker for %q, got %+v", src, fns)
		}
	}
}

func TestParity62ModuleContainerWrites(t *testing.T) {
	for _, src := range []string{
		"CACHE = {}\ndef put(k: str, v: int) -> int:\n    CACHE[k] = v\n    return v\n",
		"ITEMS = []\ndef push(v: int) -> int:\n    ITEMS.append(v)\n    return len(ITEMS)\n",
		"SEEN = set()\ndef mark(v: str) -> bool:\n    SEEN.add(v)\n    return True\n",
		"CACHE = {'a': 1}\ndef drop(k: str) -> int:\n    del CACHE[k]\n    return 0\n",
	} {
		fns, _ := fileExports("a.py", []byte(src))
		if len(fns) != 1 || !strings.Contains(fns[0].Blocker, "state") {
			t.Fatalf("expected shared-state blocker for %q, got %+v", src, fns)
		}
		if !hasRisk(scanFile(src), risks.SharedState) {
			t.Fatalf("expected SharedState risk for %q", src)
		}
	}
	// A parameter or local variable shadowing the module container is NOT module state.
	local := "CACHE = {}\ndef put(k: str, v: int) -> dict[str, int]:\n    CACHE = {}\n    CACHE[k] = v\n    return CACHE\n"
	fns, _ := fileExports("a.py", []byte(local))
	if len(fns) != 1 || fns[0].Blocker != "" {
		t.Fatalf("local shadowing container should not be blocked: %+v", fns)
	}
}

func TestParity62TypesDefaultsAliasesAndClassChecks(t *testing.T) {
	// typing.Text maps to string (#2246).
	if got := ToTSType("typing.Text"); got != "string" {
		t.Fatalf("typing.Text -> %q, want string", got)
	}
	if got := ToTSType("Text"); got != "string" {
		t.Fatalf("Text -> %q, want string", got)
	}

	// Signed numeric defaults (#1965), imaginary & non-finite stay unknown.
	src := "def f(n=-1, scale=-0.5, step=+2, z=1j, big=1e500):\n    return n\n"
	fns, _ := fileExports("a.py", []byte(src))
	if len(fns) != 1 {
		t.Fatalf("got %+v", fns)
	}
	wantTypes := []string{"int", "number", "int", "unknown", "unknown"}
	for i, want := range wantTypes {
		if fns[0].Params[i].TSType != want {
			t.Fatalf("param %d (%s): got %q, want %q", i, fns[0].Params[i].Name, fns[0].Params[i].TSType, want)
		}
	}

	// Same-file type aliases (TypeAlias and Python 3.12 `type`), plus generic/cycle blockers.
	aliasSrc := strings.Join([]string{
		"from typing import TypeAlias",
		"Row: TypeAlias = list[int]",
		"type Grid = list[Row]",
		"type Box[T] = list[T]",
		"A: TypeAlias = B",
		"B: TypeAlias = A",
		"def ok(g: Grid) -> Row:\n    return g[0]",
		"def bad_gen(b: Box[int]) -> int:\n    return len(b)",
		"def bad_cyc(x: A) -> int:\n    return 0",
	}, "\n") + "\n"
	fns, _ = fileExports("a.py", []byte(aliasSrc))
	byName := map[string]lang.Fn{}
	for _, f := range fns {
		byName[f.Name] = f
	}
	if byName["ok"].Params[0].TSType != "int[][]" || byName["ok"].Returns != "int[]" || byName["ok"].Blocker != "" {
		t.Fatalf("ok alias: %+v", byName["ok"])
	}
	if !strings.Contains(byName["bad_gen"].Blocker, "Box") {
		t.Fatalf("expected generic alias blocker naming Box, got %+v", byName["bad_gen"])
	}
	if !strings.Contains(byName["bad_cyc"].Blocker, "A") {
		t.Fatalf("expected cyclic alias blocker naming A, got %+v", byName["bad_cyc"])
	}

	// Literal["User"] return hint & nested class public attributes (6.0.0).
	clsSrc := strings.Join([]string{
		"from typing import Literal",
		"class User:",
		"    def __init__(self, n: int):",
		"        self._n = n",
		"        class Inner:",
		"            def __init__(self):",
		"                self.pub = 1",
		"    def kind(self) -> Literal['User']:",
		"        return 'User'",
	}, "\n") + "\n"
	_, classes := fileExports("a.py", []byte(clsSrc))
	if len(classes) != 1 || classes[0].Blocker != nil {
		t.Fatalf("expected User class unblocked, got %+v", classes)
	}
}

func TestParity62RemovedStdlibBOMAndInlineSetMembership(t *testing.T) {
	// Removed stdlib modules (#1961).
	for _, mod := range []string{"asyncore", "asynchat", "distutils", "imp", "smtpd", "binhex",
		"formatter", "parser", "symbol", "macpath", "dummy_threading", "_dummy_thread"} {
		if !stdlib[mod] {
			t.Fatalf("expected %s in stdlib", mod)
		}
	}

	// UTF-8 BOM in setup.cfg, requirements.txt, pyproject.toml (#1958).
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "setup.cfg"), []byte("\ufeff[options]\ninstall_requires =\n    requests>=2\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "requirements.txt"), []byte("\ufeffflask>=3\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "pyproject.toml"), []byte("\ufeff[project]\nname = \"demo\"\ndependencies = [\"click>=8\"]\n"), 0o644)
	pkg := readPackage(dir, "")
	for _, want := range []string{"requests", "flask", "click"} {
		if !contains(pkg.Deps, want) {
			t.Fatalf("missing BOM-prefixed dep %q in %v", want, pkg.Deps)
		}
	}

	// Inline set membership (`c in {'a', 'b'}`, `c not in set(x)`) is not UnorderedIteration (#1236).
	if hasRisk(scanFile("def f(c, xs):\n    return c in {'a', 'b'} or c not in set(xs)\n"), risks.UnorderedIteration) {
		t.Fatal("inline set membership should not flag UnorderedIteration")
	}
	if !hasRisk(scanFile("def f(xs):\n    s = {'a', 'b'}\n    return list(s)\n"), risks.UnorderedIteration) {
		t.Fatal("assigned set should still flag UnorderedIteration")
	}

	// Space before paren in observed() (#1503).
	obs := observed([]string{"xs"}, "def f(xs):\n    xs.append (1)\n    print (xs)\n    return 1\n")
	if len(obs.Mutates) != 1 || obs.Mutates[0] != "xs" || !obs.Prints {
		t.Fatalf("observed with spaces before paren: %+v", obs)
	}
}

func TestParityPoetryNameDynamicSetuptoolsAndAllConcatenation(t *testing.T) {
	root := t.TempDir()
	os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[tool.poetry]\nname = \"Demo_Poetry.Pkg\"\n\n[tool.poetry.dependencies]\npython = \"^3.11\"\nhttpx = \"^0.27\"\n"), 0o644)
	p := readPackage(root, "")
	if p.Name != "demo-poetry-pkg" || len(p.Deps) != 1 || p.Deps[0] != "httpx" {
		t.Errorf("poetry: %+v", p)
	}

	root = t.TempDir()
	os.WriteFile(filepath.Join(root, "deps.txt"), []byte("Flask==3.1.3\n"), 0o644)
	for _, value := range []string{"'deps.txt'", "['deps.txt', 'deps.txt']"} {
		os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[project]\ndynamic=['dependencies']\n[tool.setuptools.dynamic]\ndependencies={file="+value+"}"), 0o644)
		if p := readPackage(root, ""); len(p.Deps) != 1 || p.Deps[0] != "flask" {
			t.Errorf("dynamic %s: %+v", value, p.Deps)
		}
	}
	os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[project]\ndynamic=['dependencies']\n[tool.setuptools.dynamic.dependencies]\nfile=['deps.txt']\n"), 0o644)
	if p := readPackage(root, ""); len(p.Deps) != 1 {
		t.Errorf("table form: %+v", p.Deps)
	}

	// A backslash joins the next line, except on a comment line; quoted names, `#` inside a name,
	// and bare archive arguments.
	os.WriteFile(filepath.Join(root, "requirements.txt"), []byte("# skipped\\\r\n-r \\\r\n\"local deps.txt\" # pins\n--requirement='extra deps.txt'\n-r \"more#deps.txt\"\t# additional pins\n-r \"adjacent\"deps.txt\nrequests\\\n>=2\nlocal.whl\nlocal.whl==1.0\n"), 0o644)
	os.WriteFile(filepath.Join(root, "local deps.txt"), []byte("flask>=3\n"), 0o644)
	os.WriteFile(filepath.Join(root, "extra deps.txt"), []byte("httpx>=0.25\n"), 0o644)
	os.WriteFile(filepath.Join(root, "more#deps.txt"), []byte("click>=8\n"), 0o644)
	os.WriteFile(filepath.Join(root, "adjacentdeps.txt"), []byte("rich>=13\n"), 0o644)
	os.WriteFile(filepath.Join(root, "pyproject.toml"), []byte("[project]\nname='x'\n"), 0o644)
	want := []string{"flask", "httpx", "click", "rich", "requests", "local-whl"}
	if p := readPackage(root, ""); !reflect.DeepEqual(p.Deps, want) {
		t.Errorf("requirements: %v, want %v", p.Deps, want)
	}

	f, _ := exports("api.py", "__all__=['keep' '_me']\ndef keep_me(): pass\ndef extra(): pass\n")
	if len(f) != 1 || f[0].Name != "keep_me" {
		t.Errorf("adjacent __all__ literals: %+v", f)
	}
}
