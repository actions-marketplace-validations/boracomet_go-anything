package gate

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// C has no notion of raising (rust-anything's error_paths.rs: `reads_raises(Lang::C)` is false,
// its raise sites are empty): a C original fails on purpose nowhere, so `error cases` passes
// without asking for a failing recorded case, and the size check counts C's code lines.
func TestACOriginalFailsOnPurposeNowhere(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "m.c"), []byte("#include <stdlib.h>\n/* a comment */\nint f(int x) {\n\tif (x < 0) abort();\n\treturn x; // done\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	mod := filepath.Join(root, "go", "m-go")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	m := &core.Manifest{Schema: core.ManifestSchema, Root: "../..", Unit: "m.c", Language: core.LangC, ModuleName: "m-go",
		Exports: []core.Export{{Name: "f", File: "m.c", Line: 3, Params: []core.Param{{Name: "x", TSType: "int"}}, Returns: "int"}}}
	sites, err := (SourceOriginal{}).RaiseSites(m, mod)
	if err != nil || len(sites) != 0 {
		t.Fatalf("raise sites of a C original: %v, %v", sites, err)
	}
	if c := errorCasesCheck(sites, err, core.LangC, nil); !c.Passed() {
		t.Errorf("%s", c.Detail)
	}
	if n := (cLanguage{}).CodeLines("#include <stdlib.h>\n/* a comment */\nint f(int x) {\n\treturn x; // done\n}\n"); n != 4 {
		t.Errorf("code lines %d", n)
	}
}
