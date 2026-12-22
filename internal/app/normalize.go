package app

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"math"
	"regexp"
	"regexp/syntax"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// The built-in normalizers' patterns (rust-anything's, which RE2 reads as they are).
const (
	timestampPattern = `\b(?:Mon|Tue|Wed|Thu|Fri|Sat|Sun) (?:Jan|Feb|Mar|Apr|May|Jun|Jul|Aug|Sep|Oct|Nov|Dec) \d{2} \d{4} \d{2}:\d{2}:\d{2} GMT[+-]\d{4}(?: \([^)\n]*\))?|\d{4}-\d{2}-\d{2}[T ]\d{2}:\d{2}(?::\d{2}(?:[.,]\d+)?)?(?:Z|[+-]\d{2}:?\d{2})?|\b\d{2}:\d{2}:\d{2}(?:[.,]\d+)?\b`
	uuidPattern      = `\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`
)

// Normalizers are how a recording's outputs are compared: patterns whose matches become `[..]`,
// JSON compared with sorted keys, a float tolerance, float files and unordered outputs.
type Normalizers struct {
	patterns   []*regexp.Regexp
	keyOrder   bool
	tolerance  *float64
	floatFiles map[string]int
	unordered  map[string][]string
	dumped     []string // the --dumped files: compared by the --db-dump, not by their bytes
	// stderrStatusOnly: a case that fails with the original's exit code only needs some error
	// text where the original printed some (`app record --stderr status-only`).
	stderrStatusOnly bool
}

// NewNormalizers reads the normalizers of a configuration.
func NewNormalizers(c *Config) (*Normalizers, error) {
	n := &Normalizers{floatFiles: map[string]int{}, unordered: c.Unordered, stderrStatusOnly: c.StderrStatusOnly()}
	if c.Effects != nil {
		n.dumped = c.Effects.Dumped
	}
	type source struct{ name, pattern string }
	var sources []source
	for _, name := range c.Normalize {
		switch name {
		case "timestamps":
			sources = append(sources, source{name, timestampPattern})
		case "uuids":
			sources = append(sources, source{name, uuidPattern})
		case "key-order":
			n.keyOrder = true
		default:
			return nil, fmt.Errorf("unknown normalizer `%s`: use %s or define it as `name=regex`", name, strings.Join(BuiltinNormalizers, ", "))
		}
	}
	for _, name := range sortedKeys(c.Normalizers) {
		sources = append(sources, source{name, c.Normalizers[name]})
	}
	for _, s := range sources {
		re, err := regexp.Compile(s.pattern)
		if err != nil {
			return nil, fmt.Errorf("normalizer `%s`: %s: %w", s.name, s.pattern, err)
		}
		n.patterns = append(n.patterns, re)
	}
	if c.FloatTolerance != nil {
		if err := mismatch.CheckTolerance(*c.FloatTolerance); err != nil {
			return nil, err
		}
		t := *c.FloatTolerance
		n.tolerance = &t
	}
	for path, format := range c.FloatFiles {
		w, err := floatWidth(format)
		if err != nil {
			return nil, err
		}
		n.floatFiles[path] = w
	}
	return n, nil
}

// customNormalizer splits a `--normalize name=regex`, refusing one that would save a broken
// recording; ok is false for a built-in name.
func customNormalizer(spec string) (name, pattern string, ok bool, err error) {
	name, pattern, found := strings.Cut(spec, "=")
	if !found {
		return "", "", false, nil
	}
	if name == "" {
		return "", "", false, fmt.Errorf("--normalize `%s` has no name: give it as `name=regex`", spec)
	}
	for _, b := range BuiltinNormalizers {
		if b == name {
			return "", "", false, fmt.Errorf("--normalize `%s`: `%s` is a built-in normalizer; pass `--normalize %s` for it, or give your pattern another name", spec, name, name)
		}
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return "", "", false, fmt.Errorf("normalizer `%s`: %s: %w", name, pattern, err)
	}
	if re.MatchString("") {
		return "", "", false, fmt.Errorf("normalizer `%s` matches the empty string, so it would match everywhere and put `[..]` between every character: give a pattern that matches at least one character (e.g. `\\d+`, not `\\d*`)", name)
	}
	return name, pattern, true, nil
}

// apply replaces every match of the patterns with `[..]`.
func (n *Normalizers) apply(text string) string {
	out, _ := n.applyTracked(text)
	return out
}

// applyTracked is apply, and whether a pattern replaced a match that holds a line break.
func (n *Normalizers) applyTracked(text string) (string, bool) {
	across := false
	for _, p := range n.patterns {
		text = p.ReplaceAllStringFunc(text, func(m string) string {
			across = across || strings.Contains(m, "\n")
			return "[..]"
		})
	}
	return text, across
}

// crossesLines reports a normalizer folding a line break into a `[..]` in either run.
func (n *Normalizers) crossesLines(a, b []byte) bool {
	for _, x := range [][]byte{a, b} {
		if utf8.Valid(x) {
			if _, across := n.applyTracked(string(x)); across {
				return true
			}
		}
	}
	return false
}

func (n *Normalizers) floatFile(path string) (int, bool) {
	w, ok := n.floatFiles[path]
	return w, ok
}

// isDumped is whether a written file is compared by the `--db-dump`, not by its bytes.
func (n *Normalizers) isDumped(path string) bool { return slices.Contains(n.dumped, path) }

func (n *Normalizers) isUnordered(caseName, field string) bool {
	for _, f := range n.unordered[caseName] {
		if f == field {
			return true
		}
	}
	return false
}

// pairFiles is which file of actual each file of expected is: the one at the same path, or one
// whose path differs only where a normalizer matches (a file named by a time or an id).
func (n *Normalizers) pairFiles(expected, actual []string) map[string]string {
	exact := map[string]bool{}
	for _, p := range actual {
		exact[p] = true
	}
	pairs := map[string]string{}
	loose := map[string][]string{}
	var shapes []string
	for _, p := range expected {
		if exact[p] {
			pairs[p] = p
			continue
		}
		if shape := n.apply(p); shape != p {
			if _, ok := loose[shape]; !ok {
				shapes = append(shapes, shape)
			}
			loose[shape] = append(loose[shape], p)
		}
	}
	sort.Strings(shapes)
	for _, shape := range shapes {
		var found []string
		for _, p := range actual {
			if _, taken := pairs[p]; !taken && n.apply(p) == shape {
				found = append(found, p)
			}
		}
		for k, p := range loose[shape] {
			if k < len(found) {
				pairs[p] = found[k]
			}
		}
	}
	return pairs
}

// canonical sorts the keys of JSON text when key order is ignored: a whole JSON document is
// printed sorted and indented, and JSON lines one by one.
func (n *Normalizers) canonical(text string) string {
	if !n.keyOrder {
		return text
	}
	return sortJSONText(text)
}

func sortJSONText(text string) string {
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "{") || strings.HasPrefix(trimmed, "[") {
		if v, err := jsonv.ParseUnique([]byte(trimmed)); err == nil {
			var out bytes.Buffer
			if err := json.Indent(&out, []byte(sortValue(v).String()), "", "  "); err == nil {
				return out.String() + "\n"
			}
		}
	}
	ls := strings.Split(text, "\n")
	for i, l := range ls {
		t := strings.TrimSpace(l)
		if strings.HasPrefix(t, "{") || strings.HasPrefix(t, "[") {
			if v, err := jsonv.ParseUnique([]byte(t)); err == nil {
				ls[i] = sortValue(v).String()
			}
		}
	}
	return strings.Join(ls, "\n")
}

func sortValue(v jsonv.Value) jsonv.Value {
	switch v.Kind() {
	case jsonv.Object:
		byKey := map[string]jsonv.Value{}
		for _, m := range v.Members() {
			byKey[m.Key] = sortValue(m.Value)
		}
		members := make([]jsonv.Member, 0, len(byKey))
		for _, k := range sortedKeys(byKey) {
			members = append(members, jsonv.Member{Key: k, Value: byKey[k]})
		}
		return jsonv.ObjectValue(members...)
	case jsonv.Array:
		items := make([]jsonv.Value, len(v.Items()))
		for i, x := range v.Items() {
			items[i] = sortValue(x)
		}
		return jsonv.ArrayValue(items...)
	}
	return v
}

// spansLines reports a normalizer pattern that can match a line break.
func spansLines(pattern string) bool {
	re, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return false
	}
	var walk func(*syntax.Regexp) bool
	walk = func(r *syntax.Regexp) bool {
		switch r.Op {
		case syntax.OpLiteral:
			for _, c := range r.Rune {
				if c == '\n' {
					return true
				}
			}
		case syntax.OpCharClass:
			for i := 0; i+1 < len(r.Rune); i += 2 {
				if r.Rune[i] <= '\n' && '\n' <= r.Rune[i+1] {
					return true
				}
			}
		case syntax.OpAnyChar:
			return true
		}
		for _, sub := range r.Sub {
			if walk(sub) {
				return true
			}
		}
		return false
	}
	return walk(re)
}

func floatWidth(format string) (int, error) {
	switch format {
	case "f32le":
		return 4, nil
	case "f64le":
		return 8, nil
	}
	return 0, fmt.Errorf("float file format `%s`: use f32le or f64le", format)
}

func floats(b []byte, width int) []float64 {
	out := make([]float64, 0, len(b)/width)
	for i := 0; i+width <= len(b); i += width {
		if width == 4 {
			out = append(out, float64(math.Float32frombits(binary.LittleEndian.Uint32(b[i:]))))
		} else {
			out = append(out, math.Float64frombits(binary.LittleEndian.Uint64(b[i:])))
		}
	}
	return out
}

// compareFloats compares two float files value by value; "" when they match.
func compareFloats(expected, actual []byte, width int, tol *float64) string {
	if len(expected)%width != 0 || len(expected) != len(actual) {
		return fmt.Sprintf("%d values expected, %d bytes got (%d bytes per value)\n", len(expected)/width, len(actual), width)
	}
	e, a := floats(expected, width), floats(actual, width)
	t := 0.0
	if tol != nil {
		t = *tol
	}
	var off []int
	for i := range e {
		if !(e[i] == a[i] || (math.IsNaN(e[i]) && math.IsNaN(a[i])) || near(e[i], a[i], t)) {
			off = append(off, i)
		}
	}
	if len(off) == 0 {
		return ""
	}
	abs, rel := 0.0, 0.0
	for _, i := range off {
		d := math.Abs(e[i] - a[i])
		abs = math.Max(abs, d)
		rel = math.Max(rel, d/math.Max(math.Max(math.Abs(e[i]), math.Abs(a[i])), math.SmallestNonzeroFloat64))
	}
	first := off[0]
	return fmt.Sprintf("%d of %d values differ beyond the tolerance (%v); first at index %d: %v expected, %v got; max abs diff %s, max rel diff %s\n",
		len(off), len(e), t, first, e[first], a[first], lowerExp(abs), lowerExp(rel))
}

// lowerExp is Rust's `{:e}`: the shortest mantissa, and an exponent with no sign or zero
// padding of its own (`5e-1`, `1e300`).
func lowerExp(x float64) string {
	switch {
	case math.IsNaN(x):
		return "NaN"
	case math.IsInf(x, 1):
		return "inf"
	case math.IsInf(x, -1):
		return "-inf"
	}
	mant, exp, _ := strings.Cut(strconv.FormatFloat(x, 'e', -1, 64), "e")
	n, _ := strconv.Atoi(exp)
	return mant + "e" + strconv.Itoa(n)
}

// compareWith compares an expected output with an actual one; "" when they match, else the
// diff. wild says whether `[..]` and `...` lines in expected are wildcards (the recording's own
// noise) or text the original printed.
func compareWith(n *Normalizers, expected, actual []byte, binaryCase, unordered, wild bool) string {
	if !binaryCase && utf8.Valid(expected) && utf8.Valid(actual) {
		e := n.canonical(n.apply(string(expected)))
		a := n.canonical(n.apply(string(actual)))
		if !wild {
			e, a = escapeLiteral(e), escapeLiteral(a)
		}
		shown := func(text string) string {
			if wild {
				return text
			}
			return unescapeLiteral(text)
		}
		if unordered {
			if strings.HasSuffix(e, "\n") != strings.HasSuffix(a, "\n") {
				return shown(renderDiff(e, a, n.tolerance))
			}
			el, al := lines(e), lines(a)
			if linesMatchInAnyOrder(el, al, n.tolerance) {
				return ""
			}
			sort.Strings(el)
			sort.Strings(al)
			return shown("(lines compared in any order: the original's own runs disagreed on it)\n" +
				renderDiff(strings.Join(el, "\n"), strings.Join(al, "\n"), n.tolerance))
		}
		if textMatches(e, a, n.tolerance) {
			return ""
		}
		return shown(renderDiff(e, a, n.tolerance))
	}
	if string(expected) == string(actual) {
		return ""
	}
	return fmt.Sprintf("binary content differs (%d bytes expected, %d bytes got)\n", len(expected), len(actual))
}

func ptr[T any](v T) *T { return &v }

// locateWith is where compareWith found the outputs to part: the first changed line and the
// column where its literal text stops matching, or the first difference inside JSON.
func locateWith(n *Normalizers, expected, actual []byte, binaryCase, unordered, wild bool) mismatch.At {
	at := locateInText(n, expected, actual, binaryCase, unordered, wild)
	if !wild && at.Context != nil {
		at.Context.Expected = unescapeLiteral(at.Context.Expected)
		at.Context.Actual = unescapeLiteral(at.Context.Actual)
	}
	return at
}

func locateInText(n *Normalizers, expected, actual []byte, binaryCase, unordered, wild bool) mismatch.At {
	if binaryCase || !utf8.Valid(expected) || !utf8.Valid(actual) {
		return mismatch.At{Kind: "binary", ExpectedLen: ptr(len(expected)), ActualLen: ptr(len(actual))}
	}
	e := n.canonical(n.apply(string(expected)))
	a := n.canonical(n.apply(string(actual)))
	if !wild {
		e, a = escapeLiteral(e), escapeLiteral(a)
	}
	structured := func(v jsonv.Value) bool { return v.Kind() == jsonv.Object || v.Kind() == jsonv.Array }
	if !unordered {
		ej, err1 := jsonv.ParseUnique([]byte(e))
		aj, err2 := jsonv.ParseUnique([]byte(a))
		if err1 == nil && err2 == nil && structured(ej) && structured(aj) {
			at := mismatch.LocateIn(ej, aj, mismatch.Options{})
			at.Channel = ""
			return at
		}
	}
	el, al := lines(e), lines(a)
	if unordered {
		sort.Strings(el)
		sort.Strings(al)
	}
	ops := diffOps(el, al, func(x, y string) bool { return lineMatchesWithin(x, y, n.tolerance) })
	lengths := func(at mismatch.At) mismatch.At {
		at.ExpectedLen = ptr(utf8.RuneCountInString(e))
		at.ActualLen = ptr(utf8.RuneCountInString(a))
		return at
	}
	first := -1
	for k, o := range ops {
		if o.kind != opEqual {
			first = k
			break
		}
	}
	if first < 0 {
		trail := func(s string) bool { return strings.HasSuffix(s, "\n") || s == "" }
		kind := "text"
		if trail(e) != trail(a) {
			kind = "trailing newline"
		}
		return lengths(mismatch.At{Kind: kind, Line: ptr(max(len(el), 1))})
	}
	switch o := ops[first]; o.kind {
	case opDelete:
		insert := -1
		for _, x := range ops[first:] {
			if x.kind == opEqual {
				break
			}
			if x.kind == opInsert {
				insert = x.j
				break
			}
		}
		if insert < 0 {
			return lengths(mismatch.At{Kind: "lines missing", Line: ptr(o.i + 1)})
		}
		literal, _, _ := strings.Cut(el[o.i], "[..]")
		at := mismatch.TextAt("text", literal, al[insert])
		before, beforeBytes := 0, 0
		for _, l := range el[:o.i] {
			before += utf8.RuneCountInString(l) + 1
			beforeBytes += len(l) + 1
		}
		column := 1
		if at.Column != nil {
			column = *at.Column
		}
		res := mismatch.At{Kind: "text", Line: ptr(o.i + 1), Column: ptr(column), Context: at.Context}
		if at.Offset != nil {
			res.Offset = &mismatch.Offset{Char: before + at.Offset.Char, Byte: beforeBytes + at.Offset.Byte}
		}
		return lengths(res)
	default:
		return lengths(mismatch.At{Kind: "lines added", Line: ptr(o.j + 1)})
	}
}
