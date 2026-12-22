// Package obligations is the registry of what the original offers: its exports, commands, flags,
// routes, environment variables and error paths, read from the source and not from the
// recordings. A feature nobody recorded is listed all the same. It is rust-anything's
// `obligations` module (the registry, its ids, the closure over what the entry points reach, the
// gaps), with Go as the target language.
//
// The registry fails closed. Everything that can be named is an obligation; what exists without
// being nameable is an unenumerated site, and a family that has one stays open (`partial` or
// `unknown`).
//
// It does not certify what it cannot prove. Only the `export` family can be `complete`: its items
// are read in full from the syntax. Commands, flags, routes and environment variables are
// declared in ways no detector knows all of; those families are at best `enumerated` (what the
// detectors recognise is listed, nothing unknown was seen) or `none-found`, and a person attests
// that there is nothing else. A family that no detector reads at all is `unknown`, never
// `none-found`.
//
// Detectors plug in through RegisterDetector (surface.go): one file per detector under
// internal/obligations/python and internal/obligations/ts.
package obligations

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
)

// Schema is the version of the registry format.
const Schema = "go-anything/obligations@1"

// LedgerFile is where --write puts the registry, from the root of the repository.
const LedgerFile = "go/OBLIGATIONS.json"

// Family is a kind of thing the original offers.
type Family string

// The families, in registry order.
const (
	Export    Family = "export"
	Command   Family = "command"
	Flag      Family = "flag"
	Route     Family = "route"
	Env       Family = "env"
	ErrorPath Family = "error-path"
)

// Families lists the families in registry order.
var Families = []Family{Export, Command, Flag, Route, Env, ErrorPath}

// Label is the name written in the JSON and in the text.
func (f Family) Label() string { return string(f) }

// Noun is the name used in a sentence.
func (f Family) Noun() string {
	switch f {
	case Env:
		return "environment variable"
	case ErrorPath:
		return "error path"
	}
	return string(f)
}

func (f Family) rank() int {
	for i, x := range Families {
		if x == f {
			return i
		}
	}
	return len(Families)
}

// ParseFamily reads the name written by Label; the error lists the valid names.
func ParseFamily(s string) (Family, error) {
	for _, f := range Families {
		if f.Label() == s {
			return f, nil
		}
	}
	names := make([]string, len(Families))
	for i, f := range Families {
		names[i] = f.Label()
	}
	return "", fmt.Errorf("unknown family `%s` (one of %s)", s, strings.Join(names, ", "))
}

// Completeness is the state a family is in.
type Completeness string

const (
	// Complete: everything the family contains is listed, with proof: a complete reading of the
	// syntax. Only the export family can be this.
	Complete Completeness = "complete"
	// Enumerated: what the detectors recognise is listed and they saw nothing they could not
	// name. Not proof: a form they do not know stays invisible, and a person attests the family.
	Enumerated Completeness = "enumerated"
	// Partial: part of it is listed; some sites could not be.
	Partial Completeness = "partial"
	// Unknown: it is not known what the family contains.
	Unknown Completeness = "unknown"
	// NoneFound: the detectors found nothing and nothing signals this surface. Not proof either.
	NoneFound Completeness = "none-found"
)

// Label is the name written in the JSON and in the text.
func (c Completeness) Label() string { return string(c) }

// IsOpen: the registry knows the family holds items it does not list.
func (c Completeness) IsOpen() bool { return c == Partial || c == Unknown }

// NeedsAttestation: nothing unknown was seen, but nothing proves it: a person must attest.
func (c Completeness) NeedsAttestation() bool { return c == Enumerated || c == NoneFound }

// ParseCompleteness reads the name written by Label.
func ParseCompleteness(s string) (Completeness, error) {
	for _, c := range []Completeness{Complete, Enumerated, Partial, Unknown, NoneFound} {
		if c.Label() == s {
			return c, nil
		}
	}
	return "", fmt.Errorf("unknown state `%s` (one of complete, enumerated, partial, unknown, none-found)", s)
}

// The details of a flag that is a positional argument, and of the options that may swallow the
// ones written after them.
const (
	Positional          = "positional"
	PositionalRemainder = "positional remainder"
	OptionRemainder     = "takes the rest of the line"
)

// Obligation is a thing the original offers and that a port must carry over or set aside
// knowingly.
type Obligation struct {
	// ID is stable from one run to the next: it holds no line number.
	ID     string `json:"id"`
	Family Family `json:"family"`
	Name   string `json:"name"`
	// Site is `path/from/the/root.ts:12`, relative to the repository, `/` separators.
	Site string `json:"site"`
	// Unit is the `analyze` unit that contains the file, when there is one.
	Unit *string `json:"unit"`
	// Detail is a flag's alias, a route's handler, the statement that raises an error...
	Detail *string `json:"detail"`
}

// IsPositional: a positional argument, whether or not it swallows the options that follow it.
func (o Obligation) IsPositional() bool {
	return o.Detail != nil && (*o.Detail == Positional || *o.Detail == PositionalRemainder)
}

// IsRemainder: a positional that may swallow the options written after it.
func (o Obligation) IsRemainder() bool { return o.Detail != nil && *o.Detail == PositionalRemainder }

// IsRemainderOption: an option that may swallow the options written after it.
func (o Obligation) IsRemainderOption() bool {
	if o.Detail == nil {
		return false
	}
	for _, s := range strings.Split(*o.Detail, "; ") {
		if strings.TrimSpace(s) == OptionRemainder {
			return true
		}
	}
	return false
}

// Unresolved is a place where surface exists without having been enumerated.
type Unresolved struct {
	Family Family `json:"family"`
	Site   string `json:"site"`
	Reason string `json:"reason"`
}

// FamilyReport is what the registry says about one family.
type FamilyReport struct {
	Family       Family       `json:"family"`
	Completeness Completeness `json:"completeness"`
	Count        int          `json:"count"`
	Reason       *string      `json:"reason"`
	// Detectors are what read the family: what produced its enumeration.
	Detectors []string `json:"detectors"`
}

// Ledger is the registry of a repository.
type Ledger struct {
	Schema   string    `json:"schema"`
	Language core.Lang `json:"language"`
	// Shape is `cli`, `server` or `library`, as in `analyze --whole-app`.
	Shape       string         `json:"shape"`
	Families    []FamilyReport `json:"families"`
	Obligations []Obligation   `json:"obligations"`
	Unresolved  []Unresolved   `json:"unresolved"`
	// Scope is set when `--package`, `--include` or `--exclude`, or SourceFile, limited the
	// registry to part of the repository: what it covers and what was left out.
	Scope *analyze.ScopeReport `json:"scope,omitempty"`
}

// Family returns the report of a family.
func (l *Ledger) Family(f Family) FamilyReport {
	for _, r := range l.Families {
		if r.Family == f {
			return r
		}
	}
	return FamilyReport{Family: f, Completeness: Unknown}
}

// Of lists the obligations of a family.
func (l *Ledger) Of(f Family) []Obligation {
	var out []Obligation
	for _, o := range l.Obligations {
		if o.Family == f {
			out = append(out, o)
		}
	}
	return out
}
