// Package markdown is the Go port of Prettier 3.10.1's Markdown support
// (src/language-markdown/) for the parser `markdown`, with the parser stack Prettier 3.10.1
// bundles for it: micromark 4 with the GFM, math, wiki link and liquid extensions, and
// mdast-util-from-markdown 2 (see parse.go). The `mdx` parser (remark-parse 8) is not ported.
//
// This file ports src/language-markdown/embed.js, src/main/front-matter/embed.js and the
// language-name part of src/utilities/infer-parser.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package markdown

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"format_go/port/doc"
	"format_go/port/options"
)

func unsupported(format string, args ...any) error { return options.Unsupported(format, args...) }

// Doc parses text (BOM-stripped, LF line endings, non-empty) as Markdown and returns the doc
// Prettier prints for it. Input it does not cover returns an error wrapping
// options.ErrUnsupported.
func Doc(text string, o *options.Options) (d doc.Doc, err error) {
	if o.Parser != "markdown" && o.Parser != "remark" {
		return nil, unsupported("markdown: parser %q", o.Parser)
	}
	switch o.ProseWrap {
	case "always", "never", "preserve":
	default:
		return nil, unsupported("markdown: proseWrap %q", o.ProseWrap)
	}
	if !utf8.ValidString(text) {
		return nil, unsupported("markdown: invalid UTF-8")
	}
	if strings.ContainsRune(text, '\r') {
		return nil, unsupported("markdown: carriage return")
	}
	if o.TabWidth <= 0 {
		return nil, unsupported("markdown: tabWidth %d", o.TabWidth)
	}
	defer func() {
		if r := recover(); r != nil {
			d = nil
			if pe, ok := r.(parseError); ok {
				err = unsupported("markdown: %s", string(pe))
				return
			}
			err = fmt.Errorf("%w: markdown: internal error: %v", errInternal, r)
		}
	}()
	root, err := parseMarkdown(text)
	if err != nil {
		return nil, err
	}
	pr := &printer{o: o, text: text}
	if err := pr.preprocess(root); err != nil {
		return nil, err
	}
	pr.push(root, -1)
	d = pr.print()
	if pr.err != nil {
		return nil, pr.err
	}
	return d, nil
}

// errInternal marks a bug of the port (a panic): still unsupported for the caller.
var errInternal = fmt.Errorf("%w (internal)", options.ErrUnsupported)

// embed is the printer's embed for the current node (computed when it is printed: Prettier
// computes it before printing, the result is the same).
func (p *printer) embed() (doc.Doc, bool) {
	if p.o.EmbeddedLanguageFormatting != "auto" {
		return nil, false
	}
	n := p.node()
	switch n.Type {
	case "frontMatter":
		fm := n.fm
		if fm.language != "yaml" && fm.language != "toml" {
			return nil, false
		}
		value := strings.TrimFunc(fm.value, isJSSpaceRune)
		explicit := ""
		if fm.explicitLanguage != nil {
			explicit = *fm.explicitLanguage
		}
		if value == "" {
			return doc.MarkAsRoot([]doc.Doc{fm.startDelimiter, explicit, doc.Hardline, "", "", fm.endDelimiter}), true
		}
		parser := "yaml"
		if fm.language != "yaml" {
			parser = inferParserForLanguage(fm.language)
		}
		if parser == "" {
			return nil, false
		}
		d, ok := p.textToDoc(parser, value, "")
		if !ok {
			return nil, false
		}
		var after doc.Doc = ""
		if s, isStr := d.(string); !isStr || s != "" {
			after = doc.Hardline
		}
		return doc.MarkAsRoot([]doc.Doc{fm.startDelimiter, explicit, doc.Hardline, d, after, fm.endDelimiter}), true
	case "code":
		if n.IsIndented || n.Lang == nil || *n.Lang == "" {
			return nil, false
		}
		lang := *n.Lang
		var parser string
		switch lang {
		case "angular-ts":
			parser = inferParserForLanguage("typescript")
		case "angular-html":
			parser = "angular"
		default:
			parser = inferParserForLanguage(lang)
		}
		if parser == "" {
			return nil, false
		}
		filepath := ""
		switch lang {
		case "ts", "typescript":
			filepath = "dummy.ts"
		case "tsx":
			filepath = "dummy.tsx"
		}
		d, ok := p.textToDoc(parser, n.Value, filepath)
		if !ok {
			return nil, false
		}
		opts := p.o.DocOptions()
		opts.PrintWidth = 1 << 30
		opts.EndOfLine = "\n"
		style := printCodeFences(doc.PrintDocToString(d, opts))
		meta := ""
		if n.Meta != nil && *n.Meta != "" {
			meta = " " + *n.Meta
		}
		return doc.MarkAsRoot([]doc.Doc{style, lang, meta, doc.Hardline, doc.ReplaceEndOfLine(d, doc.Literalline), doc.Hardline, style}), true
	}
	return nil, false
}

// textToDoc formats embedded code through o.Embed. Prettier ignores an embedded formatting
// error (src/main/print-embedded.js: the code is printed as is): a syntax error the port is
// sure of (options.SyntaxError) is that; any other failure makes the whole file unsupported.
func (p *printer) textToDoc(parser, text, filepath string) (doc.Doc, bool) {
	if p.o.Embed == nil {
		p.fail(unsupported("markdown: embedded %s code (no Embed)", parser))
		return nil, false
	}
	o := p.o.Clone()
	o.Parser = parser
	if filepath != "" {
		o.Filepath = filepath
	}
	d, err := p.o.Embed(parser, text, o)
	if err != nil {
		var se *options.SyntaxError
		if errors.As(err, &se) {
			return nil, false
		}
		if !errors.Is(err, options.ErrUnsupported) {
			err = unsupported("markdown: embedded %s: %v", parser, err)
		}
		p.fail(err)
		return nil, false
	}
	return d, true
}

type language struct {
	name       string
	parser     string
	aliases    []string
	extensions []string
}

// languages are Prettier 3.10.1's bundled languages in the order inferParser searches them
// (plugins reversed: yaml, markdown, json, js, html, handlebars, graphql, css).
var languages = []language{
	{"YAML", "yaml", []string{"yml"}, []string{".yml", ".mir", ".reek", ".rviz", ".sublime-syntax", ".syntax", ".yaml", ".yaml-tmlanguage", ".yaml.sed", ".yml.mysql"}},
	{"Markdown", "markdown", []string{"md", "pandoc"}, []string{".md", ".livemd", ".markdown", ".mdown", ".mdwn", ".mkd", ".mkdn", ".mkdown", ".ronn", ".scd", ".workbook"}},
	{"MDX", "mdx", []string{"md", "pandoc"}, []string{".mdx"}},
	{"JSON.stringify", "json-stringify", []string{"geojson", "jsonl", "sarif", "topojson"}, []string{".importmap"}},
	{"JSON", "json", []string{"geojson", "jsonl", "sarif", "topojson"}, []string{".json", ".4DForm", ".4DProject", ".avsc", ".geojson", ".gltf", ".har", ".ice", ".JSON-tmLanguage", ".json.example", ".mcmeta", ".sarif", ".slnlaunch", ".tact", ".tfstate", ".tfstate.backup", ".topojson", ".webapp", ".webmanifest", ".yy", ".yyp"}},
	{"JSON with Comments", "jsonc", []string{"jsonc"}, []string{".jsonc", ".code-snippets", ".code-workspace", ".hujson", ".sublime-build", ".sublime-color-scheme", ".sublime-commands", ".sublime-completions", ".sublime-keymap", ".sublime-macro", ".sublime-menu", ".sublime-mousemap", ".sublime-project", ".sublime-settings", ".sublime-theme", ".sublime-workspace", ".sublime_metrics", ".sublime_session"}},
	{"JSON5", "json5", nil, []string{".json5"}},
	{"JavaScript", "babel", []string{"js", "node"}, []string{".js", "._js", ".bones", ".cjs", ".es", ".es6", ".gs", ".jake", ".javascript", ".jsb", ".jscad", ".jsfl", ".jslib", ".jsm", ".jspre", ".jss", ".mjs", ".njs", ".pac", ".sjs", ".ssjs", ".xsjs", ".xsjslib", ".start.frag", ".end.frag", ".wxs"}},
	{"Flow", "flow", nil, []string{".js.flow"}},
	{"JSX", "babel", nil, []string{".jsx"}},
	{"TypeScript", "typescript", []string{"ts"}, []string{".ts", ".cts", ".mts"}},
	{"TSX", "typescript", []string{"typescriptreact"}, []string{".tsx"}},
	{"Angular", "angular", []string{"xhtml"}, []string{".component.html"}},
	{"HTML", "html", []string{"xhtml"}, []string{".html", ".hta", ".htm", ".html.hl", ".inc", ".xht", ".xhtml"}},
	{"Lightning Web Components", "lwc", []string{"LWC", "lwc"}, nil},
	{"MJML", "mjml", []string{"MJML", "mjml"}, []string{".mjml"}},
	{"Vue", "vue", nil, []string{".vue"}},
	{"Handlebars", "glimmer", []string{"hbs", "htmlbars"}, []string{".handlebars", ".hbs"}},
	{"GraphQL", "graphql", nil, []string{".graphql", ".gql", ".graphqls"}},
	{"CSS", "css", nil, []string{".css", ".wxss"}},
	{"PostCSS", "css", nil, []string{".pcss", ".postcss"}},
	{"Less", "less", []string{"less-css"}, []string{".less"}},
	{"SCSS", "scss", nil, []string{".scss"}},
}

// inferParserForLanguage is inferParser(options, {language}).
func inferParserForLanguage(name string) string {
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
