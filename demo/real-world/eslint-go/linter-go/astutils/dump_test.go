package astutils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
	"unicode/utf16"

	"eslintgo/ast"
	"eslintgo/rule"
	"eslintgo/scope"
	"eslintgo/source"
)

// The dumps are written by demo/real-world/eslint-go/scripts/astutils-dump.cjs (espree's tree
// and what ast-utils.js computes on it); ASTUTILS_DUMP_DIR overrides where they are read from.
const defaultDumpDir = "/Users/boradev/Desktop/golay/.ref/eslint-work/astutils"

type dumpLine struct {
	Src  string `json:"src"`
	Opts struct {
		EcmaVersion   int    `json:"ecmaVersion"`
		SourceType    string `json:"sourceType"`
		NodejsScope   bool   `json:"nodejsScope"`
		ImpliedStrict bool   `json:"impliedStrict"`
		JSX           bool   `json:"jsx"`
	} `json:"opts"`
	Globals []string            `json:"globals"`
	Skip    bool                `json:"skip"`
	Text    string              `json:"text"`
	AU      [][]json.RawMessage `json:"au"`
	AST     json.RawMessage     `json:"ast"`
}

type stats struct {
	same, diff, declined map[string]int
	diffs                []string
	reasons              map[string]int
}

var thrown = map[string]any{"$throw": 1}

type declined struct {
	Reason string `json:"reason"`
}

// run calls fn, turning a panic into the dump's {"$throw": 1}, or a declined for a Bail.
func run(fn func() any) (v any) {
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(*rule.Unsupported); ok {
				v = declined{u.Reason}
				return
			}
			v = thrown
		}
	}()
	return fn()
}

func canonJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	var x any
	json.Unmarshal(b, &x)
	b, _ = json.Marshal(x)
	return string(b)
}

func tokJSON(t *ast.Token) any {
	if t == nil {
		return nil
	}
	return []any{t.Type, t.Value, t.Range[0]}
}

func locJSON(l ast.SourceLocation) any {
	return []int{l.Start.Line, l.Start.Column, l.End.Line, l.End.Column}
}

func optStr(s string, ok bool) any {
	if !ok {
		return nil
	}
	return s
}

var (
	reLowerStart = regexp.MustCompile(`^[a-z]`)
	reMethods    = regexp.MustCompile(`^(?:call|apply|bind|log|push)$`)
	reWords      = regexp.MustCompile(`[0-9A-Za-z_$]+`)
)

func charUnitsJSON(units []CodeUnit) any {
	out := []any{}
	for _, u := range units {
		// Lone surrogates come out of the JSON dump as U+FFFD.
		out = append(out, []any{u.Start, string(utf16.Decode(u.SourceUnits)), u.End()})
	}
	return out
}

func checkLine(t *testing.T, st *stats, l *dumpLine) {
	program, err := ast.DecodeESTree(l.AST)
	if err != nil {
		t.Fatalf("%s: %v", l.Src, err)
	}
	sm := scope.Analyze(program, scope.Options{
		EcmaVersion: l.Opts.EcmaVersion, SourceType: l.Opts.SourceType, Nodejs: l.Opts.NodejsScope,
		ImpliedStrict: l.Opts.ImpliedStrict, JSX: l.Opts.JSX, IgnoreEval: true, Fallback: "iteration",
	})
	sm.AddGlobals(l.Globals)
	sc := source.New(l.Text, program, false, sm)

	var nodes []*ast.Node
	nodeIdx := map[*ast.Node]int{}
	var walk func(n *ast.Node)
	walk = func(n *ast.Node) {
		if _, seen := nodeIdx[n]; !seen {
			nodeIdx[n] = len(nodes)
		}
		nodes = append(nodes, n)
		n.EachChild(walk)
	}
	walk(program)
	ni := func(n *ast.Node) any {
		if n == nil {
			return nil
		}
		if i, ok := nodeIdx[n]; ok {
			return i
		}
		return -1
	}
	all := sc.TokensAndComments

	compute := func(fn string, pos int) any {
		var n *ast.Node
		if pos < len(nodes) {
			n = nodes[pos]
		}
		switch fn {
		case "isNullOrUndefined":
			return IsNullOrUndefined(n)
		case "isCallee":
			return IsCallee(n)
		case "isParenthesised":
			return IsParenthesised(sc, n)
		case "isPropertyDescriptor":
			return IsPropertyDescriptor(n, sc)
		case "isTopLevelExpressionStatement":
			return IsTopLevelExpressionStatement(n)
		case "needsPrecedingSemicolon":
			return NeedsPrecedingSemicolon(sc, n)
		case "getParenthesisedText":
			return GetParenthesisedText(sc, n)
		case "isImportAttributeKey":
			return IsImportAttributeKey(n)
		case "getUpperFunction":
			return ni(GetUpperFunction(n))
		case "isInLoop":
			return IsInLoop(n)
		case "isArrayFromMethod":
			return IsArrayFromMethod(n)
		case "isArrayFromAsyncMethod":
			return IsArrayFromAsyncMethod(n)
		case "getStaticPropertyName":
			return optStr(GetStaticPropertyName(n))
		case "getStaticStringValue":
			return optStr(GetStaticStringValue(n))
		case "isSpecificMemberAccess":
			return []bool{
				IsSpecificMemberAccess(n, nil, nil),
				IsSpecificMemberAccess(n, "Math", nil),
				IsSpecificMemberAccess(n, nil, "length"),
				IsSpecificMemberAccess(n, reLowerStart, reMethods),
			}
		case "preds":
			return []bool{
				IsNullLiteral(n), IsStringLiteral(n), IsNumericLiteral(n), IsDecimalInteger(n),
				IsStaticTemplateLiteral(n), IsBreakableStatement(n), IsEmptyBlock(n), IsEmptyFunction(n),
				IsLogicalExpression(n), IsCoalesceExpression(n), IsDirective(n), IsStartOfExpressionStatement(n),
				IsFunction(n), IsLoop(n), CouldBeError(n),
			}
		case "getPrecedence":
			return GetPrecedence(n)
		case "getTrailingStatement":
			return ni(GetTrailingStatement(n))
		case "getDirectivePrologue":
			out := []any{}
			for _, d := range GetDirectivePrologue(n) {
				out = append(out, ni(d))
			}
			return out
		case "isConstant":
			s := sc.GetScope(n)
			return []any{run(func() any { return IsConstant(s, n, true) }), run(func() any { return IsConstant(s, n, false) })}
		case "isReferenceToGlobalVariable":
			return IsReferenceToGlobalVariable(sc.GetScope(n), n)
		case "getVariableByName":
			v := GetVariableByName(sc.GetScope(n), n.Name)
			if v == nil {
				return nil
			}
			return []any{v.Scope.Type, ni(v.Scope.Block), len(v.Defs)}
		case "getModuleExportName":
			return GetModuleExportName(n)
		case "hasOctalOrNonOctalDecimalEscapeSequence":
			return HasOctalOrNonOctalDecimalEscapeSequence(n.Raw)
		case "isSurroundedBy":
			return []bool{IsSurroundedBy(n.Raw, `"`), IsSurroundedBy(n.Raw, "'")}
		case "parseStringLiteral":
			return charUnitsJSON(ParseStringLiteral(sc.GetText(n)))
		case "isES5Constructor":
			return IsES5Constructor(n)
		case "isDefaultThisBinding":
			return []any{run(func() any { return IsDefaultThisBinding(n, sc, true) }), run(func() any { return IsDefaultThisBinding(n, sc, false) })}
		case "isDefaultThisBindingImplicit":
			return []any{IsDefaultThisBinding(n, sc, true)}
		case "getFunctionNameWithKind":
			return GetFunctionNameWithKind(n)
		case "getFunctionHeadLoc":
			return locJSON(GetFunctionHeadLoc(n, sc))
		case "getOpeningParenOfParams":
			return tokJSON(GetOpeningParenOfParams(n, sc))
		case "getSwitchCaseColonToken":
			return tokJSON(GetSwitchCaseColonToken(n, sc))
		case "areBracesNecessary":
			return AreBracesNecessary(n, sc)
		case "pair":
			return []any{
				run(func() any { return IsSameReference(n.Left, n.Right, false) }),
				run(func() any { return IsSameReference(n.Left, n.Right, true) }),
				EqualTokens(n.Left, n.Right, sc),
				IsMixedLogicalAndCoalesceExpressions(n.Left, n.Right),
			}
		case "isSameReferenceMembers":
			return []bool{IsSameReference(n.Left.Object, n.Right.Object, false), IsSameReference(n.Left.Property, n.Right.Property, false)}
		case "canTokensBeAdjacentStringRight":
			return CanTokensBeAdjacent(sc.GetTokenBefore(n), literalToString(n))
		case "canTokensBeAdjacentStringLeft":
			return CanTokensBeAdjacent(literalToString(n), sc.GetTokenAfter(n))
		}

		// Tokens and comments.
		var tk *ast.Token
		if pos < len(all) {
			tk = all[pos]
		}
		switch fn {
		case "tokenPreds":
			preds := []bool{
				IsArrowToken(tk), IsClosingBraceToken(tk), IsClosingBracketToken(tk), IsClosingParenToken(tk),
				IsColonToken(tk), IsCommaToken(tk), IsCommentToken(tk), IsDotToken(tk), IsQuestionDotToken(tk),
				IsKeywordToken(tk), IsNotClosingBraceToken(tk), IsNotOpeningParenToken(tk), IsOpeningBraceToken(tk),
				IsOpeningBracketToken(tk), IsOpeningParenToken(tk), IsSemicolonToken(tk), IsEqToken(tk),
				IsDecimalIntegerNumericToken(tk), CanContinueExpressionInClassBody(tk),
			}
			var b strings.Builder
			for _, p := range preds {
				if p {
					b.WriteByte('1')
				} else {
					b.WriteByte('0')
				}
			}
			return b.String()
		case "isTokenOnSameLine":
			return IsTokenOnSameLine(tk, all[pos+1])
		case "canTokensBeAdjacent":
			return CanTokensBeAdjacent(tk, all[pos+1])
		case "getNextLocation":
			pj := func(p ast.Position, ok bool) any {
				if !ok {
					return nil
				}
				return []int{p.Line, p.Column}
			}
			return []any{pj(GetNextLocation(sc, tk.Loc.Start)), pj(GetNextLocation(sc, tk.Loc.End))}
		case "comment":
			return []bool{IsDirectiveComment(tk), CommentsIgnorePattern.MatchString(tk.Value)}
		case "getNameLocationInGlobalDirectiveComment":
			var names []string
			seen := map[string]bool{}
			for _, w := range reWords.FindAllString(tk.Value, -1) {
				if !seen[w] {
					seen[w] = true
					names = append(names, w)
				}
			}
			names = append(names, "notThere")
			out := []any{}
			for _, name := range names {
				out = append(out, []any{name, locJSON(GetNameLocationInGlobalDirectiveComment(sc, tk, name))})
			}
			return out
		case "parseTemplateToken":
			return charUnitsJSON(ParseTemplateToken(tk.Value))
		case "getModifyingReferences":
			v := sm.Scopes[pos/100000].Variables[pos%100000]
			out := []any{}
			for _, r := range GetModifyingReferences(v.References) {
				out = append(out, ni(r.Identifier))
			}
			return out
		}
		t.Fatalf("unknown function %s", fn)
		return nil
	}

	for _, rec := range l.AU {
		var fn string
		var pos int
		json.Unmarshal(rec[0], &fn)
		json.Unmarshal(rec[1], &pos)
		want := canonJSON(rec[2])
		got := run(func() any { return compute(fn, pos) })
		if d, ok := got.(declined); ok {
			if want == `{"$throw":1}` {
				st.same[fn]++
				continue
			}
			st.declined[fn]++
			st.reasons[fn+": "+d.Reason]++
			continue
		}
		gotS := canonJSON(got)
		if strings.Contains(gotS, `"reason"`) { // a declined inside a list
			st.declined[fn]++
			continue
		}
		if gotS != want {
			st.diff[fn]++
			if len(st.diffs) < 60 {
				where := ""
				if pos < len(nodes) && !strings.HasPrefix(fn, "tok") && fn != "canTokensBeAdjacent" && fn != "isTokenOnSameLine" && fn != "getNextLocation" && fn != "comment" && fn != "parseTemplateToken" && fn != "getNameLocationInGlobalDirectiveComment" && fn != "getModifyingReferences" {
					n := nodes[pos]
					where = fmt.Sprintf("%s %q", n.Type, sc.Slice(n.Range[0], min(n.Range[1], n.Range[0]+60)))
				}
				st.diffs = append(st.diffs, fmt.Sprintf("%s %s@%d %s: JS %s, Go %s", l.Src, fn, pos, where, want, gotS))
			}
			continue
		}
		st.same[fn]++
	}
}

func TestAgainstASTUtils(t *testing.T) {
	dir := os.Getenv("ASTUTILS_DUMP_DIR")
	if dir == "" {
		dir = defaultDumpDir
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) == 0 {
		t.Skipf("no dumps in %s (run scripts/astutils-dump.cjs)", dir)
	}
	st := &stats{same: map[string]int{}, diff: map[string]int{}, declined: map[string]int{}, reasons: map[string]int{}}
	inputs, skipped := 0, 0
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<30)
		for sc.Scan() {
			var l dumpLine
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				t.Fatal(err)
			}
			if l.Skip {
				skipped++
				continue
			}
			inputs++
			checkLine(t, st, &l)
		}
		fh.Close()
	}
	var fns []string
	seen := map[string]bool{}
	for _, m := range []map[string]int{st.same, st.diff, st.declined} {
		for k := range m {
			if !seen[k] {
				seen[k] = true
				fns = append(fns, k)
			}
		}
	}
	sort.Strings(fns)
	total := [3]int{}
	for _, fn := range fns {
		t.Logf("%-42s same %7d  different %4d  declined %4d", fn, st.same[fn], st.diff[fn], st.declined[fn])
		total[0] += st.same[fn]
		total[1] += st.diff[fn]
		total[2] += st.declined[fn]
	}
	t.Logf("%d inputs (%d skipped): %d results identical, %d different, %d declined", inputs, skipped, total[0], total[1], total[2])
	var reasons []string
	for r, n := range st.reasons {
		reasons = append(reasons, fmt.Sprintf("%5d %s", n, r))
	}
	sort.Strings(reasons)
	for _, r := range reasons {
		t.Logf("declined: %s", r)
	}
	for _, d := range st.diffs {
		t.Log(d)
	}
	if total[1] > 0 {
		t.Errorf("%d results differ from ast-utils.js", total[1])
	}
}
