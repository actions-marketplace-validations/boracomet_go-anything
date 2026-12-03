package gate

import (
	"testing"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/mismatch"
	"github.com/boracomet/go-anything/internal/syntax"
)

// byKind finds raise sites by node kind; byCall also matches calls to `fail(...)`.
type byKind struct{}

func (byKind) RaiseKind() string                                        { return "raise_statement" }
func (byKind) CodeLines(string) int                                     { return 0 }
func (byKind) ErrorTextAgrees(core.Case, string, mismatch.Options) bool { return false }

type byCall struct{ byKind }

func (byCall) IsRaise(n *sitter.Node, src []byte) bool {
	f := n.ChildByFieldName("function")
	return n.Kind() == "call" && f != nil && f.Utf8Text(src) == "fail"
}

// A language's RaiseMatcher is asked when it has one; RaiseKind is used when it does not.
func TestARaiseMatcherIsUsedWhenPresentAndRaiseKindWhenNot(t *testing.T) {
	src := []byte("def f(x):\n    if x:\n        raise ValueError('x')\n    fail('y')\n    return 1\n")
	tree, err := syntax.Parse(syntax.Python, src)
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	fn := tree.Root().NamedChild(0)
	if got := raiseRowsFor(byKind{}, fn, src); len(got) != 1 || got[0] != 2 {
		t.Errorf("by kind: %v, want [2]", got)
	}
	if got := raiseRowsFor(byCall{}, fn, src); len(got) != 1 || got[0] != 3 {
		t.Errorf("by matcher: %v, want [3]", got)
	}
}

type withClasses struct{ byKind }

func (withClasses) FunctionKinds() []string { return []string{"class_definition"} }

// A language's FunctionKinds add its own definitions to the ones every grammar shares.
func TestFunctionKindsAddALanguagesOwnDefinitions(t *testing.T) {
	tree, err := syntax.Parse(syntax.Python, []byte("class Box:\n    pass\n\n\ndef f():\n    pass\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	names := func(lang Language) []string {
		var out []string
		for _, f := range functionNodesFor(lang, tree) {
			out = append(out, f.name)
		}
		return out
	}
	if got := names(byKind{}); len(got) != 1 || got[0] != "f" {
		t.Errorf("without FunctionKinds: %v", got)
	}
	if got := names(withClasses{}); len(got) != 2 || got[1] != "Box" {
		t.Errorf("with FunctionKinds: %v", got)
	}
}
