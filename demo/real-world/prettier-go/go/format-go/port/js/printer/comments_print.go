// Port of Prettier 3.10.1 src/main/comments/print.js and src/language-js/print/comment.js,
// src/language-js/comments/will-print-own-comments.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printCommentNode is language-js/print/comment.js printComment for the current path node.
func (p *printer) printCommentNode() D {
	c := p.path.Node()
	c.Printed = true
	return p.printJsComment(c)
}

func (p *printer) printJsComment(c *ast.Node) D {
	if isLineCommentNode(c) {
		return trimEndJS(p.text[locStart(c):locEnd(c)])
	}
	if lines := getIndentableBlockCommentLines(c); len(lines) > 0 {
		isJsdoc := len(c.Value) > 0 && c.Value[0] == '*' && (len(c.Value) < 2 || c.Value[1] != '*')
		parts := []D{}
		for i, line := range lines {
			switch {
			case i == 0:
				parts = append(parts, []D{trimEndJS(line), doc.Hardline})
			case i == len(lines)-1:
				parts = append(parts, []D{" ", line})
			default:
				trimmed := trimEndJS(line)
				content := []D{" ", trimmed}
				if isJsdoc && trimmed != "*" && strings.HasSuffix(line, "  ") {
					parts = append(parts, []D{content, "  ", doc.MarkAsRoot(doc.Literalline)})
				} else {
					parts = append(parts, []D{content, doc.Hardline})
				}
			}
		}
		return []D{"/", parts, "/"}
	}
	if isBlockCommentNode(c) {
		return []D{"/*", doc.ReplaceEndOfLine(c.Value, doc.Literalline), "*/"}
	}
	p.unsupported("not a comment")
	return nil
}

func (p *printer) printLeadingComment() D {
	c := p.path.Node()
	parts := []D{p.printCommentNode()}
	if isBlockCommentNode(c) {
		var lb D = " "
		if hasNewline(p.text, locEnd(c), false) {
			if hasNewline(p.text, locStart(c), true) {
				lb = doc.Hardline
			} else {
				lb = doc.LineD
			}
		}
		parts = append(parts, lb)
	} else {
		parts = append(parts, doc.Hardline)
	}
	idx := skipNewline(p.text, skipSpaces(p.text, locEnd(c), false), false)
	if idx != noIndex && hasNewline(p.text, idx, false) {
		parts = append(parts, doc.Hardline)
	}
	return parts
}

type printedTrailing struct {
	doc           D
	isBlock       bool
	hasLineSuffix bool
}

func (p *printer) printTrailingComment(prev *printedTrailing) *printedTrailing {
	c := p.path.Node()
	printed := p.printCommentNode()
	isBlock := isBlockCommentNode(c)
	if (prev != nil && prev.hasLineSuffix && !prev.isBlock) || hasNewline(p.text, locStart(c), true) {
		empty := isPreviousLineEmptyBeforeIndex(p.text, locStart(c))
		var e D = ""
		if empty {
			e = doc.Hardline
		}
		return &printedTrailing{doc: doc.LineSuffixB([]D{doc.Hardline, e, printed}), isBlock: isBlock, hasLineSuffix: true}
	}
	if !isBlock || (prev != nil && prev.hasLineSuffix) {
		return &printedTrailing{doc: []D{doc.LineSuffixB([]D{" ", printed}), doc.BreakParent}, isBlock: isBlock, hasLineSuffix: true}
	}
	return &printedTrailing{doc: []D{" ", printed}, isBlock: isBlock}
}

// danglingOpts are printDanglingComments' options.
type danglingOpts struct {
	indent    bool
	marker    string
	filter    func(*ast.Node) bool
	separator D // nil: the default (hardline, or two after an empty line)
}

// printDanglingComments is printDanglingComments(path, options, opts).
func (p *printer) printDanglingComments(o danglingOpts) D {
	n := p.path.Node()
	if n == nil {
		return ""
	}
	set := map[*ast.Node]bool{}
	for _, c := range n.Comments {
		if !(c.Leading || c.Trailing || commentMarker(c) != o.marker || (o.filter != nil && !o.filter(c))) {
			set[c] = true
		}
	}
	if len(set) == 0 {
		return ""
	}
	var parts []D
	var prev *ast.Node
	p.path.Each(func(int) {
		c := p.path.Node()
		if !set[c] {
			return
		}
		if prev != nil {
			if o.separator != nil {
				parts = append(parts, o.separator)
			} else if isPreviousLineEmptyBeforeIndex(p.text, locStart(c)) {
				parts = append(parts, []D{doc.Hardline, doc.Hardline})
			} else {
				parts = append(parts, doc.Hardline)
			}
		}
		parts = append(parts, p.printCommentNode())
		prev = c
	}, "comments")
	if o.indent {
		return doc.IndentB([]D{doc.Hardline, parts})
	}
	return parts
}

// printLeadingComments is printLeadingComments(path, options, {filter}).
func (p *printer) printLeadingComments(filter func(*ast.Node) bool) D {
	n := p.path.Node()
	if n == nil {
		return ""
	}
	set := map[*ast.Node]bool{}
	for _, c := range n.Comments {
		if !p.printedComments[c] && c.Leading && (filter == nil || filter(c)) {
			set[c] = true
		}
	}
	if len(set) == 0 {
		return ""
	}
	var out []D
	p.path.Each(func(int) {
		if set[p.path.Node()] {
			out = append(out, p.printLeadingComment())
		}
	}, "comments")
	return out
}

// printTrailingComments is printTrailingComments(path, options, {filter}).
func (p *printer) printTrailingComments(filter func(*ast.Node) bool) D {
	n := p.path.Node()
	if n == nil {
		return ""
	}
	should := map[*ast.Node]bool{}
	for _, c := range n.Comments {
		if c.Trailing && !p.printedComments[c] && (filter == nil || filter(c)) {
			should[c] = true
		}
	}
	if len(should) == 0 {
		return ""
	}
	var docs []D
	var prev *printedTrailing
	p.path.Each(func(int) {
		c := p.path.Node()
		if !c.Trailing {
			return
		}
		prev = p.printTrailingComment(prev)
		if should[c] {
			docs = append(docs, prev.doc)
		}
	}, "comments")
	return docs
}

// printCommentsSeparately is printCommentsSeparately(path, options, {filter}).
func (p *printer) printCommentsSeparately(filter func(*ast.Node) bool) (leading, trailing D) {
	return p.printLeadingComments(filter), p.printTrailingComments(filter)
}

// printComments is printComments(path, doc, options).
func (p *printer) printComments(d D) D {
	return p.printCommentsFiltered(d, nil)
}

func (p *printer) printCommentsFiltered(d D, filter func(*ast.Node) bool) D {
	leading := p.printLeadingComments(filter)
	trailing := p.printTrailingComments(filter)
	if truthyDoc(leading) || truthyDoc(trailing) {
		return doc.InheritLabel(d, func(d D) D { return []D{leading, d, trailing} })
	}
	return d
}

// truthyDoc is JavaScript truthiness of a doc built by these printers: "" is false, an
// array (even empty) is true.
func truthyDoc(d D) bool {
	switch d := d.(type) {
	case nil:
		return false
	case string:
		return d != ""
	}
	return true
}

var isClassLike = typeCheck("ClassDeclaration", "ClassExpression", "StructDeclaration", "DeclareClass", "DeclareInterface", "InterfaceDeclaration", "RecordDeclaration", "TSInterfaceDeclaration")

// willPrintOwnComments is language-js/comments/will-print-own-comments.js.
func (p *printer) willPrintOwnComments() bool {
	path := p.path
	key, parent := path.Key(), path.Parent()
	if parent != nil {
		if (key == "types" && isUnionType(parent)) ||
			(key == "argument" && parent.Type == "JSXSpreadAttribute") ||
			(key == "expression" && parent.Type == "JSXSpreadChild") ||
			(key == "superClass" && (isClass(parent) || parent.Type == "StructDeclaration")) ||
			((key == "id" || key == "typeParameters") && isClassLike(parent)) ||
			(key == "patterns" && parent.Type == "MatchOrPattern") ||
			isIifeCalleeOrTaggedTemplateExpressionTag(path) {
			return true
		}
	}
	n := path.Node()
	if hasNodeIgnoreComment(n) {
		return false
	}
	if n.Type == "ExpressionStatement" {
		return p.shouldExpressionStatementPrintOwnComments()
	}
	if isUnionType(n) {
		return shouldUnionTypePrintOwnComments(path)
	}
	if isJsxElement(n) {
		return true
	}
	return false
}

func (p *printer) shouldExpressionStatementPrintOwnComments() bool {
	if !p.shouldExpressionStatementPrintLeadingSemicolon() {
		return false
	}
	lead := getComments(p.path.Node(), cfLeading)
	return len(lead) > 0 && isTypeCastComment(lead[len(lead)-1])
}
