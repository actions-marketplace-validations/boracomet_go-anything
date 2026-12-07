// Package explore explores the states of a TS/JS or Python class the way a model checker explores
// a spec, with the original class as the spec (rust-anything's `explore.rs`, after
// [everystate](https://github.com/mattzcarey/everystate), rebuilt on the recording drivers).
//
// From each constructor argument list it calls every method, on small shared arguments, in every
// state found, breadth first, so each state is reached by its shortest call sequence. A state is
// the instance's own fields plus what every call answers there. Every transition is then recorded
// followed by the calls that tell the state it reaches from every other state found (the W-method
// of testing state machines), so a port that answers each call right but keeps the wrong state
// fails `diff`.
//
// The package runs nothing itself: Explore takes a Runner, which the harness gives it (the
// original's driver), so it has no dependency on the harness and the harness, `fuzz` and `gate`
// can all use it.
package explore

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

// SettingsFile is the file in the port module that sets arguments, ignored fields and bounds
// per class.
const SettingsFile = "explore.json"

var (
	defaultStrings = []string{"a", "b", "c"}
	defaultInts    = []int64{0, 1, 2}
	defaultFloats  = []float64{0, 1, 2}
	freshStrings   = []string{"a", "b", "c", "d", "x", "y", "z", "", "A", "ab", " ", "é"}
	freshInts      = []int64{-1, 0, 1, 2, 3, 4, 5, 7}
	freshFloats    = []float64{-1, 0, 0.5, 1, 1.5, 2, 3, 4}
)

const (
	unionValues    = 4
	callsPerMethod = 6
	ctorCount      = 3
	givenCount     = 8
	// MaxRuns is how many runs of the original one class's search may take.
	MaxRuns = 30_000
	// MaxScenarios is how many scenarios a class adds to the recording, transitions included.
	MaxScenarios = 10_000
	// CheckedStates is the most states whose transitions are followed by checking calls.
	CheckedStates = 2_000
	shownFields   = 96
	unset         = -1
)

// jsBuiltInErrors are the JS error classes a port can raise itself (as the harness compares
// them): any other class counts as Error.
var jsBuiltInErrors = map[string]bool{"Error": true, "TypeError": true, "RangeError": true, "SyntaxError": true,
	"ReferenceError": true, "URIError": true, "EvalError": true, "AggregateError": true}

// Bounds stop the search: at most States distinct states a class, and call sequences of at most
// Depth calls.
type Bounds struct {
	States int `json:"states"`
	Depth  int `json:"depth"`
}

// DefaultBounds are `--explore-states 100 --explore-depth 8`.
func DefaultBounds() Bounds { return Bounds{States: 100, Depth: 8} }

// Compare is how `diff` compares answers, so two states are told apart only by what `diff`
// would see.
type Compare struct {
	Messages       bool
	IgnoreKeyOrder bool
	FloatTolerance float64
	Python         bool
}

// CompareOf is the comparison a module's manifest saved.
func CompareOf(m *core.Manifest) Compare {
	return Compare{Messages: m.Messages, IgnoreKeyOrder: m.IgnoreKeyOrder, FloatTolerance: m.FloatTolerance,
		Python: m.Language == core.LangPython}
}

// answer is a step's answer as `diff` sees it: a value exactly (keys sorted when their order is
// ignored), an error by its class (and message with --messages).
func (c Compare) answer(a jsonv.Value) jsonv.Value {
	e, ok := a.Get("error")
	if !ok {
		v := exact(a)
		if c.IgnoreKeyOrder || c.FloatTolerance != 0 {
			return sorted(v)
		}
		return v
	}
	text := e.Str()
	class := ""
	if c.Python {
		class, _, _ = strings.Cut(text, ":")
	} else if t, ok := a.Get("error_type"); ok {
		class = "Error"
		if jsBuiltInErrors[t.Str()] {
			class = t.Str()
		}
	}
	members := []jsonv.Member{{Key: "error", Value: jsonv.StringValue(class)}}
	if c.Messages {
		members = append(members, jsonv.Member{Key: "message", Value: jsonv.StringValue(text)})
	}
	return jsonv.ObjectValue(members...)
}

func sorted(v jsonv.Value) jsonv.Value {
	switch v.Kind() {
	case jsonv.Array:
		items := make([]jsonv.Value, len(v.Items()))
		for i, x := range v.Items() {
			items[i] = sorted(x)
		}
		return jsonv.ArrayValue(items...)
	case jsonv.Object:
		members := make([]jsonv.Member, len(v.Members()))
		for i, m := range v.Members() {
			members[i] = jsonv.Member{Key: m.Key, Value: sorted(m.Value)}
		}
		sort.SliceStable(members, func(i, j int) bool { return members[i].Key < members[j].Key })
		return jsonv.ObjectValue(members...)
	}
	return v
}

// exact is v with every number written by its value (`1` and `1.0` are one), keys kept in order.
func exact(v jsonv.Value) jsonv.Value {
	switch v.Kind() {
	case jsonv.Number:
		if f, ok := v.Float(); ok && !math.IsInf(f, 0) {
			if n, err := jsonv.NumberLiteral(strconv.FormatFloat(f, 'g', -1, 64)); err == nil {
				return n
			}
		}
		return v
	case jsonv.Array:
		items := make([]jsonv.Value, len(v.Items()))
		for i, x := range v.Items() {
			items[i] = exact(x)
		}
		return jsonv.ArrayValue(items...)
	case jsonv.Object:
		members := make([]jsonv.Member, len(v.Members()))
		for i, m := range v.Members() {
			members[i] = jsonv.Member{Key: m.Key, Value: exact(m.Value)}
		}
		return jsonv.ObjectValue(members...)
	}
	return v
}

// Values are the small shared argument values the calls are made with.
type Values struct {
	Strings []string
	Ints    []int64
	Floats  []float64
	Seed    uint64
}

// DefaultValues are what `record` and `explore` use: "a", "b", "c"; 0, 1, 2; 0.0, 1.0, 2.0.
func DefaultValues() Values {
	return Values{Strings: defaultStrings, Ints: defaultInts, Floats: defaultFloats, Seed: 0x5EED}
}

// FreshValues are three values of each kind drawn from a seed, as every `fuzz` round and `gate`'s
// held-out check explore with.
func FreshValues(seed uint64) Values {
	rng := recording.NewRng(seed)
	return Values{Strings: someOf(freshStrings, rng), Ints: someOf(freshInts, rng), Floats: someOf(freshFloats, rng), Seed: seed}
}

func someOf[T any](from []T, rng *recording.Rng) []T {
	pool := append([]T(nil), from...)
	var out []T
	for len(out) < 3 && len(pool) > 0 {
		i := rng.Below(len(pool))
		out = append(out, pool[i])
		pool = append(pool[:i], pool[i+1:]...)
	}
	return out
}

// Call is one method call the search makes in every state.
type Call struct {
	Method string        `json:"method"`
	Args   []jsonv.Value `json:"args"`
}

func (c Call) key() string { return c.Method + "|" + jsonv.ArrayValue(c.Args...).String() }

// Domain is what the search calls: the constructor argument lists, the calls, and the fields left
// out of a state.
type Domain struct {
	Ctors  [][]jsonv.Value `json:"ctors"`
	Calls  []Call          `json:"calls"`
	Ignore []string        `json:"ignore,omitempty"`
}

// State is one state found: the constructor and the shortest call sequence that reach it, the
// instance's own fields there (when they could be read), what every call answers there, and the
// constructor's error when it threw.
type State struct {
	ID      int           `json:"id"`
	Ctor    int           `json:"ctor"`
	Path    []int         `json:"path"`
	Fields  *jsonv.Value  `json:"fields,omitempty"`
	Answers []jsonv.Value `json:"answers"`
	Failed  *jsonv.Value  `json:"failed,omitempty"`

	recorded []bool
}

// Transition is call Call made in state From; To is the state it reaches, nil when nobody looked
// (a bound stopped the search there, or the call could not be recorded).
type Transition struct {
	From int  `json:"from"`
	Call int  `json:"call"`
	To   *int `json:"to"`
}

// Bound names what stopped a search.
type Bound string

const (
	BoundStates Bound = "states"
	BoundDepth  Bound = "depth"
	BoundRuns   Bound = "runs"
)

// Graph is one class's state graph.
type Graph struct {
	Class       string       `json:"class"`
	Bounds      Bounds       `json:"bounds"`
	Domain      Domain       `json:"domain"`
	States      []State      `json:"states"`
	Transitions []Transition `json:"transitions"`
	Deepest     int          `json:"deepest"`
	StoppedBy   []Bound      `json:"stopped_by,omitempty"`
	Runs        int          `json:"runs"`
	Unrecorded  int          `json:"unrecorded"`

	// Compare is how `diff` compares answers; set before Scenarios or Summary.
	Compare Compare `json:"-"`
	plan    *plan
}

type run struct {
	ctor int
	path []int
}

type plan struct {
	runs    []run
	checked int
	capped  bool
	alike   int
	untaken int
}

// Summary is what `record` prints for a class and recorded-from.json keeps.
type Summary struct {
	Class       string  `json:"class"`
	States      int     `json:"states"`
	Transitions int     `json:"transitions"`
	Scenarios   int     `json:"scenarios"`
	Deepest     int     `json:"deepest"`
	Calls       int     `json:"calls"`
	Checked     int     `json:"checked"`
	Capped      bool    `json:"capped,omitempty"`
	StoppedBy   []Bound `json:"stopped_by,omitempty"`
	Unrecorded  int     `json:"unrecorded,omitempty"`
	Alike       int     `json:"alike,omitempty"`
	Untaken     int     `json:"untaken,omitempty"`
	Missing     int     `json:"missing,omitempty"`
	Bounds      Bounds  `json:"bounds"`
}

// ClassSettings is one class's entry of explore.json.
type ClassSettings struct {
	Ctor   [][]jsonv.Value            `json:"ctor"`
	Calls  map[string][][]jsonv.Value `json:"calls"`
	Ignore []string                   `json:"ignore"`
	States *int                       `json:"states"`
	Depth  *int                       `json:"depth"`
}

// Unsupported says why a unit's classes are not explored, "" when they are.
func Unsupported(lang core.Lang) string {
	if lang == core.LangTS || lang == core.LangPython {
		return ""
	}
	return fmt.Sprintf("state exploration runs for TS/JS and Python classes, and this unit is %s: its classes are recorded with random call sequences only", lang)
}

// Explorable are the classes of the unit that cross the bridge.
func Explorable(m *core.Manifest) []core.Class {
	var out []core.Class
	for _, c := range m.Classes {
		if c.Blocker == nil {
			out = append(out, c)
		}
	}
	return out
}

// LoadSettings reads explore.json in the module, refusing a class or method the unit does not
// have, an unknown key, and `"states": 0`. A missing file is no settings.
func LoadSettings(moduleDir string, classes []core.Class) (map[string]ClassSettings, error) {
	path := filepath.Join(moduleDir, SettingsFile)
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]ClassSettings{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", path, err)
	}
	shape := fmt.Sprintf(`%s: expected {"<Class>": {"ctor": [[..]], "calls": {"<method>": [[..]]}, "ignore": ["<field>"], "states": N, "depth": N}}`, path)
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil, fmt.Errorf("%s: %w", shape, err)
	}
	settings := map[string]ClassSettings{}
	names := make([]string, 0, len(raw))
	for name := range raw {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		dec := json.NewDecoder(strings.NewReader(string(raw[name])))
		dec.DisallowUnknownFields()
		var s ClassSettings
		if err := dec.Decode(&s); err != nil {
			return nil, fmt.Errorf("%s: %s: %w", shape, name, err)
		}
		var class *core.Class
		for i := range classes {
			if classes[i].Name == name {
				class = &classes[i]
			}
		}
		if class == nil {
			known := make([]string, 0, len(classes))
			for _, c := range classes {
				known = append(known, c.Name)
			}
			list := "none"
			if len(known) > 0 {
				list = strings.Join(known, ", ")
			}
			return nil, fmt.Errorf("%s: `%s` is not a class of this unit (its classes: %s)", path, name, list)
		}
		methods := make([]string, 0, len(s.Calls))
		for method := range s.Calls {
			methods = append(methods, method)
		}
		sort.Strings(methods)
		for _, method := range methods {
			found := false
			known := make([]string, 0, len(class.Methods))
			for _, m := range class.Methods {
				found = found || m.Name == method
				known = append(known, m.Name)
			}
			if !found {
				return nil, fmt.Errorf("%s: `%s` is not a method of %s (its methods: %s)", path, method, name, strings.Join(known, ", "))
			}
		}
		if s.States != nil && *s.States <= 0 {
			return nil, fmt.Errorf("%s: \"states\" for %s is %d; leave the class out of %s to use the default, or pass `--explore-states 0` to record to explore nothing", path, name, *s.States, SettingsFile)
		}
		if s.Depth != nil && *s.Depth < 0 {
			return nil, fmt.Errorf("%s: \"depth\" for %s is %d; it must be 0 or more", path, name, *s.Depth)
		}
		settings[name] = s
	}
	return settings, nil
}

// givenCalls are the constructor argument lists and calls of the `--inputs` scenarios of class.
func givenCalls(given []recording.Input, class string) ([][]jsonv.Value, []Call) {
	var ctors [][]jsonv.Value
	var calls []Call
	seenCtor, seenCall := map[string]bool{}, map[string]bool{}
	for _, in := range given {
		if in.Class != class {
			continue
		}
		if k := jsonv.ArrayValue(in.Ctor...).String(); !seenCtor[k] {
			seenCtor[k] = true
			ctors = append(ctors, in.Ctor)
		}
		for _, c := range in.Calls {
			method, ok1 := c.Get("method")
			args, ok2 := c.Get("args")
			if !ok1 || !ok2 || method.Kind() != jsonv.String || args.Kind() != jsonv.Array {
				continue
			}
			call := Call{Method: method.Str(), Args: args.Items()}
			if !seenCall[call.key()] {
				seenCall[call.key()] = true
				calls = append(calls, call)
			}
		}
	}
	return ctors, calls
}

// BuildDomain is what the search calls for a class: explore.json's lists as they are, else the
// `--inputs` ones first (eight at most) and small generated ones until there are three
// constructor argument lists and six argument lists a method.
func BuildDomain(class core.Class, types []recording.LocalType, settings *ClassSettings, given []recording.Input, values Values) Domain {
	gCtors, gCalls := givenCalls(given, class.Name)
	var d Domain
	if settings != nil && settings.Ctor != nil {
		d.Ctors = settings.Ctor
	} else {
		d.Ctors = merged(take(gCtors, givenCount), tuples(class.Constructor, types, ctorCount, values), ctorCount)
	}
	seen := map[string]bool{}
	for _, method := range class.Methods {
		var lists [][]jsonv.Value
		if settings != nil && settings.Calls[method.Name] != nil {
			lists = settings.Calls[method.Name]
		} else {
			var first [][]jsonv.Value
			for _, c := range gCalls {
				if c.Method == method.Name {
					first = append(first, c.Args)
				}
			}
			lists = merged(take(first, givenCount), tuples(method.Params, types, callsPerMethod, values), callsPerMethod)
		}
		for _, args := range lists {
			if args == nil {
				args = []jsonv.Value{}
			}
			call := Call{Method: method.Name, Args: args}
			if !seen[call.key()] {
				seen[call.key()] = true
				d.Calls = append(d.Calls, call)
			}
		}
	}
	if settings != nil {
		d.Ignore = settings.Ignore
	}
	return d
}

func take(lists [][]jsonv.Value, n int) [][]jsonv.Value {
	if len(lists) > n {
		return lists[:n]
	}
	return lists
}

func merged(first, generated [][]jsonv.Value, limit int) [][]jsonv.Value {
	room := max(limit, len(first))
	seen := map[string]bool{}
	for _, a := range first {
		seen[jsonv.ArrayValue(a...).String()] = true
	}
	for _, args := range generated {
		if len(first) >= room {
			break
		}
		if k := jsonv.ArrayValue(args...).String(); !seen[k] {
			seen[k] = true
			first = append(first, args)
		}
	}
	return first
}

// tuples are up to limit argument lists from each parameter's small values: first every value of
// each parameter once, side by side, then the product in order.
func tuples(params []core.Param, types []recording.LocalType, limit int, values Values) [][]jsonv.Value {
	var options [][]*jsonv.Value
	for _, p := range params {
		if !p.KeywordOnly {
			options = append(options, paramValues(p, types, values))
		}
	}
	if len(options) == 0 || limit == 0 {
		return [][]jsonv.Value{{}}
	}
	var out [][]jsonv.Value
	seen := map[string]bool{}
	add := func(picks []*jsonv.Value) {
		args := arguments(picks)
		if k := jsonv.ArrayValue(args...).String(); !seen[k] {
			seen[k] = true
			out = append(out, args)
		}
	}
	longest := 1
	for _, o := range options {
		longest = max(longest, len(o))
	}
	for i := range longest {
		picks := make([]*jsonv.Value, len(options))
		for k, o := range options {
			picks[k] = o[i%len(o)]
		}
		add(picks)
	}
	counter := make([]int, len(options))
product:
	for len(out) < limit {
		picks := make([]*jsonv.Value, len(options))
		for k, o := range options {
			picks[k] = o[counter[k]]
		}
		add(picks)
		k := len(options)
		for {
			if k == 0 {
				break product
			}
			k--
			counter[k]++
			if counter[k] < len(options[k]) {
				break
			}
			counter[k] = 0
		}
	}
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// arguments are the picks with trailing omitted ones left off, an omitted one before a given one
// passed as undefined.
func arguments(picks []*jsonv.Value) []jsonv.Value {
	keep := len(picks)
	for keep > 0 && picks[keep-1] == nil {
		keep--
	}
	out := make([]jsonv.Value, keep)
	for i, p := range picks[:keep] {
		if p == nil {
			out[i] = recording.Undefined()
		} else {
			out[i] = *p
		}
	}
	return out
}

func paramValues(p core.Param, types []recording.LocalType, values Values) []*jsonv.Value {
	var out []*jsonv.Value
	for _, v := range small(recording.ParseShape(p.TSType), types, 0, values) {
		out = append(out, &v)
	}
	if p.Optional || p.Rest || len(out) == 0 {
		out = append(out, nil)
	}
	return out
}

// small are the few values of a shape the search calls with.
func small(s recording.Shape, types []recording.LocalType, depth int, values Values) []jsonv.Value {
	var out []jsonv.Value
	switch s.Kind {
	case recording.ShStr:
		for _, v := range values.Strings {
			out = append(out, jsonv.StringValue(v))
		}
	case recording.ShNum:
		for _, v := range values.Floats {
			out = append(out, recording.Num(v))
		}
	case recording.ShInt:
		for _, v := range values.Ints {
			out = append(out, jsonv.IntValue(v))
		}
	case recording.ShBool:
		out = []jsonv.Value{jsonv.BoolValue(false), jsonv.BoolValue(true)}
	case recording.ShNull:
		out = []jsonv.Value{jsonv.NullValue()}
	case recording.ShUndefined:
		out = []jsonv.Value{recording.Undefined()}
	case recording.ShLitStr:
		out = []jsonv.Value{jsonv.StringValue(s.Str)}
	case recording.ShLitNum:
		out = []jsonv.Value{recording.Num(s.Num)}
	case recording.ShLitBool:
		out = []jsonv.Value{jsonv.BoolValue(s.Bool)}
	case recording.ShAny:
		for _, v := range values.Strings[:min(2, len(values.Strings))] {
			out = append(out, jsonv.StringValue(v))
		}
		if len(values.Ints) > 2 {
			out = append(out, jsonv.IntValue(values.Ints[2]))
		}
	case recording.ShUnion:
		for _, item := range s.Items {
			out = append(out, small(item, types, depth+1, values)...)
		}
		out = dedupe(out)
		if len(out) > unionValues {
			out = out[:unionValues]
		}
	case recording.ShArray:
		out = []jsonv.Value{jsonv.ArrayValue()}
		if first := small(*s.Elem, types, depth+1, values); len(first) > 0 {
			out = append(out, jsonv.ArrayValue(first[0]))
		}
	case recording.ShTuple:
		each := make([][]jsonv.Value, len(s.Items))
		for i, item := range s.Items {
			each[i] = small(item, types, depth+1, values)
		}
		pick := func(n int) (jsonv.Value, bool) {
			items := make([]jsonv.Value, len(each))
			for i, v := range each {
				if len(v) == 0 {
					return jsonv.Value{}, false
				}
				items[i] = v[min(n, len(v)-1)]
			}
			return jsonv.ArrayValue(items...), true
		}
		for n := range 2 {
			if v, ok := pick(n); ok {
				out = append(out, v)
			}
		}
	case recording.ShObject:
		type candidate struct {
			name     string
			optional bool
			options  []jsonv.Value
		}
		var candidates []candidate
		for _, p := range s.Props {
			candidates = append(candidates, candidate{p.Name, p.Optional, small(p.Shape, types, depth+1, values)})
		}
		object := func(n int, optional bool) (jsonv.Value, bool) {
			var members []jsonv.Member
			for _, c := range candidates {
				if c.optional && !optional {
					continue
				}
				if len(c.options) == 0 {
					return jsonv.Value{}, false
				}
				members = append(members, jsonv.Member{Key: c.name, Value: c.options[min(n, len(c.options)-1)]})
			}
			return jsonv.ObjectValue(members...), true
		}
		if v, ok := object(0, false); ok {
			out = append(out, v)
		}
		if v, ok := object(1, true); ok {
			out = append(out, v)
		}
	case recording.ShRef:
		if depth < 6 {
			out = small(recording.ResolveShapeIn(s.Str, s.Items, types), types, depth+1, values)
			break
		}
		fallthrough
	default:
		for i := range uint64(3) {
			out = append(out, recording.Shaped(s, types, recording.NewRng(values.Seed+i)))
		}
	}
	return dedupe(out)
}

func dedupe(vs []jsonv.Value) []jsonv.Value {
	seen := map[string]bool{}
	var out []jsonv.Value
	for _, v := range vs {
		if k := v.String(); !seen[k] {
			seen[k] = true
			out = append(out, v)
		}
	}
	return out
}

// Scenario is the input that constructs with ctor and makes the calls of path; with snapshot set,
// the driver also reports the instance's fields before call *snapshot.
func (d Domain) Scenario(class string, ctor int, path []int, snapshot *int) recording.Input {
	calls := make([]jsonv.Value, len(path))
	for i, c := range path {
		calls[i] = jsonv.ObjectValue(
			jsonv.Member{Key: "args", Value: jsonv.ArrayValue(d.Calls[c].Args...)},
			jsonv.Member{Key: "method", Value: jsonv.StringValue(d.Calls[c].Method)},
		)
	}
	in := recording.Input{Class: class, Ctor: append([]jsonv.Value{}, d.Ctors[ctor]...), Calls: calls}
	if snapshot != nil {
		at := *snapshot
		in.Snapshot = &at
		in.Ignore = d.Ignore
	}
	return in
}

// Line is what the original did on one scenario: each step's answer, the constructor first, and
// the fields at the snapshot (nil when none was asked for or they could not be read).
type Line struct {
	Results []jsonv.Value
	State   *jsonv.Value
}

// Runner runs scenarios on the original, one Line per input, nil for one it could not record (it
// timed out, ended the run, or its answer could not be encoded).
type Runner func(inputs []recording.Input) ([]*Line, error)

type pending struct {
	ctor int
	path []int
	via  *[2]int // the state and call it was reached by
}

func stateKey(failed, fields *jsonv.Value, answers []jsonv.Value) string {
	if failed != nil {
		return jsonv.ArrayValue(jsonv.StringValue("failed"), exact(*failed)).String()
	}
	f := jsonv.NullValue()
	if fields != nil {
		f = exact(*fields)
	}
	as := make([]jsonv.Value, len(answers))
	for i, a := range answers {
		as[i] = exact(a)
	}
	return jsonv.ArrayValue(f, jsonv.ArrayValue(as...)).String()
}

// Explore searches class's states breadth first, within the bounds.
func Explore(class string, d Domain, b Bounds, run Runner) (*Graph, error) {
	g := &Graph{Class: class, Bounds: b, Domain: d, States: []State{}, Transitions: []Transition{}}
	stop := func(bound Bound) {
		for _, s := range g.StoppedBy {
			if s == bound {
				return
			}
		}
		g.StoppedBy = append(g.StoppedBy, bound)
	}
	if b.States <= 0 || len(d.Ctors) == 0 {
		return g, nil
	}
	n := len(d.Calls)
	width := max(n, 1)
	index := map[string]int{}
	frontier := make([]pending, len(d.Ctors))
	for i := range d.Ctors {
		frontier[i] = pending{ctor: i, path: []int{}}
	}
	link := func(p pending, to *int) {
		if p.via != nil {
			g.Transitions = append(g.Transitions, Transition{From: p.via[0], Call: p.via[1], To: to})
		}
	}
	for depth := 0; len(frontier) > 0; depth++ {
		room := max(MaxRuns-g.Runs, 0) / width
		if len(frontier) > room {
			stop(BoundRuns)
			for _, p := range frontier[room:] {
				link(p, nil)
			}
			frontier = frontier[:room]
			if len(frontier) == 0 {
				break
			}
		}
		inputs := make([]recording.Input, 0, len(frontier)*width)
		for _, p := range frontier {
			at := len(p.path)
			if n == 0 {
				inputs = append(inputs, d.Scenario(class, p.ctor, p.path, &at))
				continue
			}
			for c := range n {
				path := append(append([]int{}, p.path...), c)
				var snapshot *int
				if c == 0 {
					snapshot = &at
				}
				inputs = append(inputs, d.Scenario(class, p.ctor, path, snapshot))
			}
		}
		lines, err := run(inputs)
		if err != nil {
			return nil, err
		}
		if len(lines) != len(inputs) {
			return nil, fmt.Errorf("state exploration of %s: %d cases run, %d results read back", class, len(inputs), len(lines))
		}
		g.Runs += len(inputs)
		var next []pending
		for i, p := range frontier {
			outs := lines[i*width : (i+1)*width]
			recorded := make([]bool, width)
			any := false
			for k, o := range outs {
				recorded[k] = o != nil
				any = any || o != nil
			}
			if !any {
				g.Unrecorded += width
				link(p, nil)
				continue
			}
			for _, r := range recorded {
				if !r {
					g.Unrecorded++
				}
			}
			var failed *jsonv.Value
			for _, o := range outs {
				if o != nil && len(o.Results) > 0 {
					if _, isErr := o.Results[0].Get("error"); isErr {
						f := o.Results[0]
						failed = &f
						break
					}
				}
			}
			var fields *jsonv.Value
			if outs[0] != nil && outs[0].State != nil && outs[0].State.Kind() != jsonv.Null {
				f := withoutFields(*outs[0].State, d.Ignore)
				fields = &f
			}
			answers := []jsonv.Value{}
			if n > 0 {
				answers = make([]jsonv.Value, n)
				for k, o := range outs {
					switch {
					case o == nil:
						answers[k] = jsonv.ObjectValue(jsonv.Member{Key: "$unrecorded", Value: jsonv.BoolValue(true)})
					case len(o.Results) > len(p.path)+1:
						answers[k] = o.Results[len(p.path)+1]
					default:
						answers[k] = jsonv.ObjectValue(jsonv.Member{Key: "$missing", Value: jsonv.BoolValue(true)})
					}
				}
			}
			key := stateKey(failed, fields, answers)
			if known, ok := index[key]; ok {
				link(p, &known)
				continue
			}
			if len(g.States) >= b.States {
				stop(BoundStates)
				link(p, nil)
				continue
			}
			id := len(g.States)
			index[key] = id
			link(p, &id)
			g.Deepest = max(g.Deepest, depth)
			expand := failed == nil && n > 0
			if expand && depth < b.Depth {
				for c := range n {
					if recorded[c] {
						via := [2]int{id, c}
						next = append(next, pending{ctor: p.ctor, path: append(append([]int{}, p.path...), c), via: &via})
					}
				}
			} else if expand {
				stop(BoundDepth)
				for c := range n {
					if recorded[c] {
						g.Transitions = append(g.Transitions, Transition{From: id, Call: c})
					}
				}
			}
			g.States = append(g.States, State{ID: id, Ctor: p.ctor, Path: p.path, Fields: fields, Answers: answers, Failed: failed, recorded: recorded})
		}
		frontier = next
	}
	return g, nil
}

// withoutFields leaves the ignored fields out of an object state (the drivers do too).
func withoutFields(v jsonv.Value, ignore []string) jsonv.Value {
	if v.Kind() != jsonv.Object || len(ignore) == 0 {
		return v
	}
	drop := map[string]bool{}
	for _, k := range ignore {
		drop[k] = true
	}
	var members []jsonv.Member
	for _, m := range v.Members() {
		if !drop[m.Key] {
			members = append(members, m)
		}
	}
	return jsonv.ObjectValue(members...)
}
