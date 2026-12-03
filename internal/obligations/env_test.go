package obligations_test

import (
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// The two environment detectors, the worked examples of the seam (python/env.go, ts/env.go):
// port of the parts of tests/obligations_surface.rs about environment variables that the
// detectors read.

type envCase struct {
	name    string
	src     string
	vars    []string // the variables found, sorted
	reasons []string // substrings of the unenumerated sites, in line order
}

func envOf(t *testing.T, root string, l core.Lang) ([]string, *obligations.Ledger) {
	t.Helper()
	led := build(t, root, l)
	var names []string
	for _, o := range led.Of(obligations.Env) {
		names = append(names, strings.TrimPrefix(o.ID, "env:"))
	}
	sort.Strings(names)
	return names, led
}

func runEnvCases(t *testing.T, l core.Lang, file string, mk func(*testing.T, map[string]string) string, cases []envCase) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, led := envOf(t, mk(t, map[string]string{file: c.src}), l)
			if strings.Join(got, ",") != strings.Join(c.vars, ",") {
				t.Errorf("variables %v, want %v", got, c.vars)
			}
			sites := sitesOf(led, obligations.Env)
			if len(sites) != len(c.reasons) {
				t.Fatalf("sites %v, want %d matching %v", sites, len(c.reasons), c.reasons)
			}
			for i, want := range c.reasons {
				if !strings.Contains(sites[i], want) {
					t.Errorf("site %d: %q does not contain %q", i, sites[i], want)
				}
			}
		})
	}
}

const (
	computed = "environment variable name is not a string literal"
	whole    = "the whole environment object is used"
)

func TestTheEnvironmentIsReadThroughEveryWayOfReachingProcessEnv(t *testing.T) {
	runEnvCases(t, core.LangTS, "src/a.ts", tsRepo, []envCase{
		{"dot and index", "export const a = process.env.A + process.env['B'] + process.env[\"C\"] + process.env[`D`]\n", []string{"A", "B", "C", "D"}, nil},
		{"global process", "export const a = globalThis.process.env.A + global.process.env.B\n", []string{"A", "B"}, nil},
		{"alias of the object", "const env = process.env\nexport const a = env.A\nexport function f() { return env['B'] }\n", []string{"A", "B"}, nil},
		{"alias of process", "const p = process\nexport const a = p.env.A\n", []string{"A"}, nil},
		{"alias written below its use", "export function f() { return env.A }\nconst env = process.env\n", []string{"A"}, nil},
		{"destructuring", "const { A, B: b, C = 'x' } = process.env\nexport const a = [A, b, C]\n", []string{"A", "B", "C"}, nil},
		{"destructuring a rest", "const { A, ...rest } = process.env\nexport const a = [A, rest]\n", []string{"A"}, []string{whole}},
		{"Bun", "export const a = Bun.env.A\n", []string{"A"}, nil},
		{"Deno", "export const a = Deno.env.get('A')\n", []string{"A"}, nil},
		{"Deno computed", "export const a = (n: string) => Deno.env.get(n)\n", nil, []string{computed}},
		{"import.meta.env", "export const a = import.meta.env.VITE_A\n", []string{"VITE_A"}, nil},
		{"vite constants are not variables", "export const a = import.meta.env.DEV && import.meta.env.MODE\n", nil, nil},
		{"computed name", "export const a = (n: string) => process.env[n]\n", nil, []string{computed}},
		{"template with a hole", "export const a = (n: string) => process.env[`X_${n}`]\n", nil, []string{computed}},
		{"spread", "export const a = { ...process.env }\n", nil, []string{whole}},
		{"iterated", "export const a = Object.keys(process.env)\n", nil, []string{whole}},
		{"passed on", "function use(e: unknown) {}\nuse(process.env)\n", nil, []string{whole}},
		{"object method", "export const a = process.env.hasOwnProperty('X')\n", nil, []string{whole}},
		{"a write reads nothing", "process.env.A = '1'\ndelete process.env.B\nprocess.env['C'] = '2'\n", nil, nil},
		{"handed to a launched process", "import { spawn } from 'child_process'\nspawn('ls', [], { env: process.env })\n", nil, nil},
		{"handed to another function", "run('ls', { env: process.env })\n", nil, []string{whole}},
		{"a comment and a string are not code", "// process.env.NOPE\nexport const a = 'process.env.NOPE'\n", nil, nil},
		{"two reads, one variable", "export const a = process.env.A\nexport const b = process.env.A\n", []string{"A"}, nil},
	})
}

func TestThePythonEnvironmentIsReadThroughEveryWayOfReachingOsEnviron(t *testing.T) {
	runEnvCases(t, core.LangPython, "a.py", pyRepo, []envCase{
		{"item and get", "import os\nA = os.environ['A']\nB = os.environ.get('B', 'x')\nC = os.getenv('C')\nD = os.getenv(key='D', default='y')\n", []string{"A", "B", "C", "D"}, nil},
		{"imported names", "from os import environ, getenv as g\nA = environ['A']\nB = g('B')\n", []string{"A", "B"}, nil},
		{"module alias", "import os as o\nA = o.environ['A']\nB = o.getenv('B')\n", []string{"A", "B"}, nil},
		{"posix and bytes", "import os, posix\nA = posix.environ['A']\nB = os.getenvb(b'B')\nC = os.environb[b'C']\n", []string{"A", "B", "C"}, nil},
		{"alias of the dictionary", "import os\n_env = os.environ\nA = _env['A']\nB = _env.get('B')\n", []string{"A", "B"}, nil},
		{"a public module-level alias can be read from other modules", "import os\nenv = os.environ\nA = env['A']\n", []string{"A"}, []string{"module-level alias env of the whole environment can be read from other modules"}},
		{"setdefault and pop read", "import os\nA = os.environ.setdefault('A', '1')\nB = os.environ.pop('B', None)\n", []string{"A", "B"}, nil},
		{"membership", "import os\nA = 'A' in os.environ\nB = 'B' not in os.environ\n", []string{"A", "B"}, nil},
		{"a default is the detail", "import os\nA = os.getenv('A', 'fallback')\n", []string{"A"}, nil},
		{"computed name", "import os\ndef f(n):\n    return os.environ[n]\n", nil, []string{"environment variable name is not a string literal"}},
		{"computed getenv", "import os\ndef f(n):\n    return os.getenv(n)\n", nil, []string{"environment variable name is not a string literal"}},
		{"f-string with a hole", "import os\ndef f(n):\n    return os.environ.get(f'X_{n}')\n", nil, []string{"environment variable name is not a string literal"}},
		{"the whole dictionary", "import os\nA = dict(os.environ)\nB = os.environ.copy()\nfor k in os.environ:\n    pass\n", nil, []string{"the whole environment is read", "the whole environment is read", "the whole environment is read"}},
		{"writes read nothing", "import os\nos.environ['A'] = '1'\ndel os.environ['B']\nos.environ.update({'C': '1'})\nos.environ.clear()\n", nil, nil},
		{"handed to a launched process", "import os, subprocess\nsubprocess.run(['ls'], env=os.environ)\n", nil, nil},
		{"handed to another function", "import os\nrun(['ls'], env=os.environ)\n", nil, []string{"the whole environment is read"}},
		{"a string and a comment are not code", "# os.environ['NOPE']\nA = \"os.environ['NOPE']\"\n", nil, nil},
		{"another os is not imported, so it is not the environment", "class os:\n    environ = {}\n\nA = os.environ['A']\n", nil, nil},
	})
}

func TestADefaultIsKeptAsTheDetailOfAnEnvironmentVariable(t *testing.T) {
	l := build(t, pyRepo(t, map[string]string{"a.py": "import os\nA = os.getenv('A', 'fallback value')\nB = os.getenv('B')\n"}), core.LangPython)
	for _, o := range l.Of(obligations.Env) {
		switch o.Name {
		case "A":
			if o.Detail == nil || *o.Detail != `default 'fallback value'` {
				t.Errorf("A: %v", o.Detail)
			}
		case "B":
			if o.Detail != nil {
				t.Errorf("B: %v", *o.Detail)
			}
		}
	}
}

func TestAnEnvironmentDetectorListsItsNameAndTheLibraryItSaw(t *testing.T) {
	l := build(t, fixture("python"), core.LangPython)
	if got := family(l, obligations.Env).Detectors; strings.Join(got, ",") != "tree-sitter-surface,os" {
		t.Errorf("python: %v", got)
	}
	l = build(t, fixture("ts"), core.LangTS)
	if got := family(l, obligations.Env).Detectors; strings.Join(got, ",") != "ts-surface,process.env" {
		t.Errorf("ts: %v", got)
	}
	none := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n"}), core.LangTS)
	if got := family(none, obligations.Env).Detectors; strings.Join(got, ",") != "ts-surface" {
		t.Errorf("a repository that reads nothing: %v", got)
	}
}
