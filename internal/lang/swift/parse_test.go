package swift

import (
	"testing"

	"github.com/boracomet/go-anything/internal/syntax"
)

func TestParseSwiftSource(t *testing.T) {
	src := []byte("import Foundation\n\nfunc add(_ a: Int, to b: Int = 1) throws -> Int {\n    return a + b\n}\n")
	tree, err := syntax.Parse(syntax.Swift, src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.HasError() {
		t.Fatalf("a valid file has a syntax error: %s", tree.Root().ToSexp())
	}
	var kinds []string
	for _, n := range syntax.NamedChildren(tree.Root()) {
		kinds = append(kinds, n.Kind())
	}
	if len(kinds) != 2 || kinds[0] != "import_declaration" || kinds[1] != "function_declaration" {
		t.Errorf("top-level nodes %v", kinds)
	}
	bad, _ := syntax.Parse(syntax.Swift, []byte("func (((\n"))
	defer bad.Close()
	if !bad.HasError() {
		t.Error("a broken file has no syntax error")
	}
}
