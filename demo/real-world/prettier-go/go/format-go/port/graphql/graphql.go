// Package graphql is the Go port of Prettier 3.10.1's GraphQL support (src/language-graphql)
// with graphql-js 17.1.0's lexer and parser, and of Prettier's generic comment attachment and
// printing (comments.go, comments_text.go: not GraphQL-specific).
//
// This file ports src/language-graphql/parser-graphql.js (parse, parseComments) and the
// printAstToDoc flow of src/main/ast-to-doc.js for the graphql printer.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// graphql-js is MIT licensed, Copyright (c) GraphQL Contributors (LICENSE-graphql-js).
package graphql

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
	if o.Parser != "graphql" {
		return nil, options.Unsupported("graphql: parser %q", o.Parser)
	}
	if !utf8.ValidString(text) {
		return nil, options.Unsupported("graphql: text is not valid UTF-8")
	}
	if strings.ContainsRune(text, '\r') {
		// Prettier normalizes every line ending to "\n" before parsing; a lone CR left here
		// would lex as a newline but survive in prettier-ignore'd text.
		return nil, options.Unsupported("graphql: carriage return in text")
	}
	defer func() {
		if r := recover(); r != nil {
			d, err = nil, options.Unsupported("graphql: %v", r)
		}
	}()
	ast, tokens, perr := parse(text)
	if perr != nil {
		return nil, options.Unsupported("graphql: %v", perr)
	}
	comments := make([]*Comment, len(tokens))
	for i, t := range tokens {
		comments[i] = &Comment{Start: t.start, End: t.end, Value: t.value, Data: t}
	}
	host := &CommentHost{
		Text:     text,
		LocStart: func(n any) int { return n.(*Node).Start },
		LocEnd:   func(n any) int { return n.(*Node).End },
		Children: func(n any) []any {
			cs := n.(*Node).children()
			out := make([]any, len(cs))
			for i, c := range cs {
				out[i] = c
			}
			return out
		},
		// canAttachComment: node.kind !== "Comment" (comments are never children here).
		CanAttachComment: func(any, []any) bool { return true },
		// printComment: "#" + comment.value.trimEnd().
		PrintComment: func(c *Comment) doc.Doc { return "#" + jsTrimEnd(c.Value) },
	}
	p := &printer{text: text, o: o}
	p.comments = AttachComments(host, ast, comments)
	d = p.print(ast)
	if p.err != nil {
		return nil, p.err
	}
	if err := p.comments.EnsureAllPrinted(); err != nil {
		return nil, options.Unsupported("graphql: %v", err)
	}
	return d, nil
}
