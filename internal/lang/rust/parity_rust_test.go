package rust

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Ports of rust-anything's lang/go.rs tests (Go as a source language) to Rust as a source
// language, go-anything's mirror of it.

func functionsOf(t *testing.T, src string) map[string]Func {
	t.Helper()
	fns, err := Functions([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]Func{}
	for _, f := range fns {
		out[f.Name] = f
	}
	return out
}

// maps_types (lang/go.rs:979): `[]string` is Rust's `Vec<String>`, `map[string][]int` a
// `HashMap<String, Vec<i64>>`; a struct of the crate and a map with integer keys do not cross.
func TestParityMapsTypes(t *testing.T) {
	fns := functionsOf(t, `pub fn a(x: Vec<String>) {}
pub fn b(x: HashMap<String, Vec<i64>>) {}
pub fn c(x: &Point) {}
pub fn d(x: HashMap<i64, String>) {}
`)
	for name, want := range map[string]string{"a": "string[]", "b": "Record<string, int[]>"} {
		f := fns[name]
		got, why := Dialect(f.Params[0].Type, false)
		if got != want || why != "" || f.Kept != "" {
			t.Errorf("%s: %q %q %q, want %q", name, got, why, f.Kept, want)
		}
	}
	for _, name := range []string{"c", "d"} {
		if _, why := Dialect(fns[name].Params[0].Type, false); why == "" || fns[name].Kept == "" {
			t.Errorf("%s crosses: %q", name, why)
		}
	}
}

// finds_exports (lang/go.rs:1057): the file's public functions in order; a method and a private
// function are not exports; a generic one is kept with its reason; the parameters and the return
// type read as the dialect. Go's variadic `...string` has no Rust counterpart, and a struct
// parameter stays in Rust (docs/languages.md).
func TestParityFindsExports(t *testing.T) {
	src := `pub struct Point { pub x: i64, pub y: f64, z: i64 }

pub fn add(a: i64, b: i64) -> i64 { a + b }
pub fn div(a: f64, b: f64) -> Result<f64, String> { Ok(a / b) }
impl Point { pub fn norm(&self) -> f64 { 0.0 } }
pub fn generic<T>(x: T) -> T { x }
pub fn moved(p: Point) -> Point { p }
fn hidden() {}
`
	fns, err := Functions([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, f := range fns {
		names = append(names, f.Name)
	}
	if strings.Join(names, ",") != "add,div,generic,moved" {
		t.Fatalf("%v", names)
	}
	if len(fns[0].Params) != 2 || fns[0].Kept != "" {
		t.Errorf("add %+v", fns[0])
	}
	if got, _ := Dialect(fns[0].Params[1].Type, false); got != "int" {
		t.Errorf("add's b: %q", got)
	}
	if got, why := Dialect(fns[1].Returns, true); got != "number" || why != "" || fns[1].Returns.Text != "Result<f64, String>" {
		t.Errorf("div returns %q %q (%q)", got, why, fns[1].Returns.Text)
	}
	if !strings.Contains(fns[2].Kept, "generic") {
		t.Errorf("generic: %q", fns[2].Kept)
	}
	if !strings.Contains(fns[3].Kept, "struct") {
		t.Errorf("moved: %q", fns[3].Kept)
	}
}

// The Rust side of go_mod_directives.rs: a Cargo.toml written with tabs, comments after a value
// and after a section header, and a 'literal' string, names the crate.
func TestParityCargoTomlWithTabsAndCommentsNamesTheCrate(t *testing.T) {
	root := t.TempDir()
	toml := "[package]\t# the package\nname\t=\t\"text-kit\" # its name\nversion = \"0.1.0\"\n\n[lib] # the library\nname = 'tk'\n"
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	for rel, text := range map[string]string{"Cargo.toml": toml, "src/lib.rs": "pub fn upper(s: &str) -> String { s.to_uppercase() }\n"} {
		if err := os.WriteFile(filepath.Join(root, rel), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	c, err := CrateOf(root, "src/lib.rs")
	if err != nil || c.Package != "text-kit" || c.Lib != "tk" {
		t.Fatalf("%+v %v", c, err)
	}
}
