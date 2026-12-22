package evidence

import (
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// Whether a recorded call reached an error path, for `gate`: the `error-message` rule, with "no"
// told apart from "not known". rust-anything's `evidence::reach`.

// ReachKind is what the recording says about one error path.
type ReachKind int

const (
	// Reached: a recorded call failed there.
	Reached ReachKind = iota
	// Missed: no recorded call did.
	Missed
	// Unknown: the rule cannot tell.
	Unknown
)

// Reach is the answer for one error path.
type Reach struct {
	Path obligations.Obligation
	Kind ReachKind
	// Candidate is, for Missed, a line for `record --inputs` with the input left to fill in.
	Candidate string
	// Why is, for Unknown, what keeps the rule from telling.
	Why string
}

// ReachOf reads which of the error paths of one unit its recorded cases reached. root is the
// original's repository.
func ReachOf(m *core.Manifest, root string, cases []UnitCase, errors []obligations.Obligation) []Reach {
	units := []UnitModule{{Folder: m.ModuleName, Manifest: m, Cases: cases}}
	x := newUnitIndex(units, &obligations.Ledger{Language: m.Language, Obligations: errors})
	x.root = root
	out := make([]Reach, len(errors))
	for i, o := range errors {
		out[i] = x.reach(o)
	}
	return out
}

// builtInErrors are the types a runtime raises on its own or that have no fixed text around the
// message: a failure of another text cannot be this one. An error type of the original can write
// its message its own way.
var builtInErrors = []string{"Error", "TypeError", "RangeError", "SyntaxError", "ReferenceError", "URIError",
	"EvalError", "Exception", "ValueError", "KeyError", "IndexError", "RuntimeError", "ArithmeticError",
	"ZeroDivisionError", "OverflowError", "NotImplementedError", "AssertionError", "LookupError"}

func (x *unitIndex) reach(o obligations.Obligation) Reach {
	v := x.error(o)
	if v.isMatched() {
		return Reach{Path: o, Kind: Reached}
	}
	unknown := Reach{Path: o, Kind: Unknown}
	if v.Note != nil {
		unknown.Why = *v.Note
	}
	statement := ""
	if o.Detail != nil {
		statement = *o.Detail
	}
	t := ReadThrown(statement)
	if !t.Simple {
		return unknown
	}
	file := FileOf(o)
	recorded, constructed := x.constructed(file, o.Name)
	if !constructed {
		var why string
		if recorded, why = x.failures(o, file, o.Name); why != "" {
			return unknown
		}
	}
	ty := simpleName(t.Type)
	// Python writes a KeyError's message the way it writes the key: in quotes.
	quote := "'"
	if strings.Contains(t.Message, "'") {
		quote = `"`
	}
	quoted := quote + t.Message + quote
	isKey := func(f failure) bool {
		return ty == "KeyError" && f.message == quoted && f.ty != nil && *f.ty == ty
	}
	own := x.siblings[ownerKey{file, o.Name}]
	for _, f := range recorded.failures {
		this := isKey(f) || constructed && f.message == t.Message && (f.ty == nil || *f.ty == ty)
		if this && !slices.ContainsFunc(own, func(s sibling) bool { return s.id != o.ID && competes(s, f, t.Message, ty) }) {
			return Reach{Path: o, Kind: Reached}
		}
	}
	for _, f := range recorded.failures {
		explained := slices.ContainsFunc(own, func(s sibling) bool {
			return s.id != o.ID && s.thrown.Simple && s.thrown.Message == f.message
		})
		if f.message == t.Message || isKey(f) || !slices.Contains(builtInErrors, ty) && !explained {
			return unknown
		}
	}
	if len(recorded.opaque) > 0 {
		return unknown
	}
	missed := Reach{Path: o, Kind: Missed}
	switch class, _, _ := strings.Cut(o.Name, "."); {
	case constructed:
		hint := "<input that reaches: " + statement + ">"
		missed.Candidate = `{"class":` + jstr(x.className(x.covering(file, o.Unit), file, class)) + `,"ctor":[` + jstr(hint) + `],"calls":[]}`
	case v.Candidate != nil:
		missed.Candidate = *v.Candidate
	}
	return missed
}

// constructed are the failures of a class's constructor, which a class case holds as its first
// result; ok is false when the owner is not the constructor of a bridged class.
func (x *unitIndex) constructed(file, owner string) (*seen, bool) {
	class, method, _ := strings.Cut(owner, ".")
	if method != "constructor" && method != "__init__" {
		return nil, false
	}
	var all []*UnitModule
	for i := range x.crates {
		all = append(all, &x.crates[i])
	}
	class = x.className(all, file, class)
	classes := classesOf(all, file, class)
	out := &seen{opaque: map[string]bool{}}
	for _, k := range classes {
		for _, c := range k.crate.Cases {
			if !isCall(c.Value, "class", class) {
				continue
			}
			if results, ok := getArray(c.Value, "results"); ok {
				recordOutcome(out, k.crate.Reference(c.Line), results[0], x.python)
			}
		}
	}
	return out, len(classes) > 0
}

// publicNames are the names the file exports the function or class `local` under.
func (x *unitIndex) publicNames(file, local string) []string {
	if x.root == "" {
		return nil
	}
	names, ok := x.public[file]
	if !ok {
		names = obligations.PublicNames(x.root, file)
		if x.public == nil {
			x.public = map[string]map[string][]string{}
		}
		x.public[file] = names
	}
	return names[local]
}

// calledAs are the names a case calls the function `owner` of the file by: its own when the
// bridge exports it, else the ones it is exported under.
func (x *unitIndex) calledAs(covering []*UnitModule, file, owner string) []string {
	bridged, ts := map[string]bool{}, false
	for _, c := range covering {
		for _, f := range c.Manifest.Exports {
			if sameFile(f.File, file) {
				bridged[f.Name] = true
				ts = ts || c.Manifest.Language == core.LangTS
			}
		}
	}
	if bridged[owner] {
		return []string{owner}
	}
	if !ts {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(x.publicNames(file, owner)), func(name string) bool { return !bridged[name] })
}

// className is the name the bridge lists the class `local` of the file under.
func (x *unitIndex) className(covering []*UnitModule, file, local string) string {
	if len(classesOf(covering, file, local)) > 0 {
		return local
	}
	for _, c := range covering {
		if c.Manifest.Language != core.LangTS {
			continue
		}
		for _, name := range x.publicNames(file, local) {
			if len(classesOf(covering, file, name)) > 0 {
				return name
			}
		}
	}
	return local
}
