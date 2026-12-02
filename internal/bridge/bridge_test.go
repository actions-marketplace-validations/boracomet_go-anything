package bridge

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func TestDefaultNameIsAlwaysAValidModuleName(t *testing.T) {
	for unit, want := range map[string]string{
		"add.py": "add-go", "src/my_util.ts": "my-util-go", "123.py": "unit-123-go", "---": "unit-go", "": "unit-go",
		"src/textkit/": "textkit-go", "lib/Café.ts": "caf-go", "00-index.ts": "unit-00-index-go",
	} {
		got := DefaultName(unit)
		if got != want {
			t.Errorf("DefaultName(%q) = %q, want %q", unit, got, want)
		}
		if err := validName(got); err != nil {
			t.Errorf("%q: %v", got, err)
		}
	}
}

func repo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "m.py"), []byte("def f(a):\n    return a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func exports() *core.UnitExports {
	return &core.UnitExports{Files: []string{"m.py"}, Exports: []core.Export{
		{Name: "f", File: "m.py", Line: 1, Returns: "int", Params: []core.Param{{Name: "a", TSType: "int"}}},
		{Name: "gen", File: "m.py", Line: 5, IsGenerator: true},
		{Name: "apply", File: "m.py", Line: 9, Params: []core.Param{{Name: "fn", TSType: "(x: int) => int"}}},
		{Name: "ident", File: "m.py", Line: 12, TypeParams: []string{"T"}},
		{Name: "h", File: "m.py", Line: 15, Returns: "string"},
	}, Classes: []core.Class{{Name: "Stack", File: "m.py", Line: 20}}}
}

func TestScaffoldWritesThePortModule(t *testing.T) {
	root := repo(t)
	out, err := Scaffold(Options{Root: root, Unit: "m.py", Keep: []string{"h: uses the network"}}, exports())
	if err != nil {
		t.Fatal(err)
	}
	if out.ModuleDir != filepath.Join(root, "go", "m-go") {
		t.Fatal(out.ModuleDir)
	}
	for _, f := range []string{"go.mod", "go-anything.json", "port/port.go", "main.go", "wire.go", "goany/goany.go", "python/m_go/__init__.py", ".gitignore"} {
		if _, err := os.Stat(filepath.Join(out.ModuleDir, f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	m, err := core.ReadManifest(out.ModuleDir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Root != "../.." || m.Language != core.LangPython || m.Kind != core.BridgeCShared || len(m.Exports) != 1 || m.Exports[0].Name != "f" {
		t.Fatalf("%+v", m)
	}
	reasons := map[string]string{}
	for _, k := range m.Kept {
		reasons[k.Name] = k.Reason
	}
	for name, want := range map[string]string{"gen": "generator", "apply": "function", "ident": "generic", "h": "uses the network", "Stack": "class"} {
		if !strings.Contains(reasons[name], want) {
			t.Errorf("%s kept for %q, want %q", name, reasons[name], want)
		}
	}
}

func TestAnExistingModuleNeedsForceAndKeepsItsPort(t *testing.T) {
	root := repo(t)
	out, err := Scaffold(Options{Root: root, Unit: "m.py"}, exports())
	if err != nil {
		t.Fatal(err)
	}
	port := filepath.Join(out.ModuleDir, core.PortFile)
	os.WriteFile(port, []byte("package port\n// ported by hand\n"), 0o644)
	if _, err := Scaffold(Options{Root: root, Unit: "m.py"}, exports()); err == nil || !strings.Contains(err.Error(), "--force") {
		t.Fatal(err)
	}
	again, err := Scaffold(Options{Root: root, Unit: "m.py", Force: true}, exports())
	if err != nil {
		t.Fatal(err)
	}
	data, _ := os.ReadFile(port)
	if !strings.Contains(string(data), "ported by hand") || len(again.Notes) == 0 {
		t.Fatal("--force overwrote port.go")
	}
}

func TestScaffoldRefusals(t *testing.T) {
	root := repo(t)
	for _, c := range []struct {
		opts Options
		ux   *core.UnitExports
		want string
	}{
		{Options{Root: root, Unit: "m.py", Keep: []string{"nope"}}, exports(), "no function by that name"},
		{Options{Root: root, Unit: "m.py"}, &core.UnitExports{Exports: []core.Export{{Name: "g", IsGenerator: true}}}, "no function that can cross"},
		{Options{Root: root, Unit: "m.py"}, &core.UnitExports{Exports: []core.Export{{Name: "f"}, {Name: "f"}}}, "exported twice"},
		{Options{Root: root, Unit: "m.rb", Lang: core.LangRuby}, exports(), "Python and TS/JS"},
		{Options{Root: root, Unit: "m.py", Name: "Bad Name"}, exports(), "module name"},
	} {
		if _, err := Scaffold(c.opts, c.ux); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%+v: %v, want %q", c.opts, err, c.want)
		}
	}
}

func TestBridgeSaysPlainlyThatThePluginIsMissing(t *testing.T) {
	if _, err := core.PluginFor(core.LangPython); err == nil {
		t.Skip("the Python plugin is registered in this build")
	}
	_, err := Bridge(Options{Root: repo(t), Unit: "m.py"})
	if !errors.Is(err, ErrPluginMissing) || !errors.Is(err, core.ErrNotImplemented) || !strings.Contains(err.Error(), "Python plugin") {
		t.Fatal(err)
	}
}

func TestDetectFromFiles(t *testing.T) {
	root := t.TempDir()
	os.MkdirAll(filepath.Join(root, "src"), 0o755)
	for _, f := range []string{"src/a.ts", "src/b.ts", "src/c.py"} {
		os.WriteFile(filepath.Join(root, f), nil, 0o644)
	}
	if len(core.Plugins()) == 0 {
		if got := Detect(root, "src/"); got != core.LangTS {
			t.Fatalf("Detect = %q", got)
		}
	}
	if LangOfFile("x.py") != core.LangPython || LangOfFile("x.mjs") != core.LangTS || LangOfFile("x.rb") != "" {
		t.Fatal("LangOfFile")
	}
}
