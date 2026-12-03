package python

import (
	"strings"
	"testing"

	sitter "github.com/tree-sitter/go-tree-sitter"

	"github.com/boracomet/go-anything/internal/syntax"
)

// scoped parses source and returns the tree, the scopes and a finder of identifiers by text and
// occurrence (1-based).
func scoped(t *testing.T, source string) (*scopes, []byte, func(name string, nth int) *sitter.Node) {
	t.Helper()
	src := []byte(source)
	tree, err := syntax.Parse(syntax.Python, src)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tree.Close)
	root := tree.Root()
	find := func(name string, nth int) *sitter.Node {
		var found *sitter.Node
		seen := 0
		syntax.Walk(root, func(n *sitter.Node) bool {
			if found == nil && n.Kind() == "identifier" && syntax.Text(n, src) == name {
				seen++
				if seen == nth {
					found = n
				}
			}
			return found == nil
		})
		if found == nil {
			t.Fatalf("no occurrence %d of %s", nth, name)
		}
		return found
	}
	return readScopes(root, src), src, find
}

func TestAFunctionBindsItsParametersAndAssignments(t *testing.T) {
	s, src, find := scoped(t, "x = 1\n\ndef f(a):\n    b = a\n    return b + x\n")
	// `x` in the function is the module's; `a` and `b` are the function's.
	if _, ok := s.binding(find("x", 2), src); ok {
		t.Error("x is a module name")
	}
	for _, n := range []string{"a", "b"} {
		if _, ok := s.binding(find(n, 2), src); !ok {
			t.Errorf("%s is bound by the function", n)
		}
	}
	if _, ok := s.binding(find("x", 1), src); ok {
		t.Error("a module-level name has no scope")
	}
}

func TestTwoFunctionsThatReuseANameDoNotShareIt(t *testing.T) {
	s, src, find := scoped(t, "def f():\n    p = 1\n    return p\n\ndef g():\n    p = 2\n    return p\n")
	a, ok1 := s.binding(find("p", 2), src)
	b, ok2 := s.binding(find("p", 4), src)
	if !ok1 || !ok2 || a == b {
		t.Errorf("scopes %q %q", a, b)
	}
}

func TestGlobalAndNonlocalSendANameToTheScopeThatOwnsIt(t *testing.T) {
	s, src, find := scoped(t, "total = 0\n\ndef f():\n    global total\n    total = 1\n\ndef outer():\n    n = 0\n    def inner():\n        nonlocal n\n        n = 1\n    return inner\n")
	if _, ok := s.binding(find("total", 3), src); ok {
		t.Error("`global total` binds the module's name")
	}
	outer, ok := s.binding(find("n", 1), src)
	if !ok {
		t.Fatal("n is bound in outer")
	}
	inner, ok := s.binding(find("n", 3), src)
	if !ok || inner != outer {
		t.Errorf("`nonlocal n` is outer's n: %q vs %q", inner, outer)
	}
}

func TestAClassBodyIsNotVisibleFromItsMethods(t *testing.T) {
	s, src, find := scoped(t, "class C:\n    attr = 1\n    def m(self):\n        return attr\n")
	if _, ok := s.binding(find("attr", 2), src); ok {
		t.Error("a name bound in a class body is not a free name of the method: it resolves to the module")
	}
}

func TestALocalNameShadowsAnImport(t *testing.T) {
	s, src, find := scoped(t, "import os\n\ndef f(os):\n    return os.environ\n\ndef g():\n    return os.environ\n")
	if !s.shadowsImport(find("os", 3), src) {
		t.Error("a parameter named os hides the module")
	}
	if s.shadowsImport(find("os", 4), src) {
		t.Error("in g, os is the module")
	}
}

func TestNamesBoundAtRunTimeAreRecordedWithTheirLine(t *testing.T) {
	s, _, _ := scoped(t, "x = 1\nglobals()['p'] = 2\n")
	if s.dynamic != 2 {
		t.Errorf("dynamic %d", s.dynamic)
	}
	s, _, _ = scoped(t, "exec('p = 1')\n")
	if s.dynamic != 1 {
		t.Errorf("exec: dynamic %d", s.dynamic)
	}
	s, _, _ = scoped(t, "d = globals()\nvalue = d['x']\n")
	if s.dynamic != 0 {
		t.Errorf("reading globals() binds nothing: %d", s.dynamic)
	}
}

// lastSource is the source of the last calls() call, for naming a call by its text.
var lastSource string

func calls(t *testing.T, source string) (*scopes, []*sitter.Node) {
	t.Helper()
	lastSource = source
	src := []byte(source)
	tree, err := syntax.Parse(syntax.Python, src)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(tree.Close)
	var out []*sitter.Node
	syntax.Walk(tree.Root(), func(n *sitter.Node) bool {
		if n.Kind() == "call" {
			out = append(out, n)
		}
		return true
	})
	return readScopes(tree.Root(), src), out
}

func TestTheOrderOfTwoCallsIsProvenOnlyWhereTheSourceShowsIt(t *testing.T) {
	// Same scope, no branch: source order.
	s, c := calls(t, "a()\nb()\n")
	if got := s.order(s.position(c[0]), s.position(c[1])); got != orderBefore {
		t.Errorf("a() before b(): %v", got)
	}
	if got := s.order(s.position(c[1]), s.position(c[0])); got != orderAfter {
		t.Errorf("b() after a(): %v", got)
	}
	// A call in a branch proves nothing.
	s, c = calls(t, "if x:\n    a()\nb()\n")
	if got := s.order(s.position(c[0]), s.position(c[1])); got != orderUnknown {
		t.Errorf("a() in an if: %v", got)
	}
	// Module code before any call that can run a function of the file runs before the function.
	s, c = calls(t, "setup()\ndef f():\n    use()\n")
	if got := s.order(s.position(c[0]), s.position(c[1])); got != orderBefore {
		t.Errorf("module call before a function body: %v", got)
	}
	// ... but not after `main()`, which runs a function of the file.
	s, c = calls(t, "def f():\n    use()\ndef main():\n    f()\nmain()\nlate()\n")
	var late, use *sitter.Node
	for _, n := range c {
		switch strings.TrimSpace(lastSource[n.StartByte():n.EndByte()]) {
		case "late()":
			late = n
		case "use()":
			use = n
		}
	}
	if got := s.order(s.position(late), s.position(use)); got != orderUnknown {
		t.Errorf("a call after main(): %v", got)
	}
}

func TestBaseIdentifierIsTheHeadOfAChain(t *testing.T) {
	_, _, find := scoped(t, "a.b.c = 1\n")
	head := find("a", 1)
	attr := head.Parent().Parent() // a.b.c is attribute(attribute(a, b), c)
	if got := baseIdentifier(attr); got == nil || got.Id() != head.Id() {
		t.Errorf("base of a.b.c: %v", got)
	}
	if baseIdentifier(head) == nil {
		t.Error("an identifier is its own base")
	}
}
