// Package printer is Prettier 3.10.1's estree printer (src/language-js/printer-estree and
// src/language-js/print/*) with the generic parts it runs in: src/main/ast-to-doc.js
// (printAstToDoc, mainPrint and its cache), src/main/comments/ (attach and print) and
// src/common/ast-path.js. It prints the typescript-estree AST of port/js/ast.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package printer

import (
	"errors"

	"format_go/port/doc"
	"format_go/port/js/ast"
	"format_go/port/options"
)

// D is shorthand for doc.Doc.
type D = doc.Doc

// printArgs are the `args` Prettier's print functions pass down (assignmentLayout,
// expandFirstArg, expandLastArg).
type printArgs struct {
	assignmentLayout string
	expandFirstArg   bool
	expandLastArg    bool
}

type unsupportedPanic struct{ err error }

// printer holds what Prettier keeps in `options` and the closure of printAstToDoc.
type printer struct {
	o               *options.Options
	text            string
	path            *AstPath
	cache           map[*ast.Node]D
	childCache      map[*ast.Node][]*ast.Node
	comments        []*ast.Node
	printedComments map[*ast.Node]bool

	inJestEach   bool   // options.__inJestEach
	stripped     string // stripComments cache
	strippedDone bool
}

func (p *printer) unsupported(format string, args ...any) {
	// The port of a JavaScript `throw`: Doc recovers it and returns the error.
	err := unsupportedPanic{options.Unsupported(format, args...)}
	panic(err)
}

// Doc returns the doc Prettier's estree printer builds for the program (comments attached
// with Prettier's algorithm and the JS handlers, printed, the final hardline included), for
// o.Parser "typescript" or "babel" (both get the typescript-estree AST here). Anything not
// ported returns an error wrapping options.ErrUnsupported.
func Doc(prog *ast.Program, o *options.Options) (d doc.Doc, err error) {
	if prog == nil || prog.Root == nil {
		return nil, options.Unsupported("no program")
	}
	if o.Parser != "typescript" && o.Parser != "babel" && o.Parser != "babel-ts" {
		return nil, options.Unsupported("parser %s", o.Parser)
	}
	if err := checkOptions(o); err != nil {
		return nil, err
	}
	p := &printer{
		o:               o,
		text:            prog.Text,
		cache:           map[*ast.Node]D{},
		childCache:      map[*ast.Node][]*ast.Node{},
		comments:        prog.Comments,
		printedComments: map[*ast.Node]bool{},
	}
	defer func() {
		if r := recover(); r != nil {
			if u, ok := r.(unsupportedPanic); ok {
				d, err = nil, u.err
				return
			}
			d, err = nil, options.Unsupported("internal error: %v", r)
			if debugPanics {
				panic(r)
			}
		}
	}()
	if o.Parser == "babel" && hasTypeScriptSyntax(prog.Root) {
		// Prettier's babel parser (jsx and flow plugins) rejects or reads differently the
		// TypeScript syntax typescript-estree accepts in a .js file.
		return nil, options.Unsupported("typescript syntax with the babel parser")
	}
	p.attachComments(prog.Root, prog.Comments)
	p.path = newAstPath(prog.Root)
	d = p.callPluginPrintFunction(nil)
	for _, c := range prog.Comments {
		if !c.Printed && !p.printedComments[c] {
			return nil, options.Unsupported("comment %q was not printed", c.Value)
		}
	}
	return d, nil
}

// debugPanics makes internal panics crash (tests set it).
var debugPanics = false

func checkOptions(o *options.Options) error {
	if o.ExperimentalTernaries {
		return options.Unsupported("experimentalTernaries")
	}
	if o.ExperimentalOperatorPosition != "" && o.ExperimentalOperatorPosition != "end" {
		return options.Unsupported("experimentalOperatorPosition")
	}
	if o.ObjectWrap != "" && o.ObjectWrap != "preserve" {
		return options.Unsupported("objectWrap")
	}
	if o.QuoteProps != "" && o.QuoteProps != "as-needed" {
		return options.Unsupported("quoteProps")
	}
	if o.ArrowParens != "" && o.ArrowParens != "always" {
		return options.Unsupported("arrowParens")
	}
	if !o.BracketSpacing || o.BracketSameLine || o.JSXSingleQuote || o.SingleAttributePerLine {
		return options.Unsupported("jsx/bracket options")
	}
	switch o.TrailingComma {
	case "all", "none", "es5":
	default:
		return options.Unsupported("trailingComma %s", o.TrailingComma)
	}
	return nil
}

// print is mainPrint(selector): prints the node at names (none: the current node).
func (p *printer) print(names ...any) D {
	return p.printWith(nil, names...)
}

// printWith is mainPrint(selector, args).
func (p *printer) printWith(args *printArgs, names ...any) D {
	if len(names) == 0 {
		return p.mainPrintInternal(args)
	}
	return p.path.Call(func() any { return p.mainPrintInternal(args) }, names...)
}

// mapPrint is path.map(print, ...names).
func (p *printer) mapPrint(names ...any) []D {
	return p.path.Map(func(int) any { return p.mainPrintInternal(nil) }, names...)
}

func (p *printer) mainPrintInternal(args *printArgs) D {
	n := p.path.Node()
	if n == nil {
		return ""
	}
	if args == nil {
		if d, ok := p.cache[n]; ok {
			return d
		}
	}
	d := p.callPluginPrintFunction(args)
	if args == nil {
		p.cache[n] = d
	}
	return d
}

func (p *printer) callPluginPrintFunction(args *printArgs) D {
	n := p.path.Node()
	var d D
	if p.hasPrettierIgnore() {
		d = p.printIgnoredMain(args)
	} else {
		d = p.printEstree(args)
	}
	if len(n.Comments) > 0 && !p.willPrintOwnComments() {
		d = p.printComments(d)
	}
	return d
}

// hasPrettierIgnore is the printer's hasPrettierIgnore (utilities/is-ignored.js).
func (p *printer) hasPrettierIgnore() bool { return isIgnored(p.path) }

// printIgnoredMain is src/main/print-ignored.js: the original text, comments inside marked
// printed, through the printer's printPrettierIgnored (printEstree).
func (p *printer) printIgnoredMain(args *printArgs) D {
	n := p.path.Node()
	start, end := locStart(n), locEnd(n)
	for _, c := range p.comments {
		if locStart(c) >= start && locEnd(c) <= end {
			p.printedComments[c] = true
		}
	}
	return p.printEstree(args)
}

// errUnsupported reports whether err is an unsupported error.
func errUnsupported(err error) bool { return errors.Is(err, options.ErrUnsupported) }

func errorf(format string, args ...any) error { return options.Unsupported(format, args...) }

// hasTypeScriptSyntax reports whether the tree has a TypeScript-only node.
func hasTypeScriptSyntax(root *ast.Node) bool {
	found := false
	var walk func(n *ast.Node)
	walk = func(n *ast.Node) {
		if found {
			return
		}
		if len(n.Type) > 2 && n.Type[:2] == "TS" {
			found = true
			return
		}
		n.Children(func(_ string, _ int, c *ast.Node) { walk(c) })
	}
	walk(root)
	return found
}
