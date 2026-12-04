// Package yaml is the Go port of Prettier 3.10.1's YAML support (src/language-yaml/) with the
// parser stack Prettier bundles: yaml 2.9.1 (lexer, CST parser, composer) and
// yaml-unist-parser 3.2.1 (unist tree, comment attachment).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// yaml is ISC licensed, Copyright Eemeli Aro (LICENSE-yaml).
// yaml-unist-parser is MIT licensed, Copyright (c) Ika (LICENSE-yaml-unist-parser).
package yaml

import (
	"regexp"

	"format_go/port/doc"
	"format_go/port/options"
)

var reRCFile = regexp.MustCompile(`(?:[/\\]|^)\.(?:prettier|stylelint|lintstaged)rc$`)

// Doc parses text (BOM-stripped, "\n" line ends) as YAML and returns the doc Prettier's
// printer-yaml builds for it. Input this port does not cover returns ErrUnsupported.
func Doc(text string, o *options.Options) (d doc.Doc, err error) {
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(unsupported); ok {
				err = options.Unsupported("yaml: %s", u.msg)
			} else {
				err = options.Unsupported("yaml: internal error: %v", r)
			}
			d = nil
		}
	}()
	if o.Parser != "" && o.Parser != "yaml" {
		return nil, options.Unsupported("yaml: parser %s", o.Parser)
	}
	root := parseYAML(text)
	if o.Filepath != "" && reRCFile.MatchString(o.Filepath) {
		// embed.js: try to print the whole file as JSON first
		if o.Embed == nil {
			return nil, options.Unsupported("yaml: .rc file as json")
		}
		jd, jerr := o.Embed("json", text, o)
		if jerr != nil {
			return nil, options.Unsupported("yaml: .rc file as json: %v", jerr)
		}
		return []doc.Doc{jd, doc.Hardline}, nil
	}
	p := &printer{text: text, o: o, printed: map[int]bool{}}
	return p.print(&path{node: root, allLast: true}), nil
}
