package scope

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"

	"eslintgo/ast"
)

// The dumps are written by demo/real-world/eslint-go/scripts/scope-dump.cjs (espree's tree and
// eslint-scope's analysis of it); SCOPE_DUMP_DIR overrides where they are read from.
const defaultDumpDir = "/Users/boradev/Desktop/golay/.ref/eslint-work/scope"

type dumpLine struct {
	Src  string `json:"src"`
	Opts struct {
		EcmaVersion   int    `json:"ecmaVersion"`
		SourceType    string `json:"sourceType"`
		NodejsScope   bool   `json:"nodejsScope"`
		ImpliedStrict bool   `json:"impliedStrict"`
		JSX           bool   `json:"jsx"`
		IgnoreEval    bool   `json:"ignoreEval"`
	} `json:"opts"`
	Scope json.RawMessage `json:"scope"`
	AST   json.RawMessage `json:"ast"`
}

// dumpAnalysis writes the same shape as scope-dump.cjs's dump().
func dumpAnalysis(program *ast.Node, sm *ScopeManager) any {
	var nodes []*ast.Node
	nodeIdx := map[*ast.Node]int{}
	var walk func(n *ast.Node)
	var parent *ast.Node
	walk = func(n *ast.Node) {
		// A specifier's shared identifier takes the index of its visit as `local`, as in the dump.
		if _, seen := nodeIdx[n]; !seen || (parent != nil && parent.Type == "ImportSpecifier" && parent.Local == n) {
			nodeIdx[n] = len(nodes)
		}
		nodes = append(nodes, n)
		saved := parent
		parent = n
		n.EachChild(walk)
		parent = saved
	}
	walk(program)
	nid := func(n *ast.Node) any {
		if n == nil {
			return nil
		}
		if i, ok := nodeIdx[n]; ok {
			return i
		}
		return fmt.Sprintf("?%s@%d,%d", n.Type, n.Range[0], n.Range[1])
	}
	scopeIdx := map[*Scope]int{}
	for i, s := range sm.Scopes {
		scopeIdx[s] = i
	}
	sid := func(s *Scope) int {
		if s == nil {
			return -1
		}
		return scopeIdx[s]
	}
	indexOf := func(list []*Variable, v *Variable) int {
		for i, x := range list {
			if x == v {
				return i
			}
		}
		return -1
	}
	varID := func(v *Variable) string {
		s := v.Scope
		if i := indexOf(s.Variables, v); i >= 0 {
			return fmt.Sprintf("s%d.v%d", sid(s), i)
		}
		if s.Type == "global" {
			if j := indexOf(s.Implicit.Variables, v); j >= 0 {
				return fmt.Sprintf("i%d", j)
			}
		}
		return "x:" + v.Name
	}
	refID := func(r *Reference) string {
		for i, x := range r.From.References {
			if x == r {
				return fmt.Sprintf("s%d.r%d", sid(r.From), i)
			}
		}
		return fmt.Sprintf("s%d.r-1", sid(r.From))
	}
	refIDs := func(list []*Reference) []any {
		out := []any{}
		for _, r := range list {
			out = append(out, refID(r))
		}
		return out
	}
	def := func(d *Definition) any {
		var index, kind, rest any
		if d.Index >= 0 {
			index = d.Index
		}
		if d.Kind != "" {
			kind = d.Kind
		}
		if d.Type == Parameter {
			rest = d.Rest
		}
		return map[string]any{
			"type": d.Type, "name": nid(d.Name), "node": nid(d.Node), "parent": nid(d.Parent),
			"index": index, "kind": kind, "rest": rest,
		}
	}
	variable := func(v *Variable) any {
		ids, defs := []any{}, []any{}
		for _, n := range v.Identifiers {
			ids = append(ids, nid(n))
		}
		for _, d := range v.Defs {
			defs = append(defs, def(d))
		}
		return map[string]any{
			"name": v.Name, "ids": ids, "defs": defs, "refs": refIDs(v.References),
			"tainted": v.Tainted, "stack": v.Stack,
		}
	}
	variables := func(list []*Variable) []any {
		out := []any{}
		for _, v := range list {
			out = append(out, variable(v))
		}
		return out
	}
	reference := func(r *Reference) any {
		var resolved, w any
		if r.Resolved != nil {
			resolved = varID(r.Resolved)
		}
		if r.IsWrite() {
			w = []any{nid(r.WriteExpr), r.Partial, r.Init}
		}
		return map[string]any{"id": nid(r.Identifier), "flag": r.Flag, "tainted": r.Tainted, "resolved": resolved, "w": w}
	}
	scopes := []any{}
	for _, s := range sm.Scopes {
		children, refs, taints := []any{}, []any{}, []any{}
		for _, c := range s.ChildScopes {
			children = append(children, sid(c))
		}
		for _, r := range s.References {
			refs = append(refs, reference(r))
		}
		for _, t := range s.Taints {
			taints = append(taints, t)
		}
		o := map[string]any{
			"type": s.Type, "strict": s.IsStrict, "dynamic": s.DynamicFlag, "block": nid(s.Block),
			"upper": sid(s.Upper), "vscope": sid(s.VariableScope), "fes": s.FunctionExpressionScope,
			"children": children, "vars": variables(s.Variables), "taints": taints, "refs": refs,
			"through": refIDs(s.Through), "evalScope": s.DirectCallToEvalScope, "thisFound": s.ThisFound,
			"isStatic": s.IsStatic(), "argMat": s.IsArgumentsMaterialized(), "thisMat": s.IsThisMaterialized(),
		}
		if s.Type == "global" {
			o["implicit"] = map[string]any{"vars": variables(s.Implicit.Variables), "left": refIDs(s.Implicit.Left)}
		}
		scopes = append(scopes, o)
	}
	declared, acquire := []any{}, []any{}
	for _, n := range nodes {
		if vars := sm.GetDeclaredVariables(n); len(vars) > 0 {
			ids := []any{}
			for _, v := range vars {
				ids = append(ids, varID(v))
			}
			declared = append(declared, []any{nid(n), ids})
		}
		if len(sm.AcquireAll(n)) > 0 {
			acquire = append(acquire, []any{nid(n), sid(sm.Acquire(n, false)), sid(sm.Acquire(n, true))})
		}
	}
	out := map[string]any{
		"scopes": scopes, "global": sid(sm.GlobalScope),
		"flags":    []any{sm.IsGlobalReturn(), sm.IsModule(), sm.IsImpliedStrict(), sm.IsStrictModeSupported(), sm.IsES6()},
		"declared": declared, "acquire": acquire,
	}
	g := sm.GlobalScope
	seen := map[string]bool{}
	var unique []string
	for _, r := range g.Through {
		if !seen[r.Identifier.Name] {
			seen[r.Identifier.Name] = true
			unique = append(unique, r.Identifier.Name)
		}
	}
	names := []string{}
	for i, n := range unique {
		if i%2 == 0 {
			names = append(names, n)
		}
	}
	names = append(names, "zzNotThere")
	sm.AddGlobals(names)
	nameList := []any{}
	for _, n := range names {
		nameList = append(nameList, n)
	}
	out["addGlobals"] = map[string]any{
		"names": nameList, "vars": variables(g.Variables), "through": refIDs(g.Through),
		"implicit": map[string]any{"vars": variables(g.Implicit.Variables), "left": refIDs(g.Implicit.Left)},
	}
	return out
}

// firstDiff returns the path of the first difference between two decoded JSON values.
func firstDiff(path string, a, b any) string {
	switch x := a.(type) {
	case map[string]any:
		y, ok := b.(map[string]any)
		if !ok {
			return path
		}
		keys := []string{}
		for k := range x {
			keys = append(keys, k)
		}
		for k := range y {
			if _, ok := x[k]; !ok {
				keys = append(keys, k)
			}
		}
		sort.Strings(keys)
		for _, k := range keys {
			if d := firstDiff(path+"."+k, x[k], y[k]); d != "" {
				return d
			}
		}
		return ""
	case []any:
		y, ok := b.([]any)
		if !ok {
			return path
		}
		for i := 0; i < len(x) && i < len(y); i++ {
			if d := firstDiff(fmt.Sprintf("%s[%d]", path, i), x[i], y[i]); d != "" {
				return d
			}
		}
		if len(x) != len(y) {
			return fmt.Sprintf("%s (len %d vs %d)", path, len(x), len(y))
		}
		return ""
	}
	if !reflect.DeepEqual(a, b) {
		return fmt.Sprintf("%s (%v vs %v)", path, a, b)
	}
	return ""
}

func checkLine(raw []byte) (src string, diff string) {
	var l dumpLine
	if err := json.Unmarshal(raw, &l); err != nil {
		return "?", "bad line: " + err.Error()
	}
	defer func() {
		if p := recover(); p != nil {
			diff = fmt.Sprintf("panic: %v", p)
		}
	}()
	program, err := ast.DecodeESTree(l.AST)
	if err != nil {
		return l.Src, "decode: " + err.Error()
	}
	sm := Analyze(program, Options{
		EcmaVersion:   l.Opts.EcmaVersion,
		SourceType:    l.Opts.SourceType,
		Nodejs:        l.Opts.NodejsScope,
		ImpliedStrict: l.Opts.ImpliedStrict,
		JSX:           l.Opts.JSX,
		IgnoreEval:    l.Opts.IgnoreEval,
	})
	got, _ := json.Marshal(dumpAnalysis(program, sm))
	var gotV, wantV any
	_ = json.Unmarshal(got, &gotV)
	_ = json.Unmarshal(l.Scope, &wantV)
	if reflect.DeepEqual(gotV, wantV) {
		return l.Src, ""
	}
	return l.Src, firstDiff("", gotV, wantV)
}

func TestAgainstESLintScope(t *testing.T) {
	dir := os.Getenv("SCOPE_DUMP_DIR")
	if dir == "" {
		dir = defaultDumpDir
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) == 0 {
		t.Skip("no dumps in " + dir + " (run scripts/scope-dump.cjs)")
	}
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 1<<20), 1<<30)
		lines := make(chan []byte, 64)
		type result struct{ src, diff string }
		results := make(chan result, 64)
		var wg sync.WaitGroup
		for w := 0; w < runtime.NumCPU(); w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for raw := range lines {
					src, diff := checkLine(raw)
					results <- result{src, diff}
				}
			}()
		}
		go func() {
			for sc.Scan() {
				lines <- append([]byte(nil), sc.Bytes()...)
			}
			close(lines)
			wg.Wait()
			close(results)
		}()
		total, bad := 0, 0
		var fails []string
		for r := range results {
			total++
			if r.diff != "" {
				bad++
				fails = append(fails, r.src+": "+r.diff)
			}
		}
		fh.Close()
		sort.Strings(fails)
		name := filepath.Base(f)
		t.Logf("%s: %d/%d identical", name, total-bad, total)
		if bad > 0 {
			if len(fails) > 15 {
				fails = fails[:15]
			}
			t.Errorf("%s: %d differ:\n%s", name, bad, strings.Join(fails, "\n"))
		}
	}
}
