package core

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
)

// A source language is spread over the loop: the plugin that reads its exports (Plugin), the
// wrapper its runtime loads, the driver that runs it, the block `enable` writes into it, the
// built-in original `selftest` plants bugs in, and so on. Each of those steps keeps one Registry
// of the language-specific part it needs, declared in the package that runs the step (the part
// is typed with that package's own types, which core cannot import), and each language
// registers its part from an init function in a file of its own: `internal/harness/python.go`,
// `internal/enable/ts.go`. Adding a language is adding files; no switch on the language is
// edited. docs/adding-a-language.md lists the steps in the order to implement them.
//
// A language that has no part for a step either registers nothing, and the step answers with
// its own sentence naming the languages that have it, or registers a refusal that says what to
// do instead (`shadow` for PHP: "require the wrapper in place of the original files"). Either
// way the step fails with a *MissingStep, never a silent skip.

// Step names a step of the loop a language provides a part of.
type Step string

// The steps, in the order docs/adding-a-language.md has a language implement them.
const (
	StepExports  Step = "exports"    // reading the unit's exports: Plugin (internal/lang)
	StepSource   Step = "source"     // the source files, their imports and inputs: recording.Source
	StepWrapper  Step = "wrapper"    // the wrapper the original's callers load: codegen.Wrapper
	StepBuild    Step = "build"      // what the wrapper needs installed after `go build`: build.Setup
	StepDriver   Step = "driver"     // running calls in the original's runtime: harness.Driver
	StepOriginal Step = "original"   // error paths and line counts for gate: gate.Original
	StepSelftest Step = "selftest"   // the built-in original selftest plants bugs in: selftest.Original
	StepPin      Step = "pin-clock"  // pinned clock and random numbers: pin.Pinner
	StepTests    Step = "from-tests" // capturing the calls of the original's test suite: fromtests.Capture
	StepEnable   Step = "enable"     // switching the port on in place: enable.Switch
	StepShadow   Step = "shadow"     // the drop-in that runs both sides: shadow.Shadow
	StepProfile  Step = "profile"    // profiling a workload: profile.Profiler
	StepDoctor   Step = "doctor"     // the toolchain doctor checks for: doctor.Tools
)

// Refusal says why a language has no part for a step and what to do instead. m and moduleDir
// are the port module the step was asked about; m is nil for a step that runs on a repository
// (`profile`), and moduleDir is then the repository.
type Refusal func(m *Manifest, moduleDir string) string

// MissingStep is the error of a step a language has no part for. It wraps ErrNotImplemented.
type MissingStep struct {
	Lang Lang
	Step Step
	// Why is the language's refusal, or the step's own sentence when the language registered
	// nothing.
	Why string
}

func (e *MissingStep) Error() string { return e.Why }

func (e *MissingStep) Unwrap() error { return ErrNotImplemented }

// IsMissingStep reports whether err is a *MissingStep, for that step when step is not "".
func IsMissingStep(err error, step Step) bool {
	var m *MissingStep
	return errors.As(err, &m) && (step == "" || m.Step == step)
}

// Registry holds one step's part per language.
type Registry[T any] struct {
	step Step
	// missing is the step's sentence for a language that registered nothing: it gets the
	// language and the languages that have the step.
	missing func(l Lang, have []Lang) string

	mu      sync.RWMutex
	parts   map[Lang]T
	refused map[Lang]Refusal
}

var (
	registriesMu sync.Mutex
	registries   = map[Step]func(Lang) bool{}
)

// NewRegistry makes the registry of a step. missing words the error for a language that
// registered nothing; nil gives "`<step>` is not available for <Language>: it is available for
// <languages>". Making two registries of one step panics.
func NewRegistry[T any](step Step, missing func(l Lang, have []Lang) string) *Registry[T] {
	r := &Registry[T]{step: step, missing: missing, parts: map[Lang]T{}, refused: map[Lang]Refusal{}}
	registriesMu.Lock()
	defer registriesMu.Unlock()
	if _, dup := registries[step]; dup {
		panic(fmt.Sprintf("core: two registries for the step %q", step))
	}
	registries[step] = r.Has
	return r
}

// Step is the step this registry is for.
func (r *Registry[T]) Step() Step { return r.step }

// Register adds a language's part. Registering a language twice, or a language that refused
// the step, panics: two files would answer for one language.
func (r *Registry[T]) Register(l Lang, part T) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, dup := r.parts[l]
	_, refused := r.refused[l]
	if dup || refused {
		panic(fmt.Sprintf("core: %s registered twice for the step %q", l.DisplayName(), r.step))
	}
	r.parts[l] = part
}

// Refuse records that a language has no part for the step, and what to say instead.
// Refusing a language twice, or one that registered a part, panics.
func (r *Registry[T]) Refuse(l Lang, why Refusal) {
	r.mu.Lock()
	defer r.mu.Unlock()
	_, dup := r.parts[l]
	_, refused := r.refused[l]
	if dup || refused {
		panic(fmt.Sprintf("core: %s registered twice for the step %q", l.DisplayName(), r.step))
	}
	r.refused[l] = why
}

// Has reports whether a language registered a part.
func (r *Registry[T]) Has(l Lang) bool {
	r.mu.RLock()
	defer r.mu.RUnlock()
	_, ok := r.parts[l]
	return ok
}

// Lookup is the language's part, or false. Use it where a missing part is not an error (a
// language without a regex trap list simply gets no regex traps); everywhere else use For.
func (r *Registry[T]) Lookup(l Lang) (T, bool) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	p, ok := r.parts[l]
	return p, ok
}

// For is the language's part, or a *MissingStep naming the language and the step. m and
// moduleDir go to a refusal; they may be nil and "".
func (r *Registry[T]) For(l Lang, m *Manifest, moduleDir string) (T, error) {
	r.mu.RLock()
	p, ok := r.parts[l]
	why, refused := r.refused[l]
	r.mu.RUnlock()
	if ok {
		return p, nil
	}
	var zero T
	if refused {
		return zero, &MissingStep{Lang: l, Step: r.step, Why: why(m, moduleDir)}
	}
	return zero, &MissingStep{Lang: l, Step: r.step, Why: r.missingText(l)}
}

func (r *Registry[T]) missingText(l Lang) string {
	have := r.Languages()
	if r.missing != nil {
		return r.missing(l, have)
	}
	if len(have) == 0 {
		return fmt.Sprintf("`%s` is not available for %s: no language provides it yet", r.step, l.DisplayName())
	}
	return fmt.Sprintf("`%s` is not available for %s: it is available for %s", r.step, l.DisplayName(), LangList(have))
}

// Languages are the languages that registered a part, ordered by name.
func (r *Registry[T]) Languages() []Lang {
	r.mu.RLock()
	defer r.mu.RUnlock()
	out := make([]Lang, 0, len(r.parts))
	for l := range r.parts {
		out = append(out, l)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

// LangList is languages as a sentence writes them: "TypeScript/JavaScript and Python".
func LangList(langs []Lang) string {
	names := make([]string, len(langs))
	for i, l := range langs {
		names[i] = l.DisplayName()
	}
	switch len(names) {
	case 0:
		return "no language"
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Langs are every source language the tool knows, in rust-anything's order (its `Lang` enum
// without Go), then Rust: the order a sentence that lists languages the way the reference does
// keeps, and the order `selftest` and `--lang` go through them in.
var Langs = []Lang{LangTS, LangPython, LangC, LangRuby, LangJava, LangKotlin, LangPHP, LangCSharp, LangPowerShell, LangSwift, LangRust}

// InOrder is langs in the order of Langs, languages not in it last by name.
func InOrder(langs []Lang) []Lang {
	rank := func(l Lang) int {
		for i, x := range Langs {
			if x == l {
				return i
			}
		}
		return len(Langs)
	}
	out := append([]Lang(nil), langs...)
	sort.SliceStable(out, func(i, j int) bool {
		ri, rj := rank(out[i]), rank(out[j])
		return ri < rj || ri == rj && out[i] < out[j]
	})
	return out
}

// ShortList is languages by their short names: "Python and TS/JS".
func ShortList(langs []Lang) string {
	names := make([]Lang, len(langs))
	copy(names, langs)
	out := make([]string, len(names))
	for i, l := range names {
		out[i] = l.ShortName()
	}
	switch len(out) {
	case 0:
		return "no language"
	case 1:
		return out[0]
	}
	return strings.Join(out[:len(out)-1], ", ") + " and " + out[len(out)-1]
}

// Provides lists the steps a language has a part for among the registries the program links
// in, ordered by name: what `doctor` and the docs can say a language covers.
func Provides(l Lang) []Step {
	registriesMu.Lock()
	defer registriesMu.Unlock()
	var out []Step
	for s, has := range registries {
		if has(l) {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
