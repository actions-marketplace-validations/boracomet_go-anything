package syntax

import "testing"

func TestTheCSharpGrammarParses(t *testing.T) {
	tree, err := Parse(CSharp, []byte("namespace Acme;\npublic static class Slug\n{\n    public static int Add(int a, int b) => a + b;\n}\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Root().Kind() != "compilation_unit" || tree.HasError() {
		t.Errorf("root %q, error %v", tree.Root().Kind(), tree.HasError())
	}
	broken, err := Parse(CSharp, []byte("public static class { int Add(int a,\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer broken.Close()
	if !broken.HasError() {
		t.Error("a syntax error parsed clean")
	}
}
