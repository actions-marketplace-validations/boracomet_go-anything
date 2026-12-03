package syntax

import (
	"testing"

	sitter "github.com/tree-sitter/go-tree-sitter"
	python "github.com/tree-sitter/tree-sitter-python/bindings/go"
)

func TestARegisteredGrammarParses(t *testing.T) {
	g := Grammar("test-python-again")
	Register(g, func() *sitter.Language { return sitter.NewLanguage(python.Language()) })
	tree, err := Parse(g, []byte("def f():\n    return 1\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if tree.Root().Kind() != "module" || tree.HasError() {
		t.Errorf("root %q, error %v", tree.Root().Kind(), tree.HasError())
	}
	defer func() {
		if recover() == nil {
			t.Error("registering a grammar twice did not panic")
		}
	}()
	Register(g, func() *sitter.Language { return nil })
}

func TestAnUnknownGrammarIsAnError(t *testing.T) {
	if _, err := Parse(Grammar("no-such-grammar"), nil); err == nil {
		t.Error("an unknown grammar parsed")
	}
}
