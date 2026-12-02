package syntax

import "testing"

func TestEveryGrammarParses(t *testing.T) {
	cases := []struct {
		g    Grammar
		src  string
		root string
	}{
		{Python, "def f(x, *, y=1):\n    return x\n", "module"},
		{JavaScript, "export function f(x) { return x }\n", "program"},
		{TypeScript, "export function f(x: string): number { return x.length }\n", "program"},
		{TSX, "export const A = () => <div>hi</div>\n", "program"},
	}
	for _, c := range cases {
		tree, err := Parse(c.g, []byte(c.src))
		if err != nil {
			t.Fatalf("%s: %v", c.g, err)
		}
		if got := tree.Root().Kind(); got != c.root {
			t.Errorf("%s: root is %q, want %q", c.g, got, c.root)
		}
		if tree.HasError() {
			t.Errorf("%s: unexpected syntax error", c.g)
		}
		tree.Close()
	}
}

func TestSyntaxErrorIsReported(t *testing.T) {
	tree, err := Parse(Python, []byte("def f(:\n"))
	if err != nil {
		t.Fatal(err)
	}
	defer tree.Close()
	if !tree.HasError() {
		t.Error("a broken file parsed clean")
	}
}
