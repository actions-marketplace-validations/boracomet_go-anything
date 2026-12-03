// Port of Prettier 3.10.1 src/language-js/print/block.js, statement-sequence.js,
// expression-statement.js, clause.js, if-statement.js, for-statement.js, for-x-statement.js,
// while-statement.js, do-while-statement.js, try-statement.js, switch-statement.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printBlock is block.js printBlock.
func (p *printer) printBlock() D {
	body := p.printBlockBody()
	n, parent := p.path.Node(), p.path.Parent()
	if n.Type == "Program" && (parent == nil || parent.Type != "ModuleExpression") {
		if truthyDoc(body) {
			return []D{body, doc.Hardline}
		}
		return ""
	}
	var parts []D
	if n.Type == "StaticBlock" {
		parts = append(parts, "static ")
	}
	parts = append(parts, "{")
	if truthyDoc(body) {
		parts = append(parts, doc.IndentB([]D{doc.Hardline, body}), doc.Hardline)
	} else {
		gp := p.path.Grandparent()
		if !(parent.Is("ArrowFunctionExpression", "FunctionExpression", "FunctionDeclaration", "ComponentDeclaration",
			"HookDeclaration", "ObjectMethod", "ClassMethod", "ClassPrivateMethod", "ForStatement", "WhileStatement",
			"DoWhileStatement", "DoExpression", "ModuleExpression", "MatchStatementCase") ||
			(parent.Type == "CatchClause" && gp.N("finalizer") == nil) ||
			isModuleDeclaration(parent) || n.Type == "StaticBlock") {
			parts = append(parts, doc.Hardline)
		}
	}
	parts = append(parts, "}")
	return parts
}

func (p *printer) printBlockBody() D {
	n := p.path.Node()
	directives := n.L("directives")
	hasDirectives := len(directives) > 0
	hasBody := false
	for _, s := range n.L("body") {
		if s.Type != "EmptyStatement" {
			hasBody = true
		}
	}
	hasDangling := hasComment(n, cfDangling)
	if !hasDirectives && !hasBody && !hasDangling {
		return ""
	}
	var parts []D
	if hasDirectives {
		parts = append(parts, p.printStatementSequence("directives"))
		if hasBody || hasDangling {
			parts = append(parts, doc.Hardline)
			if p.isNextLineEmpty(directives[len(directives)-1]) {
				parts = append(parts, doc.Hardline)
			}
		}
	}
	if hasBody {
		parts = append(parts, p.printStatementSequence("body"))
	}
	if hasDangling {
		parts = append(parts, p.printDanglingComments(danglingOpts{}))
	}
	return parts
}

// printStatementSequence is statement-sequence.js.
func (p *printer) printStatementSequence(property string) D {
	n := p.path.Node()
	var last *ast.Node
	for _, s := range n.L(property) {
		if s.Type != "EmptyStatement" {
			last = s
		}
	}
	parts := []D{}
	p.path.Each(func(int) {
		s := p.path.Node()
		if s.Type == "EmptyStatement" {
			return
		}
		parts = append(parts, p.print())
		if s != last {
			parts = append(parts, doc.Hardline)
			if p.isNextLineEmpty(s) {
				parts = append(parts, doc.Hardline)
			}
		}
	}, property)
	return parts
}

// printExpressionStatement is expression-statement.js.
func (p *printer) printExpressionStatement() D {
	parts := []D{p.print("expression")}
	if p.shouldExpressionStatementPrintLeadingSemicolon() {
		if p.shouldExpressionStatementPrintOwnComments() {
			lead := getComments(p.path.Node(), cfLeading)
			tc := lead[len(lead)-1]
			tcDoc := p.printLeadingComments(func(c *ast.Node) bool { return c == tc })
			return p.printCommentsFiltered(append([]D{";", tcDoc}, parts...), func(c *ast.Node) bool { return c != tc })
		}
		parts = append([]D{";"}, parts...)
	} else if p.o.Semi {
		parts = append(parts, ";")
	}
	return parts
}

func (p *printer) shouldPrintLeadingHardline(n *ast.Node) bool {
	lead := getComments(n, cfLeading)
	if len(lead) == 0 {
		return false
	}
	start := locStart(lead[0])
	return hasNewlineInRange(p.text, start, locEnd(lead[0])) || hasNewline(p.text, start, true)
}

// printClause is clause.js printClause ("" property is "body").
func (p *printer) printClause(property string) D {
	if property == "" {
		property = "body"
	}
	return p.path.Call(func() any {
		n := p.path.Node()
		d := p.print()
		if n.Type == "EmptyStatement" {
			if hasComment(n, cfLeading) {
				return []D{" ", d}
			}
			return d
		}
		isBlock := n.Type == "BlockStatement"
		if p.shouldPrintLeadingHardline(n) {
			if isBlock {
				return []D{doc.Hardline, d}
			}
			return doc.IndentB([]D{doc.Hardline, d})
		}
		if isBlock || (n.Type == "IfStatement" && p.path.Parent().Type == "IfStatement" && p.path.Key() == "alternate") {
			return []D{" ", d}
		}
		return doc.IndentB([]D{doc.LineD, d})
	}, property)
}

// printIfStatement is if-statement.js.
func (p *printer) printIfStatement() D {
	n := p.path.Node()
	opening := doc.GroupB([]D{"if (", p.printIfOrWhileConditionOrWithStatementObject(), ")", p.printClause("consequent")})
	if n.N("alternate") == nil {
		return opening
	}
	isBlock := n.N("consequent").Type == "BlockStatement"
	parts := []D{opening}
	needSpace := isBlock
	if !isBlock {
		parts = append(parts, doc.Hardline)
		needSpace = false
	}
	dangling := getComments(n, cfDangling)
	if len(dangling) > 0 {
		first := dangling[0]
		if p.isPreviousLineEmpty(first) {
			if isBlock {
				parts = append(parts, []D{doc.Hardline, doc.Hardline})
			} else {
				parts = append(parts, doc.Hardline)
			}
		} else if hasNewline(p.text, locStart(first), true) {
			if isBlock {
				parts = append(parts, doc.Hardline)
			} else {
				parts = append(parts, "")
			}
		} else {
			parts = append(parts, " ")
		}
		var after D = " "
		if needsHardlineAfterDanglingComment(n) || hasNewline(p.text, locEnd(dangling[len(dangling)-1]), false) {
			after = doc.Hardline
		}
		parts = append(parts, p.printDanglingComments(danglingOpts{}), after)
		needSpace = false
	}
	sp := ""
	if needSpace {
		sp = " "
	}
	parts = append(parts, sp, "else", doc.GroupB(p.printClause("alternate")))
	return parts
}

// printForStatement is for-statement.js.
func (p *printer) printForStatement() D {
	n := p.path.Node()
	body := p.printClause("body")
	dangling := p.printDanglingComments(danglingOpts{})
	var printed D = ""
	if truthyDoc(dangling) {
		printed = []D{dangling, doc.Softline}
	}
	if n.N("init") == nil && n.N("test") == nil && n.N("update") == nil {
		return []D{printed, doc.GroupB([]D{"for (;;)", body})}
	}
	var update D = ""
	if n.N("update") != nil {
		update = []D{doc.LineD, p.print("update")}
	}
	return []D{printed, doc.GroupB([]D{
		"for (",
		doc.GroupB([]D{doc.IndentB([]D{doc.Softline, p.print("init"), ";", doc.LineD, p.print("test"), ";", update}), doc.Softline}),
		")",
		body,
	})}
}

// printForXStatement is for-x-statement.js.
func (p *printer) printForXStatement() D {
	n := p.path.Node()
	isOf := n.Type == "ForOfStatement"
	aw, kw := "", "in"
	if isOf {
		kw = "of"
		if n.B("await") {
			aw = " await"
		}
	}
	return doc.GroupB([]D{"for", aw, " (", p.print("left"), doc.AlignN(1, doc.LineSuffixBoundary), " ", kw, " ", p.print("right"), ")", p.printClause("body")})
}

// printWhileStatement is while-statement.js.
func (p *printer) printWhileStatement() D {
	kw := "while"
	if p.path.Node().Type == "WithStatement" {
		kw = "with"
	}
	return doc.GroupB([]D{kw, " (", p.printIfOrWhileConditionOrWithStatementObject(), ")", p.printClause("body")})
}

// printDoWhileStatement is do-while-statement.js.
func (p *printer) printDoWhileStatement() D {
	var sep D = doc.Hardline
	if p.path.Node().N("body").Type == "BlockStatement" {
		sep = " "
	}
	return []D{doc.GroupB([]D{"do", p.printClause("body")}), sep, "while (", p.printIfOrWhileConditionOrWithStatementObject(), ")", p.printSemicolon()}
}

// printTryStatement is try-statement.js.
func (p *printer) printTryStatement() D {
	n := p.path.Node()
	var h, f D = "", ""
	if n.N("handler") != nil {
		h = []D{" ", p.print("handler")}
	}
	if n.N("finalizer") != nil {
		f = []D{" finally ", p.print("finalizer")}
	}
	return []D{"try ", p.print("block"), h, f}
}

func (p *printer) printCatchClause() D {
	n := p.path.Node()
	if param := n.N("param"); param != nil {
		has := hasComment(param, 0, func(c *ast.Node) bool {
			return !isBlockCommentNode(c) || (c.Leading && hasNewline(p.text, locEnd(c), false)) || (c.Trailing && hasNewline(p.text, locStart(c), true))
		})
		pd := p.print("param")
		var pp D = []D{"(", pd, ") "}
		if has {
			pp = []D{"(", doc.IndentB([]D{doc.Softline, pd}), doc.Softline, ") "}
		}
		return []D{"catch ", pp, p.print("body")}
	}
	return []D{"catch ", p.print("body")}
}

// printSwitchStatement is switch-statement.js.
func (p *printer) printSwitchStatement() D {
	n := p.path.Node()
	var cases D
	if len(n.L("cases")) > 0 {
		items := p.path.Map(func(int) any {
			var e D = ""
			if !p.path.IsLast() && p.isNextLineEmpty(p.path.Node()) {
				e = doc.Hardline
			}
			return []D{p.print(), e}
		}, "cases")
		cases = doc.IndentB([]D{doc.Hardline, doc.Join(doc.Hardline, items)})
	} else {
		cases = p.printDanglingComments(danglingOpts{indent: true})
	}
	return []D{
		doc.GroupB([]D{"switch (", doc.IndentB([]D{doc.Softline, p.print("discriminant")}), doc.Softline, ")"}),
		" {", cases, doc.Hardline, "}",
	}
}

func (p *printer) printSwitchCase() D {
	n := p.path.Node()
	var parts []D
	if n.N("test") != nil {
		parts = append(parts, "case ", p.print("test"), ":")
	} else {
		parts = append(parts, "default:")
	}
	if hasComment(n, cfDangling) {
		parts = append(parts, " ", p.printDanglingComments(danglingOpts{}))
	}
	var cons []*ast.Node
	for _, c := range n.L("consequent") {
		if c.Type != "EmptyStatement" {
			cons = append(cons, c)
		}
	}
	if len(cons) > 0 {
		c := p.printStatementSequence("consequent")
		if len(cons) == 1 && cons[0].Type == "BlockStatement" {
			parts = append(parts, []D{" ", c})
		} else {
			parts = append(parts, doc.IndentB([]D{doc.Hardline, c}))
		}
	}
	return parts
}
