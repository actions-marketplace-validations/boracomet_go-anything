package shadow

import (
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
