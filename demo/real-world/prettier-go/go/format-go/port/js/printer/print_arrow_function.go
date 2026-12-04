// Port of Prettier 3.10.1 src/language-js/print/arrow-function.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// shouldAddParensIfNotBreak: in order to avoid confusion between
// a => a ? a : a
// a <= a ? a : a
func shouldAddParensIfNotBreak(n *ast.Node) bool {
	return n.Type == "ConditionalExpression" &&
		!startsWithNoLookaheadToken(n, func(n *ast.Node) bool { return n.Type == "ObjectExpression" })
}

// shouldAlwaysAddParens: we handle sequence expressions as the body of arrows specially,
// so that the required parentheses end up on their own lines.
func shouldAlwaysAddParens(n *ast.Node) bool { return n.Type == "SequenceExpression" }

// printArrowFunction prints ArrowFunctionExpression.
func (p *printer) printArrowFunction(args *printArgs) D {
	if args == nil {
		args = &printArgs{}
	}
	var signatureDocs []D
	var bodyDoc D
	var bodyComments []D
	shouldBreakChain := false
	shouldPrintAsChain := !args.expandLastArg && p.path.Node().N("body").Type == "ArrowFunctionExpression"
	var functionBody *ast.Node

	var rec func()
	rec = func() {
		n := p.path.Node()
		signatureDoc := p.printArrowFunctionSignature(args)
		if len(signatureDocs) == 0 {
			signatureDocs = append(signatureDocs, signatureDoc)
		} else {
			leading, trailing := p.printCommentsSeparately(nil)
			signatureDocs = append(signatureDocs, []D{leading, signatureDoc})
			bodyComments = append([]D{trailing}, bodyComments...)
		}

		if shouldPrintAsChain {
			params := getFunctionParameters(n)
			if !shouldBreakChain {
				shouldBreakChain = (n.N("returnType") != nil && len(params) > 0) ||
					n.N("typeParameters") != nil
				if !shouldBreakChain {
					for _, param := range params {
						if param.Type != "Identifier" {
							shouldBreakChain = true
							break
						}
					}
				}
			}
		}

		if !shouldPrintAsChain || n.N("body").Type != "ArrowFunctionExpression" {
			bodyDoc = p.printWith(args, "body")
			functionBody = n.N("body")
		} else {
			p.path.Do(rec, "body")
		}
	}
	rec()

	// We want to always keep these types of nodes on the same line
	// as the arrow.
	shouldPutBodyOnSameLine := !p.hasLeadingOwnLineComment(functionBody) &&
		(shouldAlwaysAddParens(functionBody) ||
			p.mayBreakAfterShortPrefix(functionBody, bodyDoc) ||
			(!shouldBreakChain && shouldAddParensIfNotBreak(functionBody)))

	isCallee := p.path.Key() == "callee" && isCallLikeExpression(p.path.Parent())
	chainGroupID := doc.NewID("arrow-chain")

	signaturesDoc := p.printArrowFunctionSignatures(args, signatureDocs, shouldBreakChain)
	shouldBreakSignatures := false
	shouldIndentSignatures := false
	shouldPrintSoftlineInIndent := false
	if shouldPrintAsChain && (isCallee || args.assignmentLayout != "") {
		shouldIndentSignatures = true
		// If the arrow function has a leading line comment, there should be a hardline above it
		// so we should not print a softline in indent call
		// https://github.com/prettier/prettier/issues/16067
		// (Prettier passes `Leading & Line`, which is 0: any comment.)
		shouldPrintSoftlineInIndent = !hasComment(p.path.Node(), cfLeading&cfLine)
		shouldBreakSignatures = args.assignmentLayout == "chain-tail-arrow-chain" ||
			(isCallee && !shouldPutBodyOnSameLine)
	}

	bodyDoc = p.printArrowFunctionBody(args, bodyDoc, bodyComments, functionBody, shouldPutBodyOnSameLine)

	var sig D = signaturesDoc
	if shouldIndentSignatures {
		var sl D = ""
		if shouldPrintSoftlineInIndent {
			sl = doc.Softline
		}
		sig = doc.IndentB([]D{sl, signaturesDoc})
	}
	var body D
	if shouldPrintAsChain {
		body = doc.IndentIfBreakB(bodyDoc, chainGroupID, false)
	} else {
		body = doc.GroupB(bodyDoc)
	}
	var tail D = ""
	if shouldPrintAsChain && isCallee {
		tail = doc.IfBreakID(doc.Softline, "", chainGroupID)
	}
	return doc.GroupB([]D{
		doc.GroupOpts(sig, shouldBreakSignatures, chainGroupID),
		" =>",
		body,
		tail,
	})
}

func (p *printer) printArrowFunctionSignature(args *printArgs) D {
	n := p.path.Node()
	var parts []D

	if n.B("async") {
		parts = append(parts, "async ")
	}

	if p.shouldPrintParamsWithoutParens() {
		parts = append(parts, p.print("params", 0))
	} else {
		shouldExpandParameters := args.expandLastArg || args.expandFirstArg
		returnTypeDoc := p.printReturnType()
		if shouldExpandParameters {
			if doc.WillBreak(returnTypeDoc) {
				panic(argExpansionBailout{})
			}
			returnTypeDoc = doc.GroupB(doc.RemoveLines(returnTypeDoc))
		}
		parts = append(parts, doc.GroupB([]D{
			p.printFunctionParameters(shouldExpandParameters, true),
			returnTypeDoc,
		}))
	}

	dangling := p.printDanglingCommentsWithSeparatorFn("commentBeforeArrow", func(previous, comment *ast.Node) D {
		if locEnd(previous) == locStart(comment) {
			return ""
		}
		return " "
	})
	if truthyDoc(dangling) {
		parts = append(parts, " ", dangling)
	}
	return parts
}

// printDanglingCommentsWithSeparatorFn is printDanglingComments(path, options, {marker,
// separator}) with a separator function ({previous, comment}) => Doc.
func (p *printer) printDanglingCommentsWithSeparatorFn(marker string, separator func(previous, comment *ast.Node) D) D {
	n := p.path.Node()
	if n == nil {
		return ""
	}
	set := map[*ast.Node]bool{}
	for _, c := range n.Comments {
		if !(c.Leading || c.Trailing || commentMarker(c) != marker) {
			set[c] = true
		}
	}
	if len(set) == 0 {
		return ""
	}
	var parts []D
	var previous *ast.Node
	p.path.Each(func(int) {
		c := p.path.Node()
		if !set[c] {
			return
		}
		if previous != nil {
			parts = append(parts, separator(previous, c))
		}
		parts = append(parts, p.printCommentNode())
		previous = c
	}, "comments")
	return parts
}

func (p *printer) mayBreakAfterShortPrefix(functionBody *ast.Node, bodyDoc D) bool {
	// bodyDoc.label?.hug / .embed come from embedded templates, which are refused.
	return isArrayExpression(functionBody) ||
		isObjectExpression(functionBody) ||
		functionBody.Type == "ArrowFunctionExpression" ||
		functionBody.Type == "DoExpression" ||
		functionBody.Type == "BlockStatement" ||
		isJsxElement(functionBody) ||
		isTemplateOnItsOwnLine(functionBody, p.text)
}

func (p *printer) printArrowFunctionSignatures(args *printArgs, signatureDocs []D, shouldBreak bool) D {
	if len(signatureDocs) == 1 {
		return signatureDocs[0]
	}

	parent, key := p.path.Parent(), p.path.Key()
	if (key != "callee" && isCallLikeExpression(parent)) || isBinaryish(parent) {
		return doc.GroupOpts([]D{
			signatureDocs[0],
			" =>",
			doc.IndentB([]D{doc.LineD, doc.Join([]D{" =>", doc.LineD}, signatureDocs[1:])}),
		}, shouldBreak, nil)
	}

	if (key == "callee" && isCallLikeExpression(parent)) || args.assignmentLayout != "" {
		return doc.GroupOpts(doc.Join([]D{" =>", doc.LineD}, signatureDocs), shouldBreak, nil)
	}

	return doc.GroupOpts(doc.IndentB(doc.Join([]D{" =>", doc.LineD}, signatureDocs)), shouldBreak, nil)
}

func (p *printer) printArrowFunctionBody(args *printArgs, bodyDoc D, bodyComments []D, functionBody *ast.Node, shouldPutBodyOnSameLine bool) D {
	n, parent := p.path.Node(), p.path.Parent()

	var trailingComma D = ""
	if args.expandLastArg {
		trailingComma = p.printTrailingComma("all")
	}

	// if the arrow function is expanded as last argument, we are adding a
	// level of indentation and need to add a softline to align the closing )
	// with the opening (, or if it's inside a JSXExpression (e.g. an attribute)
	// we should align the expression's closing } with the line with the opening {.
	var trailingSpace D = ""
	if (args.expandLastArg || parent.Type == "JSXExpressionContainer") && !hasComment(n, 0) {
		trailingSpace = doc.Softline
	}

	if bodyComments == nil {
		bodyComments = []D{}
	}

	if shouldPutBodyOnSameLine && shouldAddParensIfNotBreak(functionBody) {
		return []D{
			" ",
			doc.GroupB([]D{
				doc.IfBreakB("", "("),
				doc.IndentB([]D{doc.Softline, bodyDoc}),
				doc.IfBreakB("", ")"),
				trailingComma,
				trailingSpace,
			}),
			bodyComments,
		}
	}

	if shouldPutBodyOnSameLine {
		return []D{" ", bodyDoc, bodyComments}
	}
	return []D{doc.IndentB([]D{doc.LineD, bodyDoc, bodyComments}), trailingComma, trailingSpace}
}
