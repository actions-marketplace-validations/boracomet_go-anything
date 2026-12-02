package recording

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/syntax"
)

// Source is what `record` needs to know about a source language besides its runtime: what a
// file imports (the recording's fingerprint covers the files the unit imports), whether a file
// uses regular expressions (its string inputs then get the regex traps), and how the language's
// callers pass arguments. A language registers one from an init function in its own file
// (python.go, ts.go).
type Source interface {
	// Imports are the files of the repository at root that file (whose text is text) imports,
	// as paths; ImportedClosure keeps those inside root.
	Imports(root, file, text string) []string
	// UsesRegex reports source text that uses regular expressions.
	UsesRegex(text string) bool
	// IntsForFloats is true when the language's callers pass ints where floats are expected
	// (Python): every fourth generated input of a function passes its integral `number`
	// arguments as ints (Intify).
	IntsForFloats() bool
	// Extensions are the file name extensions of the language's source files (".py"), lower
	// case: how a unit's files and a file's language are told apart.
	Extensions() []string
	// Grammar is the tree-sitter grammar of a source file of the language, false for a file it
	// does not parse.
	Grammar(path string) (syntax.Grammar, bool)
	// KeywordArguments is true when the language's callers pass arguments by name (Python
	// `kwargs`); `--inputs` lines may then hold "kwargs", and keyword-only parameters are sent
	// by name.
	KeywordArguments() bool
}

// Sources are the registered languages' Source parts.
var Sources = core.NewRegistry[Source](core.StepSource, nil)

// KeywordArguments is whether lang's callers pass arguments by name (Source.KeywordArguments).
func KeywordArguments(lang core.Lang) bool { return keywordArguments(lang) }

func keywordArguments(lang core.Lang) bool {
	src, ok := Sources.Lookup(lang)
	return ok && src.KeywordArguments()
}

// ShapeArgs makes generated input number i of a function look as the language's callers write
// it: for a language whose callers pass ints where floats go, every fourth input passes its
// integral `number` arguments as ints. record, fuzz and gate's held-out inputs all call it.
func ShapeArgs(lang core.Lang, i int, params []core.Param, args []jsonv.Value) {
	if src, ok := Sources.Lookup(lang); ok && src.IntsForFloats() && i%4 == 3 {
		Intify(params, args)
	}
}

// keywordLanguages names the languages whose `--inputs` lines may hold "kwargs".
func keywordLanguages() string {
	var langs []core.Lang
	for _, l := range Sources.Languages() {
		if keywordArguments(l) {
			langs = append(langs, l)
		}
	}
	return core.LangList(langs)
}

// LangOfFile is the language whose Source claims the file's extension, or "".
func LangOfFile(file string) core.Lang {
	ext := strings.ToLower(filepath.Ext(file))
	for _, l := range Sources.Languages() {
		src, _ := Sources.Lookup(l)
		for _, e := range src.Extensions() {
			if e == ext {
				return l
			}
		}
	}
	return ""
}

// Grammar is the tree-sitter grammar of a source file: its language's Source.Grammar.
func Grammar(path string) (syntax.Grammar, bool) {
	src, ok := Sources.Lookup(LangOfFile(path))
	if !ok {
		return "", false
	}
	return src.Grammar(path)
}

// Extensions are a language's source file extensions, nil for a language without a Source.
func Extensions(lang core.Lang) []string {
	if src, ok := Sources.Lookup(lang); ok {
		return src.Extensions()
	}
	return nil
}

// needSource is the language's Source, or the error that names the language and the step.
func needSource(m *core.Manifest) error {
	if _, err := Sources.For(m.Language, m, ""); err != nil {
		return fmt.Errorf("record: %w", err)
	}
	return nil
}
