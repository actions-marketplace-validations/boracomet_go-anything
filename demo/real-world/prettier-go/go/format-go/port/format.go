package port

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"

	"format_go/port/doc"
	"format_go/port/options"
)

// The dispatcher: Prettier 3.10.1's format() around the language ports (src/main/core.js
// formatWithCursor, normalizeInputAndOptions and coreFormat; src/utilities/infer-parser.js;
// src/main/multiparser.js textToDoc for embedded code).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

type language struct {
	name, parser                                 string
	extensions, filenames, aliases, interpreters []string
}

// DocFunc is a language port's entry: the doc of text (BOM-stripped, "\n" line ends, not
// blank) for o.Parser.
type DocFunc func(text string, o *options.Options) (doc.Doc, error)

var (
	docFuncsMu sync.RWMutex
	docFuncs   = map[string]DocFunc{}
)

// Register makes parsers answer through fn.
func Register(fn DocFunc, parsers ...string) {
	docFuncsMu.Lock()
	defer docFuncsMu.Unlock()
	for _, p := range parsers {
		docFuncs[p] = fn
	}
}

func docFunc(parser string) DocFunc {
	docFuncsMu.RLock()
	defer docFuncsMu.RUnlock()
	return docFuncs[parser]
}

// InferParser is inferParser for a file path (getLanguageByFileName: file names first, then
// extensions, on the lowercased basename). It returns "" when no language matches; a file
// without an extension may still have a language by its shebang, which only Prettier checks.
func InferParser(path string) string {
	if path == "" {
		return ""
	}
	base := strings.ToLower(filepath.Base(path))
	for _, l := range languages {
		for _, n := range l.filenames {
			if strings.ToLower(n) == base {
				return l.parser
			}
		}
	}
	for _, l := range languages {
		for _, e := range l.extensions {
			if strings.HasSuffix(base, e) {
				return l.parser
			}
		}
	}
	return ""
}

// ParserByLanguageName is getLanguageByLanguageName (Markdown code fences use it): the
// language's name in lower case, an alias, or an extension.
func ParserByLanguageName(name string) string {
	if name == "" {
		return ""
	}
	for _, l := range languages {
		if strings.ToLower(l.name) == name {
			return l.parser
		}
	}
	for _, l := range languages {
		for _, a := range l.aliases {
			if a == name {
				return l.parser
			}
		}
	}
	for _, l := range languages {
		for _, e := range l.extensions {
			if e == "."+name {
				return l.parser
			}
		}
	}
	return ""
}

// jsWhitespace is what String.prototype.trim removes.
func jsWhitespace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xA0, 0x1680, 0x2028, 0x2029, 0x202F, 0x205F, 0x3000, 0xFEFF:
		return true
	}
	return r >= 0x2000 && r <= 0x200A
}

const bom = "\uFEFF"

// FormatText is format(text, options) once the options are resolved (o.Parser set): BOM and
// line ends handled as normalizeInputAndOptions does, then coreFormat.
func FormatText(text string, o *options.Options) (string, error) {
	o = o.Clone()
	hasBOM := strings.HasPrefix(text, bom)
	if hasBOM {
		text = text[len(bom):]
	}
	if o.EndOfLine == "auto" {
		o.EndOfLine = "lf"
		if i := strings.IndexByte(text, '\r'); i >= 0 {
			o.EndOfLine = "cr"
			if i+1 < len(text) && text[i+1] == '\n' {
				o.EndOfLine = "crlf"
			}
		}
	}
	if strings.Contains(text, "\r") {
		text = strings.ReplaceAll(text, "\r\n", "\n")
		text = strings.ReplaceAll(text, "\r", "\n")
	}
	formatted, err := coreFormat(text, o)
	if err != nil {
		return "", err
	}
	if hasBOM {
		formatted = bom + formatted
	}
	return formatted, nil
}

func coreFormat(text string, o *options.Options) (string, error) {
	if strings.TrimFunc(text, jsWhitespace) == "" {
		return "", nil
	}
	d, err := TextToDoc(o.Parser, text, o)
	if err != nil {
		var se *options.SyntaxError
		if errors.As(err, &se) {
			se.Locate(text)
		}
		return "", err
	}
	return doc.PrintDocToString(d, o.DocOptions()), nil
}

// TextToDoc is the doc of text for parser, with o.Embed set for the language's embedded code.
func TextToDoc(parser, text string, o *options.Options) (doc.Doc, error) {
	fn := docFunc(parser)
	if fn == nil {
		return nil, options.Unsupported("parser %q is not ported", parser)
	}
	o = o.Clone()
	o.Parser = parser
	o.Embed = embed
	return fn(text, o)
}

// embed is textToDoc of src/main/multiparser.js: the embedded text's doc without its final
// hardline.
func embed(parser, text string, o *options.Options) (doc.Doc, error) {
	d, err := TextToDoc(parser, text, o)
	if err != nil {
		return nil, err
	}
	return doc.StripTrailingHardline(d), nil
}
