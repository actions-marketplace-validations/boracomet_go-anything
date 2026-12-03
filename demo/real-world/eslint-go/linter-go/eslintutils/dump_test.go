package eslintutils

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/scope"
	"eslintgo/source"
)

// The dumps are written by demo/real-world/eslint-go/scripts/eslint-utils-dump.cjs (espree's
// tree and what eslint-utils computes on it); ESLINT_UTILS_DUMP_DIR overrides where they are
// read from.
const defaultDumpDir = "/Users/boradev/Desktop/golay/.ref/eslint-work/eslintutils"

type dumpLine struct {
	Src  string `json:"src"`
	Opts struct {
		EcmaVersion   int    `json:"ecmaVersion"`
		SourceType    string `json:"sourceType"`
		NodejsScope   bool   `json:"nodejsScope"`
		ImpliedStrict bool   `json:"impliedStrict"`
		JSX           bool   `json:"jsx"`
	} `json:"opts"`
	Globals []string        `json:"globals"`
	Skip    bool            `json:"skip"`
	Text    string          `json:"text"`
	AST     json.RawMessage `json:"ast"`
	Utils   struct {
		Vals   [][]json.RawMessage `json:"vals"`
		Paren  []int               `json:"paren"`
		Paren2 []int               `json:"paren2"`
		Side   [][2]int            `json:"side"`
		Props  [][]json.RawMessage `json:"props"`
		Fns    [][]json.RawMessage `json:"fns"`
		Refs   [][]json.RawMessage `json:"refs"`
	} `json:"utils"`
}

// encodeValue writes a value as the dump's enc() does.
func encodeValue(v any) any {
	switch x := v.(type) {
	case nil:
		return nil
	case bool:
		return x
	case float64:
		if x == 0 && math.Signbit(x) {
			return map[string]any{"$n": "-0"}
		}
		return map[string]any{"$n": jsval.NumberToString(x)}
	case string:
		if wellFormed(x) {
			return x
		}
		var units []any
		for _, u := range utf16(x) {
			units = append(units, float64(u))
		}
		return map[string]any{"$w": units}
	case *BigInt:
		return map[string]any{"$b": x.V.String()}
	case *Array:
		a := []any{}
		for _, el := range x.Elems {
			if el == Hole {
				a = append(a, map[string]any{"$": "h"})
			} else {
				a = append(a, encodeValue(el))
			}
		}
		return map[string]any{"$a": a}
	case *jsval.Object:
		entries := []any{}
		for _, k := range x.Keys() {
			entries = append(entries, []any{k, encodeValue(x.Value(k))})
		}
		return map[string]any{"$o": entries}
	case *RegExp:
		src, _ := x.getter("source")
		flags, _ := x.getter("flags")
		return map[string]any{"$r": []any{src, flags, 0.0}}
	case *builtinObj:
		return map[string]any{"$g": x.name}
	}
	if isUndefined(v) {
		return map[string]any{"$": "u"}
	}
	return map[string]any{"$x": fmt.Sprintf("%T", v)}
}

func canon(raw json.RawMessage) string {
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		panic(err)
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func canonValue(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

type counts struct {
	files, skipped                               int
	identical, declined, different, declinedNull int
	otherSame, otherDiff, otherDeclined          int
	refSame, refDiff, refDeclined                int
	diffs                                        []string
	reasons                                      map[string]int
}

func (c *counts) diff(format string, args ...any) {
	if len(c.diffs) < 40 {
		c.diffs = append(c.diffs, fmt.Sprintf(format, args...))
	}
}

func tm(read, call, construct bool, kv ...any) *TraceMap {
	t := &TraceMap{Props: map[string]*TraceMap{}, Order: []string{}}
	if read {
		t.Read = 1
	}
	if call {
		t.Call = 1
	}
	if construct {
		t.Construct = 1
	}
	for i := 0; i < len(kv); i += 2 {
		k := kv[i].(string)
		t.Props[k] = kv[i+1].(*TraceMap)
		t.Order = append(t.Order, k)
	}
	return t
}

func esm(t *TraceMap) *TraceMap { t.ESM = true; return t }

// The trace maps of scripts/eslint-utils-dump.cjs.
var (
	globalTrace = tm(false, false, false,
		"RegExp", tm(true, true, true, "prototype", tm(true, false, false, "exec", tm(false, true, false))),
		"Atomics", tm(false, true, true),
		"JSON", tm(false, true, true, "parse", tm(true, true, false), "stringify", tm(false, true, false)),
		"Math", tm(false, true, true, "max", tm(false, true, false), "PI", tm(true, false, false)),
		"Reflect", tm(false, true, true),
		"Intl", tm(false, true, true),
		"Object", tm(true, false, false, "keys", tm(false, true, false), "assign", tm(true, true, false),
			"prototype", tm(false, false, false, "hasOwnProperty", tm(false, false, false, "call", tm(false, true, false)))),
		"Promise", tm(false, false, true, "all", tm(false, true, false), "resolve", tm(false, true, false)),
		"require", tm(false, true, false),
		"process", tm(false, false, false, "env", tm(true, false, false, "NODE_ENV", tm(true, false, false)), "exit", tm(false, true, false)),
		"console", tm(false, false, false, "log", tm(false, true, false), "error", tm(true, false, false)),
		"Buffer", tm(false, false, true, "from", tm(false, true, false)),
		"Symbol", tm(false, true, false, "iterator", tm(true, false, false)),
		"Array", tm(false, true, true, "from", tm(false, true, false), "isArray", tm(false, true, false)),
	)
	cjsTrace = tm(false, false, false,
		"fs", tm(true, false, false, "readFileSync", tm(false, true, false), "promises", tm(false, false, false, "readFile", tm(false, true, false))),
		"path", tm(true, false, false, "join", tm(false, true, false), "resolve", tm(true, true, false)),
		"node:path", tm(false, false, false, "join", tm(false, true, false)),
		"assert", tm(false, true, false, "strictEqual", tm(false, true, false)),
		"util", tm(false, false, false, "inspect", tm(false, true, false)),
	)
	esmTrace = tm(false, false, false,
		"fs", tm(true, false, false, "readFileSync", tm(false, true, false), "default", tm(true, false, false, "readFileSync", tm(false, true, false))),
		"node:fs", esm(tm(false, false, false, "readFileSync", tm(true, true, false), "default", tm(true, false, false, "readFileSync", tm(false, true, false)))),
		"path", tm(false, false, false, "join", tm(false, true, false), "default", tm(false, false, false, "join", tm(false, true, false))),
		"a", esm(tm(true, false, false, "b", tm(true, false, false), "default", tm(true, false, false, "c", tm(false, true, false)))),
		"mod", tm(true, false, false, "x", tm(true, false, false, "y", tm(false, true, false)), "default", tm(false, false, true)),
	)
)

var refTypeNames = map[RefType]string{READ: "read", CALL: "call", CONSTRUCT: "construct", ESM: "esm"}

func checkLine(t *testing.T, c *counts, l *dumpLine) {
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
	var parent *ast.Node
	var walk func(n *ast.Node)
	walk = func(n *ast.Node) {
		if _, seen := nodeIdx[n]; !seen || (parent != nil && parent.Local == n) {
			nodeIdx[n] = len(nodes)
		}
		nodes = append(nodes, n)
		saved := parent
		parent = n
		n.EachChild(walk)
		parent = saved
	}
	walk(program)

	vals := map[int][]json.RawMessage{}
	for _, v := range l.Utils.Vals {
		var pos int
		json.Unmarshal(v[0], &pos)
		vals[pos] = v
	}
	for pos, n := range nodes {
		if _, ok := operations[n.Type]; !ok {
			continue
		}
		s := GetInnermostScope(sm.GlobalScope, n)
		exp, has := vals[pos]
		got, err := GetStaticValue(n, s)
		if err != nil {
			c.declined++
			if !has {
				c.declinedNull++
			}
			c.reasons[reasonKey(err)]++
			continue
		}
		if got == nil {
			if has {
				c.different++
				c.diff("%s @%d %s %q: JS %s, Go null", l.Src, pos, n.Type, snippet(l.Text, n), canon(exp[1]))
			} else {
				c.identical++
			}
			continue
		}
		if !has {
			c.different++
			c.diff("%s @%d %s %q: JS null, Go %s", l.Src, pos, n.Type, snippet(l.Text, n), canonValue(encodeValue(got.Value)))
			continue
		}
		want := canon(exp[1])
		if strings.Contains(want, `"$x"`) {
			c.different++
			c.diff("%s @%d %s %q: JS %s (not reproducible), Go %s", l.Src, pos, n.Type, snippet(l.Text, n), want, canonValue(encodeValue(got.Value)))
			continue
		}
		var optional bool
		json.Unmarshal(exp[2], &optional)
		gotEnc := canonValue(encodeValue(got.Value))
		if gotEnc != want || optional != got.Optional {
			c.different++
			c.diff("%s @%d %s %q: JS %s %v, Go %s %v", l.Src, pos, n.Type, snippet(l.Text, n), want, optional, gotEnc, got.Optional)
			continue
		}
		str, ok, err := GetStringIfConstant(n, s)
		if err != nil {
			c.declined++
			c.reasons["getStringIfConstant: "+reasonKey(err)]++
			continue
		}
		wantStr := canon(exp[3])
		gotStr := "null"
		if ok {
			gotStr = canonValue(encodeValue(str))
		}
		if wantStr != gotStr {
			c.different++
			c.diff("%s @%d getStringIfConstant: JS %s, Go %q %v", l.Src, pos, exp[3], str, ok)
			continue
		}
		c.identical++
	}

	// isParenthesized.
	paren := map[int]bool{}
	for _, p := range l.Utils.Paren {
		paren[p] = true
	}
	paren2 := map[int]bool{}
	for _, p := range l.Utils.Paren2 {
		paren2[p] = true
	}
	for pos, n := range nodes {
		if n.Parent == nil {
			continue
		}
		if IsParenthesizedTimes(1, n, sc) != paren[pos] || IsParenthesizedTimes(2, n, sc) != paren2[pos] {
			c.otherDiff++
			c.diff("%s @%d isParenthesized %s", l.Src, pos, n.Type)
		} else {
			c.otherSame++
		}
	}
	// hasSideEffect.
	side := map[int]int{}
	for _, p := range l.Utils.Side {
		side[p[0]] = p[1]
	}
	for pos, n := range nodes {
		bits := 0
		if HasSideEffect(n, nil, HasSideEffectOptions{}) {
			bits |= 1
		}
		if HasSideEffect(n, nil, HasSideEffectOptions{ConsiderGetters: true}) {
			bits |= 2
		}
		if HasSideEffect(n, nil, HasSideEffectOptions{ConsiderImplicitTypeConversion: true}) {
			bits |= 4
		}
		if bits != side[pos] {
			c.otherDiff++
			c.diff("%s @%d hasSideEffect %s: JS %d Go %d", l.Src, pos, n.Type, side[pos], bits)
		} else {
			c.otherSame++
		}
	}
	// getPropertyName.
	for _, p := range l.Utils.Props {
		var pos int
		json.Unmarshal(p[0], &pos)
		n := nodes[pos]
		name, ok, err := GetPropertyName(n, GetInnermostScope(sm.GlobalScope, n))
		if err != nil {
			c.otherDeclined++
			continue
		}
		var want *string
		json.Unmarshal(p[1], &want)
		if string(p[1]) == `{"$":"u"}` {
			want = nil
		}
		if (want == nil) != !ok || (ok && *want != name) {
			c.otherDiff++
			c.diff("%s @%d getPropertyName: JS %s, Go %q %v", l.Src, pos, p[1], name, ok)
		} else {
			c.otherSame++
		}
	}
	// getFunctionNameWithKind, getFunctionHeadLocation.
	for _, f := range l.Utils.Fns {
		var pos int
		var want string
		var loc [4]int
		json.Unmarshal(f[0], &pos)
		json.Unmarshal(f[1], &want)
		json.Unmarshal(f[2], &loc)
		n := nodes[pos]
		got, err := GetFunctionNameWithKind(n, sc)
		if err != nil {
			c.otherDeclined++
			continue
		}
		hl := GetFunctionHeadLocation(n, sc)
		gotLoc := [4]int{hl.Start.Line, hl.Start.Column, hl.End.Line, hl.End.Column}
		if got != want || gotLoc != loc {
			c.otherDiff++
			c.diff("%s @%d function: JS %q %v, Go %q %v", l.Src, pos, want, loc, got, gotLoc)
		} else {
			c.otherSame++
		}
	}
	// ReferenceTracker.
	var gotRefs []string
	rec := func(kind string, refs []TrackedReference, err error) bool {
		if err != nil {
			return false
		}
		for _, r := range refs {
			idx := -1
			if i, ok := nodeIdx[r.Node]; ok {
				idx = i
			}
			path, _ := json.Marshal(r.Path)
			if r.Path == nil {
				path = []byte("[]")
			}
			gotRefs = append(gotRefs, fmt.Sprintf(`[%q,%d,%s,%q]`, kind, idx, path, refTypeNames[r.Type]))
		}
		return true
	}
	strict := NewReferenceTracker(sm.GlobalScope, ReferenceTrackerOptions{})
	ok := rec("global", strict.IterateGlobalReferences(globalTrace), nil)
	cjs, err := strict.IterateCjsReferences(cjsTrace)
	ok = ok && rec("cjs", cjs, err)
	esmRefs, err := strict.IterateEsmReferences(esmTrace)
	ok = ok && rec("esm", esmRefs, err)
	legacy := NewReferenceTracker(sm.GlobalScope, ReferenceTrackerOptions{Mode: "legacy", GlobalObjectNames: []string{"window", "globalThis"}})
	esmRefs, err = legacy.IterateEsmReferences(esmTrace)
	ok = ok && rec("esmLegacy", esmRefs, err)
	ok = ok && rec("globalLegacy", legacy.IterateGlobalReferences(globalTrace), nil)
	if !ok {
		c.refDeclined++
		return
	}
	var wantRefs []string
	for _, r := range l.Utils.Refs {
		parts := make([]string, len(r))
		for i, x := range r {
			parts[i] = canon(x)
		}
		wantRefs = append(wantRefs, "["+strings.Join(parts, ",")+"]")
	}
	for i := range gotRefs {
		gotRefs[i] = canon(json.RawMessage(gotRefs[i]))
	}
	for i := range wantRefs {
		wantRefs[i] = canon(json.RawMessage(wantRefs[i]))
	}
	if strings.Join(gotRefs, "\n") != strings.Join(wantRefs, "\n") {
		c.refDiff++
		c.diff("%s ReferenceTracker:\n JS %v\n Go %v", l.Src, wantRefs, gotRefs)
	} else {
		c.refSame++
	}
}

func reasonKey(err error) string {
	r := err.Error()
	if i := strings.IndexAny(r, "0123456789\""); i > 0 && strings.Contains(r, "of ") {
		r = r[:i]
	}
	return r
}

func snippet(text string, n *ast.Node) string {
	u := ast.UTF16(text)
	e := n.Range[1]
	if e > len(u) {
		e = len(u)
	}
	if e-n.Range[0] > 60 {
		e = n.Range[0] + 60
	}
	return string(ast.WTF8(nil, u[n.Range[0]:e]))
}

func TestAgainstESLintUtils(t *testing.T) {
	dir := os.Getenv("ESLINT_UTILS_DUMP_DIR")
	if dir == "" {
		dir = defaultDumpDir
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if len(files) == 0 {
		t.Skip("no dumps in " + dir + " (run scripts/eslint-utils-dump.cjs dump)")
	}
	total := &counts{reasons: map[string]int{}}
	for _, f := range files {
		fh, err := os.Open(f)
		if err != nil {
			t.Fatal(err)
		}
		c := &counts{reasons: total.reasons}
		sc := bufio.NewScanner(fh)
		sc.Buffer(make([]byte, 64<<20), 64<<20)
		for sc.Scan() {
			var l dumpLine
			if err := json.Unmarshal(sc.Bytes(), &l); err != nil {
				t.Fatal(err)
			}
			c.files++
			if l.Skip {
				c.skipped++
				continue
			}
			func() {
				defer func() {
					if r := recover(); r != nil {
						c.different++
						c.diff("%s: panic %v", l.Src, r)
					}
				}()
				checkLine(t, c, &l)
			}()
		}
		fh.Close()
		t.Logf("%s: %d inputs (%d skipped: lone surrogates the JSON decoder cannot keep)", filepath.Base(f), c.files, c.skipped)
		t.Logf("  getStaticValue: %d identical, %d declined (%d of them where JS gives null), %d different",
			c.identical, c.declined, c.declinedNull, c.different)
		t.Logf("  isParenthesized/hasSideEffect/getPropertyName/getFunction*: %d identical, %d declined, %d different",
			c.otherSame, c.otherDeclined, c.otherDiff)
		t.Logf("  ReferenceTracker (per input): %d identical, %d declined, %d different", c.refSame, c.refDeclined, c.refDiff)
		for _, d := range c.diffs {
			t.Log("  DIFF " + d)
		}
		if c.different+c.otherDiff+c.refDiff > 0 {
			t.Errorf("%s: %d differences", filepath.Base(f), c.different+c.otherDiff+c.refDiff)
		}
	}
	var reasons []string
	for r, n := range total.reasons {
		reasons = append(reasons, fmt.Sprintf("%6d %s", n, r))
	}
	sort.Sort(sort.Reverse(sort.StringSlice(reasons)))
	if len(reasons) > 25 {
		reasons = reasons[:25]
	}
	t.Logf("decline reasons:\n%s", strings.Join(reasons, "\n"))
}
