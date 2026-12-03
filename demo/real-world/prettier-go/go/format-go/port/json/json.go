// Package json is the Go port of Prettier 3.10.1's JSON formatting: the `json`, `json5`,
// `jsonc` and `json-stringify` parsers (src/language-json/parsers.js, parse/json.js), the
// `estree-json` printer used by `json-stringify` (src/language-json/print/json.js) and the part
// of the estree printer the other three parsers use (estree.go), with the comment algorithm
// (comments.go, estree_comments.go).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// @babel/parser is MIT licensed, Copyright (C) 2012-2014 by various contributors
// (LICENSE-babel-parser).
package json

import (
	"strings"
	"unicode/utf8"

	"format_go/port/doc"
	"format_go/port/options"
)

// Doc parses text (already BOM-stripped, CRLF normalized to "\n", non-empty) with o.Parser and
// returns the doc Prettier's printer builds for it, the final hardline included, comments
// attached and printed. Unsupported input returns an error wrapping options.ErrUnsupported.
func Doc(text string, o *options.Options) (d doc.Doc, err error) {
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, options.Unsupported("json: internal error: %v", r)
		}
	}()
	switch o.Parser {
	case "json", "json5", "jsonc", "json-stringify":
	default:
		return nil, options.Unsupported("json: parser %q", o.Parser)
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, '\r') {
		return nil, options.Unsupported("json: invalid UTF-8 or carriage return")
	}
	src := []rune(text)
	value, comments, err := parseJSON(src, o.Parser != "json-stringify", o.Parser == "jsonc")
	if err != nil {
		return nil, err
	}
	if o.Parser == "json-stringify" {
		return printJSONStringify(value, o), nil
	}
	oo := o.Clone()
	if oo.Parser == "json" {
		// normalize-format-options.js
		oo.TrailingComma = "none"
	}
	if len(comments) > 0 && hasTemplateLiteral(value) {
		// The estree embed step formats template literals marked by a comment (`/* GraphQL */`,
		// `/* HTML */`); not ported.
		return nil, options.Unsupported("json: template literal with comments")
	}
	root := &Node{Type: "JsonRoot", Start: 0, End: len(src), Value: value}
	attachComments(root, comments, src)
	p := &printer{text: src, o: oo, ignoredPrinted: map[*Comment]bool{}, siblingsQuoted: map[*Node]bool{}}
	d = p.print(root, nil, "")
	if p.err != nil {
		return nil, p.err
	}
	for _, c := range comments {
		if !c.Printed && !p.ignoredPrinted[c] {
			// ensureAllCommentsPrinted throws.
			return nil, options.Unsupported("json: comment was not printed")
		}
	}
	return d, nil
}
