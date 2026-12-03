package swift

import "testing"

func TestParseSwiftSource(t *testing.T) {
	src := []byte("import Foundation\n\nfunc add(_ a: Int, to b: Int = 1) throws -> Int {\n    return a + b\n}\n")
	tree, err := Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.HasError() {
		t.Fatalf("a valid file has a syntax error: %s", tree.Root().ToSexp())
	}
	if got := tree.Root().Kind(); got != "source_file" {
		t.Errorf("root is %q", got)
	}
	var kinds []string
	for i := uint(0); i < tree.Root().NamedChildCount(); i++ {
		kinds = append(kinds, tree.Root().NamedChild(i).Kind())
	}
	if len(kinds) != 2 || kinds[0] != "import_declaration" || kinds[1] != "function_declaration" {
		t.Errorf("top-level nodes %v", kinds)
	}
	bad, _ := Parse([]byte("func (((\n"))
	defer bad.Close()
	if !bad.HasError() {
		t.Error("a broken file has no syntax error")
	}
}
