package syntax

import "testing"

func TestCParses(t *testing.T) {
	tree, err := Parse(C, []byte("int add(int a, int b) { return a + b; }\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.HasError() || tree.Root().Kind() != "translation_unit" {
		t.Fatalf("%s", tree.Root().ToSexp())
	}
	broken, err := Parse(C, []byte("int add(int a, int b { return a + b; }\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer broken.Close()
	if !broken.HasError() {
		t.Error("a syntax error is seen")
	}
}
