package parser

// Compares the parser with espree on the corpus scripts/espree-dump.cjs records (default
// /Users/boradev/Desktop/golay/.ref/eslint-work/parser/dump.jsonl, or $ESPREE_DUMP): the whole
// tree (every ast.Node field), tokens, comments, ForOfStatement's await, and errors with their
// message, index, line and column. Skipped when the dump is missing.

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"reflect"
	"sort"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"eslintgo/ast"
)

type dumpRecord struct {
	Name    string   `json:"name"`
	Text    string   `json:"text"`
	Units   []uint16 `json:"textUnits"`
	Options struct {
		EcmaVersion   any    `json:"ecmaVersion"`
		SourceType    string `json:"sourceType"`
		JSX           bool   `json:"jsx"`
		GlobalReturn  bool   `json:"globalReturn"`
		ImpliedStrict bool   `json:"impliedStrict"`
		AllowReserved *bool  `json:"allowReserved"`
	} `json:"options"`
	AST   json.RawMessage `json:"ast"`
	Error *struct {
		Message    string `json:"message"`
		Index      *int   `json:"index"`
		LineNumber *int   `json:"lineNumber"`
		Column     *int   `json:"column"`
	} `json:"error"`
}

func dumpPath() string {
	if p := os.Getenv("ESPREE_DUMP"); p != "" {
		return p
	}
	return "/Users/boradev/Desktop/golay/.ref/eslint-work/parser/dump.jsonl"
}

func recordOptions(r *dumpRecord) Options {
	o := Options{SourceType: r.Options.SourceType, JSX: r.Options.JSX, GlobalReturn: r.Options.GlobalReturn, ImpliedStrict: r.Options.ImpliedStrict}
	switch v := r.Options.EcmaVersion.(type) {
	case string:
		if v == "latest" {
			o.EcmaVersion = LatestEcmaVersion
		} else {
			o.EcmaVersion = -1
		}
	case float64:
		o.EcmaVersion = int(v)
		if float64(o.EcmaVersion) != v {
			o.EcmaVersion = -1
		}
	}
	if r.Options.AllowReserved != nil {
		o.AllowReserved = *r.Options.AllowReserved
	}
	return o
}

// fffd replaces lone surrogates (WTF-8) with U+FFFD, as encoding/json reads them.
func fffd(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 && i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 {
			b.WriteRune(0xFFFD)
			i += 3
			continue
		}
		b.WriteString(s[i : i+n])
		i += n
	}
	return b.String()
}

var nodeType = reflect.TypeOf(ast.Node{})

// diffNodes returns the path of the first difference between want and got ("" when equal).
func diffNodes(want, got *ast.Node, path string) string {
	if want == nil || got == nil {
		if want == nil && got == nil {
			return ""
		}
		return fmt.Sprintf("%s: nil mismatch (want %v, got %v)", path, typeOf(want), typeOf(got))
	}
	wv, gv := reflect.ValueOf(want).Elem(), reflect.ValueOf(got).Elem()
	for i := 0; i < nodeType.NumField(); i++ {
		f := nodeType.Field(i)
		switch f.Name {
		case "Parent", "Tokens", "Comments":
			continue
		}
		p := path + "." + want.Type + "." + f.Name
		a, b := wv.Field(i), gv.Field(i)
		switch v := a.Interface().(type) {
		case *ast.Node:
			if d := diffNodes(v, b.Interface().(*ast.Node), p); d != "" {
				return d
			}
		case []*ast.Node:
			g := b.Interface().([]*ast.Node)
			if len(v) != len(g) {
				return fmt.Sprintf("%s: length %d vs %d", p, len(v), len(g))
			}
			for j := range v {
				if d := diffNodes(v[j], g[j], fmt.Sprintf("%s[%d]", p, j)); d != "" {
					return d
				}
			}
		case float64:
			g := b.Interface().(float64)
			if !(v == g || math.IsNaN(v) && math.IsNaN(g)) || math.Signbit(v) != math.Signbit(g) {
				return fmt.Sprintf("%s: %v vs %v", p, v, g)
			}
		case *ast.Regex:
			g := b.Interface().(*ast.Regex)
			if (v == nil) != (g == nil) || v != nil && (v.Pattern != fffd(g.Pattern) || v.Flags != g.Flags) {
				return fmt.Sprintf("%s: %v vs %v", p, v, g)
			}
		case string:
			if g := fffd(b.Interface().(string)); v != g {
				return fmt.Sprintf("%s: %q vs %q", p, v, g)
			}
		default:
			if !reflect.DeepEqual(a.Interface(), b.Interface()) {
				return fmt.Sprintf("%s: %v vs %v", p, a.Interface(), b.Interface())
			}
		}
	}
	return ""
}

func typeOf(n *ast.Node) string {
	if n == nil {
		return "nil"
	}
	return n.Type
}

func diffTokens(kind string, want, got []*ast.Token) string {
	if len(want) != len(got) {
		n := len(want)
		if len(got) < n {
			n = len(got)
		}
		for i := 0; i < n; i++ {
			if d := diffToken(want[i], got[i]); d != "" {
				return fmt.Sprintf("%s[%d] (count %d vs %d): %s", kind, i, len(want), len(got), d)
			}
		}
		return fmt.Sprintf("%s: count %d vs %d", kind, len(want), len(got))
	}
	for i := range want {
		if d := diffToken(want[i], got[i]); d != "" {
			return fmt.Sprintf("%s[%d]: %s", kind, i, d)
		}
	}
	return ""
}

func diffToken(w, g *ast.Token) string {
	gg := *g
	gg.Value = fffd(gg.Value)
	if gg.Regex != nil {
		r := *gg.Regex
		r.Pattern = fffd(r.Pattern)
		gg.Regex = &r
	}
	if !reflect.DeepEqual(*w, gg) {
		return fmt.Sprintf("%s %q %v vs %s %q %v", w.Type, w.Value, w.Range, g.Type, g.Value, g.Range)
	}
	return ""
}

// forAwaits collects "start-end:await" for every ForOfStatement in espree's JSON.
func forAwaits(v any, out *[]string) {
	switch x := v.(type) {
	case map[string]any:
		if x["type"] == "ForOfStatement" {
			r, _ := x["range"].([]any)
			*out = append(*out, fmt.Sprintf("%v-%v:%v", r[0], r[1], x["await"]))
		}
		for k, c := range x {
			if k != "tokens" && k != "comments" && k != "loc" {
				forAwaits(c, out)
			}
		}
	case []any:
		for _, c := range x {
			forAwaits(c, out)
		}
	}
}

func category(d string) string {
	// The category is the path's last two segments plus the kind of difference.
	head, _, _ := strings.Cut(d, ": ")
	parts := strings.Split(head, ".")
	if len(parts) > 2 {
		parts = parts[len(parts)-2:]
	}
	c := strings.Join(parts, ".")
	if i := strings.IndexByte(c, '['); i >= 0 {
		c = c[:i]
	}
	return c
}

func TestCompareWithEspree(t *testing.T) { compareDump(t, dumpPath()) }

// TestCompareVariants runs the corpus `espree-dump.cjs ... variants` writes: the rule-test texts
// under other ecmaVersions and options ($ESPREE_VARIANTS or variants.jsonl beside the dump).
func TestCompareVariants(t *testing.T) {
	p := os.Getenv("ESPREE_VARIANTS")
	if p == "" {
		p = strings.TrimSuffix(dumpPath(), "dump.jsonl") + "variants.jsonl"
	}
	compareDump(t, p)
}

func compareDump(t *testing.T, path string) {
	if testing.Short() {
		t.Skip("short")
	}
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("no dump: %v", err)
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 64<<20), 512<<20)

	total, same := 0, 0
	cats := map[string]int{}
	examples := map[string]string{}
	only := os.Getenv("ESPREE_ONLY")
	var elapsed time.Duration
	for sc.Scan() {
		var rec dumpRecord
		if err := json.Unmarshal(sc.Bytes(), &rec); err != nil {
			t.Fatal(err)
		}
		if only != "" && !strings.Contains(rec.Name, only) {
			continue
		}
		total++
		if rec.Units != nil {
			rec.Text = string(ast.WTF8(nil, rec.Units))
		}
		opts := recordOptions(&rec)
		start := time.Now()
		prog, p, perr := parse(rec.Text, opts)
		elapsed += time.Since(start)

		d := ""
		switch {
		case rec.Error != nil && perr == nil:
			d = "error: espree fails (" + rec.Error.Message + "), we parse"
		case rec.Error == nil && perr != nil:
			d = "error: we fail (" + perr.Error() + "), espree parses"
		case rec.Error != nil:
			pe, ok := perr.(*ParseError)
			if fffd(perr.Error()) != rec.Error.Message {
				d = fmt.Sprintf("error: message %q vs %q", rec.Error.Message, perr.Error())
			} else if ok && rec.Error.Index != nil && (pe.Index != *rec.Error.Index || pe.LineNumber != *rec.Error.LineNumber || pe.Column != *rec.Error.Column) {
				d = fmt.Sprintf("error: position %d %d:%d vs %d %d:%d", *rec.Error.Index, *rec.Error.LineNumber, *rec.Error.Column, pe.Index, pe.LineNumber, pe.Column)
			}
		default:
			want, err := ast.DecodeESTree(rec.AST)
			if err != nil {
				t.Fatal(err)
			}
			d = diffNodes(want, prog, "Program")
			if d == "" {
				d = diffTokens("tokens", want.Tokens, prog.Tokens)
			}
			if d == "" {
				d = diffTokens("comments", want.Comments, prog.Comments)
			}
			if d == "" {
				var raw any
				_ = json.Unmarshal(rec.AST, &raw)
				var w []string
				forAwaits(raw, &w)
				var g []string
				ast.SetParents(prog)
				var walk func(n *ast.Node)
				walk = func(n *ast.Node) {
					if n.Type == "ForOfStatement" {
						aw, ok := p.state.forAwait[n]
						var v any = aw
						if !ok {
							v = nil
						}
						g = append(g, fmt.Sprintf("%d-%d:%v", n.Range[0], n.Range[1], v))
					}
					n.EachChild(walk)
				}
				walk(prog)
				sort.Strings(w)
				sort.Strings(g)
				if strings.Join(w, ",") != strings.Join(g, ",") {
					d = fmt.Sprintf("ForOfStatement.await: %v vs %v", w, g)
				}
			}
		}
		if d == "" {
			same++
			continue
		}
		c := category(d)
		if strings.HasPrefix(d, "error:") {
			c = d
			if len(c) > 90 {
				c = c[:90]
			}
		}
		cats[c]++
		if _, ok := examples[c]; !ok {
			examples[c] = rec.Name + ": " + d + "\n    text: " + clip(rec.Text)
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	t.Logf("%d inputs, %d match espree, %d differ (parse time %v)", total, same, total-same, elapsed)
	keys := make([]string, 0, len(cats))
	for k := range cats {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return cats[keys[i]] > cats[keys[j]] })
	for i, k := range keys {
		if i >= 60 {
			break
		}
		t.Logf("%5d  %s\n    e.g. %s", cats[k], k, examples[k])
	}
	if same != total {
		t.Errorf("%d of %d inputs differ from espree", total-same, total)
	}
}

func clip(s string) string {
	if len(s) > 300 {
		s = s[:300] + "..."
	}
	return fmt.Sprintf("%q", s)
}

// TestCompareExtra runs the hand-written edge cases (`espree-dump.cjs ... extra`).
func TestCompareExtra(t *testing.T) {
	compareDump(t, strings.TrimSuffix(dumpPath(), "dump.jsonl")+"extra.jsonl")
}

// BenchmarkLargestFiles parses the largest real files of the corpus.
func BenchmarkLargestFiles(b *testing.B) {
	for _, name := range []string{"eslint/lib/rules/utils/ast-utils.js", "eslint/lib/linter/code-path-analysis/code-path-state.js", "real/Fuse/dist/fuse.js", "eslint/lib/rules/indent.js"} {
		data, err := os.ReadFile("/Users/boradev/Desktop/golay/.ref/eslint-work/" + name)
		if err != nil {
			b.Skip(err)
		}
		src := string(data)
		st := "commonjs"
		if strings.HasPrefix(name, "real/Fuse") {
			st = "module"
		}
		b.Run(name, func(b *testing.B) {
			b.SetBytes(int64(len(src)))
			for i := 0; i < b.N; i++ {
				if _, err := Parse(src, Options{EcmaVersion: LatestEcmaVersion, SourceType: st}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}
