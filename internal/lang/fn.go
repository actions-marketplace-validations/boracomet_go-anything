package lang

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

// Overloaded is why an export of an overloaded name stays in the original: the bindings name
// each export by its name alone, so one name cannot carry several signatures.
const Overloaded = "overloaded: one name, several signatures"

// ReturnsNothingReason is why an export that returns nothing stays in the original.
const ReturnsNothingReason = "returns nothing: the recording only compares return values, " +
	"so a port that does nothing would pass"

// ReturnsNothing reports whether a return type, as the plugins write it in the type dialect, is
// "no value".
func ReturnsNothing(returns string) bool {
	r := strings.TrimSpace(returns)
	if inner, ok := strings.CutPrefix(r, "Promise<"); ok {
		if inner, ok := strings.CutSuffix(inner, ">"); ok {
			r = strings.TrimSpace(inner)
		}
	}
	switch r {
	case "void", "undefined", "null", "never":
		return true
	}
	return false
}

// UsesClass is why an export that takes or returns an object of a class stays in the original.
func UsesClass(class string) string { return fmt.Sprintf("uses the class `%s`", class) }

// IsUsesClass reports whether reason is UsesClass: the export hands over an object, and state
// the original owns with it.
func IsUsesClass(reason string) bool { return strings.HasPrefix(reason, "uses the class `") }

// ReadsAppState is why an export that reads state the running app owns stays in the original.
func ReadsAppState(what string) string { return fmt.Sprintf("reads app state (%s)", what) }

// HoldsState reports whether a reason says the export depends on state the original owns: an
// object of a class, app state, the clock or the default locale.
func HoldsState(reason string) bool {
	if IsUsesClass(reason) {
		return true
	}
	for _, p := range []string{"reads app state (", "reads the clock (", "reads the default locale ("} {
		if strings.HasPrefix(reason, p) {
			return true
		}
	}
	return false
}

// Fn is an exported function as a plugin reads it: the manifest's core.Export plus what only
// the planning needs.
type Fn struct {
	core.Export
	// Blocker is why the function must stay in its language, found by the language plugin.
	Blocker string
	// Calls are the functions the body calls, as the plugin names them: `name`, or
	// `Owner.name` through a class (`Config.instance`). The planner follows them to the unit's
	// other functions.
	Calls []string
	// Qualified is the function's full name where its language has one (Java and Kotlin:
	// `mini.Query.page`): a call through an owner matches the end of it, so `PureHelper.value`
	// is not `StatefulHelper.value` and `a.PureHelper.value` is not `b.PureHelper.value`.
	Qualified string
}

// Class is an exported class as a plugin reads it.
type Class struct {
	core.Class
}

// TypeEnv answers what a TS-like type name means in the file being planned. TypeScript supplies
// the types declared in scope; Python has none (a nil TypeEnv is fine).
type TypeEnv interface {
	// HasFunctions reports whether the named type has function members.
	HasFunctions(name string) bool
	// Opaque returns why the named type cannot cross the bridge as plain data (a class, an
	// external or a library type), or "" when it can.
	Opaque(name string) string
}

var keyRe = regexp.MustCompile(`([A-Za-z_$][A-Za-z0-9_$]*)\s*\??\s*:`)

// withoutLiterals blanks the insides of string literals (`'A' | 'B'` names no type `A`).
func withoutLiterals(t string) string {
	var b strings.Builder
	var quote rune
	for _, c := range t {
		switch {
		case quote == 0 && (c == '\'' || c == '"' || c == '`'):
			quote = c
			b.WriteByte(' ')
		case quote != 0 && c == quote:
			quote = 0
			b.WriteByte(' ')
		case quote != 0:
			b.WriteByte(' ')
		default:
			b.WriteRune(c)
		}
	}
	return b.String()
}

func isWordChar(c rune) bool {
	return c == '_' || c == '$' || (c >= '0' && c <= '9') || (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || c > 127
}

// Words splits a type into its identifiers, literals blanked.
func Words(t string) []string {
	return strings.FieldsFunc(withoutLiterals(t), func(c rune) bool { return !isWordChar(c) })
}

// propertyKeyCounts counts how many times each name in t is a property key
// (`{ Name: string }`, `Name?: number`) and so names no type there.
func propertyKeyCounts(t string) map[string]int {
	counts := map[string]int{}
	for _, m := range keyRe.FindAllStringSubmatch(withoutLiterals(t), -1) {
		counts[m[1]]++
	}
	return counts
}

// IsTSFile reports whether a path is TS/JS, where types the bridge cannot see through are a
// reason to keep an export (types read from other languages are in the dialect, which has no
// such names).
func IsTSFile(file string) bool {
	for _, e := range []string{"ts", "mts", "cts", "js", "mjs", "cjs", "tsx", "jsx", "vue", "svelte", "astro"} {
		if strings.HasSuffix(file, "."+e) {
			return true
		}
	}
	return false
}

// KeptReason says why an export cannot cross the bridge unchanged, or "" when it can.
//
// Functions, iterators, RegExp objects and objects with function members are values of the
// original's runtime that a Go function can neither take nor return; porting them would change
// the public API.
func KeptReason(f *Fn, env TypeEnv) string {
	if r := SignatureReason(f, env); r != "" {
		return r
	}
	return unobservedReason(f)
}

// unobservedReason is why a top-level function cannot be checked by `record`, which compares
// return values only: it returns nothing. (Printing and changing an argument in place are found
// by the plugins: such a function is seen through the arguments after the call and what it
// printed.)
func unobservedReason(f *Fn) string {
	if !ReturnsNothing(f.Returns) {
		return ""
	}
	if len(f.Mutates) > 0 || f.Prints {
		return ""
	}
	return ReturnsNothingReason
}

// SignatureReason is the part of KeptReason that judges the signature, which holds for a
// class's methods as well: a method that returns nothing is seen through the calls that follow
// it.
func SignatureReason(f *Fn, env TypeEnv) string {
	types := make([]string, 0, len(f.Params)+1)
	for _, p := range f.Params {
		types = append(types, p.TSType)
	}
	types = append(types, f.Returns)
	// A function type is the plainest reason, and the one a `.d.ts` or JSDoc gives an untyped
	// function whose body only calls its parameter.
	for _, t := range types {
		if strings.Contains(t, "=>") {
			return "takes or returns a function"
		}
	}
	if f.Blocker != "" {
		return f.Blocker
	}
	if f.IsGenerator {
		return "generator: returns a lazy iterator"
	}
	if f.UsesInstanceof {
		return "checks `instanceof`: class identity does not survive the bridge"
	}
	ts := IsTSFile(f.File)
	for _, t := range types {
		keys := propertyKeyCounts(t)
		for _, word := range Words(t) {
			switch word {
			case "RegExp":
				return "takes or returns a RegExp"
			case "Generator", "Iterator", "IterableIterator", "AsyncGenerator", "AsyncIterable":
				return fmt.Sprintf("uses `%s`, a lazy iterator", word)
			case "Function":
				return "takes or returns a function"
			}
			for _, tp := range f.TypeParams {
				if tp == word {
					return fmt.Sprintf("generic over `%s`: values of any shape, functions included", word)
				}
			}
			if env != nil && env.HasFunctions(word) {
				return fmt.Sprintf("uses `%s`, which has function members", word)
			}
			// A property key (`{ Name: string }`) names no type: use up one key occurrence.
			isKey := false
			if n := keys[word]; n > 0 {
				isKey = true
				keys[word] = n - 1
			}
			if ts && !isKey && (word == "symbol" || word == "Symbol") {
				return "uses `symbol`: symbol identity does not survive the bridge"
			}
			if ts && !isKey && env != nil {
				if why := env.Opaque(word); why != "" {
					return why
				}
			}
		}
	}
	return ""
}

// ClassReason says why a class has to stay in the source language: its blocker, else the first
// method (and, for TS/JS, the constructor) that cannot cross. "" when it can be bridged.
func ClassReason(c *Class, env TypeEnv, ts bool) string {
	if c.Blocker != nil {
		return *c.Blocker
	}
	var fns []Fn
	if ts {
		fns = append(fns, Fn{Export: core.Export{
			Name: c.Name + " constructor", File: c.File, Line: c.Line,
			Params: c.Constructor, Returns: "void",
		}})
	}
	for _, m := range c.Methods {
		fns = append(fns, Fn{Export: m})
	}
	for i := range fns {
		if r := SignatureReason(&fns[i], env); r != "" {
			return fmt.Sprintf("`%s`: %s", fns[i].Name, r)
		}
	}
	return ""
}

// StateThroughCalls returns, for each of a unit's functions, why it reaches state the original
// owns: it takes or returns an object of a class, or calls a function of the unit that does,
// directly or through others ("calls `instance`, which uses the class `Config`"). A port in Go
// has no such object to call it with, so a caller stays with it. A function kept for its
// signature alone (overloaded, takes a callback) can be ported along with its caller and keeps
// no one. `outside` are functions of other units this one calls.
func StateThroughCalls(fns, outside []Fn) []string {
	all := append(append([]Fn(nil), fns...), outside...)
	inside := len(fns)
	state := make([]string, len(all))
	for i, f := range all {
		if f.Blocker != "" && (i >= inside || HoldsState(f.Blocker)) {
			state[i] = f.Blocker
		}
	}
	for {
		before := append([]string(nil), state...)
		for i := range all {
			if state[i] != "" {
				continue
			}
			for _, call := range all[i].Calls {
				found := ""
				for j := range all {
					why := before[j]
					if why == "" {
						continue
					}
					if j != i && (j < inside || strings.Contains(call, ".")) && isCallTo(call, &all[j]) {
						found = fmt.Sprintf("calls `%s`, which %s", call, why)
						break
					}
				}
				if found != "" {
					state[i] = found
					break
				}
			}
		}
		same := true
		for i := range state {
			if state[i] != before[i] {
				same = false
				break
			}
		}
		if same {
			return state[:inside]
		}
	}
}

// isCallTo reports whether `call`, as a plugin names it in Fn.Calls, is a call to f: the bare
// name, or `Owner.name` matching the end of the function's qualified name.
func isCallTo(call string, f *Fn) bool {
	if !strings.Contains(call, ".") {
		return call == f.Name
	}
	name := f.Name
	if f.Qualified != "" {
		name = f.Qualified
	}
	return name == call || strings.HasSuffix(name, "."+call)
}

// OutsideState is, of every function of other files (read by fileFns, which returns nil for a
// file not of the language), those that reach state the original owns, with the reason as
// their Blocker, after following each file's own calls (rust-anything's `outside_state`). Only
// functions whose name ends one of the owner-qualified calls of fns are returned (its
// `outside_state_calls`): a bare call stays inside its own file.
func OutsideState(fns []Fn, files []string, fileFns func(file string) []Fn) []Fn {
	wanted := map[string]bool{}
	for _, f := range fns {
		for _, c := range f.Calls {
			if i := strings.LastIndex(c, "."); i >= 0 {
				wanted[c[i+1:]] = true
			}
		}
	}
	if len(wanted) == 0 {
		return nil
	}
	var out []Fn
	for _, file := range files {
		got := fileFns(file)
		states := StateThroughCalls(got, nil)
		for i, f := range got {
			if states[i] != "" && wanted[f.Name] {
				f.Blocker = states[i]
				out = append(out, f)
			}
		}
	}
	return out
}

// Planner sorts a unit's functions and classes into what crosses the bridge and what stays in
// the original, the way `bridge` plans a unit. Add each file of the unit in order, then call
// Finish. Kept holds every export that stays, with its reason; a class that stays is listed
// there as `class: <reason>`.
type Planner struct {
	out           core.UnitExports
	exports       []Fn
	all           []Fn
	keptOverloads map[[2]string]bool
}

// NewPlanner starts a plan for a unit whose files are `files`.
func NewPlanner(files []string) *Planner {
	return &Planner{out: core.UnitExports{Files: files}, keptOverloads: map[[2]string]bool{}}
}

// AddFile plans one file. TS/JS plans a file's classes before its functions, the other
// languages the functions first, which fixes the order of Kept.
func (p *Planner) AddFile(fns []Fn, classes []Class, env TypeEnv, classesFirst bool) {
	if classesFirst {
		p.addClasses(classes, env)
	}
	p.all = append(p.all, fns...)
	for _, f := range fns {
		reason := KeptReason(&f, env)
		if reason == "" {
			p.exports = append(p.exports, f)
			continue
		}
		if f.Blocker == Overloaded {
			key := [2]string{f.Name, f.File}
			if p.keptOverloads[key] {
				continue
			}
			p.keptOverloads[key] = true
		}
		p.out.Kept = append(p.out.Kept, core.Kept{Name: f.Name, File: f.File, Line: f.Line, Reason: reason})
	}
	if !classesFirst {
		p.addClasses(classes, env)
	}
}

func (p *Planner) addClasses(classes []Class, env TypeEnv) {
	for i := range classes {
		c := &classes[i]
		if reason := ClassReason(c, env, IsTSFile(c.File)); reason != "" {
			p.out.Kept = append(p.out.Kept, core.Kept{Name: c.Name, File: c.File, Line: c.Line, Reason: "class: " + reason})
			continue
		}
		p.out.Classes = append(p.out.Classes, c.Class)
	}
}

// Finish returns the plan. `outside` are functions of other units the unit's functions call
// (see StateThroughCalls); with `stateful` false (TS/JS, whose functions do not reach app state
// through calls) the call chain is not followed.
func (p *Planner) Finish(stateful bool, outside []Fn) *core.UnitExports {
	exports := p.exports
	if stateful {
		states := StateThroughCalls(p.all, outside)
		moved := map[[3]string]string{}
		for i, f := range p.all {
			if states[i] != "" {
				moved[[3]string{f.Name, f.File, fmt.Sprint(f.Line)}] = states[i]
			}
		}
		var kept []Fn
		for _, f := range exports {
			if why, ok := moved[[3]string{f.Name, f.File, fmt.Sprint(f.Line)}]; ok {
				p.out.Kept = append(p.out.Kept, core.Kept{Name: f.Name, File: f.File, Line: f.Line, Reason: why})
				continue
			}
			kept = append(kept, f)
		}
		exports = kept
	}
	for _, f := range exports {
		p.out.Exports = append(p.out.Exports, f.Export)
	}
	out := p.out
	return &out
}
