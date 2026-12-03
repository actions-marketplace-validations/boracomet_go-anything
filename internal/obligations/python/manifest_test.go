package python

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/lang"
)

func TestIniValuesContinueOnIndentedLinesAndKeysAreLowercased(t *testing.T) {
	entries := iniEntries("[options]\nScripts = bin/a, bin/b\n\n[options.entry_points]\n# command\nconsole_scripts =\n    x = pkg.cli:main\n\ty = pkg.other:run\nother: z\n")
	type shown struct {
		section, key string
		line         int
		values       []iniValue
	}
	var got []shown
	for _, e := range entries {
		got = append(got, shown{e.section, e.key, e.line, e.values})
	}
	want := []shown{
		{"options", "scripts", 2, []iniValue{{"bin/a, bin/b", 1}}},
		{"options.entry_points", "console_scripts", 6, []iniValue{{"x = pkg.cli:main", 2}, {"y = pkg.other:run", 3}}},
		{"options.entry_points", "other", 9, []iniValue{{"z", 1}}},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got  %+v\nwant %+v", got, want)
	}
}

func TestAScriptPathIsBroughtBackToTheRootOrRefused(t *testing.T) {
	for _, c := range []struct {
		dir, written, want string
		ok                 bool
	}{
		{"", "bin/tool", "bin/tool", true},
		{"", "./bin//tool", "bin/tool", true},
		{"sub", "bin/tool", "sub/bin/tool", true},
		{"a/b", "../bin/tool", "a/bin/tool", true},
		{"sub", "../sibling/t.py", "sibling/t.py", true},
		// Absolute: never behind the package folder.
		{"sub", "/usr/bin/env", "", false},
		{"", "/usr/bin/env", "", false},
		// Above the root.
		{"", "../x", "", false},
		{"sub", "../../x", "", false},
		{"sub", "bin/../../../x", "", false},
	} {
		got, ok := repoPath(c.dir, c.written)
		if got != c.want || ok != c.ok {
			t.Errorf("repoPath(%q, %q) = %q, %v; want %q, %v", c.dir, c.written, got, ok, c.want, c.ok)
		}
	}
}

func TestAKeyLineFindsTheAssignmentBeforeAnyMention(t *testing.T) {
	text := "[tool]\n# script-files is documented here\nscript-files = [\"a\"]\n"
	if got := keyLine(text, "script-files"); got != 3 {
		t.Errorf("line %d", got)
	}
	if got := keyLine("[x]\n\"quoted\" = 1\n", "quoted"); got != 2 {
		t.Errorf("quoted key: line %d", got)
	}
	if got := keyLine("[x]\n", "missing"); got != 1 {
		t.Errorf("missing key: line %d", got)
	}
}

// repo writes files into a fresh folder and returns it.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		p := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func rootPackage() *lang.Workspace {
	return &lang.Workspace{Packages: []lang.Package{{Name: "pkg", Dir: "", SrcRoot: "src"}}}
}

func gapReasons(e ManifestEntries) []string {
	var out []string
	for _, g := range e.Gaps {
		out = append(out, g.Site+": "+g.Reason)
	}
	return out
}

func TestSetupPyScriptsAndEntryPointsAreReadAndTheirFilesReturned(t *testing.T) {
	root := repo(t, map[string]string{
		"setup.py":            "from setuptools import setup\n\nsetup(\n    name='pkg',\n    scripts=['bin/tool', 'bin/tool.sh'],\n    entry_points={'console_scripts': ['pkg = pkg.cli:main', 'gone = pkg.gone:main'], 'other': ['x = y:z']},\n)\n",
		"bin/tool":            "#!/usr/bin/env python3\nprint('hi')\n",
		"bin/tool.sh":         "#!/bin/sh\necho hi\n",
		"src/pkg/__init__.py": "",
		"src/pkg/cli.py":      "def main():\n    pass\n",
	})
	e := ReadManifestEntries(root, rootPackage(), nil, nil)
	if !e.CLI {
		t.Error("a manifest declares commands")
	}
	if want := []string{"bin/tool", "src/pkg/cli.py"}; !reflect.DeepEqual(e.Files, want) {
		t.Errorf("files %v, want %v", e.Files, want)
	}
	got := strings.Join(gapReasons(e), "\n")
	for _, want := range []string{
		"setup.py:5: setup() `scripts` lists `bin/tool.sh`, which is not Python",
		"setup.py:6: setup() `entry_points` `console_scripts` entry `gone` points at `pkg.gone:main`, whose module `pkg.gone` is not in the repository",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if len(e.Gaps) != 2 {
		t.Errorf("%d gaps: %v", len(e.Gaps), gapReasons(e))
	}
}

func TestASetupThatIsNotALiteralIsASite(t *testing.T) {
	root := repo(t, map[string]string{
		"setup.py": "from setuptools import setup\nsetup(name='x', scripts=SCRIPTS, entry_points=build())\nsetup(**kw)\n",
	})
	e := ReadManifestEntries(root, rootPackage(), nil, nil)
	got := strings.Join(gapReasons(e), "\n")
	for _, want := range []string{
		"setup.py:2: setup() `scripts` is not a list of string literals",
		"setup.py:2: setup() `entry_points` is not a literal",
		"setup.py:3: setup() takes *args or **kwargs",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if !e.CLI {
		t.Error("a site counts as a declared command surface")
	}
}

func TestSetupCfgListsScriptsAndEntryPointsAndRefusesFileAndAttr(t *testing.T) {
	root := repo(t, map[string]string{
		"setup.cfg":       "[options]\nscripts =\n    bin/run\n\n[options.entry_points]\nconsole_scripts =\n    tool = pkg.cli:main\ngui_scripts = file: gui.txt\n",
		"bin/run":         "#!/usr/bin/python\n",
		"pkg/__init__.py": "",
		"pkg/cli.py":      "",
	})
	ws := &lang.Workspace{Packages: []lang.Package{{Name: "pkg", Dir: "", SrcRoot: ""}}}
	e := ReadManifestEntries(root, ws, nil, nil)
	if want := []string{"bin/run", "pkg/cli.py"}; !reflect.DeepEqual(e.Files, want) {
		t.Errorf("files %v", e.Files)
	}
	if got := gapReasons(e); len(got) != 1 || !strings.Contains(got[0], "gui_scripts` is read from `file: gui.txt`") {
		t.Errorf("gaps %v", got)
	}
}

func TestPyprojectEntryPointsScriptFilesAndTheRootProjectScripts(t *testing.T) {
	root := repo(t, map[string]string{
		"pyproject.toml":   "[project]\nname = \"pkg\"\n\n[project.scripts]\nmain = \"pkg.cli:main\"\n\n[project.gui-scripts]\nwin = \"pkg.gui:run\"\n\n[project.entry-points.console_scripts]\nextra = \"pkg.extra:go\"\nbad = 3\n\n[tool.setuptools]\nscript-files = [\"tools/x.py\", 7]\n",
		"tools/x.py":       "print(1)\n",
		"src/pkg/cli.py":   "",
		"src/pkg/gui.py":   "",
		"src/pkg/extra.py": "",
	})
	declared := []DeclaredEntry{{Name: "main", Path: "pkg.cli:main", Evidence: "pyproject.toml scripts"}}
	e := ReadManifestEntries(root, rootPackage(), nil, declared)
	if want := []string{"src/pkg/cli.py", "src/pkg/extra.py", "src/pkg/gui.py", "tools/x.py"}; !reflect.DeepEqual(e.Files, want) {
		t.Errorf("files %v, want %v", e.Files, want)
	}
	got := strings.Join(gapReasons(e), "\n")
	for _, want := range []string{
		"entry `bad` is not a string: its target is not known",
		"holds a value that is not a string",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
}

func TestAProjectScriptWithoutATargetIsASiteAtItsLine(t *testing.T) {
	root := repo(t, map[string]string{"pyproject.toml": "[project]\nname = \"p\"\n\n[project.scripts]\nbroken = 1\n"})
	declared := []DeclaredEntry{{Name: "broken", Path: "", Evidence: "pyproject.toml scripts"}}
	e := ReadManifestEntries(root, rootPackage(), nil, declared)
	got := gapReasons(e)
	if len(got) != 1 || !strings.HasPrefix(got[0], "pyproject.toml:5: `[project.scripts]` entry `broken` is not a string") {
		t.Errorf("gaps %v", got)
	}
}

func TestExtensionlessScriptsWithAPythonShebangAreReadOutsideTestsAndSkippedFolders(t *testing.T) {
	root := repo(t, map[string]string{
		"bin/tool":       "#!/usr/bin/env python3\n",
		"bin/shell":      "#!/bin/bash\n",
		"bin/README":     "not a script\n",
		"tests/helper":   "#!/usr/bin/env python\n",
		"venv/bin/x":     "#!/usr/bin/python\n",
		"scripts/a.py":   "#!/usr/bin/env python\n",
		"scripts/linkme": "#!/usr/bin/env pypy\n",
	})
	files := []string{"bin/tool", "bin/shell", "bin/README", "tests/helper", "venv/bin/x", "scripts/a.py", "scripts/linkme"}
	e := ReadManifestEntries(root, &lang.Workspace{}, files, nil)
	if want := []string{"bin/tool"}; !reflect.DeepEqual(e.Files, want) || !e.CLI {
		t.Errorf("files %v, cli %v", e.Files, e.CLI)
	}
}

// A manifest that is a link out of the repository is not opened: what it declares is a site. A
// script path that climbs out is refused, and never read.
func TestALinkOutOfTheRepositoryAndAnAbsolutePathAreNotRead(t *testing.T) {
	outside := repo(t, map[string]string{"setup.py": "from setuptools import setup\nsetup(scripts=['bin/x'])\n"})
	root := repo(t, map[string]string{
		"setup.cfg": "[options]\nscripts =\n    ../escape\n    /usr/bin/env\n",
		"escape":    "#!/usr/bin/env python3\n",
	})
	if err := os.Symlink(filepath.Join(outside, "setup.py"), filepath.Join(root, "setup.py")); err != nil {
		t.Skip("no symlinks here")
	}
	e := ReadManifestEntries(root, rootPackage(), nil, nil)
	got := strings.Join(gapReasons(e), "\n")
	for _, want := range []string{
		"setup.py:1: `setup.py` is a link that leaves the repository: the commands it declares are not read",
		"lists `../escape`, which is outside the repository",
		"lists `/usr/bin/env`, which is outside the repository",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if len(e.Files) != 0 {
		t.Errorf("files %v", e.Files)
	}
}

func TestAnEntryPointThatIsNotAModulePathIsASite(t *testing.T) {
	root := repo(t, map[string]string{
		"setup.cfg": "[options.entry_points]\nconsole_scripts =\n    one = not a module\n    two = 9bad:main\n    three\n",
	})
	e := ReadManifestEntries(root, rootPackage(), nil, nil)
	// The module is the target up to the first space or `[` or `:` (extras follow it), as in the
	// reference: `not a module` names the module `not`.
	got := strings.Join(gapReasons(e), "\n")
	for _, want := range []string{
		"entry `one` points at `not a module`, whose module `not` is not in the repository",
		"entry `two` points at `9bad:main`, which is not a module path",
		"entry `three` is not `name = module:attribute`",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in\n%s", want, got)
		}
	}
	if len(e.Gaps) != 3 {
		t.Errorf("gaps %v", gapReasons(e))
	}
}

func TestPackagesInASubfolderResolveTheirModulesUnderTheirOwnRoot(t *testing.T) {
	root := repo(t, map[string]string{
		"sub/setup.cfg":      "[options.entry_points]\nconsole_scripts =\n    s = lib.cmd:main\n",
		"sub/src/lib/cmd.py": "",
	})
	ws := &lang.Workspace{Packages: []lang.Package{{Name: "sub", Dir: "sub", SrcRoot: "sub/src"}}}
	e := ReadManifestEntries(root, ws, nil, nil)
	if want := []string{"sub/src/lib/cmd.py"}; !reflect.DeepEqual(e.Files, want) || len(e.Gaps) != 0 {
		t.Errorf("files %v, gaps %v", e.Files, gapReasons(e))
	}
}

func TestSetupPyIniEntryPointsGetTheLineOfTheirValue(t *testing.T) {
	root := repo(t, map[string]string{
		"setup.py": "from setuptools import setup\nsetup(\n    entry_points=\"\"\"\n[console_scripts]\nonly = nowhere:main\n\"\"\",\n)\n",
	})
	e := ReadManifestEntries(root, rootPackage(), nil, nil)
	got := gapReasons(e)
	if len(got) != 1 || !strings.HasPrefix(got[0], "setup.py:5:") || !strings.Contains(got[0], "whose module `nowhere` is not in the repository") {
		t.Errorf("gaps %v", got)
	}
}
