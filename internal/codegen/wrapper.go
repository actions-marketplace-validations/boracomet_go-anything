package codegen

import (
	"github.com/boracomet/go-anything/internal/core"
)

// Wrapper is what `bridge` and `refresh` generate for a source language: the wrapper its
// runtime loads in place of the original (it keeps the original's names, parameters and error
// classes and calls the Go library through the language's FFI), and the few ways the generated
// Go side encodes values for that runtime. A language registers one from an init function in
// its own file (python.go, node.go).
type Wrapper interface {
	// Files are the wrapper's files, by path relative to the port module, for a manifest whose
	// original is at root. initial is true for `bridge`, false for `refresh`, which writes again
	// only what follows the signatures (index.cjs, not the package.json that pins koffi).
	Files(m *core.Manifest, root string, initial bool) (map[string][]byte, error)
	// NoneIsNull is true when a Go nil crosses back as null in every case (Python's None);
	// false when it is undefined unless the type said null (JS).
	NoneIsNull() bool
	// WireBytes is true when the binary wire carries bytes and paths to and from the language.
	WireBytes() bool
	// FloatNumbers is true when the language's numbers are floats (JS): an int64 crosses the
	// binary wire as a float, and a string batch crosses as UTF-16 units.
	FloatNumbers() bool
	// BatchCheckEncoders is Go source defining `encFloat(float64) goany.Value` and
	// `encInt(int64) goany.Value` the way the language's record driver writes numbers, for the
	// program gate's batch check builds.
	BatchCheckEncoders() string
	// NothingType is the dialect type of a function that returns nothing ("None", "void"), and
	// BytesType the dialect type of Go's []byte ("" when the language has none): what
	// `refresh` writes into the manifest for those Go types.
	NothingType() string
	BytesType() string
}

// Wrappers are the registered languages' Wrapper parts.
var Wrappers = core.NewRegistry[Wrapper](core.StepWrapper, func(l core.Lang, have []core.Lang) string {
	return "`bridge` has no wrapper for " + l.DisplayName() + " yet: it bridges " + core.LangList(have)
})

// noWrapper answers for a language without a Wrapper where the generators only need a trait:
// bridge and refresh refuse such a language before they generate anything.
type noWrapper struct{}

func (noWrapper) Files(*core.Manifest, string, bool) (map[string][]byte, error) {
	return nil, nil
}
func (noWrapper) NoneIsNull() bool           { return false }
func (noWrapper) WireBytes() bool            { return false }
func (noWrapper) FloatNumbers() bool         { return false }
func (noWrapper) BatchCheckEncoders() string { return "" }
func (noWrapper) NothingType() string        { return "void" }
func (noWrapper) BytesType() string          { return "" }

// traits is the language's Wrapper, or noWrapper.
func traits(lang core.Lang) Wrapper {
	if w, ok := Wrappers.Lookup(lang); ok {
		return w
	}
	return noWrapper{}
}

// WrapperFiles are the wrapper's files for the manifest's language, or the error naming the
// language and the step.
func WrapperFiles(m *core.Manifest, root string, initial bool) (map[string][]byte, error) {
	w, err := Wrappers.For(m.Language, m, "")
	if err != nil {
		return nil, err
	}
	return w.Files(m, root, initial)
}

// NothingType is the dialect type of a function of lang that returns nothing.
func NothingType(lang core.Lang) string { return traits(lang).NothingType() }

// BytesType is the dialect type of Go's []byte for lang, "" when it has none.
func BytesType(lang core.Lang) string { return traits(lang).BytesType() }
