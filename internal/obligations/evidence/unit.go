package evidence

// The exports and the error paths, bound to the cases of the port modules.
//
// The link goes through the module's manifest, not through the `module` field of a case (which
// the recording does not keep): a module names the export `name` of the file `file`, and its
// cases `{"fn": "name"}` call it. `bridge` refuses a name defined twice in a unit, so within a
// module a name designates a single file.
//
// An error path is bound only by `error-message`: the statement must have the form "an error
// built with a simple literal as its only argument" (`throw new T('msg')`, `throw T('msg')`,
// `raise T("msg")`), and the recorded failure must carry exactly that message (equality, never
// inclusion), with the same type when the case notes it (`{"name","message"}` or
// `"Type: message"`). A computed message, a template, an escape, a second argument or a
// truncated statement cannot be read: the path stays without a case.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/obligations"
)

// candidateStatement is the maximum length, in characters, of the statement quoted in a
// candidate.
const candidateStatement = 80

// Thrown is what is read from a statement that throws: Simple (a type and a literal message)
// or Unreadable (with the reason).
type Thrown struct {
	Simple     bool
	Type       string
	Message    string
	Unreadable string
}

func unreadable(why string) Thrown { return Thrown{Unreadable: why} }

// ReadThrown reads `throw new T('msg')`, `throw T('msg')` or `raise T("msg")`, a final `;`
// allowed. Everything else is unreadable.
func ReadThrown(statement string) Thrown {
	s := strings.TrimSpace(statement)
	var rest string
	switch {
	case strings.HasPrefix(s, "throw"):
		rest = s[len("throw"):]
	case strings.HasPrefix(s, "raise"):
		rest = s[len("raise"):]
	default:
		return unreadable("not a throw or raise statement")
	}
	if rest == "" || !startsWithSpace(rest) {
		return unreadable("not a throw or raise statement")
	}
	rest = strings.TrimLeftFunc(rest, unicode.IsSpace)
	if r, ok := strings.CutPrefix(rest, "new"); ok && startsWithSpace(r) {
		rest = strings.TrimLeftFunc(r, unicode.IsSpace)
	}
	end := strings.IndexFunc(rest, func(c rune) bool {
		return !(unicode.IsLetter(c) || unicode.IsNumber(c) || c == '_' || c == '.' || c == '$')
	})
	if end < 0 {
		end = len(rest)
	}
	ty := rest[:end]
	args, ok := strings.CutPrefix(strings.TrimLeftFunc(rest[end:], unicode.IsSpace), "(")
	if !ok || ty == "" {
		return unreadable("not an error built with a message literal")
	}
	args = strings.TrimLeftFunc(args, unicode.IsSpace)
	if args == "" {
		return unreadable("a message that is not a plain string literal")
	}
	quote := args[0]
	switch quote {
	case '\'', '"':
	case '`':
		return unreadable("a template literal")
	default:
		return unreadable("a message that is not a plain string literal")
	}
	if strings.HasPrefix(args, strings.Repeat(string(quote), 3)) {
		return unreadable("a triple-quoted string")
	}
	body := args[1:]
	closeAt := strings.IndexByte(body, quote)
	if closeAt < 0 {
		return unreadable("an unterminated string")
	}
	message := body[:closeAt]
	if strings.Contains(message, `\`) {
		return unreadable("a string with an escape")
	}
	if message == "" {
		return unreadable("an empty message")
	}
	tail := strings.TrimSpace(body[closeAt+1:])
	if t, ok := strings.CutSuffix(tail, ";"); ok {
		tail = strings.TrimRightFunc(t, unicode.IsSpace)
	}
	if tail != ")" {
		return unreadable("more than a single message literal in the call")
	}
	return Thrown{Simple: true, Type: ty, Message: message}
}

func startsWithSpace(s string) bool {
	for _, c := range s {
		return unicode.IsSpace(c)
	}
	return false
}

// simpleName is the last component of a type (`errors.Bad` gives `Bad`): the name cases record.
func simpleName(ty string) string {
	if i := strings.LastIndexByte(ty, '.'); i >= 0 {
		return ty[i+1:]
	}
	return ty
}

// failure is an error of the original: the case that saw it, its type when noted, its message.
type failure struct {
	reference string
	ty        *string
	message   string
}

// seen is the failures that the cases of an owner recorded.
type seen struct {
	failures []failure
	// opaque is the cases that failed without the message being readable.
	opaque map[string]bool
}

type outcomeKind int

const (
	passed outcomeKind = iota
	failed
	opaque
)

type outcomeOf struct {
	kind    outcomeKind
	ty      *string
	message string
}

func strPtr(s string) *string { return &s }

// getStr is the string at `key` of an object value.
func getStr(v jsonv.Value, key string) (string, bool) {
	x, ok := v.Get(key)
	if !ok || x.Kind() != jsonv.String {
		return "", false
	}
	return x.Str(), true
}

func has(v jsonv.Value, key string) bool {
	if v.Kind() != jsonv.Object {
		return false
	}
	_, ok := v.Get(key)
	return ok
}

func getArray(v jsonv.Value, key string) ([]jsonv.Value, bool) {
	x, ok := v.Get(key)
	if !ok || x.Kind() != jsonv.Array {
		return nil, false
	}
	return x.Items(), true
}

// outcome is the recorded outcome. In Python, `error` is `"Type: message"`; in TypeScript, the
// message alone or `{"name","message"}`; elsewhere, the message and `error_type`.
func outcome(value jsonv.Value, python bool) outcomeOf {
	if has(value, "panic") {
		return outcomeOf{kind: opaque}
	}
	e, ok := value.Get("error")
	if !ok || value.Kind() != jsonv.Object {
		return outcomeOf{kind: passed}
	}
	switch e.Kind() {
	case jsonv.String:
		text := e.Str()
		if python {
			ty, message, ok := strings.Cut(text, ": ")
			if ok && ty != "" && !strings.ContainsFunc(ty, unicode.IsSpace) {
				return outcomeOf{kind: failed, ty: strPtr(ty), message: message}
			}
			return outcomeOf{kind: opaque}
		}
		var ty *string
		if t, ok := getStr(value, "error_type"); ok {
			ty = &t
		}
		return outcomeOf{kind: failed, ty: ty, message: text}
	case jsonv.Object:
		message, ok := getStr(e, "message")
		if !ok {
			return outcomeOf{kind: opaque}
		}
		var ty *string
		for _, k := range []string{"name", "type"} {
			if t, ok := getStr(e, k); ok {
				ty = &t
				break
			}
		}
		return outcomeOf{kind: failed, ty: ty, message: message}
	}
	return outcomeOf{kind: opaque}
}

type sibling struct {
	id        string
	thrown    Thrown
	statement string
}

type ownerKey struct{ file, owner string }

type unitIndex struct {
	crates []UnitModule
	// siblings is the error paths of the registry by (file, owner).
	siblings map[ownerKey][]sibling
	// python: Python cases record the error in the form `Type: message`.
	python bool
	// root is the repository, to read the names a file exports its functions under; "" follows no
	// other name than the function's own.
	root   string
	public map[string]map[string][]string
}

func newUnitIndex(crates []UnitModule, ledger *obligations.Ledger) *unitIndex {
	siblings := map[ownerKey][]sibling{}
	for _, o := range ledger.Obligations {
		if o.Family != obligations.ErrorPath {
			continue
		}
		statement := ""
		if o.Detail != nil {
			statement = *o.Detail
		}
		k := ownerKey{FileOf(o), o.Name}
		siblings[k] = append(siblings[k], sibling{id: o.ID, thrown: ReadThrown(statement), statement: statement})
	}
	return &unitIndex{crates: crates, siblings: siblings, python: ledger.Language == core.LangPython}
}

// covering is the modules whose unit covers the file.
func (x *unitIndex) covering(file string, unit *string) []*UnitModule {
	var out []*UnitModule
	for i := range x.crates {
		if covers(x.crates[i].Manifest.Unit, file, unit) {
			out = append(out, &x.crates[i])
		}
	}
	return out
}

type bridgedFn struct {
	crate *UnitModule
	fn    *core.Export
}

func (x *unitIndex) export(o obligations.Obligation) Verdict {
	file := FileOf(o)
	head, member, hasMember := strings.Cut(o.Name, ".")
	if !hasMember {
		head = o.Name
	}
	covering := x.covering(file, o.Unit)

	for _, c := range covering {
		for _, j := range c.Manifest.Kept {
			if sameFile(j.File, file) && (j.Name == o.Name || (hasMember && j.Name == head)) {
				return Uncovered("kept in the original, not bridged: "+j.Reason, strPtr(fnCandidate(o.Name, nil)))
			}
		}
	}

	// A function exported under this exact name.
	var bridged []bridgedFn
	for _, c := range covering {
		for i := range c.Manifest.Exports {
			f := &c.Manifest.Exports[i]
			if sameFile(f.File, file) && f.Name == o.Name {
				bridged = append(bridged, bridgedFn{c, f})
			}
		}
	}
	if len(bridged) > 0 {
		cases := set{}
		for _, b := range bridged {
			for _, line := range FnCaseLines(b.crate.Cases, o.Name) {
				cases[b.crate.Reference(line)] = true
			}
		}
		if len(cases) == 0 {
			return Uncovered(fmt.Sprintf("bridged in %s, but no recorded case calls `%s`", folders(bridged), o.Name),
				strPtr(fnCandidate(o.Name, bridged[0].fn)))
		}
		return Matched("unit-fn", cases)
	}

	if !hasMember {
		return x.class(o, covering, file)
	}
	method := member
	if method == "constructor" {
		return Uncovered("a constructor is not linked automatically: bind a case", strPtr(classCandidate(head, "<method>")))
	}
	classes := classesOf(covering, file, head)
	if len(classes) == 0 {
		return x.nowhere(o)
	}
	var entry *core.Export
	for i := range classes[0].class.Methods {
		m := &classes[0].class.Methods[i]
		if m.Name == method || m.Name == o.Name {
			entry = m
			break
		}
	}
	if entry == nil {
		return Uncovered("not a method the bridge lists (a getter, a setter, a field or an accessor): bind a case",
			strPtr(classCandidate(head, method)))
	}
	cases, unaligned := set{}, set{}
	for _, k := range classes {
		linedUp, off := MethodCaseLines(k.crate.Cases, head, method, entry.Name)
		for _, l := range linedUp {
			cases[k.crate.Reference(l)] = true
		}
		for _, l := range off {
			unaligned[k.crate.Reference(l)] = true
		}
	}
	if len(cases) > 0 {
		return Matched("unit-method", cases)
	}
	note := fmt.Sprintf("no recorded case calls `%s`", o.Name)
	if len(unaligned) > 0 {
		note = fmt.Sprintf("%s call it, but their recorded results do not line up with the calls (the constructor failed?)", Cite(unaligned))
	}
	return Uncovered(note, strPtr(classCandidate(head, method)))
}

// class: a name without a dot that is not a function.
func (x *unitIndex) class(o obligations.Obligation, covering []*UnitModule, file string) Verdict {
	classes := classesOf(covering, file, o.Name)
	if len(classes) == 0 {
		return x.nowhere(o)
	}
	cases := set{}
	for _, k := range classes {
		for _, l := range ClassCaseLines(k.crate.Cases, o.Name) {
			cases[k.crate.Reference(l)] = true
		}
	}
	if len(cases) == 0 {
		return Uncovered(fmt.Sprintf("no recorded case constructs `%s`", o.Name), strPtr(classCandidate(o.Name, "<method>")))
	}
	return Matched("unit-class", cases)
}

// nowhere: the export belongs to no module.
func (x *unitIndex) nowhere(o obligations.Obligation) Verdict {
	note := "not an export of any bridged unit: bridge it, or bind a case"
	if len(x.crates) == 0 {
		note = "no unit module under " + core.GoDir + "/ lists it: bridge the unit and record its cases"
	}
	return Uncovered(note, strPtr(fnCandidate(o.Name, nil)))
}

func (x *unitIndex) error(o obligations.Obligation) Verdict {
	file := FileOf(o)
	owner := o.Name
	statement := ""
	if o.Detail != nil {
		statement = *o.Detail
	}
	var candidate *string
	if owner != "(module)" {
		called, covering := owner, x.covering(file, o.Unit)
		if class, method, ok := strings.Cut(owner, "."); ok {
			called = x.className(covering, file, class) + "." + method
		} else if names := x.calledAs(covering, file, owner); len(names) > 0 {
			called = names[0]
		}
		candidate = strPtr(errorCandidate(called, statement))
	}
	uncovered := func(note string) Verdict { return Uncovered(note, candidate) }
	if owner == "(module)" {
		return uncovered("raised at module level, outside any function: bind a case")
	}
	t := ReadThrown(statement)
	if !t.Simple {
		return uncovered(fmt.Sprintf("the message is %s: bind a case", t.Unreadable))
	}
	literal := t.Message
	want := simpleName(t.Type)
	own := x.siblings[ownerKey{file, owner}]
	sn, note := x.failures(o, file, owner)
	if note != "" {
		return uncovered(note)
	}
	cases, ambiguous := set{}, set{}
	for _, f := range sn.failures {
		if f.message != literal || (f.ty != nil && *f.ty != want) {
			continue
		}
		rival := false
		for _, s := range own {
			if s.id != o.ID && competes(s, f, literal, want) {
				rival = true
				break
			}
		}
		if rival {
			ambiguous[f.reference] = true
		} else {
			cases[f.reference] = true
		}
	}
	if len(cases) > 0 {
		return Matched("error-message", cases)
	}
	switch {
	case len(ambiguous) > 0:
		note = fmt.Sprintf("%s fail with the same message as another error path of `%s` (same type, or a type the case does not record): bind a case", Cite(ambiguous), owner)
	case len(sn.failures) == 0 && len(sn.opaque) == 0:
		note = fmt.Sprintf("no recorded case of `%s` fails", owner)
	case len(sn.failures) == 0:
		note = fmt.Sprintf("the failures recorded for `%s` have a text the rule cannot read (%s): bind a case", owner, Cite(sn.opaque))
	default:
		note = fmt.Sprintf("no recorded failure of `%s` has exactly this message (`%s`) and this type (`%s`)", owner, literal, want)
	}
	return uncovered(note)
}

// failures is the recorded failures of the owner, or (as a non-empty note) why they cannot be
// read.
func (x *unitIndex) failures(o obligations.Obligation, file, owner string) (*seen, string) {
	covering := x.covering(file, o.Unit)
	out := &seen{opaque: map[string]bool{}}
	if class, method, ok := strings.Cut(owner, "."); ok {
		class = x.className(covering, file, class)
		classes := classesOf(covering, file, class)
		listed := false
		for _, k := range classes {
			for _, m := range k.class.Methods {
				if m.Name == method || m.Name == owner {
					listed = true
				}
			}
		}
		if !listed {
			return nil, fmt.Sprintf("`%s` is not a method of a class bridged from this file: bind a case", owner)
		}
		for _, k := range classes {
			for _, c := range k.crate.Cases {
				classFailures(k.crate, c.Line, c.Value, class, method, owner, x.python, out)
			}
		}
		return out, ""
	}
	names := x.calledAs(covering, file, owner)
	if len(names) == 0 {
		return nil, fmt.Sprintf("`%s` is not an exported function of a bridged unit: bind a case", owner)
	}
	for _, c := range covering {
		for _, k := range c.Cases {
			for _, name := range names {
				if isCall(k.Value, "fn", name) {
					recordOutcome(out, c.Reference(k.Line), k.Value, x.python)
				}
			}
		}
	}
	return out, ""
}

func recordOutcome(s *seen, reference string, value jsonv.Value, python bool) {
	switch oc := outcome(value, python); oc.kind {
	case failed:
		s.failures = append(s.failures, failure{reference: reference, ty: oc.ty, message: oc.message})
	case opaque:
		s.opaque[reference] = true
	}
}

// competes: could another path of the same owner have produced this failure?
func competes(rival sibling, f failure, literal, want string) bool {
	if rival.thrown.Simple {
		return rival.thrown.Message == literal && (f.ty == nil || simpleName(rival.thrown.Type) == want)
	}
	// A message that is not read could be any message: it competes when its written text
	// contains what this statement writes.
	return strings.Contains(rival.statement, literal)
}

func classFailures(c *UnitModule, line int, value jsonv.Value, class, method, full string, python bool, out *seen) {
	if !isCall(value, "class", class) || !aligned(value) {
		return
	}
	calls, ok1 := getArray(value, "calls")
	results, ok2 := getArray(value, "results")
	if !ok1 || !ok2 {
		return
	}
	for k := 1; k < len(results); k++ {
		named := false
		if k-1 < len(calls) {
			if m, ok := getStr(calls[k-1], "method"); ok && (m == method || m == full) {
				named = true
			}
		}
		if named {
			recordOutcome(out, c.Reference(line), results[k], python)
		}
	}
}

// FnCaseLines is the lines of the cases that call the function `name`: the `unit-fn` rule,
// without a registry, so that `gate` and the evidence decide "has a case" with the same code.
func FnCaseLines(cases []UnitCase, name string) []int {
	var out []int
	for _, c := range cases {
		if isCall(c.Value, "fn", name) {
			out = append(out, c.Line)
		}
	}
	return out
}

// ClassCaseLines is the lines of the cases that construct the class `name`: `unit-class`.
func ClassCaseLines(cases []UnitCase, name string) []int {
	var out []int
	for _, c := range cases {
		if isCall(c.Value, "class", name) {
			out = append(out, c.Line)
		}
	}
	return out
}

// MethodCaseLines is the lines of the cases of `class` that call `method` (or `entryName`, its
// full name) with results lined up with the calls, then those that call it without knowing which
// result is which: the `unit-method` rule.
func MethodCaseLines(cases []UnitCase, class, method, entryName string) (linedUp, off []int) {
	for _, c := range cases {
		if !isCall(c.Value, "class", class) || !callsMethod(c.Value, method, entryName) {
			continue
		}
		if aligned(c.Value) {
			linedUp = append(linedUp, c.Line)
		} else {
			off = append(off, c.Line)
		}
	}
	return linedUp, off
}

// Uncased is an export of the manifest that no recorded case exercises.
type Uncased struct {
	// ID is the id of the obligation (`export:<file>#<name>`).
	ID string
	// Name is the name of the export, `Class.method` for a method.
	Name string
}

// ExportsWithoutCase is the exports of the module (functions, classes and methods the manifest
// lists, apart from the kept ones) without a case in `cases`, judged by the evidence's rules.
func ExportsWithoutCase(m *core.Manifest, cases []UnitCase) []Uncased {
	var out []Uncased
	push := func(file, name string) {
		out = append(out, Uncased{ID: "export:" + strings.ReplaceAll(file, `\`, "/") + "#" + name, Name: name})
	}
	for _, f := range m.Exports {
		if len(FnCaseLines(cases, f.Name)) == 0 {
			push(f.File, f.Name)
		}
	}
	for _, class := range m.Classes {
		if len(ClassCaseLines(cases, class.Name)) == 0 {
			push(class.File, class.Name)
		}
		for _, meth := range class.Methods {
			method := strings.TrimPrefix(meth.Name, class.Name+".")
			if lined, _ := MethodCaseLines(cases, class.Name, method, meth.Name); len(lined) == 0 {
				push(class.File, class.Name+"."+method)
			}
		}
	}
	return out
}

// isCall: the case `key` (`fn` or `class`) names `name` and has a recorded result.
func isCall(value jsonv.Value, key, name string) bool {
	if s, ok := getStr(value, key); !ok || s != name {
		return false
	}
	if key == "fn" {
		return has(value, "ok") || has(value, "error") || has(value, "panic")
	}
	r, ok := getArray(value, "results")
	return ok && len(r) > 0
}

// callsMethod: the class case calls the method `method` (or `full`, its full name).
func callsMethod(value jsonv.Value, method, full string) bool {
	calls, ok := getArray(value, "calls")
	if !ok {
		return false
	}
	for _, c := range calls {
		if m, ok := getStr(c, "method"); ok && (m == method || m == full) {
			return true
		}
	}
	return false
}

// aligned: the results follow the calls, the constructor's then one per call.
func aligned(value jsonv.Value) bool {
	calls, ok1 := getArray(value, "calls")
	results, ok2 := getArray(value, "results")
	return ok1 && ok2 && len(results) == len(calls)+1
}

type crateClass struct {
	crate *UnitModule
	class *core.Class
}

// classesOf is the classes of the file that the modules list under this name.
func classesOf(covering []*UnitModule, file, name string) []crateClass {
	var out []crateClass
	for _, c := range covering {
		for i := range c.Manifest.Classes {
			k := &c.Manifest.Classes[i]
			if sameFile(k.File, file) && k.Name == name {
				out = append(out, crateClass{c, k})
			}
		}
	}
	return out
}

func folders(bridged []bridgedFn) string {
	s := set{}
	for _, b := range bridged {
		s[b.crate.Folder] = true
	}
	return strings.Join(s.sorted(), ", ")
}

func sameFile(manifestFile, file string) bool {
	return strings.ReplaceAll(manifestFile, `\`, "/") == file
}

// covers: the manifest's unit covers the file: it is the file, a folder that contains it, or the
// unit of the obligation.
func covers(manifestUnit, file string, unit *string) bool {
	m := strings.ReplaceAll(manifestUnit, `\`, "/")
	if m == "" {
		return false
	}
	dir := m
	if !strings.HasSuffix(dir, "/") {
		dir += "/"
	}
	return m == file || (unit != nil && *unit == m) || strings.HasPrefix(file, dir)
}

// compact is a JSON value written without spaces and without escaping markup, as serde_json
// writes it.
func compact(v any) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// jstr is a JSON string literal.
func jstr(s string) string { return compact(s) }

func jlist(items []string) string {
	parts := make([]string, len(items))
	for i, s := range items {
		parts[i] = jstr(s)
	}
	return "[" + strings.Join(parts, ",") + "]"
}

func fnCandidate(name string, entry *core.Export) string {
	args := []string{"<arg>"}
	if entry != nil {
		args = []string{}
		for _, p := range entry.Params {
			args = append(args, "<"+p.Name+">")
		}
	}
	return `{"fn":` + jstr(name) + `,"args":` + jlist(args) + `}`
}

func classCandidate(class, method string) string {
	return `{"class":` + jstr(class) + `,"ctor":[],"calls":[{"method":` + jstr(method) + `,"args":["<arg>"]}]}`
}

func errorCandidate(owner, statement string) string {
	short := []rune(statement)
	if len(short) > candidateStatement {
		short = short[:candidateStatement]
	}
	hint := "<input that reaches: " + string(short) + ">"
	if class, method, ok := strings.Cut(owner, "."); ok {
		return `{"class":` + jstr(class) + `,"ctor":[],"calls":[{"method":` + jstr(method) + `,"args":[` + jstr(hint) + `]}]}`
	}
	return `{"fn":` + jstr(owner) + `,"args":[` + jstr(hint) + `]}`
}

// set is a set of strings, read in sorted order.
type set map[string]bool

func (s set) sorted() []string {
	out := make([]string, 0, len(s))
	for k := range s {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
