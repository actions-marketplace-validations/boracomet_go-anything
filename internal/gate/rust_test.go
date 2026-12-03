package gate

import (
	"testing"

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
