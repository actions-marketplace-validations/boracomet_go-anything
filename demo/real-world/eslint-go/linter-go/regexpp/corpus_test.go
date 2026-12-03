package regexpp

// Compares the port with regexpp itself on the corpus written by
// scripts/regexpp-corpus.cjs (validator results and callback traces, parser ASTs, for
// patterns, literals and flags). The JSON written here mirrors the script's ser() / tracer().

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"strconv"
	"testing"
)

const corpusPath = "/Users/boradev/Desktop/golay/.ref/eslint-work/regexpp/corpus.jsonl"

// --- a JSON writer that matches JSON.stringify ---------------------------------------------

type jw struct{ b bytes.Buffer }

func (w *jw) raw(s string) { w.b.WriteString(s) }

func (w *jw) str(s string) {
	units := toUTF16(s)
	w.b.WriteByte('"')
	for i := 0; i < len(units); i++ {
		c := units[i]
		switch {
		case c == '"':
			w.raw(`\"`)
		case c == '\\':
			w.raw(`\\`)
		case c == '\b':
			w.raw(`\b`)
		case c == '\f':
			w.raw(`\f`)
		case c == '\n':
			w.raw(`\n`)
		case c == '\r':
			w.raw(`\r`)
		case c == '\t':
			w.raw(`\t`)
		case c < 0x20:
			fmt.Fprintf(&w.b, `\u%04x`, c)
		case c >= 0xd800 && c <= 0xdbff && i+1 < len(units) && units[i+1] >= 0xdc00 && units[i+1] <= 0xdfff:
			w.raw(wtf8(units[i : i+2]))
			i++
		case c >= 0xd800 && c <= 0xdfff:
			fmt.Fprintf(&w.b, `\u%04x`, c)
		default:
			w.raw(wtf8(units[i : i+1]))
		}
	}
	w.b.WriteByte('"')
}

// num writes a number as the script's num() + JSON.stringify do (non-finite as a string).
func (w *jw) num(f float64) {
	switch {
	case math.IsInf(f, 1):
		w.str("Infinity")
	case math.IsInf(f, -1):
		w.str("-Infinity")
	case f == math.Trunc(f) && math.Abs(f) < 1e21:
		w.raw(strconv.FormatFloat(f, 'f', -1, 64))
	default:
		w.raw(strconv.FormatFloat(f, 'e', -1, 64))
	}
}

func (w *jw) boolean(b bool) {
	if b {
		w.raw("true")
	} else {
		w.raw("false")
	}
}

func (w *jw) key(first *bool, k string) {
	if !*first {
		w.b.WriteByte(',')
	}
	*first = false
	w.str(k)
	w.b.WriteByte(':')
}

func (w *jw) list(nodes []*Node, fn func(*Node)) {
	w.b.WriteByte('[')
	for i, n := range nodes {
		if i > 0 {
			w.b.WriteByte(',')
		}
		fn(n)
	}
	w.b.WriteByte(']')
}

func (w *jw) node(n *Node) {
	if n == nil {
		w.raw("null")
		return
	}
	first := true
	w.b.WriteByte('{')
	w.key(&first, "type")
	w.str(n.Type)
	w.key(&first, "parent")
	if n.Parent == nil {
		w.raw("null")
	} else {
		w.str(fmt.Sprintf("%s@%d", n.Parent.Type, n.Parent.Start))
	}
	w.key(&first, "start")
	w.num(float64(n.Start))
	w.key(&first, "end")
	w.num(float64(n.End))
	w.key(&first, "raw")
	w.str(n.Raw)
	k := func(name string) { w.key(&first, name) }
	nodes := func(name string, ns []*Node) { k(name); w.list(ns, w.node) }
	refs := func(name string, ns []*Node) {
		k(name)
		w.list(ns, func(g *Node) { w.str(fmt.Sprintf("@%d", g.Start)) })
	}
	switch n.Type {
	case TypeFlags:
		for _, f := range []struct {
			n string
			v bool
		}{{"global", n.Global}, {"ignoreCase", n.IgnoreCase}, {"multiline", n.Multiline}, {"unicode", n.Unicode},
			{"sticky", n.Sticky}, {"dotAll", n.DotAll}, {"hasIndices", n.HasIndices}, {"unicodeSets", n.UnicodeSets}} {
			k(f.n)
			w.boolean(f.v)
		}
	case TypePattern:
		nodes("alternatives", n.Alternatives)
	case TypeAlternative, TypeStringAlternative:
		nodes("elements", n.Elements)
	case TypeGroup:
		k("modifiers")
		w.node(n.Modifiers)
		nodes("alternatives", n.Alternatives)
	case TypeModifiers:
		k("add")
		w.node(n.Add)
		k("remove")
		w.node(n.Remove)
	case TypeModifierFlags:
		k("ignoreCase")
		w.boolean(n.IgnoreCase)
		k("multiline")
		w.boolean(n.Multiline)
		k("dotAll")
		w.boolean(n.DotAll)
	case TypeCapturingGroup:
		k("name")
		if n.HasName {
			w.str(n.Name)
		} else {
			w.raw("null")
		}
		nodes("alternatives", n.Alternatives)
		refs("references", n.References)
	case TypeQuantifier:
		k("min")
		w.num(n.Min)
		k("max")
		w.num(n.Max)
		k("greedy")
		w.boolean(n.Greedy)
		k("element")
		w.node(n.Element)
	case TypeAssertion:
		k("kind")
		w.str(n.Kind)
		if n.Kind != "start" && n.Kind != "end" {
			k("negate")
			w.boolean(n.Negate)
		}
		if n.Kind == "lookahead" || n.Kind == "lookbehind" {
			nodes("alternatives", n.Alternatives)
		}
	case TypeCharacterSet:
		k("kind")
		w.str(n.Kind)
		switch n.Kind {
		case "any":
		case "property":
			k("strings")
			w.boolean(n.Strings)
			k("key")
			w.str(n.Key)
			k("value")
			if n.HasPropertyValue {
				w.str(n.PropertyValue)
			} else {
				w.raw("null")
			}
			k("negate")
			w.boolean(n.Negate)
		default:
			k("negate")
			w.boolean(n.Negate)
		}
	case TypeCharacter:
		k("value")
		w.num(float64(n.Value))
	case TypeBackreference:
		k("ref")
		if n.RefIsName {
			w.str(n.RefName)
		} else {
			w.num(float64(n.RefNum))
		}
		k("ambiguous")
		w.boolean(n.Ambiguous)
		if n.Ambiguous {
			refs("resolved", n.Resolved)
		} else {
			k("resolved")
			w.str(fmt.Sprintf("@%d", n.Resolved[0].Start))
		}
	case TypeCharacterClass:
		k("unicodeSets")
		w.boolean(n.UnicodeSets)
		k("negate")
		w.boolean(n.Negate)
		nodes("elements", n.Elements)
	case TypeCharacterClassRange:
		k("min")
		w.node(n.MinChar)
		k("max")
		w.node(n.MaxChar)
	case TypeClassIntersection, TypeClassSubtraction:
		k("left")
		w.node(n.Left)
		k("right")
		w.node(n.Right)
	case TypeExpressionCharacterClass:
		k("negate")
		w.boolean(n.Negate)
		k("expression")
		w.node(n.Expression)
	case TypeClassStringDisjunction:
		nodes("alternatives", n.Alternatives)
	case TypeRegExpLiteral:
		k("pattern")
		w.node(n.Pattern)
		k("flags")
		w.node(n.Flags)
	}
	w.b.WriteByte('}')
}

func (w *jw) errObj(err error) {
	var se *RegExpSyntaxError
	if errors.As(err, &se) {
		w.raw(`{"m":`)
		w.str(se.Message)
		w.raw(`,"i":`)
		w.num(float64(se.Index))
		w.raw("}")
		return
	}
	w.raw(`{"m":`)
	w.str(err.Error())
	w.raw(`,"x":1}`)
}

// --- the trace -----------------------------------------------------------------------------

func newTrace() (*[]string, *Handlers) {
	evs := &[]string{}
	ev := func(name string, args ...any) {
		var w jw
		w.raw("[")
		w.str(name)
		for _, a := range args {
			w.raw(",")
			switch a := a.(type) {
			case int:
				w.num(float64(a))
			case float64:
				w.num(a)
			case string:
				w.str(a)
			case bool:
				w.boolean(a)
			case nil:
				w.raw("null")
			case RegExpFlags:
				w.raw(fmt.Sprintf(`{"global":%t,"ignoreCase":%t,"multiline":%t,"unicode":%t,"sticky":%t,"dotAll":%t,"hasIndices":%t,"unicodeSets":%t}`,
					a.Global, a.IgnoreCase, a.Multiline, a.Unicode, a.Sticky, a.DotAll, a.HasIndices, a.UnicodeSets))
			case ModifierFlagSet:
				w.raw(fmt.Sprintf(`{"ignoreCase":%t,"multiline":%t,"dotAll":%t}`, a.IgnoreCase, a.Multiline, a.DotAll))
			default:
				panic(fmt.Sprintf("arg %T", a))
			}
		}
		w.raw("]")
		*evs = append(*evs, w.b.String())
	}
	name := func(n string, has bool) any {
		if has {
			return n
		}
		return nil
	}
	h := &Handlers{
		OnLiteralEnter:     func(s int) { ev("onLiteralEnter", s) },
		OnLiteralLeave:     func(s, e int) { ev("onLiteralLeave", s, e) },
		OnRegExpFlags:      func(s, e int, f RegExpFlags) { ev("onRegExpFlags", s, e, f) },
		OnPatternEnter:     func(s int) { ev("onPatternEnter", s) },
		OnPatternLeave:     func(s, e int) { ev("onPatternLeave", s, e) },
		OnDisjunctionEnter: func(s int) { ev("onDisjunctionEnter", s) },
		OnDisjunctionLeave: func(s, e int) { ev("onDisjunctionLeave", s, e) },
		OnAlternativeEnter: func(s, i int) { ev("onAlternativeEnter", s, i) },
		OnAlternativeLeave: func(s, e, i int) { ev("onAlternativeLeave", s, e, i) },
		OnGroupEnter:       func(s int) { ev("onGroupEnter", s) },
		OnGroupLeave:       func(s, e int) { ev("onGroupLeave", s, e) },
		OnModifiersEnter:   func(s int) { ev("onModifiersEnter", s) },
		OnModifiersLeave:   func(s, e int) { ev("onModifiersLeave", s, e) },
		OnAddModifiers:     func(s, e int, f ModifierFlagSet) { ev("onAddModifiers", s, e, f) },
		OnRemoveModifiers:  func(s, e int, f ModifierFlagSet) { ev("onRemoveModifiers", s, e, f) },
		OnCapturingGroupEnter: func(s int, n string, has bool) {
			ev("onCapturingGroupEnter", s, name(n, has))
		},
		OnCapturingGroupLeave: func(s, e int, n string, has bool) {
			ev("onCapturingGroupLeave", s, e, name(n, has))
		},
		OnQuantifier: func(s, e int, min, max float64, g bool) { ev("onQuantifier", s, e, min, max, g) },
		OnLookaroundAssertionEnter: func(s int, k string, n bool) {
			ev("onLookaroundAssertionEnter", s, k, n)
		},
		OnLookaroundAssertionLeave: func(s, e int, k string, n bool) {
			ev("onLookaroundAssertionLeave", s, e, k, n)
		},
		OnEdgeAssertion:         func(s, e int, k string) { ev("onEdgeAssertion", s, e, k) },
		OnWordBoundaryAssertion: func(s, e int, k string, n bool) { ev("onWordBoundaryAssertion", s, e, k, n) },
		OnAnyCharacterSet:       func(s, e int, k string) { ev("onAnyCharacterSet", s, e, k) },
		OnEscapeCharacterSet:    func(s, e int, k string, n bool) { ev("onEscapeCharacterSet", s, e, k, n) },
		OnUnicodePropertyCharacterSet: func(s, e int, k, key, value string, hasValue, n, str bool) {
			ev("onUnicodePropertyCharacterSet", s, e, k, key, name(value, hasValue), n, str)
		},
		OnCharacter: func(s, e, v int) { ev("onCharacter", s, e, v) },
		OnBackreference: func(s, e int, r Ref) {
			if r.IsName {
				ev("onBackreference", s, e, r.Name)
			} else {
				ev("onBackreference", s, e, r.Num)
			}
		},
		OnCharacterClassEnter:         func(s int, n, u bool) { ev("onCharacterClassEnter", s, n, u) },
		OnCharacterClassLeave:         func(s, e int, n bool) { ev("onCharacterClassLeave", s, e, n) },
		OnCharacterClassRange:         func(s, e, min, max int) { ev("onCharacterClassRange", s, e, min, max) },
		OnClassIntersection:           func(s, e int) { ev("onClassIntersection", s, e) },
		OnClassSubtraction:            func(s, e int) { ev("onClassSubtraction", s, e) },
		OnClassStringDisjunctionEnter: func(s int) { ev("onClassStringDisjunctionEnter", s) },
		OnClassStringDisjunctionLeave: func(s, e int) { ev("onClassStringDisjunctionLeave", s, e) },
		OnStringAlternativeEnter:      func(s, i int) { ev("onStringAlternativeEnter", s, i) },
		OnStringAlternativeLeave:      func(s, e, i int) { ev("onStringAlternativeLeave", s, e, i) },
	}
	return evs, h
}

// full writes {"v":..., "t":[...], "a":...}.
func full(verr error, trace []string, ast *Node, perr error) string {
	var w jw
	w.raw(`{"v":`)
	if verr == nil {
		w.raw("null")
	} else {
		w.errObj(verr)
	}
	w.raw(`,"t":[`)
	for i, e := range trace {
		if i > 0 {
			w.raw(",")
		}
		w.raw(e)
	}
	w.raw(`],"a":`)
	if perr != nil {
		w.raw(`{"error":`)
		w.errObj(perr)
		w.raw("}")
	} else {
		w.node(ast)
	}
	w.raw("}")
	return w.b.String()
}

type corpusHeader struct {
	Configs []struct {
		Kind   string `json:"kind"`
		Mode   string `json:"mode"`
		Strict bool   `json:"strict"`
		Ecma   int    `json:"ecma"`
	} `json:"configs"`
	LitConfigs []struct {
		Strict      bool `json:"strict"`
		EcmaVersion int  `json:"ecmaVersion"`
	} `json:"litConfigs"`
	FlagEcmas []int  `json:"flagEcmas"`
	Version   string `json:"version"`
}

type corpusLine struct {
	K   string            `json:"k"`
	U16 []uint16          `json:"u16"`
	R   []json.RawMessage `json:"r"`
}

func modeFlags(m string) PatternFlags {
	switch m {
	case "u":
		return PatternFlags{Unicode: true}
	case "v":
		return PatternFlags{UnicodeSets: true}
	}
	return PatternFlags{}
}

func TestCorpus(t *testing.T) {
	f, err := os.Open(corpusPath)
	if err != nil {
		t.Skipf("no corpus (%v): run scripts/regexpp-corpus.cjs", err)
	}
	defer f.Close()
	rd := bufio.NewReaderSize(f, 1<<20)
	readLine := func() []byte {
		b, err := rd.ReadBytes('\n')
		if err == io.EOF && len(b) == 0 {
			return nil
		}
		return bytes.TrimRight(b, "\n")
	}
	var hdr corpusHeader
	if err := json.Unmarshal(readLine(), &hdr); err != nil {
		t.Fatal(err)
	}
	counts := map[string][2]int{} // kind -> {cases, failures}
	shown := 0
	report := func(kind, src, cfg, want, got string) {
		c := counts[kind]
		c[1]++
		counts[kind] = c
		if shown < 15 {
			shown++
			t.Errorf("%s %q %s\n want %s\n got  %s", kind, src, cfg, want, got)
		}
	}
	for {
		line := readLine()
		if line == nil {
			break
		}
		var cl corpusLine
		if err := json.Unmarshal(line, &cl); err != nil {
			t.Fatal(err)
		}
		src := wtf8(cl.U16)
		var gots []string
		switch cl.K {
		case "p":
			for _, c := range hdr.Configs {
				flags := modeFlags(c.Mode)
				if c.Kind == "validate" {
					err := NewValidator(Options{EcmaVersion: c.Ecma}, nil).ValidatePattern(src, 0, -1, flags)
					var w jw
					if err == nil {
						w.raw("null")
					} else {
						w.errObj(err)
					}
					gots = append(gots, w.b.String())
					continue
				}
				opts := Options{Strict: c.Strict}
				evs, h := newTrace()
				verr := NewValidator(opts, h).ValidatePattern(src, 0, -1, flags)
				ast, perr := NewParser(opts).ParsePattern(src, 0, -1, flags)
				gots = append(gots, full(verr, *evs, ast, perr))
			}
		case "l":
			for _, c := range hdr.LitConfigs {
				opts := Options{Strict: c.Strict, EcmaVersion: c.EcmaVersion}
				evs, h := newTrace()
				verr := NewValidator(opts, h).ValidateLiteral(src, 0, -1)
				ast, perr := NewParser(opts).ParseLiteral(src, 0, -1)
				gots = append(gots, full(verr, *evs, ast, perr))
			}
		case "f":
			for _, e := range hdr.FlagEcmas {
				opts := Options{EcmaVersion: e}
				evs, h := newTrace()
				verr := NewValidator(opts, h).ValidateFlags(src, 0, -1)
				ast, perr := NewParser(opts).ParseFlags(src, 0, -1)
				gots = append(gots, full(verr, *evs, ast, perr))
			}
		}
		for i, want := range cl.R {
			c := counts[cl.K]
			c[0]++
			counts[cl.K] = c
			if string(want) != gots[i] {
				report(cl.K, src, fmt.Sprint(i), string(want), gots[i])
			}
		}
	}
	for _, k := range []string{"p", "l", "f"} {
		t.Logf("%s: %d results, %d differ (regexpp %s)", k, counts[k][0], counts[k][1], hdr.Version)
	}
}
