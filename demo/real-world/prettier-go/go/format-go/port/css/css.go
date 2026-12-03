// Package css is the port of Prettier 3.10.1's CSS, SCSS and Less support
// (src/language-css/) with the parsers Prettier bundles: postcss 8.5.32, postcss-scss 4.0.9,
// postcss-less 7.0.1, postcss-values-parser 2.0.1, postcss-selector-parser 2.2.3 and
// postcss-media-query-parser 0.2.3.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// The parser packages' licences are in LICENSE-postcss, LICENSE-postcss-scss,
// LICENSE-postcss-less, LICENSE-postcss-values-parser, LICENSE-postcss-selector-parser and
// LICENSE-postcss-media-query-parser.
package css

import (
	"fmt"
	"strings"

	"format_go/port/doc"
	"format_go/port/options"
)

// jsOnlySpaces are the characters JavaScript's \s and trim() treat as white space that the
// byte-level port does not: text holding any of them is refused.
var jsOnlySpaces = []string{"\v", "\u00a0", "\u1680", "\u2028", "\u2029", "\u202f", "\u205f", "\u3000", "\ufeff", "\u2000", "\u2001", "\u2002", "\u2003", "\u2004", "\u2005", "\u2006", "\u2007", "\u2008", "\u2009", "\u200a"}

// Doc parses text (already BOM-stripped, CRLF normalized to "\n", non-empty) with o.Parser
// and returns the doc Prettier's printer builds for it, the final hardline included.
// Unsupported input returns an error wrapping options.ErrUnsupported.
func Doc(text string, o *options.Options) (d doc.Doc, err error) {
	switch o.Parser {
	case "css", "scss", "less":
	default:
		return nil, options.Unsupported("css: parser %q", o.Parser)
	}
	if hasUnsafeSpace(text) {
		return nil, options.Unsupported("css: non-ASCII white space outside a string")
	}
	if strings.Contains(text, "\r") {
		return nil, options.Unsupported("css: carriage return")
	}
	defer func() {
		if r := recover(); r != nil {
			switch e := r.(type) {
			case unsupportedPanic:
				d, err = nil, options.Unsupported("css: %s", string(e))
			case *cssSyntaxError:
				d, err = nil, options.Unsupported("css: %s", e.Error())
			case *valueError:
				d, err = nil, options.Unsupported("css: values parser: %s", e.msg)
			case *selectorError:
				d, err = nil, options.Unsupported("css: selector parser: %s", e.msg)
			default:
				// A Go runtime error is a TypeError in the original: Prettier throws there too.
				d, err = nil, options.Unsupported("css: %v", fmt.Sprint(r))
			}
		}
	}()
	root, err := parseCSSText(text, o.Parser)
	if err != nil {
		return nil, err
	}
	pr := &printer{o: &printOpts{
		parser:        o.Parser,
		singleQuote:   o.SingleQuote,
		originalText:  text,
		trailingComma: o.TrailingComma,
		o:             o,
	}}
	pr.path.push(root, "")
	return pr.print(), nil
}

// hasUnsafeSpace reports a JavaScript-only white space character outside a quoted string.
func hasUnsafeSpace(text string) bool {
	has := false
	for _, s := range jsOnlySpaces {
		if strings.Contains(text, s) {
			has = true
		}
	}
	if !has {
		return false
	}
	isUnsafeAt := func(i int) bool {
		for _, s := range jsOnlySpaces {
			if strings.HasPrefix(text[i:], s) {
				return true
			}
		}
		return false
	}
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(text) && text[j] != c && text[j] != '\n' {
				if text[j] == '\\' {
					j++
				}
				j++
			}
			if j >= len(text) || text[j] != c {
				return true
			}
			i = j
		case c >= 0x80 || c == '\v':
			if isUnsafeAt(i) {
				return true
			}
		}
	}
	return false
}
