// Package coverage says which inputs a recording lacks: the shapes and the number of different
// values each parameter got, calls that repeat, functions that only threw, methods no scenario
// reached, the parts of a numeric interval no case falls in, and the constants the original
// compares with that no case hits. It is rust-anything's `coverage.rs` (the `coverage` command),
// with the last part added from internal/boundaries. It reads the recording and the original's
// source; nothing is replayed, and no argument value is printed.
//
// How many lines of the original the cases ran is another number: gate's `coverage` check.
package coverage

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
	"github.com/boracomet/go-anything/internal/state"
)

const (
	limitations = "Recorded inputs only. Distinct inputs include positional and keyword arguments in wire order. " +
		"Numeric intervals use binary64 and strict interiors. Marginal and pair counts cannot establish joint coverage, branch execution or parity."
	maxIntervals = 16
	// maxKeys bounds the hashes kept to count distinct values; maxDistinct the count of one.
	maxKeys     = 1_000_000
	maxDistinct = 65_536
)

// Interval is a numeric range the user cares about for one argument of a function.
type Interval struct {
	Function     string
	Index        int
	Lower, Upper float64
}

// ParseInterval reads FUNCTION:INDEX:LOWER:UPPER. The function's own name may hold colons.
func ParseInterval(text string) (Interval, error) {
	usage := fmt.Errorf("%q: expected FUNCTION:INDEX:LOWER:UPPER with a zero-based index and finite LOWER < UPPER", text)
	parts := strings.Split(text, ":")
	n := len(parts)
	if n < 4 {
		return Interval{}, usage
	}
	function := strings.Join(parts[:n-3], ":")
	index, err := strconv.ParseUint(parts[n-3], 10, 31)
	lower, lerr := strconv.ParseFloat(parts[n-2], 64)
	upper, uerr := strconv.ParseFloat(parts[n-1], 64)
	if err != nil || lerr != nil || uerr != nil || strings.TrimSpace(function) == "" || !finite(lower) || !finite(upper) || lower >= upper {
		return Interval{}, usage
	}
	return Interval{function, int(index), lower, upper}, nil
}

func finite(f float64) bool { return !math.IsNaN(f) && !math.IsInf(f, 0) }

// Report is what `coverage` prints.
type Report struct {
	Schema       string `json:"schema"`
	Scope        string `json:"scope"`
	Language     string `json:"language"`
	Limitations  string `json:"limitations"`
	Cases        int    `json:"cases"`
	Unrecognized int    `json:"unrecognized_cases"`
	// DistinctLimit is where a distinct count stops; DistinctCapped says one did.
	DistinctLimit  int         `json:"distinct_limit"`
	DistinctCapped bool        `json:"distinct_counts_capped"`
	Functions      []*Function `json:"functions"`
	Classes        []*Class    `json:"classes"`
	// Boundaries counts the constants the original compares a parameter with; Untested are the
	// ones no case hits exactly, where a `>` ported for a `>=` goes unseen.
	Boundaries int                  `json:"boundaries"`
	Untested   []recording.Untested `json:"untested_boundaries"`
	Findings   []Finding            `json:"findings"`
}

// Finding is one gap. Argument is the position of the parameter, nil for the whole export.
type Finding struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Export   string `json:"export"`
	Argument *int   `json:"argument"`
	Message  string `json:"message"`
}

// Function is the recorded calls of one export.
type Function struct {
	Name  string `json:"name"`
	Cases int    `json:"cases"`
	Threw int    `json:"threw"`
	// NotRerun counts C calls that crashed the original, which the port is not run on.
	NotRerun       int          `json:"not_rerun"`
	DistinctInputs int          `json:"distinct_inputs"`
	Parameters     []*Parameter `json:"parameters"`
	Intervals      []*Range     `json:"intervals"`
	Pairs          []*Pair      `json:"pairs"`
}

// Parameter is what one parameter was given, by shape; never a value.
type Parameter struct {
	Index    int            `json:"index"`
	Name     string         `json:"name"`
	Omitted  int            `json:"omitted"`
	Distinct int            `json:"distinct"`
	Shapes   map[string]int `json:"shapes"`
	rest     bool
	keyword  bool
}

// Range is how the values of one argument fall around an interval. Quarters splits the strict
// interior in four, in ascending order.
type Range struct {
	Argument               int     `json:"argument"`
	Lower                  float64 `json:"lower"`
	Upper                  float64 `json:"upper"`
	Omitted                int     `json:"omitted"`
	NonNumeric             int     `json:"non_numeric"`
	NonFinite              int     `json:"non_finite"`
	Below                  int     `json:"below"`
	AtLower                int     `json:"at_lower"`
	Interior               int     `json:"interior"`
	AtUpper                int     `json:"at_upper"`
	Above                  int     `json:"above"`
	Quarters               [4]int  `json:"quarters"`
	DistinctInteriorValues int     `json:"distinct_interior_values"`
	DistinctInteriorInputs int     `json:"distinct_interior_inputs"`
	FiniteReturnsInside    int     `json:"finite_returns_inside"`
	ThrewInside            int     `json:"threw_inside"`
	// InteriorWithOthers: this argument strictly inside and the other selected ones in range.
	InteriorWithOthers      int `json:"interior_with_others_in_range"`
	FiniteReturnsWithOthers int `json:"finite_returns_with_others_in_range"`
}

// Pair compares two selected arguments on the calls where both are in range.
type Pair struct {
	Left    int `json:"left"`
	Right   int `json:"right"`
	Less    int `json:"less"`
	Equal   int `json:"equal"`
	Greater int `json:"greater"`
}

// Class is the recorded scenarios of one class. A method counts when its constructor worked.
type Class struct {
	Name              string         `json:"name"`
	Cases             int            `json:"cases"`
	ConstructorErrors int            `json:"constructor_errors"`
	Methods           map[string]int `json:"methods"`
	UnrecognizedCalls int            `json:"unrecognized_calls"`
}

// counter counts distinct values up to a limit.
type counter struct {
	seen   map[[32]byte]bool
	limit  int
	capped bool
}

func (c *counter) add(metric, value string, n *int) {
	key := sha256.Sum256([]byte(metric + "\x00" + value))
	if *n == c.limit {
		c.capped = c.capped || !c.seen[key]
	} else if !c.seen[key] {
		c.seen[key] = true
		*n++
	}
}

// Audit reads the recording of a port module and reports its gaps.
func Audit(ctx context.Context, moduleDir string, intervals []Interval) (*Report, error) {
	moduleDir, err := filepath.Abs(moduleDir)
	if err != nil {
		return nil, err
	}
	m, err := core.ReadManifest(moduleDir)
	if err != nil {
		return nil, err
	}
	// The recording stays as it is until its last case is read.
	_, unlock, err := recording.LockRecording(ctx, moduleDir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return nil, err
	}
	root, err := m.OriginalRoot(moduleDir)
	if err != nil {
		return nil, err
	}
	return scan(m, cases, intervals, recording.FindBoundaries(m, root))
}

func scan(m *core.Manifest, cases []core.Case, intervals []Interval, found *recording.Boundaries) (*Report, error) {
	if len(m.Exports)+len(m.Classes) == 0 {
		return nil, errors.New("no bridged exports to audit")
	}
	r := &Report{Schema: state.Schema("coverage"), Scope: "recorded_inputs", Language: string(m.Language), Limitations: limitations,
		Functions: []*Function{}, Classes: []*Class{}, Untested: []recording.Untested{}, Findings: []Finding{}}
	functions, classes := map[string]*Function{}, map[string]*Class{}
	metrics := 0
	for _, e := range m.Exports {
		f := &Function{Name: e.Name, Parameters: []*Parameter{}, Intervals: []*Range{}, Pairs: []*Pair{}}
		for i, p := range e.Params {
			f.Parameters = append(f.Parameters, &Parameter{Index: i, Name: p.Name, Shapes: map[string]int{}, rest: p.Rest, keyword: p.KeywordOnly})
		}
		metrics += 1 + len(e.Params)
		functions[e.Name] = f
		r.Functions = append(r.Functions, f)
	}
	for _, i := range intervals {
		f := functions[i.Function]
		switch {
		case f == nil:
			return nil, fmt.Errorf("--interval %s: not a bridged function", i.Function)
		case i.Index >= len(f.Parameters):
			return nil, fmt.Errorf("--interval %s:%d: the function has %d recorded parameters, counted from 0", i.Function, i.Index, len(f.Parameters))
		case f.Parameters[i.Index].rest:
			return nil, fmt.Errorf("--interval %s:%d needs one value, not a rest parameter", i.Function, i.Index)
		case len(f.Intervals) == maxIntervals:
			return nil, fmt.Errorf("--interval %s: at most %d intervals per function", i.Function, maxIntervals)
		}
		for _, x := range f.Intervals {
			if x.Argument == i.Index {
				return nil, fmt.Errorf("--interval %s:%d: one interval per parameter", i.Function, i.Index)
			}
		}
		f.Intervals = append(f.Intervals, &Range{Argument: i.Index, Lower: i.Lower, Upper: i.Upper})
		metrics += 2
	}
	for _, f := range r.Functions {
		sort.Slice(f.Intervals, func(a, b int) bool { return f.Intervals[a].Argument < f.Intervals[b].Argument })
		for a := range f.Intervals {
			for b := a + 1; b < len(f.Intervals); b++ {
				f.Pairs = append(f.Pairs, &Pair{Left: f.Intervals[a].Argument, Right: f.Intervals[b].Argument})
			}
		}
	}
	for _, c := range m.Classes {
		k := &Class{Name: c.Name, Methods: map[string]int{}}
		for _, method := range c.Methods {
			k.Methods[method.Name] = 0
		}
		classes[c.Name] = k
		r.Classes = append(r.Classes, k)
	}
	counts := &counter{seen: map[[32]byte]bool{}, limit: max(1, min(maxKeys/max(metrics, 1), maxDistinct))}
	r.DistinctLimit = counts.limit
	for _, c := range cases {
		r.Cases++
		if f := functions[c.Fn]; f != nil && !c.IsScenario() {
			f.observe(m.Language, c, counts)
		} else if k := classes[c.Class]; k != nil && c.IsScenario() {
			k.observe(c)
		} else {
			r.Unrecognized++
		}
	}
	r.DistinctCapped = counts.capped
	if found != nil {
		missed, total := found.Untested(m, cases)
		r.Boundaries, r.Untested = total, append(r.Untested, missed...)
	}
	r.findGaps(m)
	return r, nil
}

// number is the value of a recorded number. Only the Python recorder writes `$float` (a whole
// float) and `$int` (an int outside 2^53): in another recording such an object is data.
func number(v jsonv.Value, lang core.Lang) (float64, bool) {
	if f, ok := v.Float(); ok {
		return f, true
	}
	members := v.Members()
	if len(members) != 1 {
		return 0, false
	}
	text := members[0].Value.Str()
	switch members[0].Key {
	case "$num":
		switch text {
		case "-0":
			return math.Copysign(0, -1), true
		case "NaN":
			return math.NaN(), true
		case "Infinity":
			return math.Inf(1), true
		case "-Infinity":
			return math.Inf(-1), true
		}
	case "$float":
		if f, err := strconv.ParseFloat(text, 64); lang == core.LangPython && err == nil && finite(f) && f == math.Trunc(f) {
			return f, true
		}
	case "$int":
		// Only an integer binary64 holds exactly: a rounded one would be counted where it is not.
		if f, err := strconv.ParseFloat(text, 64); lang == core.LangPython && err == nil && strconv.FormatFloat(f, 'f', 0, 64) == text && text != "-0" {
			return f, true
		}
	}
	return 0, false
}

// shape is one of a fixed set of words: an unusual key or marker may be private data and never
// becomes a label.
func shape(v jsonv.Value, lang core.Lang) string {
	if n, ok := number(v, lang); ok {
		whole := n == math.Trunc(n)
		switch {
		case !finite(n):
			return "non_finite"
		case n == 0 && math.Signbit(n):
			return "negative_zero"
		case n == 0:
			return "zero"
		case n < 0 && whole:
			return "negative_integer"
		case n < 0:
			return "negative_fractional"
		case whole:
			return "positive_integer"
		}
		return "positive_fractional"
	}
	switch v.Kind() {
	case jsonv.Null:
		return "null"
	case jsonv.Bool:
		return "boolean"
	case jsonv.Number:
		return "number"
	case jsonv.String:
		if v.Str() == "" {
			return "empty_string"
		}
		return "string"
	case jsonv.Array:
		return arrayShape(len(v.Items()))
	}
	m := v.Members()
	switch {
	case len(m) == 0:
		return "empty_object"
	case len(m) == 1 && m[0].Key == "$undefined" && m[0].Value.Bool():
		return "undefined"
	case len(m) == 1 && strings.HasPrefix(m[0].Key, "$"):
		return "marker"
	}
	return "object"
}

func arrayShape(n int) string {
	switch n {
	case 0:
		return "empty_array"
	case 1:
		return "singleton_array"
	}
	return "multi_array"
}

func (p *Parameter) argument(c core.Case) (jsonv.Value, bool) {
	if !p.keyword && p.Index < len(c.Args) {
		return c.Args[p.Index], true
	}
	if c.Kwargs != nil {
		return c.Kwargs.Get(p.Name)
	}
	return jsonv.Value{}, false
}

func (f *Function) observe(lang core.Lang, c core.Case, counts *counter) {
	f.Cases++
	threw := c.OK == nil
	if threw {
		f.Threw++
	}
	if lang == core.LangC && c.Error != nil && strings.HasPrefix(*c.Error, "crash:") {
		f.NotRerun++
	}
	input := jsonv.ArrayValue(c.Args...).String()
	if c.Kwargs != nil && len(c.Kwargs.Members()) > 0 {
		input += c.Kwargs.String()
	}
	counts.add(f.Name+"\x00inputs", input, &f.DistinctInputs)
	for _, p := range f.Parameters {
		var value, kind string
		if p.rest {
			tail := c.Args[min(p.Index, len(c.Args)):]
			value, kind = jsonv.ArrayValue(tail...).String(), arrayShape(len(tail))
		} else if v, ok := p.argument(c); ok {
			value, kind = v.String(), shape(v, lang)
		} else {
			p.Omitted++
			continue
		}
		counts.add(fmt.Sprintf("%s\x00arg%d", f.Name, p.Index), value, &p.Distinct)
		p.Shapes[kind]++
	}
	if len(f.Intervals) == 0 {
		return
	}
	values := make([]float64, len(f.Intervals))
	in := make([]bool, len(f.Intervals))
	all := true
	for i, r := range f.Intervals {
		v, given := f.Parameters[r.Argument].argument(c)
		values[i], in[i] = r.observe(v, given, lang)
		all = all && in[i]
	}
	returns := false
	if c.OK != nil {
		result := *c.OK
		if lang == core.LangC { // a call that writes through pointers wraps its return value
			if inner, ok := result.Get("return"); ok {
				result = inner
			}
		}
		n, ok := number(result, lang)
		returns = ok && finite(n)
	}
	for i, r := range f.Intervals {
		if !in[i] || values[i] <= r.Lower || values[i] >= r.Upper {
			continue
		}
		counts.add(fmt.Sprintf("%s\x00value%d", f.Name, i), strconv.FormatFloat(values[i]+0, 'g', -1, 64), &r.DistinctInteriorValues)
		counts.add(fmt.Sprintf("%s\x00input%d", f.Name, i), input, &r.DistinctInteriorInputs)
		for n, yes := range map[*int]bool{&r.ThrewInside: threw, &r.FiniteReturnsInside: returns, &r.InteriorWithOthers: all, &r.FiniteReturnsWithOthers: all && returns} {
			if yes {
				*n++
			}
		}
	}
	k := 0
	for a := range f.Intervals {
		for b := a + 1; b < len(f.Intervals); b++ {
			p := f.Pairs[k]
			k++
			if !in[a] || !in[b] {
				continue
			}
			switch {
			case values[a] < values[b]:
				p.Less++
			case values[a] > values[b]:
				p.Greater++
			default:
				p.Equal++
			}
		}
	}
}

func (r *Range) edges() [5]float64 {
	mid := func(a, b float64) float64 { return a/2 + b/2 } // a+b can overflow
	m := mid(r.Lower, r.Upper)
	return [5]float64{r.Lower, mid(r.Lower, m), m, mid(m, r.Upper), r.Upper}
}

// observe counts a value; in is true when it lies in the closed interval.
func (r *Range) observe(v jsonv.Value, given bool, lang core.Lang) (n float64, in bool) {
	if !given {
		r.Omitted++
		return 0, false
	}
	n, ok := number(v, lang)
	switch {
	case !ok:
		r.NonNumeric++
		return 0, false
	case !finite(n):
		r.NonFinite++
		return 0, false
	case n < r.Lower:
		r.Below++
		return n, false
	case n > r.Upper:
		r.Above++
		return n, false
	case n == r.Lower:
		r.AtLower++
	case n == r.Upper:
		r.AtUpper++
	default:
		r.Interior++
		e, q := r.edges(), 0
		for q < 3 && n >= e[q+1] {
			q++
		}
		r.Quarters[q]++
	}
	return n, true
}

func (r *Range) thin() string {
	e := r.edges()
	for i, n := range r.Quarters {
		lo, hi := e[i], e[i+1]
		if n == 0 && math.Max(lo, math.Nextafter(r.Lower, math.Inf(1))) < hi {
			start := "["
			if lo == r.Lower {
				start = "("
			}
			return fmt.Sprintf("No interior samples in %s%v, %v). Probe that part of the range if valid.", start, lo, hi)
		}
	}
	total := r.Interior + r.Below + r.Above + r.AtLower + r.AtUpper
	if r.Interior*10 < total {
		return fmt.Sprintf("Only %d of %d finite inputs are interior. Check the units and add more interior examples.", r.Interior, total)
	}
	return ""
}

func (k *Class) observe(c core.Case) {
	k.Cases++
	if len(c.Results) > 0 {
		if _, failed := c.Results[0].Get("error"); failed {
			k.ConstructorErrors++
			return
		}
	}
	for _, call := range c.Calls {
		name, _ := call.Get("method")
		if _, ok := k.Methods[name.Str()]; ok {
			k.Methods[name.Str()]++
		} else {
			k.UnrecognizedCalls++
		}
	}
}

const (
	warning = "warning"
	info    = "info"
)

func (r *Report) findGaps(m *core.Manifest) {
	flag := func(export string, argument int, severity, code, message string) {
		f := Finding{Code: code, Severity: severity, Export: export, Message: message}
		if argument >= 0 {
			f.Argument = &argument
		}
		r.Findings = append(r.Findings, f)
	}
	if r.Unrecognized > 0 {
		flag("", -1, warning, "unrecognized_cases", fmt.Sprintf("%d cases name exports outside this manifest. Check that the recording belongs to this bridge.", r.Unrecognized))
	}
	for _, f := range r.Functions {
		switch {
		case f.Cases == 0:
			flag(f.Name, -1, warning, "missing_export", "No recorded calls. Record an ordinary input for this function.")
			continue
		case f.NotRerun == f.Cases:
			flag(f.Name, -1, warning, "no_replayable_cases", "The original crashed on every recorded call, so the port is run on none. Add a replayable input.")
			continue
		case f.Threw == f.Cases:
			flag(f.Name, -1, warning, "errors_only", "Every call threw. Include a successful call if possible.")
		}
		r.inputGaps(f, flag)
		for _, u := range r.Untested {
			if u.Fn != f.Name {
				continue
			}
			at := -1
			for _, p := range f.Parameters {
				if p.Name == u.Param {
					at = p.Index
				}
			}
			flag(f.Name, at, warning, "untested_boundary", fmt.Sprintf("The original compares %s with %s (%s:%d) and no case is exactly that. Record again, or add it with --inputs.", u.Subject, u.Value, u.File, u.Line))
		}
		f.intervalGaps(flag)
	}
	for _, c := range r.Classes {
		switch {
		case c.Cases == 0:
			flag(c.Name, -1, warning, "missing_export", "No recorded scenarios. Exercise the constructor and a method.")
		case c.ConstructorErrors == c.Cases:
			flag(c.Name, -1, warning, "errors_only", "Every constructor threw. Include a successful scenario if possible.")
		default:
			names := make([]string, 0, len(c.Methods))
			for name := range c.Methods {
				names = append(names, name)
			}
			sort.Strings(names)
			for _, name := range names {
				if c.Methods[name] == 0 {
					flag(c.Name, -1, info, "missing_method", "No scenario reached "+name+". Include it in a valid sequence.")
				}
			}
		}
	}
}

type flagger func(export string, argument int, severity, code, message string)

func (r *Report) inputGaps(f *Function, flag flagger) {
	if len(f.Parameters) == 0 {
		return
	}
	if f.DistinctInputs == 1 {
		flag(f.Name, -1, info, "thin_inputs", "Only one argument list. Try another valid input and a boundary.")
		return
	}
	if f.Cases < 5 {
		return
	}
	if f.DistinctInputs < r.DistinctLimit && f.DistinctInputs*10 <= f.Cases {
		flag(f.Name, -1, info, "thin_inputs", "At least 90% of calls repeat an argument list. Review whether more varied inputs are useful.")
	}
	for _, p := range f.Parameters {
		switch {
		case p.Omitted == f.Cases:
			flag(f.Name, p.Index, info, "omitted_argument", "This parameter is always omitted. Try supplying a value.")
		case p.Distinct <= 1 && p.Omitted == 0:
			flag(f.Name, p.Index, info, "constant_argument", "Only one supplied value. Vary it while holding other arguments fixed.")
		case len(p.Shapes) == 1 && p.Omitted == 0 && p.Shapes["string"]+p.Shapes["multi_array"]+p.Shapes["singleton_array"]+p.Shapes["object"] > 0:
			flag(f.Name, p.Index, info, "uniform_shape", "Only one nonempty shape. Include empty or different-sized inputs if supported.")
		}
	}
}

func (f *Function) intervalGaps(flag flagger) {
	for _, r := range f.Intervals {
		if r.Interior == 0 {
			flag(f.Name, r.Argument, warning, "no_interior", "No values strictly inside the selected interval. Check the units and add interior inputs if valid.")
		} else {
			if r.ThrewInside == r.Interior && f.Threw != f.Cases {
				flag(f.Name, r.Argument, warning, "interior_errors_only", "Every interior call threw. Try a valid combination of arguments.")
			}
			if reason := r.thin(); reason != "" {
				flag(f.Name, r.Argument, info, "thin_interior", reason)
			}
			if r.InteriorWithOthers*2 < r.Interior {
				flag(f.Name, r.Argument, info, "thin_joint", fmt.Sprintf("Only %d of %d interior calls meet all selected ranges. Add examples satisfying the ranges together.", r.InteriorWithOthers, r.Interior))
			}
		}
		if r.AtLower == 0 || r.AtUpper == 0 {
			flag(f.Name, r.Argument, info, "missing_boundary", "At least one endpoint is absent. Probe the boundary and its neighbors if valid.")
		}
	}
	k := 0
	for a := range f.Intervals {
		for b := a + 1; b < len(f.Intervals); b++ {
			p, left, right := f.Pairs[k], f.Intervals[a], f.Intervals[b]
			k++
			if p.Equal == 0 && p.Less+p.Greater >= 5 && math.Max(left.Lower, right.Lower) <= math.Min(left.Upper, right.Upper) {
				flag(f.Name, p.Left, info, "missing_equality", fmt.Sprintf("No in-range equality with argument %d. Add a tie if the inputs share units and equality is valid.", p.Right))
			}
		}
	}
}

// Text is the report for a person. The JSON also holds every parameter's shapes.
func Text(r *Report) string {
	var b strings.Builder
	say := func(format string, args ...any) { fmt.Fprintf(&b, format+"\n", args...) }
	say("%d cases, %d functions, %d classes", r.Cases, len(r.Functions), len(r.Classes))
	say("%s", r.Limitations)
	if r.DistinctCapped {
		say("Distinct counts at %d are lower bounds.", r.DistinctLimit)
	}
	for _, f := range r.Functions {
		say("%s: %d calls, %d distinct inputs, %d threw", f.Name, f.Cases, f.DistinctInputs, f.Threw)
		for _, x := range f.Intervals {
			say("  args[%d] (%v, %v): %d interior, %d distinct values, %d distinct inputs, %d finite returns", x.Argument, x.Lower, x.Upper,
				x.Interior, x.DistinctInteriorValues, x.DistinctInteriorInputs, x.FiniteReturnsInside)
			say("    %d lower / %d upper hits, %d outside, %d nonfinite, %d nonnumeric or omitted", x.AtLower, x.AtUpper, x.Below+x.Above, x.NonFinite, x.NonNumeric+x.Omitted)
			if len(f.Intervals) > 1 {
				say("    %d interior with all other arguments in their selected ranges, %d finite returns", x.InteriorWithOthers, x.FiniteReturnsWithOthers)
			}
		}
	}
	for _, c := range r.Classes {
		reached := 0
		for _, n := range c.Methods {
			if n > 0 {
				reached++
			}
		}
		say("%s: %d scenarios, %d constructor errors, %d of %d methods reached", c.Name, c.Cases, c.ConstructorErrors, reached, len(c.Methods))
	}
	if r.Boundaries > 0 {
		say("Compared constants: cases hit %d of the %d the original compares a parameter with", r.Boundaries-len(r.Untested), r.Boundaries)
	}
	for _, f := range r.Findings {
		at := ""
		if f.Argument != nil {
			at = fmt.Sprintf(" args[%d]", *f.Argument)
		}
		say("%s %s%s [%s] %s", f.Severity, f.Export, at, f.Code, f.Message)
	}
	return b.String()
}
