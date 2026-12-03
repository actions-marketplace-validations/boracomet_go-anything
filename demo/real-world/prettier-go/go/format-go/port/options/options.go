// Package options holds what every language port shares: Prettier 3.10.1's resolved format
// options (src/main/normalize-format-options.js, each language's options.js) and the error a
// port returns for input it does not cover.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package options

import (
	"errors"
	"fmt"

	"format_go/port/doc"
)

// ErrUnsupported marks input a port does not cover: the caller hands the whole file to
// Prettier. A port never returns output it is not sure of; it returns this instead. Syntax
// errors are unsupported too (Prettier's own message is what the user must see).
var ErrUnsupported = errors.New("not ported")

// Unsupported wraps ErrUnsupported with what was not covered.
func Unsupported(format string, args ...any) error {
	return fmt.Errorf("%w: %s", ErrUnsupported, fmt.Sprintf(format, args...))
}

// Options are Prettier's options after defaults, as the printers read them.
type Options struct {
	Filepath string
	// Parser is the parser Prettier inferred or was given: babel, typescript, json, json5,
	// jsonc, json-stringify, css, less, scss, markdown, mdx, yaml, graphql, ...
	Parser string

	PrintWidth int    // 80
	TabWidth   int    // 2
	UseTabs    bool   // false
	EndOfLine  string // "lf", "crlf", "cr" or "auto"

	Semi                         bool   // true
	SingleQuote                  bool   // false
	JSXSingleQuote               bool   // false
	QuoteProps                   string // "as-needed"
	TrailingComma                string // "all"
	BracketSpacing               bool   // true
	BracketSameLine              bool   // false
	ObjectWrap                   string // "preserve"
	ArrowParens                  string // "always"
	ExperimentalTernaries        bool   // false
	ExperimentalOperatorPosition string // "end"
	ProseWrap                    string // "preserve"
	EmbeddedLanguageFormatting   string // "auto"
	SingleAttributePerLine       bool   // false

	// Embed is Prettier's textToDoc for embedded code (a Markdown code block, front matter):
	// the doc of text parsed with parser (for example "babel", "css", "yaml") and printed with
	// o, trailing hardline stripped (stripTrailingHardline). It returns ErrUnsupported when that
	// port does not cover the text. Set by the dispatcher (port.Format).
	Embed func(parser, text string, o *Options) (doc.Doc, error) `json:"-"`
}

// Defaults returns Prettier's defaults.
func Defaults() Options {
	return Options{
		PrintWidth:                   80,
		TabWidth:                     2,
		EndOfLine:                    "lf",
		Semi:                         true,
		QuoteProps:                   "as-needed",
		TrailingComma:                "all",
		BracketSpacing:               true,
		ObjectWrap:                   "preserve",
		ArrowParens:                  "always",
		ExperimentalOperatorPosition: "end",
		ProseWrap:                    "preserve",
		EmbeddedLanguageFormatting:   "auto",
	}
}

// Clone copies o (Embed included).
func (o *Options) Clone() *Options { c := *o; return &c }

// NewLine is convertEndOfLineOptionToCharacter for a resolved endOfLine ("auto" is resolved
// by the caller from the text: guessEndOfLine).
func (o *Options) NewLine() string {
	switch o.EndOfLine {
	case "crlf":
		return "\r\n"
	case "cr":
		return "\r"
	}
	return "\n"
}

// DocOptions are the doc printer's options for o.
func (o *Options) DocOptions() doc.Options {
	return doc.Options{PrintWidth: o.PrintWidth, TabWidth: o.TabWidth, UseTabs: o.UseTabs, EndOfLine: o.NewLine()}
}
