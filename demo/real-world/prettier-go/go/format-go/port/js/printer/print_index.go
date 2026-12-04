// Port of Prettier 3.10.1 src/language-js/print/index.js (the estree printer's print) and
// print/ignored.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
)

func (p *printer) printWithoutParentheses(args *printArgs) D {
	if d, ok := p.printJsx(); ok {
		return d
	}
	if d, ok := p.printTypescript(args); ok {
		return d
	}
	return p.printEstreeNode(args)
}

var shouldPrintDirectly = typeCheck("ClassMethod", "ClassPrivateMethod", "ClassProperty", "ClassAccessorProperty",
	"StructDeclaration", "AccessorProperty", "AbstractPropertyDefinition", "TSAbstractAccessorProperty",
	"PropertyDefinition", "TSAbstractPropertyDefinition", "ClassPrivateProperty", "MethodDefinition",
	"AbstractMethodDefinition", "TSAbstractMethodDefinition", "TSDeclareMethod")

// printEstree is print/index.js print().
func (p *printer) printEstree(args *printArgs) D {
	n := p.path.Node()
	var d D
	if isIgnored(p.path) {
		d = p.printIgnored()
	} else {
		d = p.printWithoutParentheses(args)
	}
	if !truthyDoc(d) {
		return ""
	}
	if shouldPrintDirectly(n) {
		return d
	}
	d = p.printCommentsForFunction(d)
	var decorators D = ""
	if n.Type != "ClassExpression" && len(n.L("decorators")) > 0 {
		decorators = p.printDecorators()
	}
	needsParens := p.needsParens()
	if !truthyDoc(decorators) && !needsParens {
		return d
	}
	return doc.InheritLabel(d, func(d D) D {
		var open, cl D = "", ""
		if needsParens {
			open, cl = "(", ")"
		}
		if truthyDoc(decorators) {
			d = doc.GroupB([]D{decorators, d})
		}
		return []D{open, d, cl}
	})
}

func (p *printer) printCommentsForFunction(d D) D {
	n := p.path.Node()
	if (hasComment(n, cfLeading) || hasComment(n, cfTrailing)) && isIifeCalleeOrTaggedTemplateExpressionTag(p.path) {
		return []D{doc.IndentB([]D{doc.Softline, p.printComments(d)}), doc.Softline}
	}
	return d
}

// printIgnored is print/ignored.js.
func (p *printer) printIgnored() D {
	n := p.path.Node()
	text := p.text[locStart(n):locEnd(n)]
	if p.o.Semi {
		if p.shouldIgnoredNodePrintSemicolon() {
			text += ";"
		}
	} else if p.shouldIgnoredExpressionStatementPrintLeadingSemicolon() {
		text = ";" + text
	}
	if n.Type == "ClassExpression" && len(n.L("decorators")) > 0 {
		return []D{doc.IndentB([]D{doc.Softline, text}), doc.Softline}
	}
	return text
}
