// Port of Prettier 3.10.1 src/language-js/print/call-arguments.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"format_go/port/doc"
	"format_go/port/js/ast"
)

// printCallArguments prints the arguments of NewExpression, ImportExpression,
// OptionalCallExpression, CallExpression, TSImportType and TSExternalModuleReference.
func (p *printer) printCallArguments() D {
	n := p.path.Node()
	args := getCallArguments(n)

	if len(args) == 0 {
		return doc.GroupB([]D{"(", p.printDanglingCommentsInList(nil), ")"})
	}

	lastArgIndex := len(args) - 1

	// useEffect(() => { ... }, [foo, bar, baz])
	if isReactHookCallWithDepsArray(args) {
		parts := []D{"("}
		iterateCallArgumentsPath(p.path, func(index int) {
			parts = append(parts, p.print())
			if index != lastArgIndex {
				parts = append(parts, ", ")
			}
		})
		parts = append(parts, ")")
		return parts
	}

	anyArgEmptyLine := false
	var printedArguments []D
	iterateCallArgumentsPath(p.path, func(index int) {
		arg := p.path.Node()
		var argDoc D = p.print()
		if index == lastArgIndex {
			// do nothing
		} else if p.isNextLineEmpty(arg) {
			anyArgEmptyLine = true
			argDoc = []D{argDoc, ",", doc.Hardline, doc.Hardline}
		} else {
			argDoc = []D{argDoc, ",", doc.LineD}
		}
		printedArguments = append(printedArguments, argDoc)
	})

	var trailingComma D = ""
	if p.path.Root().Type != "NGRoot" &&
		!(n.Type == "ImportExpression" && !n.B("sync")) &&
		n.Type != "DeclareClassExtendsCall" &&
		!isImportType(n) &&
		!isExternalModuleRef(n) {
		trailingComma = p.printTrailingComma("all")
	}

	allArgsBrokenOut := func() D {
		inner := append([]D{doc.LineD}, printedArguments...)
		return doc.GroupOpts([]D{"(", doc.IndentB(inner), trailingComma, doc.LineD, ")"}, true, nil)
	}

	if anyArgEmptyLine || (p.path.Parent().Type != "Decorator" && isFunctionCompositionArguments(args)) {
		return allArgsBrokenOut()
	}

	if p.shouldExpandFirstArg(args) {
		tailArgs := printedArguments[1:]
		for _, d := range tailArgs {
			if doc.WillBreak(d) {
				return allArgsBrokenOut()
			}
		}
		var firstArg D
		if catchArgExpansionBailout(func() {
			firstArg = p.printWith(&printArgs{expandFirstArg: true}, getCallArgumentSelector(n, 0)...)
		}) {
			return allArgsBrokenOut()
		}

		if doc.WillBreak(firstArg) {
			return []D{
				doc.BreakParent,
				doc.ConditionalGroup([]D{
					concatDocs([]D{"(", doc.GroupOpts(firstArg, true, nil), ", "}, tailArgs, []D{")"}),
					allArgsBrokenOut(),
				}, false),
			}
		}

		return doc.ConditionalGroup([]D{
			concatDocs([]D{"(", firstArg, ", "}, tailArgs, []D{")"}),
			concatDocs([]D{"(", doc.GroupOpts(firstArg, true, nil), ", "}, tailArgs, []D{")"}),
			allArgsBrokenOut(),
		}, false)
	}

	if p.shouldExpandLastArg(args, printedArguments) {
		headArgs := printedArguments[:len(printedArguments)-1]
		for _, d := range headArgs {
			if doc.WillBreak(d) {
				return allArgsBrokenOut()
			}
		}
		var lastArg D
		if catchArgExpansionBailout(func() {
			lastArg = p.printWith(&printArgs{expandLastArg: true}, getCallArgumentSelector(n, -1)...)
		}) {
			return allArgsBrokenOut()
		}

		if doc.WillBreak(lastArg) {
			return []D{
				doc.BreakParent,
				doc.ConditionalGroup([]D{
					concatDocs([]D{"("}, headArgs, []D{doc.GroupOpts(lastArg, true, nil), ")"}),
					allArgsBrokenOut(),
				}, false),
			}
		}

		return doc.ConditionalGroup([]D{
			concatDocs([]D{"("}, headArgs, []D{lastArg, ")"}),
			concatDocs([]D{"("}, headArgs, []D{doc.GroupOpts(lastArg, true, nil), ")"}),
			allArgsBrokenOut(),
		}, false)
	}

	contents := []D{
		"(",
		doc.IndentB(append([]D{doc.Softline}, printedArguments...)),
		trailingComma,
		doc.Softline,
		")",
	}
	if isLongCurriedCallExpression(p.path) {
		// By not wrapping the arguments in a group, the printer prioritizes
		// breaking up these arguments rather than the args of the parent call.
		return contents
	}

	shouldBreak := anyArgEmptyLine
	for _, d := range printedArguments {
		if doc.WillBreak(d) {
			shouldBreak = true
		}
	}
	return doc.GroupOpts(contents, shouldBreak, nil)
}

// concatDocs is [...a, ...b, ...c] into a fresh array.
func concatDocs(parts ...[]D) []D {
	var out []D
	for _, p := range parts {
		out = append(out, p...)
	}
	return out
}

func couldExpandArg(arg *ast.Node, arrowChainRecursion bool) bool {
	if isObjectExpression(arg) && (len(arg.L("properties")) > 0 || hasComment(arg, 0)) {
		return true
	}
	if isArrayExpression(arg) && (len(arg.L("elements")) > 0 || hasComment(arg, 0)) {
		return true
	}
	if (isBinaryCastExpression(arg) || arg.Type == "TSTypeAssertion") && couldExpandArg(arg.N("expression"), false) {
		return true
	}
	if arg.Type == "FunctionExpression" || arg.Type == "DoExpression" || arg.Type == "ModuleExpression" {
		return true
	}
	if arg.Type == "ArrowFunctionExpression" {
		body := arg.N("body")
		if body.Type == "BlockStatement" || isJsxElement(body) || isObjectExpression(body) || isArrayExpression(body) {
			return true
		}
		if body.Type == "ArrowFunctionExpression" && couldExpandArg(body, true) {
			return true
		}
		if !arrowChainRecursion {
			if body.Type == "ConditionalExpression" {
				return true
			}
			if isCallExpression(stripChainElementWrappers(body)) {
				return true
			}
		}
	}
	return false
}

func (p *printer) shouldExpandLastArg(args []*ast.Node, argDocs []D) bool {
	if len(args) == 1 {
		// lastArgDoc.label?.embed && lastArgDoc.label?.hug !== false: embedded templates are
		// refused by the template literal printer, so no "embed" label reaches here.
		if l := doc.LabelOf(argDocs[len(argDocs)-1]); l == "embed" {
			p.unsupported("embed label in call arguments")
		}
	}

	lastArg := args[len(args)-1]
	var penultimateArg *ast.Node
	if len(args) >= 2 {
		penultimateArg = args[len(args)-2]
	}
	return !hasComment(lastArg, cfLeading) &&
		!hasComment(lastArg, cfTrailing) &&
		couldExpandArg(lastArg, false) &&
		// If the last two arguments are of the same type, disable last element expansion.
		(penultimateArg == nil || penultimateArg.Type != lastArg.Type) &&
		// useMemo(() => func(), [foo, bar, baz])
		(len(args) != 2 || penultimateArg.Type != "ArrowFunctionExpression" || !isArrayExpression(lastArg)) &&
		!(len(args) > 1 && p.isConciselyPrintedArray(lastArg))
}

func (p *printer) shouldExpandFirstArg(args []*ast.Node) bool {
	if len(args) != 2 {
		return false
	}
	firstArg, secondArg := args[0], args[1]

	if firstArg.Type == "ModuleExpression" && isTypeModuleObjectExpression(secondArg) {
		return true
	}

	return !hasComment(firstArg, 0) &&
		(firstArg.Type == "FunctionExpression" ||
			(firstArg.Type == "ArrowFunctionExpression" && firstArg.N("body").Type == "BlockStatement")) &&
		secondArg.Type != "FunctionExpression" &&
		secondArg.Type != "ArrowFunctionExpression" &&
		secondArg.Type != "ConditionalExpression" &&
		isHopefullyShortCallArgument(secondArg) &&
		!couldExpandArg(secondArg, false)
}

// isHopefullyShortCallArgument is a hack to fix most manifestations of
// https://github.com/prettier/prettier/issues/2456 (and 5172, 12892).
func isHopefullyShortCallArgument(n *ast.Node) bool {
	if n.Type == "ParenthesizedExpression" {
		return isHopefullyShortCallArgument(n.N("expression"))
	}

	if isBinaryCastExpression(n) || n.Type == "TypeCastExpression" {
		typeAnnotation := n.N("typeAnnotation")
		if typeAnnotation.Type == "TypeAnnotation" {
			typeAnnotation = typeAnnotation.N("typeAnnotation")
		}
		if typeAnnotation.Type == "TSArrayType" {
			typeAnnotation = typeAnnotation.N("elementType")
			if typeAnnotation.Type == "TSArrayType" {
				typeAnnotation = typeAnnotation.N("elementType")
			}
		}
		if typeAnnotation.Type == "GenericTypeAnnotation" || typeAnnotation.Type == "TSTypeReference" {
			if ta := typeAnnotation.N("typeArguments"); ta != nil && len(ta.L("params")) == 1 {
				typeAnnotation = ta.L("params")[0]
			}
		}
		return isSimpleType(typeAnnotation) && isSimpleCallArgument(n.N("expression"), 1)
	}

	if isCallLikeExpression(n) && len(getCallArguments(n)) > 1 {
		return false
	}

	if isBinaryish(n) {
		return isSimpleCallArgument(n.N("left"), 1) && isSimpleCallArgument(n.N("right"), 1)
	}

	return isRegExpLiteral(n) || isSimpleCallArgument(n)
}

// isReactHookCallWithDepsArray checks if the arguments of a function are a call to a React
// Hook with a dependencies array.
func isReactHookCallWithDepsArray(args []*ast.Node) bool {
	if len(args) == 2 {
		return isValidHookCallbackAndDepsFormat(args, 0)
	}
	if len(args) == 3 {
		return args[0].Type == "Identifier" && isValidHookCallbackAndDepsFormat(args, 1)
	}
	return false
}

func isValidHookCallbackAndDepsFormat(args []*ast.Node, baseIndex int) bool {
	maybeArrowFunction := args[baseIndex]
	maybeDepsArray := args[baseIndex+1]
	if !(maybeArrowFunction.Type == "ArrowFunctionExpression" &&
		len(getFunctionParameters(maybeArrowFunction)) == 0 &&
		maybeArrowFunction.N("body").Type == "BlockStatement" &&
		maybeDepsArray.Type == "ArrayExpression") {
		return false
	}
	for _, a := range args {
		if hasComment(a, 0) {
			return false
		}
	}
	return true
}

// isTypeModuleObjectExpression: `{ type: "module" }` and `{"type": "module"}`.
func isTypeModuleObjectExpression(n *ast.Node) bool {
	if !(n.Type == "ObjectExpression" && len(n.L("properties")) == 1) {
		return false
	}
	property := n.L("properties")[0]
	if !isObjectProperty(property) {
		return false
	}
	key, value := property.N("key"), property.N("value")
	return !property.B("computed") &&
		((key.Type == "Identifier" && key.S("name") == "type") ||
			(isStringLiteral(key) && key.S("value") == "type")) &&
		isStringLiteral(value) && value.S("value") == "module"
}
