package syntax

import (
	"reflect"
	"testing"

	sitter "github.com/tree-sitter/go-tree-sitter"
)

func TestWalkVisitsInSourceOrder(t *testing.T) {
	tree, err := Parse(Python, []byte("import a\nimport b\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	var got []string
	Walk(tree.Root(), func(n *sitter.Node) bool {
		if n.Kind() == "dotted_name" {
			got = append(got, tree.Text(n))
		}
		return true
	})
	if !reflect.DeepEqual(got, []string{"a", "b"}) {
		t.Errorf("got %v", got)
	}
}

func TestFieldChildrenAndLine(t *testing.T) {
	tree, err := Parse(Python, []byte("x = 1\nfrom m import a, b as c\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	stmt := NamedChildren(tree.Root())[1]
	if stmt.Kind() != "import_from_statement" || Line(stmt) != 2 {
		t.Fatalf("%s line %d", stmt.Kind(), Line(stmt))
	}
	names := FieldChildren(stmt, "name")
	if len(names) != 2 || names[1].Kind() != "aliased_import" {
		t.Errorf("names: %d", len(names))
	}
	if Text(Field(stmt, "module_name"), tree.Source) != "m" {
		t.Error("module_name")
	}
}

func TestCodeLines(t *testing.T) {
	if n := CodeLines("# c\n\nx = 1\n  #\ny\n", []string{"#"}); n != 2 {
		t.Errorf("got %d", n)
	}
}
