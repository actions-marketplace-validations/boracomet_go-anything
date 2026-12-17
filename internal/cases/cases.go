// Package cases reads what a recording holds (cases.jsonl): per function or class, how many
// cases, how many threw and what they threw, where each case came from and what kinds of values
// it passed. Ported from rust-anything's src/cases.rs (MIT), adapted to this port's recording:
// it never prints argument or result values, only their kinds and counts, so there is nothing to
// redact beyond the first line of an error message, cut to messageChars.
package cases

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
)

const (
	topErrors    = 3
	minCases     = 5
	messageChars = 120
	// maxLine bounds one recorded line: a longer one is a corrupt file, not a case.
	maxLine = 256 << 20
)

// Case is one parsed line of cases.jsonl and the 1-based line it came from.
type Case struct {
	Line  int
	Value jsonv.Value
	raw   string
}

type ErrorCount struct {
	Error string `json:"error"`
	Cases int    `json:"cases"`
}

type Summary struct {
	Name      string         `json:"name"`
	Cases     int            `json:"cases"`
	Threw     int            `json:"threw"`
	TopErrors []ErrorCount   `json:"top_errors"`
	Sources   map[string]int `json:"sources,omitempty"`
}

type Placed struct {
	Args    int `json:"args"`
	Results int `json:"results"`
}

type Stats struct {
	Name      string            `json:"name"`
	Kind      string            `json:"kind"`
	Cases     int               `json:"cases"`
	Threw     int               `json:"threw"`
	Args      []map[string]int  `json:"args"`
	Items     []map[string]int  `json:"items"`
	Results   map[string]int    `json:"results"`
	Errors    map[string]int    `json:"errors"`
	TopErrors []ErrorCount      `json:"top_errors"`
	Markers   map[string]Placed `json:"markers"`
	Methods   map[string]int    `json:"methods,omitempty"`
	Sources   map[string]int    `json:"sources,omitempty"`
}

// Report is the machine-readable answer of `cases`.
type Report struct {
	Cases     int       `json:"cases"`
	Functions []Summary `json:"functions"`
	Warnings  []string  `json:"warnings"`
	Stats     []Stats   `json:"stats,omitempty"`
}

// Read parses the recording of a module folder.
func Read(moduleDir string) ([]Case, error) {
	path := filepath.Join(moduleDir, core.CasesFile)
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no %s in %s (run `%s record` first)", core.CasesFile, moduleDir, core.Name)
		}
		return nil, err
	}
	return parse(path, data)
}

func parse(path string, data []byte) ([]Case, error) {
	var out []Case
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 0, 1<<20), maxLine)
	for n := 1; sc.Scan(); n++ {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		v, err := jsonv.Parse([]byte(line))
		if err != nil || v.Kind() != jsonv.Object {
			if err == nil {
				err = fmt.Errorf("a case is a JSON object, got %s", v.Kind())
			}
			return nil, fmt.Errorf("%s:%d: %w", path, n, err)
		}
		out = append(out, Case{Line: n, Value: v, raw: line})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return out, nil
}

func str(v jsonv.Value, key string) (string, bool) {
	x, ok := v.Get(key)
	if !ok || x.Kind() != jsonv.String {
		return "", false
	}
	return x.Str(), true
}

// owner is the class or function a line belongs to.
func owner(v jsonv.Value) (name string, class bool) {
	if c, ok := str(v, "class"); ok {
		return c, true
	}
	if f, ok := str(v, "fn"); ok {
		return f, false
	}
	return "?", false
}

func errorOf(v jsonv.Value) (string, bool) {
	x, ok := v.Get("error")
	if !ok {
		return "", false
	}
	msg := x.String()
	if x.Kind() == jsonv.String {
		msg = x.Str()
	}
	if t, ok := str(v, "error_type"); ok && !strings.HasPrefix(msg, t) {
		msg = t + ": " + msg
	}
	return msg, true
}

func thrown(v jsonv.Value) (string, bool) {
	if e, ok := errorOf(v); ok {
		return e, true
	}
	if rs, ok := v.Get("results"); ok && rs.Kind() == jsonv.Array {
		for _, r := range rs.Items() {
			if e, ok := errorOf(r); ok {
				return e, true
			}
		}
	}
	return "", false
}

// cut keeps the first line of a message, at most messageChars characters.
func cut(text string) string {
	line, _, more := strings.Cut(text, "\n")
	if utf8.RuneCountInString(line) > messageChars {
		line = string([]rune(line)[:messageChars])
		more = true
	}
	if more {
		return line + "..."
	}
	return line
}

// SourceKind is where a case came from: the `from.source` it carries, else `unknown` (this
// port's record does not tag the cases it generates).
func SourceKind(v jsonv.Value) string {
	if from, ok := v.Get("from"); ok {
		if s, ok := str(from, "source"); ok {
			return s
		}
	}
	return "unknown"
}

func sortedErrors(m map[string]int, limit int) []ErrorCount {
	out := make([]ErrorCount, 0, len(m))
	for e, n := range m {
		out = append(out, ErrorCount{e, n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Cases != out[j].Cases {
			return out[i].Cases > out[j].Cases
		}
		return out[i].Error < out[j].Error
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

// Summaries counts per function or class, sorted by name.
func Summaries(cs []Case) []Summary {
	type acc struct {
		n       int
		errs    map[string]int
		sources map[string]int
	}
	by := map[string]*acc{}
	for _, c := range cs {
		name, _ := owner(c.Value)
		a := by[name]
		if a == nil {
			a = &acc{errs: map[string]int{}, sources: map[string]int{}}
			by[name] = a
		}
		a.n++
		a.sources[SourceKind(c.Value)]++
		if e, ok := thrown(c.Value); ok {
			a.errs[cut(e)]++
		}
	}
	names := make([]string, 0, len(by))
	for n := range by {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]Summary, 0, len(names))
	for _, n := range names {
		a := by[n]
		threw := 0
		for _, k := range a.errs {
			threw += k
		}
		out = append(out, Summary{Name: n, Cases: a.n, Threw: threw, TopErrors: sortedErrors(a.errs, topErrors), Sources: a.sources})
	}
	return out
}

func percent(part, whole int) string {
	if whole == 0 {
		return "0%"
	}
	return fmt.Sprintf("%.0f%%", float64(part)*100/float64(whole))
}

func counted(m map[string]int) string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if m[keys[i]] != m[keys[j]] {
			return m[keys[i]] > m[keys[j]]
		}
		return keys[i] < keys[j]
	})
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = fmt.Sprintf("%d %s", m[k], k)
	}
	return strings.Join(parts, ", ")
}

func noun(n int) string {
	if n == 1 {
		return "case"
	}
	return "cases"
}

// SummaryLines is the plain-text form of Summaries.
func SummaryLines(ss []Summary) []string {
	var lines []string
	for _, s := range ss {
		if s.Threw == 0 {
			lines = append(lines, fmt.Sprintf("  %s: %d %s, none threw", s.Name, s.Cases, noun(s.Cases)))
		} else {
			lines = append(lines, fmt.Sprintf("  %s: %d %s, %d threw (%s)", s.Name, s.Cases, noun(s.Cases), s.Threw, percent(s.Threw, s.Cases)))
		}
		for _, e := range s.TopErrors {
			lines = append(lines, fmt.Sprintf("    %d x %s", e.Cases, e.Error))
		}
		if len(s.Sources) > 0 && !(len(s.Sources) == 1 && s.Sources["unknown"] > 0) {
			lines = append(lines, "    from: "+counted(s.Sources))
		}
	}
	return lines
}

// Warnings names the functions whose recorded cases mostly threw.
func Warnings(ss []Summary) []string {
	out := []string{}
	for _, s := range ss {
		if s.Cases < minCases || s.Threw*3 <= s.Cases {
			continue
		}
		most := ""
		if len(s.TopErrors) > 0 {
			most = fmt.Sprintf(", most often `%s`", s.TopErrors[0].Error)
		}
		out = append(out, fmt.Sprintf("`%s` threw on %d of its %d recorded cases (%s)%s: the generated inputs probably do not fit its parameters, so its cases mostly check error paths. Give real inputs with --inputs, annotate the parameter types, or record the original's own tests with --from-tests",
			s.Name, s.Threw, s.Cases, percent(s.Threw, s.Cases), most))
	}
	return out
}

// marker is the key of a wire marker ({"$num": ...}): an object with one key that starts with $.
func marker(v jsonv.Value) (string, bool) {
	if v.Kind() != jsonv.Object || len(v.Members()) != 1 {
		return "", false
	}
	k := v.Members()[0].Key
	return k, strings.HasPrefix(k, "$")
}

func kind(v jsonv.Value) string {
	if m, ok := marker(v); ok {
		return m
	}
	switch v.Kind() {
	case jsonv.Null:
		return "null"
	case jsonv.Bool:
		return "boolean"
	case jsonv.Number:
		if _, ok := v.Int(); ok {
			return "integer"
		}
		return "float"
	case jsonv.String:
		return "string"
	case jsonv.Array:
		return "array"
	}
	return "object"
}

func countMarkers(v jsonv.Value, found map[string]int) {
	if m, ok := marker(v); ok {
		found[m]++
		if m == "$object" {
			// The immediate object is escaped data; its values are still wire values.
			if inner := v.Members()[0].Value; inner.Kind() == jsonv.Object {
				for _, f := range inner.Members() {
					countMarkers(f.Value, found)
				}
				return
			}
		}
	}
	switch v.Kind() {
	case jsonv.Array:
		for _, x := range v.Items() {
			countMarkers(x, found)
		}
	case jsonv.Object:
		for _, f := range v.Members() {
			countMarkers(f.Value, found)
		}
	}
}

func errorClass(v jsonv.Value) (string, bool) {
	if _, ok := v.Get("error"); !ok {
		return "", false
	}
	if t, ok := str(v, "error_type"); ok {
		return t, true
	}
	return "error", true
}

func bump(ms *[]map[string]int, i int, k string) {
	for len(*ms) <= i {
		*ms = append(*ms, map[string]int{})
	}
	(*ms)[i][k]++
}

// ComputeStats adds, per function, the kinds of each argument and result, error classes and
// where codec markers appear.
func ComputeStats(cs []Case, ss []Summary) []Stats {
	sum := map[string]Summary{}
	for _, s := range ss {
		sum[s.Name] = s
	}
	by := map[string]*Stats{}
	for _, c := range cs {
		name, class := owner(c.Value)
		s := by[name]
		if s == nil {
			k := "function"
			if class {
				k = "class"
			}
			s = &Stats{Name: name, Kind: k, Cases: sum[name].Cases, Threw: sum[name].Threw,
				Args: []map[string]int{}, Items: []map[string]int{}, Results: map[string]int{}, Errors: map[string]int{},
				TopErrors: sum[name].TopErrors, Markers: map[string]Placed{}, Sources: sum[name].Sources}
			if s.TopErrors == nil {
				s.TopErrors = []ErrorCount{}
			}
			if class {
				s.Methods = map[string]int{}
			}
			by[name] = s
		}
		key := "args"
		if class {
			key = "ctor"
		}
		inArgs, inResults := map[string]int{}, map[string]int{}
		if args, ok := c.Value.Get(key); ok {
			for i, a := range args.Items() {
				bump(&s.Args, i, kind(a))
				for len(s.Items) < len(s.Args) {
					s.Items = append(s.Items, map[string]int{})
				}
				if a.Kind() == jsonv.Array {
					for _, it := range a.Items() {
						s.Items[i][kind(it)]++
					}
				}
				countMarkers(a, inArgs)
			}
		}
		if kw, ok := c.Value.Get("kwargs"); ok {
			countMarkers(kw, inArgs)
		}
		results := []jsonv.Value{c.Value}
		if class {
			results = nil
			if calls, ok := c.Value.Get("calls"); ok {
				for _, call := range calls.Items() {
					if m, ok := str(call, "method"); ok {
						s.Methods[m]++
					}
					if as, ok := call.Get("args"); ok {
						for _, a := range as.Items() {
							countMarkers(a, inArgs)
						}
					}
				}
			}
			if rs, ok := c.Value.Get("results"); ok {
				results = rs.Items()
			}
		}
		for _, r := range results {
			if cl, ok := errorClass(r); ok {
				s.Errors[cl]++
			} else if ok, has := r.Get("ok"); has {
				s.Results[kind(ok)]++
				countMarkers(ok, inResults)
			}
		}
		for m, n := range inArgs {
			p := s.Markers[m]
			p.Args += n
			s.Markers[m] = p
		}
		for m, n := range inResults {
			p := s.Markers[m]
			p.Results += n
			s.Markers[m] = p
		}
	}
	names := make([]string, 0, len(by))
	for n := range by {
		names = append(names, n)
	}
	sort.Strings(names)
	out := make([]Stats, len(names))
	for i, n := range names {
		out[i] = *by[n]
	}
	return out
}

// StatsLines is the plain-text form of ComputeStats.
func StatsLines(ss []Stats) []string {
	var lines []string
	for _, s := range ss {
		head := fmt.Sprintf("  %s (%s): %d %s", s.Name, s.Kind, s.Cases, noun(s.Cases))
		if s.Threw > 0 {
			head += fmt.Sprintf(", %d threw (%s)", s.Threw, percent(s.Threw, s.Cases))
		}
		lines = append(lines, head)
		for i, a := range s.Args {
			l := fmt.Sprintf("    arg %d: %s", i, counted(a))
			if i < len(s.Items) && len(s.Items[i]) > 0 {
				l += " (items: " + counted(s.Items[i]) + ")"
			}
			lines = append(lines, l)
		}
		if len(s.Results) > 0 {
			lines = append(lines, "    results: "+counted(s.Results))
		}
		if len(s.Errors) > 0 {
			lines = append(lines, "    errors: "+counted(s.Errors))
		}
		for _, e := range s.TopErrors {
			lines = append(lines, fmt.Sprintf("    %d x %s", e.Cases, e.Error))
		}
		if len(s.Methods) > 0 {
			lines = append(lines, "    methods: "+counted(s.Methods))
		}
		if len(s.Markers) > 0 {
			keys := make([]string, 0, len(s.Markers))
			for k := range s.Markers {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			parts := make([]string, len(keys))
			for i, k := range keys {
				parts[i] = fmt.Sprintf("%s (%d in args, %d in results)", k, s.Markers[k].Args, s.Markers[k].Results)
			}
			lines = append(lines, "    markers: "+strings.Join(parts, ", "))
		}
		if len(s.Sources) > 0 && !(len(s.Sources) == 1 && s.Sources["unknown"] > 0) {
			lines = append(lines, "    from: "+counted(s.Sources))
		}
	}
	return lines
}

// Build is the whole report for a recording.
func Build(cs []Case, withStats bool) Report {
	ss := Summaries(cs)
	r := Report{Cases: len(cs), Functions: ss, Warnings: Warnings(ss)}
	if r.Functions == nil {
		r.Functions = []Summary{}
	}
	if withStats {
		r.Stats = ComputeStats(cs, ss)
	}
	return r
}
