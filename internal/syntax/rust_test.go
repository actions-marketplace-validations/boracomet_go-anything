package syntax

import "testing"

func TestTheRustGrammarParses(t *testing.T) {
	tree, err := Parse(Rust, []byte("pub fn add(a: i32, b: i32) -> i32 {\n    a + b\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Root().Kind() != "source_file" || tree.HasError() {
		t.Errorf("root %q, error %v", tree.Root().Kind(), tree.HasError())
	}
	broken, err := Parse(Rust, []byte("pub fn add(a: i32 -> {\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer broken.Close()
	if !broken.HasError() {
		t.Error("a syntax error parsed clean")
	}
}
