// Package mismatch says where a recorded case and the port's answer part, which mismatches are
// the same difference, and how to show them without their values (rust-anything's
// `mismatch.rs`), and decides whether two values match under the loosenings a recording allows
// (its `tolerance.rs`).
//
// LocateValue finds the first place two results part: the channel (`return`, `throw`,
// `return vs throw`, `arguments after the call`, `stdout`, or `call N` in a class scenario), the
// JSON path, the kind of
// difference and, for text, the character. Groups counts the cases that differ the same way
// under a short stable id. RedactMismatch replaces arguments and outputs with types, lengths
// and hashes.
package mismatch

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// contextChars is how many characters of context are kept on each side of a text difference.
const contextChars = 16

// Offset is where two texts part, in characters and in bytes.
type Offset struct {
	Char int `json:"char"`
	Byte int `json:"byte"`
}

// Context is a few characters around a difference on each side, the differing one in ⟨⟩.
type Context struct {
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
}

// At is where a mismatch starts.
type At struct {
	// Channel is `return`, `throw`, `return vs throw`, `arguments after the call`,
	// `keyword arguments after the call`, `stdout`, or `call N` for step N of a class scenario
	// (`call 0` is the constructor).
	Channel string `json:"channel"`
	// Path is the JSON path of the first difference, `$` for the whole value.
	Path *string `json:"path,omitempty"`
	// Kind is `value`, `type`, `missing key`, `extra key`, `key order`, `length`,
	// `error class` or `no response`.
	Kind         string   `json:"kind"`
	Line         *int     `json:"line,omitempty"`
	Column       *int     `json:"column,omitempty"`
	Offset       *Offset  `json:"offset,omitempty"`
	ExpectedType string   `json:"expected_type,omitempty"`
	ActualType   string   `json:"actual_type,omitempty"`
	ExpectedLen  *int     `json:"expected_len,omitempty"`
	ActualLen    *int     `json:"actual_len,omitempty"`
	Context      *Context `json:"context,omitempty"`
}

func ptr[T any](v T) *T { return &v }

// PathText is the path, or "" when there is none.
func (a At) PathText() string {
	if a.Path == nil {
		return ""
	}
	return *a.Path
}

// Label is `return $.rest (value)`: where and what kind.
func (a At) Label() string {
	out := a.Channel
	if a.Path != nil {
		out += " " + *a.Path
	}
	return out + " (" + a.Kind + ")"
}

// Describe is `at return $.rest, char 3: expected "…ab⟨c⟩…", got "…ab⟨d⟩…"`, or the label and
// the shape when there is no context.
func (a At) Describe() string {
	place := a.Channel
	if a.Path != nil {
		place += " " + *a.Path
	}
	switch {
	case a.Context != nil && a.Offset != nil:
		where := ""
		if a.Line != nil && a.Column != nil && (*a.Line > 1 || a.Path == nil) {
			where = fmt.Sprintf(", line %d, column %d", *a.Line, *a.Column)
		}
		return fmt.Sprintf("at %s%s, char %d: expected %s, got %s", place, where, a.Offset.Char, strconv.Quote(a.Context.Expected), strconv.Quote(a.Context.Actual))
	case a.Context != nil:
		return fmt.Sprintf("at %s (%s): expected %s, got %s", place, a.Kind, a.Context.Expected, a.Context.Actual)
	}
	return "at " + a.Shape()
}

// Shape is where and what kind, with line, column, types and lengths: no values.
func (a At) Shape() string {
	out := a.Label()
	if a.Line != nil {
		out += fmt.Sprintf(", line %d", *a.Line)
	}
	if a.Column != nil {
		out += fmt.Sprintf(", column %d", *a.Column)
	}
	if a.Offset != nil {
		out += fmt.Sprintf(", char %d", a.Offset.Char)
	}
	if a.ExpectedType != "" && a.ActualType != "" && a.ExpectedType != a.ActualType {
		out += fmt.Sprintf(", expected %s, got %s", a.ExpectedType, a.ActualType)
	}
	if a.ExpectedLen != nil && a.ActualLen != nil {
		out += fmt.Sprintf(", length %d expected, %d got", *a.ExpectedLen, *a.ActualLen)
	}
	return out
}

func typeName(v jsonv.Value) string { return v.Kind().String() }

// keyPath appends a key to a JSON path: `.name` when it is plain, `["a b"]` otherwise.
func keyPath(path, key string) string {
	plain := key != ""
	for i, r := range key {
		if i == 0 && unicode.IsDigit(r) {
			plain = false
		}
		if !(unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '$') {
			plain = false
		}
	}
	if plain {
		return path + "." + key
	}
	return path + "[" + jsonv.StringValue(key).String() + "]"
}

// firstDifference is the char and byte index where two texts first part.
func firstDifference(expected, actual string) (int, int) {
	a := []rune(actual)
	i := 0
	for byteAt, e := range expected {
		if i >= len(a) || a[i] != e {
			return i, byteAt
		}
		i++
	}
	return utf8.RuneCountInString(expected), len(expected)
}

func around(text string, at int) string {
	chars := []rune(text)
	start := max(at-contextChars, 0)
	end := min(at+1+contextChars, len(chars))
	var b strings.Builder
	if start > 0 {
		b.WriteString("…")
	}
	b.WriteString(string(chars[start:min(at, len(chars))]))
	b.WriteString("⟨")
	if at < len(chars) {
		b.WriteRune(chars[at])
	}
	b.WriteString("⟩")
	if at < len(chars) {
		b.WriteString(string(chars[at+1 : end]))
	}
	if end < len(chars) {
		b.WriteString("…")
	}
	return b.String()
}

// TextAt is the first difference between two texts, as a kind at a character.
func TextAt(kind, expected, actual string) At {
	char, byteAt := firstDifference(expected, actual)
	before := expected[:byteAt]
	line := strings.Count(before, "\n") + 1
	lastLine := before
	if i := strings.LastIndexByte(before, '\n'); i >= 0 {
		lastLine = before[i+1:]
	}
	return At{
		Kind:        kind,
		Line:        ptr(line),
		Column:      ptr(utf8.RuneCountInString(lastLine) + 1),
		Offset:      &Offset{Char: char, Byte: byteAt},
		ExpectedLen: ptr(utf8.RuneCountInString(expected)),
		ActualLen:   ptr(utf8.RuneCountInString(actual)),
		Context:     &Context{Expected: around(expected, char), Actual: around(actual, char)},
	}
}

func walk(expected, actual jsonv.Value, path string, o Options) *At {
	at := func(kind string) *At {
		return &At{Path: ptr(path), Kind: kind, ExpectedType: typeName(expected), ActualType: typeName(actual)}
	}
	if expected.Kind() == jsonv.String && actual.Kind() == jsonv.String {
		if expected.Str() == actual.Str() {
			return nil
		}
		a := TextAt("value", expected.Str(), actual.Str())
		a.Path, a.ExpectedType, a.ActualType = ptr(path), "string", "string"
		return &a
	}
	if Same(expected, actual, o) {
		return nil
	}
	switch {
	case expected.Kind() == jsonv.Object && actual.Kind() == jsonv.Object:
		for _, m := range expected.Members() {
			av, ok := actual.Get(m.Key)
			if !ok {
				return &At{Path: ptr(keyPath(path, m.Key)), Kind: "missing key", ExpectedType: typeName(m.Value)}
			}
			if found := walk(m.Value, av, keyPath(path, m.Key), o); found != nil {
				return found
			}
		}
		for _, m := range actual.Members() {
			if _, ok := expected.Get(m.Key); !ok {
				return &At{Path: ptr(keyPath(path, m.Key)), Kind: "extra key", ActualType: typeName(m.Value)}
			}
		}
		// Same keys, same values: the keys came in another order.
		a := at("key order")
		a.Context = &Context{Expected: keyList(expected), Actual: keyList(actual)}
		return a
	case expected.Kind() == jsonv.Array && actual.Kind() == jsonv.Array:
		e, a := expected.Items(), actual.Items()
		for i := 0; i < len(e) && i < len(a); i++ {
			if found := walk(e[i], a[i], fmt.Sprintf("%s[%d]", path, i), o); found != nil {
				return found
			}
		}
		if len(e) != len(a) {
			r := at("length")
			r.ExpectedLen, r.ActualLen = ptr(len(e)), ptr(len(a))
			return r
		}
		return at("value")
	case expected.Kind() != actual.Kind():
		return at("type")
	}
	r := at("value")
	r.Context = &Context{Expected: expected.String(), Actual: actual.String()}
	return r
}

func keyList(v jsonv.Value) string {
	var ks []string
	for _, m := range v.Members() {
		ks = append(ks, jsonv.StringValue(m.Key).String())
	}
	return "[" + strings.Join(ks, ", ") + "]"
}

// LocateIn is the first difference inside two JSON values, rooted at `$`, with no channel.
func LocateIn(expected, actual jsonv.Value, o Options) At {
	if found := walk(expected, actual, "$", o); found != nil {
		return *found
	}
	return At{Path: ptr("$"), Kind: "value"}
}

// ErrorClass is the class of an `{"error": ..}` result: its `error_type` (TS/JS), else the text
// before the first ": " (Python).
func ErrorClass(result jsonv.Value) string {
	if t, ok := result.Get("error_type"); ok {
		return t.Str()
	}
	e, _ := result.Get("error")
	class, _, _ := strings.Cut(e.Str(), ": ")
	return class
}

var effectChannels = []struct{ key, channel string }{
	{"args_after", "arguments after the call"},
	{"kwargs_after", "keyword arguments after the call"},
	{"stdout", "stdout"},
}

// LocateSteps is the first difference between a class scenario's recorded steps and the
// port's: `call 0` is the constructor, `call N` the Nth method call. The first step that does
// not agree is located, preferring one that is not two errors (two errors of different text
// are more often the same failure than the difference); when every step both sides ran agrees,
// the difference is how many steps there were (`length`, at the first missing step). agree says
// whether two steps agree; nil compares them as LocateValue does.
func LocateSteps(expected, actual jsonv.Value, o Options, agree func(e, a jsonv.Value) bool) At {
	if expected.Kind() != jsonv.Array || actual.Kind() != jsonv.Array {
		if _, ok := actual.Get("missing"); ok {
			return At{Channel: "call 0", Kind: "no response"}
		}
		r := LocateIn(expected, actual, o)
		r.Channel = "call 0"
		return r
	}
	if agree == nil {
		agree = func(e, a jsonv.Value) bool { return stepAgrees(e, a, o) }
	}
	e, a := expected.Items(), actual.Items()
	n := min(len(e), len(a))
	step := -1
	for i := 0; i < n && step < 0; i++ {
		if !agree(e[i], a[i]) && !(isError(e[i]) && isError(a[i])) {
			step = i
		}
	}
	for i := 0; i < n && step < 0; i++ {
		if !agree(e[i], a[i]) {
			step = i
		}
	}
	if step < 0 {
		return At{Channel: fmt.Sprintf("call %d", n), Kind: "length", ExpectedLen: ptr(len(e)), ActualLen: ptr(len(a))}
	}
	r := LocateValue(e[step], a[step], o)
	r.Channel = fmt.Sprintf("call %d", step)
	return r
}

func isError(step jsonv.Value) bool {
	_, ok := step.Get("error")
	return ok
}

func stepAgrees(e, a jsonv.Value, o Options) bool {
	eOK, hasEOK := e.Get("ok")
	aOK, hasAOK := a.Get("ok")
	eErr, hasEErr := e.Get("error")
	aErr, hasAErr := a.Get("error")
	return (hasEOK && hasAOK && Same(eOK, aOK, o)) ||
		(hasEErr && hasAErr && ErrorClass(e) == ErrorClass(a) && (!o.Messages || eErr.Str() == aErr.Str()))
}

// LocateValue is the first difference between a recorded result and the port's: `{ok}` and
// `{error}` results with the call's effects (`args_after`, `kwargs_after`, `stdout`), or a class
// scenario's list of steps (LocateSteps).
func LocateValue(expected, actual jsonv.Value, o Options) At {
	if expected.Kind() == jsonv.Array {
		return LocateSteps(expected, actual, o, nil)
	}
	eOK, hasEOK := expected.Get("ok")
	aOK, hasAOK := actual.Get("ok")
	eErr, hasEErr := expected.Get("error")
	aErr, hasAErr := actual.Get("error")
	agrees := (hasEOK && hasAOK && Same(eOK, aOK, o)) || (hasEErr && hasAErr && ErrorClass(expected) == ErrorClass(actual) && (!o.Messages || eErr.Str() == aErr.Str()))
	if agrees {
		for _, c := range effectChannels {
			e, _ := expected.Get(c.key)
			a, _ := actual.Get(c.key)
			if c.key == "stdout" {
				if e.Str() != a.Str() {
					r := LocateIn(jsonv.StringValue(e.Str()), jsonv.StringValue(a.Str()), o)
					r.Channel = c.channel
					return r
				}
				continue
			}
			if !Same(e, a, o) {
				r := LocateIn(e, a, o)
				r.Channel = c.channel
				return r
			}
		}
	}
	switch {
	case hasEOK && hasAOK:
		r := LocateIn(eOK, aOK, o)
		r.Channel = "return"
		return r
	case hasEErr && hasAErr:
		if ec, ac := ErrorClass(expected), ErrorClass(actual); ec != ac {
			return At{Channel: "throw", Path: ptr("$"), Kind: "error class", Context: &Context{Expected: ec, Actual: ac}}
		}
		r := LocateIn(eErr, aErr, o)
		r.Channel = "throw"
		return r
	case (hasEOK || hasEErr) && (hasAOK || hasAErr):
		kind := func(ok bool) string {
			if ok {
				return "return"
			}
			return "throw"
		}
		return At{Channel: "return vs throw", Kind: "type", ExpectedType: kind(hasEOK), ActualType: kind(hasAOK)}
	}
	if _, ok := actual.Get("missing"); ok {
		return At{Channel: "return", Kind: "no response"}
	}
	r := LocateIn(expected, actual, o)
	r.Channel = "return"
	return r
}

// Group is a difference many cases share: the same function, channel, path (indices dropped)
// and kind.
type Group struct {
	ID      string      `json:"id"`
	Fn      string      `json:"fn,omitempty"`
	Channel string      `json:"channel"`
	Path    *string     `json:"path,omitempty"`
	Kind    string      `json:"kind"`
	Cases   int         `json:"cases"`
	Example jsonv.Value `json:"example"`
	// First is the position of the example among the mismatches Groups was given.
	First int `json:"-"`
}

// Label is `count: return $ (value)`.
func (g Group) Label() string {
	out := ""
	if g.Fn != "" {
		out = g.Fn + ": "
	}
	out += g.Channel
	if g.Path != nil {
		out += " " + *g.Path
	}
	return out + " (" + g.Kind + ")"
}

// WithoutIndices is `$.items[2].name` as `$.items[].name`; digits inside a quoted key stay.
func WithoutIndices(path string) string {
	var b strings.Builder
	quoted, escaped := false, false
	rs := []rune(path)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		b.WriteRune(c)
		switch {
		case quoted && escaped:
			escaped = false
		case quoted && c == '\\':
			escaped = true
		case quoted && c == '"':
			quoted = false
		case !quoted && c == '"':
			quoted = true
		case !quoted && c == '[' && i+1 < len(rs) && unicode.IsDigit(rs[i+1]):
			for i+1 < len(rs) && unicode.IsDigit(rs[i+1]) {
				i++
			}
		}
	}
	return b.String()
}

func fnv(b []byte) uint64 {
	h := uint64(0xcbf29ce484222325)
	for _, c := range b {
		h ^= uint64(c)
		h *= 0x100000001b3
	}
	return h
}

// GroupID is the short stable id of a difference.
func GroupID(fn string, at At, path string) string {
	key := fn + "\x00" + at.Channel + "\x00" + path + "\x00" + at.Kind
	return fmt.Sprintf("%016x", fnv([]byte(key)))[:8]
}

// Located is one mismatch with where it starts.
type Located struct {
	Fn      string
	At      At
	Example jsonv.Value
}

// Groups are the distinct differences among mismatches, most cases first.
func Groups(ms []Located) []Group {
	var out []Group
	index := map[string]int{}
	for n, m := range ms {
		var path *string
		if m.At.Path != nil {
			path = ptr(WithoutIndices(*m.At.Path))
		}
		p := ""
		if path != nil {
			p = *path
		}
		id := GroupID(m.Fn, m.At, p)
		if i, ok := index[id]; ok {
			out[i].Cases++
			continue
		}
		index[id] = len(out)
		out = append(out, Group{ID: id, Fn: m.Fn, Channel: m.At.Channel, Path: path, Kind: m.At.Kind, Cases: 1, Example: m.Example, First: n})
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Cases > out[j].Cases })
	return out
}

func canonical(v jsonv.Value) jsonv.Value {
	switch v.Kind() {
	case jsonv.Object:
		members := append([]jsonv.Member(nil), v.Members()...)
		sort.SliceStable(members, func(i, j int) bool { return members[i].Key < members[j].Key })
		for i := range members {
			members[i].Value = canonical(members[i].Value)
		}
		return jsonv.ObjectValue(members...)
	case jsonv.Array:
		items := make([]jsonv.Value, len(v.Items()))
		for i, x := range v.Items() {
			items[i] = canonical(x)
		}
		return jsonv.ArrayValue(items...)
	}
	return v
}

// Hash is FNV-64 of the value's JSON with sorted keys.
func Hash(v jsonv.Value) string { return fmt.Sprintf("%016x", fnv([]byte(canonical(v).String()))) }

// RedactPath replaces every quoted key of a path with its hash.
func RedactPath(path string) string {
	var b strings.Builder
	rest := path
	for {
		at := strings.Index(rest, `["`)
		if at < 0 {
			break
		}
		b.WriteString(rest[:at])
		end := closingQuote(rest[at+2:])
		if end < 0 {
			b.WriteString(rest[at:])
			rest = ""
			break
		}
		lit := rest[at+1 : at+2+end+1]
		key, err := strconv.Unquote(lit)
		if err != nil {
			key = lit
		}
		fmt.Fprintf(&b, `["#%s"`, Hash(jsonv.StringValue(key)))
		rest = rest[at+2+end+1:]
	}
	b.WriteString(rest)
	return b.String()
}

func closingQuote(s string) int {
	escaped := false
	for i, c := range s {
		switch {
		case escaped:
			escaped = false
		case c == '\\':
			escaped = true
		case c == '"':
			return i
		}
	}
	return -1
}

// inner is a result's value: its `ok`, else its `error`, else the whole result.
func inner(result jsonv.Value) jsonv.Value {
	if v, ok := result.Get("ok"); ok {
		return v
	}
	if v, ok := result.Get("error"); ok {
		return v
	}
	return result
}

// RedactMismatch is a mismatch as its shape: the function, a hash of the arguments, hashes of
// the results (strings, arrays and objects only: a small number or a boolean is too easy to
// guess from its hash) and where they part, without the context.
func RedactMismatch(fn string, args, expected, actual jsonv.Value, at At) jsonv.Value {
	members := []jsonv.Member{{Key: "fn", Value: jsonv.StringValue(fn)}, {Key: "case", Value: jsonv.StringValue(Hash(args))}}
	for _, side := range []struct {
		key string
		v   jsonv.Value
	}{{"expected_hash", expected}, {"actual_hash", actual}} {
		switch v := inner(side.v); v.Kind() {
		case jsonv.String, jsonv.Array, jsonv.Object:
			members = append(members, jsonv.Member{Key: side.key, Value: jsonv.StringValue(Hash(v))})
		}
	}
	at.Context = nil
	if at.Path != nil {
		at.Path = ptr(RedactPath(*at.Path))
	}
	members = append(members, jsonv.Member{Key: "at", Value: AtValue(at)})
	return jsonv.ObjectValue(members...)
}

// AtValue is At as a JSON object.
func AtValue(a At) jsonv.Value {
	m := []jsonv.Member{{Key: "channel", Value: jsonv.StringValue(a.Channel)}}
	if a.Path != nil {
		m = append(m, jsonv.Member{Key: "path", Value: jsonv.StringValue(*a.Path)})
	}
	m = append(m, jsonv.Member{Key: "kind", Value: jsonv.StringValue(a.Kind)})
	addInt := func(k string, p *int) {
		if p != nil {
			m = append(m, jsonv.Member{Key: k, Value: jsonv.IntValue(int64(*p))})
		}
	}
	addInt("line", a.Line)
	addInt("column", a.Column)
	if a.Offset != nil {
		m = append(m, jsonv.Member{Key: "offset", Value: jsonv.ObjectValue(
			jsonv.Member{Key: "char", Value: jsonv.IntValue(int64(a.Offset.Char))},
			jsonv.Member{Key: "byte", Value: jsonv.IntValue(int64(a.Offset.Byte))})})
	}
	if a.ExpectedType != "" {
		m = append(m, jsonv.Member{Key: "expected_type", Value: jsonv.StringValue(a.ExpectedType)})
	}
	if a.ActualType != "" {
		m = append(m, jsonv.Member{Key: "actual_type", Value: jsonv.StringValue(a.ActualType)})
	}
	addInt("expected_len", a.ExpectedLen)
	addInt("actual_len", a.ActualLen)
	if a.Context != nil {
		m = append(m, jsonv.Member{Key: "context", Value: jsonv.ObjectValue(
			jsonv.Member{Key: "expected", Value: jsonv.StringValue(a.Context.Expected)},
			jsonv.Member{Key: "actual", Value: jsonv.StringValue(a.Context.Actual)})})
	}
	return jsonv.ObjectValue(m...)
}

// Options are the loosenings a recording allows.
type Options struct {
	// FloatTolerance lets two floats match when they differ by at most this times the larger
	// magnitude (absolute below 1). Integers, strings and structure still match exactly.
	FloatTolerance float64
	// IgnoreKeyOrder compares objects as sets of keys.
	IgnoreKeyOrder bool
	// Messages compares error messages as well as classes.
	Messages bool
}

// CheckTolerance refuses a tolerance that is not at least 0 and below 1.
func CheckTolerance(t float64) error {
	if math.IsNaN(t) || t < 0 || t >= 1 {
		return fmt.Errorf("--float-tolerance must be at least 0 and below 1 (e.g. 1e-9), not %v", t)
	}
	return nil
}

// LargeTolerance is the largest tolerance that needs no explicit permission: floats from a port
// of numeric code differ by rounding, around 1e-9.
const LargeTolerance = 1e-6

func near(e, a, tol float64) bool {
	return math.Abs(e-a) <= tol*math.Max(math.Max(math.Abs(e), math.Abs(a)), 1)
}

func isFloatLiteral(lit string) bool { return strings.ContainsAny(lit, ".eE") }

// isFloatMarker is whether v is the wire's {"$float": "<repr>"}: a Python float with an integral
// value, or one from 2^53 up, which a JSON number would not keep apart from an int
// (docs/wire.md).
func isFloatMarker(v jsonv.Value) bool {
	if v.Kind() != jsonv.Object || len(v.Members()) != 1 {
		return false
	}
	inner, ok := v.Get("$float")
	return ok && inner.Kind() == jsonv.String
}

// numeric is v as a float, and whether it is one: a number, or a $float marker.
func numeric(v jsonv.Value) (f float64, isFloat, ok bool) {
	if isFloatMarker(v) {
		inner, _ := v.Get("$float")
		f, err := strconv.ParseFloat(inner.Str(), 64)
		return f, true, err == nil
	}
	if v.Kind() != jsonv.Number {
		return 0, false, false
	}
	f, ok = v.Float()
	return f, isFloatLiteral(v.Literal()), ok
}

// sameFloat compares two values one of which is a $float marker, under a tolerance: the
// reference's tolerance compares every f64, and on its wire these are plain numbers. An int and
// a float of one value stay a formatting difference, as Same says for plain numbers.
func sameFloat(expected, actual jsonv.Value, tol float64) bool {
	if jsonv.Equal(expected, actual) {
		return true
	}
	x, xFloat, okX := numeric(expected)
	y, yFloat, okY := numeric(actual)
	return okX && okY && (xFloat || yFloat) && x != y && near(x, y, tol)
}

// Same reports whether a port's value matches the recorded one: equal, with floats within the
// tolerance and objects in any key order when the options say so. The same value written
// differently (`3` and `3.0`) is a formatting difference, not rounding, and never passes on
// tolerance alone.
func Same(expected, actual jsonv.Value, o Options) bool {
	if o.FloatTolerance != 0 && (isFloatMarker(expected) || isFloatMarker(actual)) {
		return sameFloat(expected, actual, o.FloatTolerance)
	}
	if expected.Kind() != actual.Kind() {
		return false
	}
	switch expected.Kind() {
	case jsonv.Number:
		if jsonv.Equal(expected, actual) {
			return true
		}
		if o.FloatTolerance == 0 || (!isFloatLiteral(expected.Literal()) && !isFloatLiteral(actual.Literal())) {
			return false
		}
		x, okX := expected.Float()
		y, okY := actual.Float()
		return okX && okY && x != y && near(x, y, o.FloatTolerance)
	case jsonv.Array:
		e, a := expected.Items(), actual.Items()
		if len(e) != len(a) {
			return false
		}
		for i := range e {
			if !Same(e[i], a[i], o) {
				return false
			}
		}
		return true
	case jsonv.Object:
		e, a := expected.Members(), actual.Members()
		if len(e) != len(a) {
			return false
		}
		for i, m := range e {
			if !o.IgnoreKeyOrder && a[i].Key != m.Key {
				return false
			}
			other, ok := actual.Get(m.Key)
			if !ok || !Same(m.Value, other, o) {
				return false
			}
		}
		return true
	}
	return jsonv.Equal(expected, actual)
}
