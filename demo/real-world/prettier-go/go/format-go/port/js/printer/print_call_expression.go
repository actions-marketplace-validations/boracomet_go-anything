// Port of Prettier 3.10.1 src/language-js/print/call-expression.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printCallExpression prints NewExpression, ImportExpression, OptionalCallExpression,
// CallExpression, TSImportType and TSExternalModuleReference.
func (p *printer) printCallExpression() D {
	n := p.path.Node()
	isNewExpression := n.Type == "NewExpression"

	optional := p.printOptionalToken()
	args := getCallArguments(n)
	var typeArgumentsDoc D = ""
	if n.Type != "TSImportType" && n.N("typeArguments") != nil {
		typeArgumentsDoc = []D{p.print("typeArguments"), doc.LineSuffixBoundary}
	}

	isTemplateLiteralSingleArg := len(args) == 1 && isTemplateOnItsOwnLine(args[0], p.text)

	if isTemplateLiteralSingleArg ||
		p.isSimpleModuleImport() ||
		p.isCommonsJsOrAmdModuleDefinition() ||
		isTestCall(n, p.path.Parent()) {
		var printed []D
		iterateCallArgumentsPath(p.path, func(int) {
			printed = append(printed, p.print())
		})
		// printed[0].label?.embed: embedded templates are refused by the template literal
		// printer, so the label is never "embed" here.
		if !(isTemplateLiteralSingleArg && doc.LabelOf(printed[0]) == "embed") {
			return []D{p.printCallee(), optional, typeArgumentsDoc, "(", doc.Join(", ", printed), ")"}
		}
	}

	isDynamicImportLike := n.Type == "ImportExpression" || isImportType(n) || isExternalModuleRef(n)

	if !isDynamicImportLike && !isNewExpression && isMemberish(n.N("callee")) {
		names := []any{"callee"}
		if n.N("callee").Type == "ChainExpression" {
			names = append(names, "expression")
		}
		if !p.path.Call(func() any { return p.needsParens() }, names...).(bool) {
			return p.printMemberChain()
		}
	}

	contents := []D{p.printCallee(), optional, typeArgumentsDoc, p.printCallArguments()}

	if isDynamicImportLike || isCallExpression(n.N("callee")) {
		return doc.GroupB(contents)
	}
	return contents
}

func (p *printer) printCallee() D {
	n := p.path.Node()
	if n.Type == "ImportExpression" {
		s := "import"
		if ph := n.S("phase"); ph != "" {
			s += "." + ph
		}
		if n.B("sync") {
			s += ".sync"
		}
		return s
	}
	if isImportType(n) {
		return "import"
	}
	if isExternalModuleRef(n) {
		return "require"
	}
	newKw := ""
	if n.Type == "NewExpression" {
		newKw = "new "
	}
	return []D{newKw, p.print("callee"), doc.LineSuffixBoundary}
}

var moduleImportCallees = []string{"require", "require.resolve", "require.resolve.paths", "import.meta.resolve"}

func (p *printer) isSimpleModuleImport() bool {
	n := p.path.Node()
	if !(n.Type == "ImportExpression" || isImportType(n) || isExternalModuleRef(n) ||
		(n.Type == "CallExpression" && !n.B("optional") && isNodeMatches(n.N("callee"), moduleImportCallees))) {
		return false
	}
	args := getCallArguments(n)
	return len(args) == 1 && isStringLiteral(args[0]) && !hasComment(args[0], 0)
}

func (p *printer) isCommonsJsOrAmdModuleDefinition() bool {
	n := p.path.Node()
	if n.Type != "CallExpression" || n.B("optional") {
		return false
	}
	if n.N("callee").Type != "Identifier" {
		return false
	}
	args := getCallArguments(n)
	var first *ast.Node
	if len(args) > 0 {
		first = args[0]
	}
	if n.N("callee").S("name") == "require" {
		return ((len(args) == 1 && isStringLiteral(args[0])) || len(args) > 1) && !hasComment(first, 0)
	}
	if n.N("callee").S("name") == "define" && p.path.Parent().Type == "ExpressionStatement" {
		return len(args) == 1 ||
			(len(args) == 2 && args[0].Type == "ArrayExpression") ||
			(len(args) == 3 && isStringLiteral(args[0]) && args[1].Type == "ArrayExpression")
	}
	return false
}
