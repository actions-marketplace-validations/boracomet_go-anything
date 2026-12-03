package source

import (
	"testing"

	"eslintgo/ast"
	"eslintgo/parser"
	"eslintgo/scope"
)

func parse(t *testing.T, text string) *SourceCode {
	t.Helper()
	prog, err := parser.Parse(text, parser.Options{EcmaVersion: 2026, SourceType: "module"})
	if err != nil {
		t.Fatal(err)
	}
	sm := scope.Analyze(prog, scope.Options{EcmaVersion: 2026, SourceType: "module", IgnoreEval: true})
	return New(text, prog, false, sm)
}

func TestTokenStoreAndLines(t *testing.T) {
	sc := parse(t, "/*a*/ x = 1; // c\ny  \"é😀\"")
	if len(sc.Lines) != 3 || sc.Lines[1] != "y" {
		t.Fatalf("lines %q", sc.Lines)
	}
	stmt := sc.AST.BodyList[0]
	if tok := sc.GetFirstToken(stmt); tok.Value != "x" {
		t.Errorf("first token %q", tok.Value)
	}
	if tok := sc.GetTokenBefore(stmt, IncludeComments); tok == nil || tok.Type != "Block" {
		t.Errorf("token before with comments %v", tok)
	}
	if tok := sc.GetTokenBefore(stmt); tok != nil {
		t.Errorf("token before %v", tok)
	}
	if toks := sc.GetFirstTokens(stmt, N(2)); len(toks) != 2 || toks[1].Value != "=" {
		t.Errorf("first tokens %v", toks)
	}
	if tok := sc.GetLastToken(stmt, Skip(1)); tok.Value != "1" {
		t.Errorf("last token skip 1: %q", tok.Value)
	}
	if c := sc.GetCommentsAfter(stmt); len(c) != 1 || c[0].Value != " c" {
		t.Errorf("comments after %v", c)
	}
	last := sc.AST.BodyList[len(sc.AST.BodyList)-1]
	if got := sc.GetText(last); got != "\"é😀\"" {
		t.Errorf("text %q", got)
	}
	if loc := sc.GetLocFromIndex(last.Range[0]); loc != (ast.Position{Line: 3, Column: 1}) {
		t.Errorf("loc %v", loc)
	}
	if i := sc.GetIndexFromLoc(ast.Position{Line: 3, Column: 1}); i != last.Range[0] {
		t.Errorf("index %d", i)
	}
}

func TestDirectives(t *testing.T) {
	d, ok := ParseDirective(" eslint-disable-next-line a, 'b' -- why ")
	if !ok || d.Label != "eslint-disable-next-line" || d.Value != "a, 'b'" || d.Justification != "why" {
		t.Errorf("%+v", d)
	}
	if got := ParseListConfig(d.Value); len(got) != 2 || got[1] != "b" {
		t.Errorf("%q", got)
	}
	e := ParseStringConfig("a : true,  b c:off")
	if len(e) != 3 || e[0].Value != "true" || !e[1].IsNull || e[2].Value != "off" {
		t.Errorf("%+v", e)
	}
}
