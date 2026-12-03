package python_test

// The Go counterpart of rust-anything's `tests/obligations_python_entries.rs`: the entry points
// that Python manifests declare. A script or the module of a command that the repository contains
// is read; a script that is not Python, a missing module or a computed value leaves a site on
// commands, flags and the environment.

import (
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/obligations"
)

// repo writes files into a fresh folder.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for p, text := range files {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// siteIn lists the sites of a family whose reason contains needle, as (site, reason).
func siteIn(l *obligations.Ledger, f obligations.Family, needle string) [][2]string {
	out := [][2]string{}
	for _, u := range l.Unresolved {
		if u.Family == f && strings.Contains(u.Reason, needle) {
			out = append(out, [2]string{u.Site, u.Reason})
		}
	}
	return out
}

const xtool = "#!/usr/bin/env python3\nimport sys, os\nif sys.argv[1] == \"run\":\n    print(os.environ[\"XTOOL_HOME\"])\n"

// leaky is a script outside the repository: reading it would put `--leaked` and `OUTSIDE_HOME`
// into the registry.
const leaky = "#!/usr/bin/env python3\nimport argparse, os\np = argparse.ArgumentParser()\np.add_argument(\"--leaked\")\np.parse_args()\nos.environ[\"OUTSIDE_HOME\"]\n"

func nothingLeaked(t *testing.T, l *obligations.Ledger) {
	t.Helper()
	for _, o := range l.Obligations {
		if strings.Contains(o.ID, "leaked") || strings.Contains(o.ID, "OUTSIDE_HOME") {
			t.Errorf("a file outside the repository was read: %+v", o)
		}
	}
}

func equal(t *testing.T, what string, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
}

var manifestFamilies = []obligations.Family{obligations.Command, obligations.Flag, obligations.Env}

func TestAScriptPathInASubPackageIsJudgedAsWritten(t *testing.T) {
	// `sub/usr/bin/fake` exists: prefixed with the package folder, `/usr/bin/fake` would point to it.
	l := ledgerOf(t, repo(t, map[string]string{
		"sub/setup.py":     "from setuptools import setup\nsetup(name=\"sub\",\n      scripts=[\"/usr/bin/fake\", \"../sibling/tool.py\", \"../../gone/tool\", \"bin/ok.py\"])\n",
		"sub/usr/bin/fake": "import os\nos.environ[\"FAKE_HOME\"]\n",
		"sub/bin/ok.py":    "import os\nos.environ[\"OK_HOME\"]\n",
		"sibling/tool.py":  "import os\nos.environ[\"SIBLING_HOME\"]\n",
	}))
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:OK_HOME", "env:SIBLING_HOME"})
	for _, o := range l.Obligations {
		if strings.Contains(o.ID, "//") || strings.Contains(o.Site, "//") {
			t.Errorf("a doubled slash: %+v", o)
		}
	}
	for _, f := range manifestFamilies {
		equal(t, string(f), siteIn(l, f, "setup()"), [][2]string{
			{"sub/setup.py:3", "setup() `scripts` lists `../../gone/tool`, which is outside the repository: it is not read"},
			{"sub/setup.py:3", "setup() `scripts` lists `/usr/bin/fake`, which is outside the repository: it is not read"},
		})
	}
}

func TestALinkThatLeavesTheRepositoryIsNeverFollowed(t *testing.T) {
	outside := repo(t, map[string]string{"pkgdir/__init__.py": "", "pkgdir/cli.py": leaky, "leaf.py": leaky, "m.py": leaky, "tool": leaky})
	root := repo(t, map[string]string{
		"setup.py":        "from setuptools import setup\nsetup(\n    name=\"l\",\n    scripts=[\"bin/linkout\", \"bin/linkin\"],\n    entry_points={\"console_scripts\": [\n        \"a = lnpkg.cli:main\",\n        \"b = pkg.lnfile:main\",\n        \"c = pkg.ok:main\",\n    ]},\n)\n",
		"pkg/__init__.py": "",
		"pkg/ok.py":       "import os\n\ndef main():\n    return os.environ[\"OK_HOME\"]\n",
		"inner/tool.py":   "#!/usr/bin/env python3\nimport os\nos.environ[\"INNER_HOME\"]\n",
		"main.py":         "import os\nimport lnmod\n\nos.environ[\"MAIN_HOME\"]\n",
		"bin/keep":        "",
	})
	for link, target := range map[string]string{
		"lnpkg":         filepath.Join(outside, "pkgdir"),
		"pkg/lnfile.py": filepath.Join(outside, "leaf.py"),
		"lnmod.py":      filepath.Join(outside, "m.py"),
		"bin/linkout":   filepath.Join(outside, "tool"),
		// A link that stays inside the repository is read.
		"bin/linkin": filepath.Join(root, "inner", "tool.py"),
	} {
		if err := os.Symlink(target, filepath.Join(root, filepath.FromSlash(link))); err != nil {
			t.Fatal(err)
		}
	}
	l := ledgerOf(t, root)
	nothingLeaked(t, l)
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:INNER_HOME", "env:MAIN_HOME", "env:OK_HOME"})
	equal(t, "command sites", siteIn(l, obligations.Command, "setup()"), [][2]string{
		{"setup.py:4", "setup() `scripts` lists `bin/linkout`, which is outside the repository: it is not read"},
		// An entry is located at the line of `entry_points`, like the other sites of the manifest.
		{"setup.py:5", "setup() `entry_points` `console_scripts` entry `a` points at `lnpkg.cli:main`, whose module `lnpkg.cli` is not in the repository"},
		{"setup.py:5", "setup() `entry_points` `console_scripts` entry `b` points at `pkg.lnfile:main`, whose module `pkg.lnfile` is not in the repository"},
	})
	// The import in `main.py` points to the link: the file is not opened, and it says so.
	for _, f := range []obligations.Family{obligations.Export, obligations.Flag, obligations.Env} {
		equal(t, string(f), siteIn(l, f, "leaves the repository"), [][2]string{
			{"lnmod.py:1", "the file is a link that leaves the repository; it is not read"},
		})
	}
}

func TestAManifestThatIsALinkOutOfTheRepositoryIsNotOpened(t *testing.T) {
	// Read, these manifests would leave sites that name `bin/pygone`, `bin/cfggone`, `bin/tomlgone`
	// and `leak.cli`.
	outside := repo(t, map[string]string{
		"setup.py":       "from setuptools import setup\nsetup(name=\"o\", scripts=[\"bin/pygone\"])\n",
		"setup.cfg":      "[options]\nscripts = bin/cfggone\n",
		"pyproject.toml": "[project]\nname = \"o\"\n\n[project.scripts]\nleak = \"leak.cli:main\"\n\n[tool.setuptools]\nscript-files = [\"bin/tomlgone\"]\n",
	})
	root := repo(t, map[string]string{"main.py": "import os\n\nos.environ[\"MAIN_HOME\"]\n"})
	for _, name := range []string{"setup.py", "setup.cfg", "pyproject.toml"} {
		if err := os.Symlink(filepath.Join(outside, name), filepath.Join(root, name)); err != nil {
			t.Fatal(err)
		}
	}
	l := ledgerOf(t, root)
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:MAIN_HOME"})
	for _, u := range l.Unresolved {
		if strings.Contains(u.Reason, "gone") || strings.Contains(u.Reason, "leak") {
			t.Errorf("a manifest outside the repository was read: %+v", u)
		}
	}
	for _, f := range manifestFamilies {
		found := siteIn(l, f, "leaves the repository")
		sort.Slice(found, func(i, j int) bool { return found[i][0] < found[j][0] })
		equal(t, string(f), found, [][2]string{
			{"pyproject.toml:1", "`pyproject.toml` is a link that leaves the repository: the commands it declares are not read"},
			{"setup.cfg:1", "`setup.cfg` is a link that leaves the repository: the commands it declares are not read"},
			{"setup.py:1", "`setup.py` is a link that leaves the repository: the commands it declares are not read"},
		})
	}
}

func TestSetupPyScriptsAreReadWhenPythonAndSitesOtherwise(t *testing.T) {
	l := ledgerOf(t, repo(t, map[string]string{
		"setup.py":      "from setuptools import setup\nsetup(name=\"x\", packages=[\"x\"],\n      scripts=[\"bin/xtool\", \"bin/run.sh\", \"bin/gone\"])\n",
		"bin/xtool":     xtool,
		"bin/run.sh":    "#!/bin/sh\necho \"$HOME\"\n",
		"x/__init__.py": "def lib():\n    return 1\n",
	}))
	if l.Shape != "library" {
		t.Errorf("shape %s", l.Shape)
	}
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:XTOOL_HOME"})
	for _, f := range manifestFamilies {
		equal(t, string(f), siteIn(l, f, "setup()"), [][2]string{
			{"setup.py:3", "setup() `scripts` lists `bin/gone`, which is not in the repository: the command it installs is not read"},
			{"setup.py:3", "setup() `scripts` lists `bin/run.sh`, which is not Python: the commands, flags and environment variables it reads are not read"},
		})
	}
}

func TestAScriptPathThatLeavesTheRepositoryIsASiteAndIsNeverRead(t *testing.T) {
	// The neighbouring script exists and reads `OUTSIDE_HOME`: it must not be opened.
	outside := repo(t, map[string]string{"bin/pytool": leaky})
	neighbour := filepath.Base(outside)
	// The neighbour is a sibling folder of the repository: put the repository next to it.
	parent := filepath.Dir(outside)
	root := filepath.Join(parent, "repo-under-test")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatal(err)
	}
	setup := "from setuptools import setup\nsetup(name=\"x\", packages=[\"x\"],\n      scripts=[\"/usr/bin/env\", \"../" + neighbour + "/bin/pytool\", \"bin/xtool\"])\n"
	for p, text := range map[string]string{"setup.py": setup, "bin/xtool": xtool, "x/__init__.py": "def lib():\n    return 1\n"} {
		full := filepath.Join(root, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() { os.RemoveAll(root) })
	l := ledgerOf(t, root)
	nothingLeaked(t, l)
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:XTOOL_HOME"})
	for _, o := range l.Obligations {
		if strings.Contains(o.ID, "..") || strings.Contains(o.ID, "/usr/") || strings.HasPrefix(o.Site, "/") || strings.HasPrefix(o.Site, "..") {
			t.Errorf("an obligation outside the repository: %+v", o)
		}
	}
	escaped := "setup() `scripts` lists `../" + neighbour + "/bin/pytool`, which is outside the repository: it is not read"
	for _, f := range manifestFamilies {
		equal(t, string(f), siteIn(l, f, "outside the repository"), [][2]string{
			{"setup.py:3", escaped},
			{"setup.py:3", "setup() `scripts` lists `/usr/bin/env`, which is outside the repository: it is not read"},
		})
	}
}

func TestSetupPyEntryPointsNameAMissingModuleOrAComputedValue(t *testing.T) {
	l := ledgerOf(t, repo(t, map[string]string{
		"setup.py":      "from setuptools import setup\nSCRIPTS = []\nsetup(\n    name=\"y\",\n    entry_points={\n        \"console_scripts\": [\"ytool=y.gone:main\", \"yok = y.cli:main\"],\n        \"gui_scripts\": SCRIPTS,\n        \"pytest11\": [\"plug = y.plugin\"],\n    },\n)\n",
		"y/__init__.py": "def lib():\n    return 1\n",
		"y/cli.py":      "import os\n\ndef main():\n    return os.getenv(\"Y_HOME\")\n",
	}))
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:Y_HOME"})
	equal(t, "command sites", siteIn(l, obligations.Command, "setup()"), [][2]string{
		{"setup.py:6", "setup() `entry_points` `console_scripts` entry `ytool` points at `y.gone:main`, whose module `y.gone` is not in the repository"},
		{"setup.py:7", "setup() `entry_points` `gui_scripts` is not a list of string literals: the commands it declares are not known"},
	})
	// A plugin's group does not install a command.
	if got := siteIn(l, obligations.Command, "plug"); len(got) != 0 {
		t.Errorf("a plugin group: %v", got)
	}
}

func TestSetupCfgScriptsAndEntryPointsAreRead(t *testing.T) {
	l := ledgerOf(t, repo(t, map[string]string{
		"setup.cfg":     "[metadata]\nname = z\n\n[options]\npackages = z\nscripts =\n    bin/xtool\n    bin/tool.sh\n\n[options.entry_points]\nconsole_scripts =\n    zz = z.missing:main\n",
		"bin/xtool":     xtool,
		"bin/tool.sh":   "#!/bin/sh\n",
		"z/__init__.py": "",
	}))
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:XTOOL_HOME"})
	equal(t, "flag sites", siteIn(l, obligations.Flag, "setup.cfg"), [][2]string{
		{"setup.cfg:8", "setup.cfg `[options] scripts` lists `bin/tool.sh`, which is not Python: the commands, flags and environment variables it reads are not read"},
		{"setup.cfg:12", "setup.cfg `[options.entry_points] console_scripts` entry `zz` points at `z.missing:main`, whose module `z.missing` is not in the repository"},
	})
}

func TestPyprojectEntryPointsNameMissingModulesAndReadPresentOnes(t *testing.T) {
	l := ledgerOf(t, repo(t, map[string]string{
		"pyproject.toml": "[project]\nname = \"ep\"\nversion = \"1\"\n[project.scripts]\nep = \"ep.missing_cli:main\"\n[project.entry-points.console_scripts]\nep2 = \"ep.cli2:main\"\n[project.gui-scripts]\ndemo = \"examples.demo:main\"\n[tool.setuptools]\nscript-files = [\"bin/run.sh\"]\n",
		"ep/__init__.py": "def lib():\n    return 1\n",
		// `examples/` is left out by discovery: only the command makes it read.
		"examples/demo.py": "import os\n\ndef main():\n    return os.environ[\"DEMO_TOKEN\"]\n",
		"bin/run.sh":       "#!/bin/sh\n",
	}))
	if l.Shape != "cli" {
		t.Errorf("shape %s", l.Shape)
	}
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:DEMO_TOKEN"})
	equal(t, "env sites", siteIn(l, obligations.Env, "`["), [][2]string{
		{"pyproject.toml:5", "`[project.scripts]` entry `ep` points at `ep.missing_cli:main`, whose module `ep.missing_cli` is not in the repository"},
		{"pyproject.toml:7", "`[project.entry-points.console_scripts]` entry `ep2` points at `ep.cli2:main`, whose module `ep.cli2` is not in the repository"},
		{"pyproject.toml:11", "`[tool.setuptools] script-files` lists `bin/run.sh`, which is not Python: the commands, flags and environment variables it reads are not read"},
	})
}

func TestAnExtensionlessScriptWithAPythonShebangIsRead(t *testing.T) {
	l := ledgerOf(t, repo(t, map[string]string{
		"lib.py":       "def a():\n    return 1\n",
		"tool":         "#!/usr/bin/env python3\nimport argparse\np = argparse.ArgumentParser()\np.add_argument(\"--zz\")\np.parse_args()\n",
		"tests/helper": "#!/usr/bin/env python3\nimport os\nos.environ[\"TEST_ONLY\"]\n",
		"notes":        "#!/bin/sh\n",
	}))
	equal(t, "flags", idsOf(l, obligations.Flag), []string{"flag:tool#--zz"})
	if got := idsOf(l, obligations.Env); len(got) != 0 {
		t.Errorf("env %v", got)
	}
}

func fixtureLedger(t *testing.T, name string) *obligations.Ledger {
	t.Helper()
	l, err := obligations.Build(filepath.Join("..", "..", "..", "testdata", "fixtures", "analyze", filepath.FromSlash(name)), obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func familySites(l *obligations.Ledger, f obligations.Family) [][2]string {
	out := [][2]string{}
	for _, u := range l.Unresolved {
		if u.Family == f {
			out = append(out, [2]string{u.Site, u.Reason})
		}
	}
	return out
}

func TestTheHandWrittenPythonCLIIsNotSilentlyEmpty(t *testing.T) {
	l := fixtureLedger(t, "cli/python")
	if l.Shape != "cli" {
		t.Errorf("shape %s", l.Shape)
	}
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		if got := idsOf(l, f); len(got) != 0 {
			t.Errorf("%s: %v", f, got)
		}
		if c := l.Family(f).Completeness; c != obligations.Unknown {
			t.Errorf("%s is %s", f, c)
		}
		equal(t, string(f)+" sites", familySites(l, f), [][2]string{{"tcli.py:52", "sys.argv is read directly"}})
	}
}

func TestTheHandWrittenPythonServerReadsPort(t *testing.T) {
	l := fixtureLedger(t, "http/python")
	equal(t, "env", idsOf(l, obligations.Env), []string{"env:PORT"})
	for _, o := range l.Of(obligations.Env) {
		if o.Detail == nil || *o.Detail != `default "8080"` {
			t.Errorf("detail %v", o.Detail)
		}
	}
	if c := l.Family(obligations.Env).Completeness; c != obligations.Enumerated {
		t.Errorf("env is %s", c)
	}
}

func TestChainedAssignmentsMatchBlocksAndTypeAliasesAreExports(t *testing.T) {
	l := ledgerOf(t, repo(t, map[string]string{
		"pyproject.toml":  "[project]\nname = \"pkg\"\n",
		"pkg/__init__.py": "",
		"pkg/mod.py":      "import sys\napplication = app = object()\nclass C:\n    X = Y = 1\nif sys.version_info > (3,):\n    P = Q = 1\nmatch sys.platform:\n    case \"linux\":\n        def md(): pass\ntype J = int\ntype K[T] = list[T]\ni: int\n",
	}))
	got := map[string]bool{}
	for _, id := range idsOf(l, obligations.Export) {
		got[id] = true
	}
	for _, name := range []string{"application", "app", "C.X", "C.Y", "P", "Q", "md", "J", "K"} {
		if !got["export:pkg/mod.py#"+name] {
			t.Errorf("export:pkg/mod.py#%s is not an export: %v", name, idsOf(l, obligations.Export))
		}
	}
	if got["export:pkg/mod.py#i"] {
		t.Error("a bare annotation is not an export")
	}
	if c := l.Family(obligations.Export).Completeness; c != obligations.Complete {
		t.Errorf("exports are %s", c)
	}
}

func TestExecAtTheModuleLevelLeavesTheExportsIncomplete(t *testing.T) {
	l := ledgerOf(t, repo(t, map[string]string{
		"pyproject.toml":  "[project]\nname = \"pkg\"\n",
		"pkg/__init__.py": "",
		"pkg/mod.py":      "exec(\"dyn = 1\")\n",
	}))
	if c := l.Family(obligations.Export).Completeness; c == obligations.Complete {
		t.Errorf("exports are %s", c)
	}
	found := false
	for _, s := range familySites(l, obligations.Export) {
		found = found || strings.Contains(s[1], "`exec`")
	}
	if !found {
		t.Errorf("no `exec` site: %v", l.Unresolved)
	}
}
