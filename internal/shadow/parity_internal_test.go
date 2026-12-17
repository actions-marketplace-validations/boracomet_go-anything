package shadow

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// shadow.rs: builds_relative_specifiers. The TS shadow imports each original by a specifier
// relative to the shadow's folder, with `./` in front when it does not leave the folder; the
// wrapper (index.cjs) is joined to the shadow's own folder at run time, so its path needs none.
func TestParityShadowBuildsRelativeSpecifiers(t *testing.T) {
	if got := relative("/r/go/x/shadow", "/r/src/a.ts"); got != "../../../src/a.ts" {
		t.Errorf("relative = %q", got)
	}
	if got := relative("/r/go/x", "/r/go/x/index.cjs"); got != "index.cjs" {
		t.Errorf("relative = %q", got)
	}
	m := &core.Manifest{ModuleName: "a-go", Language: core.LangTS, Kind: core.BridgeCShared,
		Exports: []core.Export{{Name: "f", File: "src/a.ts", Line: 1}}}
	for shadowDir, want := range map[string]string{
		"/r/go/a-go/shadow": "import * as legacy0 from '../../../src/a.ts'",
		"/r/src":            "import * as legacy0 from './a.ts'",
	} {
		code, err := tsShadow("/r/go/a-go", "/r", m, shadowDir)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(code, want+"\n") {
			t.Errorf("written to %s: no %q in\n%s", shadowDir, want, code)
		}
	}
}

// shadow.rs: python_shadow_helpers_come_from_driver_py. The shadow encodes values with the record
// driver's own `enc`, so the shadow and `diff` compare the same thing; the driver's decoder is not
// part of it.
func TestParityPythonShadowHelpersComeFromDriverPy(t *testing.T) {
	m := &core.Manifest{ModuleName: "a-go", Language: core.LangPython, Kind: core.BridgeCShared,
		Exports: []core.Export{{Name: "f", File: "a.py", Line: 1}}}
	code, err := pythonShadow("/r/go/a-go", "/r", m, "/r/go/a-go/shadow")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"BIG = 2 ** 53", "def enc(", "def enc_str(", "def standard_value(", "def canon("} {
		if !strings.Contains(code, want) {
			t.Errorf("the shadow has no %q", want)
		}
	}
	if strings.Contains(code, "def dec(") {
		t.Error("the shadow carries the driver's decoder")
	}
}

// 5.2.0 (#1725): the TS shadow loads when the original exports a function named `check`, `same`,
// `enc` or another name the shadow uses for itself: each such helper is declared once.
func TestParity62PostTSShadowHelpersDoNotCollideWithExports(t *testing.T) {
	m := &core.Manifest{ModuleName: "a-go", Language: core.LangTS, Kind: core.BridgeCShared,
		Exports: []core.Export{{Name: "check", File: "a.ts", Line: 1}, {Name: "same", File: "a.ts", Line: 2},
			{Name: "enc", File: "a.ts", Line: 3}, {Name: "call", File: "a.ts", Line: 4}, {Name: "fine", File: "a.ts", Line: 5}}}
	code, err := tsShadow("/r/go/a-go", "/r", m, "/r/go/a-go/shadow")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"check", "same", "enc", "call"} {
		if n := strings.Count(code, "export const "+name+":"); n != 1 {
			t.Errorf("%s exported %d times", name, n)
		}
		for _, decl := range []string{"\nfunction " + name + "(", "\nconst " + name + " ", "\nlet " + name + " "} {
			if strings.Contains(code, decl) {
				t.Errorf("the helper %s is still declared: %q", name, decl)
			}
		}
		if !strings.Contains(code, "raShadow_"+name) {
			t.Errorf("no renamed helper for %s", name)
		}
	}
	if strings.Contains(code, "raShadow_fine") {
		t.Error("a helper nobody collides with was renamed")
	}
}

// 5.2.0 (#1629, #1697): the same module, loaded by Node: each export answers through the original, the
// helper the export `call` would have hidden still serves every other export, and what the shadow
// does not wrap (a constant, the default export) is re-exported from the original.
func TestParity62PostTSShadowWithCollidingExportsLoadsAndAnswers(t *testing.T) {
	if _, err := exec.LookPath("node"); err != nil {
		t.Skip("no node")
	}
	root := t.TempDir()
	dir := filepath.Join(root, "go", "a-go")
	if err := os.MkdirAll(filepath.Join(dir, "shadow"), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "export function check(x: number): number { return x + 1 }\nexport function same(x: number): number { return x + 2 }\nexport function enc(x: number): number { return x + 3 }\nexport function call(x: number): number { return x + 4 }\nexport const LIMIT = 9\nexport interface Shape { n: number }\nexport default function main(): number { return 7 }\n"
	if err := os.WriteFile(filepath.Join(root, "a.ts"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{ModuleName: "a-go", Language: core.LangTS, Kind: core.BridgeCShared}
	for i, n := range []string{"check", "same", "enc", "call"} {
		m.Exports = append(m.Exports, core.Export{Name: n, File: "a.ts", Line: i + 1})
	}
	code, err := tsShadow(dir, root, m, filepath.Join(dir, "shadow"))
	if err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"a.ts":                src,
		"go/a-go/shadow/s.ts": code,
		"run.mts":             "import * as s from './go/a-go/shadow/s.ts'\nconsole.log(s.check(1), s.same(1), s.enc(1), s.call(1), s.LIMIT, s.default())\n",
	} {
		if err := os.WriteFile(filepath.Join(root, filepath.FromSlash(name)), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := exec.Command("node", "--experimental-strip-types", filepath.Join(root, "run.mts")).CombinedOutput()
	if err != nil || !strings.Contains(string(out), "2 3 4 5 9 7") {
		t.Errorf("%v\n%s", err, out)
	}
}
