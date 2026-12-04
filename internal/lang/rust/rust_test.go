package rust

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

const fixture = "../../../testdata/fixtures/rust"

func exportsOf(t *testing.T, unit string) *core.UnitExports {
	t.Helper()
	ux, err := Plugin{}.Exports(fixture, unit)
	if err != nil {
		t.Fatal(err)
	}
	return ux
}

func TestTheFixturesPublicFunctionsCrossWithTheirTypes(t *testing.T) {
	math := exportsOf(t, "src/math.rs")
	got := map[string]string{}
	for _, e := range math.Exports {
		var ps []string
		for _, p := range e.Params {
			ps = append(ps, p.Name+": "+p.TSType)
		}
		got[e.Name] = "(" + strings.Join(ps, ", ") + ") -> " + e.Returns
	}
	for name, want := range map[string]string{
		"checked_sum": "(a: int, b: int) -> int",
		"mean":        "(xs: number[]) -> number",
		"parse_level": "(s: string) -> int",
		"divide":      "(a: int, b: int) -> int",
	} {
		if got[name] != want {
			t.Errorf("%s: %q, want %q", name, got[name], want)
		}
	}
	if len(math.Kept) != 1 || math.Kept[0].Name != "largest" || !strings.Contains(math.Kept[0].Reason, "generic") {
		t.Errorf("kept %+v", math.Kept)
	}
	text := exportsOf(t, "src/text.rs")
	got = map[string]string{}
	for _, e := range text.Exports {
		got[e.Name] = e.Returns
	}
	if got["word_count"] != "uint" || got["first_word"] != "string | null" || got["word_freq"] != "Record<string, int>" || got["prefix"] != "string" {
		t.Errorf("%v", got)
	}
	if len(text.Kept) != 1 || text.Kept[0].Name != "shout" || !strings.Contains(text.Kept[0].Reason, "prints") {
		t.Errorf("kept %+v", text.Kept)
	}
}

func TestAPrivateModuleKeepsItsFunctionsInRust(t *testing.T) {
	ux := exportsOf(t, "src/private.rs")
	if len(ux.Exports) != 0 || len(ux.Kept) != 1 || !strings.Contains(ux.Kept[0].Reason, "module `private` is not `pub`") {
		t.Errorf("%+v", ux)
	}
	c, err := CrateOf(fixture, "src/math.rs")
	if err != nil || c.Lib != "textstat" || c.Package != "textstat" {
		t.Fatalf("%+v %v", c, err)
	}
	if p, err := c.ModulePath(filepath.Join(fixture, "src/lib.rs")); err != nil || p != "" {
		t.Errorf("lib.rs: %q %v", p, err)
	}
	if p, err := c.ModulePath(filepath.Join(fixture, "src/text.rs")); err != nil || p != "text" {
		t.Errorf("text.rs: %q %v", p, err)
	}
}

func TestSignaturesThatDoNotCrossSayWhy(t *testing.T) {
	src := `pub fn a(x: &mut Vec<i32>) {}
pub fn b(x: (i32, i32)) -> i32 { 0 }
pub fn c() -> Result<i32, std::io::Error> { Ok(1) }
pub fn d(x: i128) -> i128 { x }
pub async fn e(x: i32) -> i32 { x }
pub fn f(m: &HashMap<i32, String>) -> usize { 0 }
pub fn g() -> Result<Vec<String>, Box<dyn std::error::Error>> { Ok(vec![]) }
pub(crate) fn h(x: i32) -> i32 { x }
fn i(x: i32) -> i32 { x }
`
	fns, err := Functions([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	why := map[string]string{}
	for _, f := range fns {
		why[f.Name] = f.Kept
	}
	for name, want := range map[string]string{"a": "&mut", "b": "does not cross", "c": "rebuilds an error only", "d": "wider than", "e": "async", "f": "keys that are not strings", "g": ""} {
		if got, ok := why[name]; !ok || (want == "" && got != "") || (want != "" && !strings.Contains(got, want)) {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if _, ok := why["h"]; ok {
		t.Error("pub(crate) is not public")
	}
}

func TestDiscoverAndDetect(t *testing.T) {
	ws, err := Plugin{}.Discover(fixture)
	if err != nil {
		t.Fatal(err)
	}
	if len(ws.Packages) != 1 || ws.Packages[0].Name != "textstat" || len(ws.Files) != 4 {
		t.Errorf("%+v", ws)
	}
	if (Plugin{}).Detect(fixture) < 1000 {
		t.Error("a Cargo.toml at the root is Rust")
	}
	bad := t.TempDir()
	os.WriteFile(filepath.Join(bad, "Cargo.toml"), []byte("[package]\nname = \"x\"\n"), 0o644)
	os.MkdirAll(filepath.Join(bad, "src"), 0o755)
	os.WriteFile(filepath.Join(bad, "src", "lib.rs"), []byte("pub fn f(a: i32 -> {\n"), 0o644)
	if _, err := (Plugin{}).Exports(bad, "src/lib.rs"); err == nil || !strings.Contains(err.Error(), "parse error") {
		t.Errorf("%v", err)
	}
}
