package gate

import (
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/syntax"
)

func TestRustRaiseSites(t *testing.T) {
	src := []byte(`pub fn f(s: &str, n: i32) -> Result<i32, String> {
    if s.is_empty() {
        return Err("empty".to_string());
    }
    let v: i32 = s.parse().map_err(|e| format!("{e}"))?;
    assert!(n >= 0);
    let w = Some(1).unwrap();
    println!("{v}");
    Ok(v + n + w)
}
`)
	tree, err := syntax.Parse(syntax.Rust, src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	var _ RaiseMatcher = rustLanguage{}
	rows := raiseRowsFor(rustLanguage{}, tree.Root(), src)
	want := []int{2, 4, 5, 6}
	if len(rows) != len(want) {
		t.Fatalf("raise rows %v, want %v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("raise rows %v, want %v", rows, want)
		}
	}
	if (rustLanguage{}).CodeLines("// c\n/// doc\nfn f() {}\n\n") != 1 {
		t.Error("code lines")
	}
}

// The fixture's raise sites, as gate's `error cases` reads them: the Err returns of mean and
// parse_level, the `?` of parse_level and the panic! of divide; checked_sum's overflow is not a
// raise site in the source.
func TestTheRustFixturesRaiseSites(t *testing.T) {
	mod := t.TempDir()
	fixture, err := filepath.Abs("../../testdata/fixtures/rust")
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(mod, fixture)
	if err != nil {
		t.Fatal(err)
	}
	var exports []core.Export
	for name, line := range map[string]int{"checked_sum": 4, "mean": 9, "parse_level": 17, "divide": 26} {
		exports = append(exports, core.Export{Name: name, File: "src/math.rs", Line: line})
	}
	m := &core.Manifest{Root: rel, Unit: "src/math.rs", Language: core.LangRust, Exports: exports}
	sites, err := SourceOriginal{}.RaiseSites(m, mod)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]int{}
	for _, s := range sites {
		by[s.Export]++
	}
	if by["checked_sum"] != 0 || by["mean"] != 1 || by["parse_level"] != 2 || by["divide"] != 1 {
		t.Errorf("raise sites by export %v: %+v", by, sites)
	}
}
