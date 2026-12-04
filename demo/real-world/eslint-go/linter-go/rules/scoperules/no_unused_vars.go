// Ports eslint/lib/rules/no-unused-vars.js (ESLint 10.15.0).

package scoperules

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/rules"
	"eslintgo/scope"
	"eslintgo/source"
)

func init() {
	rules.Register("no-unused-vars", &rule.Rule{
		Meta: rule.Meta{
			Type: "problem",
			Docs: rule.Docs{
				Description: "Disallow unused variables",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unused-vars",
			},
			HasSuggestions: true,
			Schema: `[{
				"oneOf": [
					{"enum": ["all", "local"]},
					{
						"type": "object",
						"properties": {
							"vars": {"enum": ["all", "local"]},
							"varsIgnorePattern": {"type": "string"},
							"args": {"enum": ["all", "after-used", "none"]},
							"ignoreRestSiblings": {"type": "boolean"},
							"argsIgnorePattern": {"type": "string"},
							"caughtErrors": {"enum": ["all", "none"]},
							"caughtErrorsIgnorePattern": {"type": "string"},
							"destructuredArrayIgnorePattern": {"type": "string"},
							"ignoreClassWithStaticInitBlock": {"type": "boolean"},
							"ignoreUsingDeclarations": {"type": "boolean"},
							"reportUsedIgnorePattern": {"type": "boolean"}
						},
						"additionalProperties": false
					}
				]
			}]`,
			DefaultOptions: `[{
				"vars": "all",
				"args": "after-used",
				"ignoreRestSiblings": false,
				"caughtErrors": "all",
				"ignoreClassWithStaticInitBlock": false,
				"ignoreUsingDeclarations": false,
				"reportUsedIgnorePattern": false
			}]`,
			Messages: map[string]string{
				"unusedVar":      "'{{varName}}' is {{action}} but never used{{additional}}.",
				"usedIgnoredVar": "'{{varName}}' is marked as ignored but is used{{additional}}.",
				"removeVar":      "Remove unused variable '{{varName}}'.",
			},
		},
		Create: noUnusedVarsCreate,
	})
}

// noUnusedVarsConfig is the rule's config: DEFAULT_OPTIONS (or the object option) with the
// patterns built as RegExps (nil when the option is absent or empty).
type noUnusedVarsConfig struct {
	vars                           string
	args                           string
	caughtErrors                   string
	ignoreRestSiblings             bool
	ignoreClassWithStaticInitBlock bool
	ignoreUsingDeclarations        bool
	reportUsedIgnorePattern        bool
	varsIgnorePattern              *jsRegExp
	argsIgnorePattern              *jsRegExp
	caughtErrorsIgnorePattern      *jsRegExp
	destructuredArrayIgnorePattern *jsRegExp
}

func newNoUnusedVarsConfig(firstOption any) *noUnusedVarsConfig {
	if s, ok := firstOption.(string); ok {
		return &noUnusedVarsConfig{vars: s, args: "after-used", caughtErrors: "all"}
	}
	o, _ := firstOption.(*jsval.Object)
	str := func(k string) string { s, _ := o.Value(k).(string); return s }
	pattern := func(k string) *jsRegExp {
		v := o.Value(k)
		if !jsval.Truthy(v) {
			return nil
		}
		s, ok := v.(string)
		if !ok {
			rule.Bail("no-unused-vars: %s is not a string", k)
		}
		return newJSRegExpU(s)
	}
	return &noUnusedVarsConfig{
		vars:                           str("vars"),
		args:                           str("args"),
		caughtErrors:                   str("caughtErrors"),
		ignoreRestSiblings:             jsval.Truthy(o.Value("ignoreRestSiblings")),
		ignoreClassWithStaticInitBlock: jsval.Truthy(o.Value("ignoreClassWithStaticInitBlock")),
		ignoreUsingDeclarations:        jsval.Truthy(o.Value("ignoreUsingDeclarations")),
		reportUsedIgnorePattern:        jsval.Truthy(o.Value("reportUsedIgnorePattern")),
		varsIgnorePattern:              pattern("varsIgnorePattern"),
		argsIgnorePattern:              pattern("argsIgnorePattern"),
		caughtErrorsIgnorePattern:      pattern("caughtErrorsIgnorePattern"),
		destructuredArrayIgnorePattern: pattern("destructuredArrayIgnorePattern"),
	}
}

// isStatementType is STATEMENT_TYPE (/(?:Statement|Declaration)$/u).
func isStatementType(t string) bool {
	return strings.HasSuffix(t, "Statement") || strings.HasSuffix(t, "Declaration")
}

// isRestPropertyType is REST_PROPERTY_TYPE.
func isRestPropertyType(t string) bool {
	return t == "RestElement" || t == "RestProperty" || t == "ExperimentalRestProperty"
}

func noUnusedVarsCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	config := newNoUnusedVarsConfig(ctx.Option(0))

	// defToVariableType determines what variable type a def is.
	defToVariableType := func(def *scope.Definition) string {
		if config.destructuredArrayIgnorePattern != nil && def.Name.Parent.Type == "ArrayPattern" {
			return "array-destructure"
		}
		switch def.Type {
		case "CatchClause":
			return "catch-clause"
		case "Parameter":
			return "parameter"
		}
		return "variable"
	}

	// getVariableDescription gets a variable type's description and its ignore pattern.
	getVariableDescription := func(variableType string) (string, *jsRegExp) {
		switch variableType {
		case "array-destructure":
			return "elements of array destructuring", config.destructuredArrayIgnorePattern
		case "catch-clause":
			return "caught errors", config.caughtErrorsIgnorePattern
		case "parameter":
			return "args", config.argsIgnorePattern
		}
		return "vars", config.varsIgnorePattern
	}

	unusedMessageData := func(unusedVar *scope.Variable, action string) *jsval.Object {
		additional := ""
		if len(unusedVar.Defs) > 0 {
			description, pattern := getVariableDescription(defToVariableType(unusedVar.Defs[0]))
			if pattern != nil {
				additional = ". Allowed unused " + description + " must match " + pattern.String()
			}
		}
		return rule.D("varName", unusedVar.Name, "action", action, "additional", additional)
	}
	// getDefinedMessageData and getAssignedMessageData.
	getDefinedMessageData := func(v *scope.Variable) *jsval.Object { return unusedMessageData(v, "defined") }
	getAssignedMessageData := func(v *scope.Variable) *jsval.Object { return unusedMessageData(v, "assigned a value") }

	getUsedIgnoredMessageData := func(variable *scope.Variable, variableType string) *jsval.Object {
		description, pattern := getVariableDescription(variableType)
		additional := ""
		if pattern != nil {
			additional = ". Used " + description + " must not match " + pattern.String()
		}
		return rule.D("varName", variable.Name, "additional", additional)
	}

	// isExported determines if a given variable is being exported from a module.
	isExported := func(variable *scope.Variable) bool {
		if len(variable.Defs) == 0 {
			return false
		}
		definition := variable.Defs[0]
		node := definition.Node
		if node.Type == "VariableDeclarator" {
			node = node.Parent
		} else if definition.Type == "Parameter" {
			return false
		}
		return strings.HasPrefix(node.Parent.Type, "Export")
	}

	// usesExplicitResourceManagement: declared with `using` or `await using`.
	usesExplicitResourceManagement := func(variable *scope.Variable) bool {
		if len(variable.Defs) == 0 {
			return false
		}
		d := variable.Defs[0]
		return d.Type == "Variable" && (d.Parent.Kind == "using" || d.Parent.Kind == "await using")
	}

	// hasRestSibling checks whether a node is a sibling of the rest property or not.
	hasRestSibling := func(node *ast.Node) bool {
		return node.Type == "Property" && node.Parent.Type == "ObjectPattern" &&
			isRestPropertyType(node.Parent.Properties[len(node.Parent.Properties)-1].Type)
	}

	hasRestSpreadSibling := func(variable *scope.Variable) bool {
		if !config.ignoreRestSiblings {
			return false
		}
		for _, def := range variable.Defs {
			if hasRestSibling(def.Name.Parent) {
				return true
			}
		}
		for _, ref := range variable.References {
			if hasRestSibling(ref.Identifier.Parent) {
				return true
			}
		}
		return false
	}

	// isSelfReference: the reference is inside one of the function nodes.
	isSelfReference := func(ref *scope.Reference, nodes []*ast.Node) bool {
		for s := ref.From; s != nil; s = s.Upper {
			for _, n := range nodes {
				if n == s.Block {
					return true
				}
			}
		}
		return false
	}

	getFunctionDefinitions := func(variable *scope.Variable) []*ast.Node {
		var functionDefinitions []*ast.Node
		for _, def := range variable.Defs {
			if def.Type == "FunctionName" {
				functionDefinitions = append(functionDefinitions, def.Node)
			}
			if def.Type == "Variable" && def.Node.Init != nil &&
				(def.Node.Init.Type == "FunctionExpression" || def.Node.Init.Type == "ArrowFunctionExpression") {
				functionDefinitions = append(functionDefinitions, def.Node.Init)
			}
		}
		return functionDefinitions
	}

	isInside := func(inner, outer *ast.Node) bool {
		return inner.Range[0] >= outer.Range[0] && inner.Range[1] <= outer.Range[1]
	}

	var isUnusedExpression func(node *ast.Node) bool
	isUnusedExpression = func(node *ast.Node) bool {
		parent := node.Parent
		if parent.Type == "ExpressionStatement" {
			return true
		}
		if parent.Type == "SequenceExpression" {
			if parent.Expressions[len(parent.Expressions)-1] != node {
				return true
			}
			return isUnusedExpression(parent)
		}
		return false
	}

	getRhsNode := func(ref *scope.Reference, prevRhsNode *ast.Node) *ast.Node {
		id := ref.Identifier
		parent := id.Parent
		refScope := ref.From.VariableScope
		varScope := ref.Resolved.Scope.VariableScope
		canBeUsedLater := refScope != varScope || isInLoop(id)
		if prevRhsNode != nil && isInside(id, prevRhsNode) {
			return prevRhsNode
		}
		if parent.Type == "AssignmentExpression" && isUnusedExpression(parent) && id == parent.Left && !canBeUsedLater {
			return parent.Right
		}
		return nil
	}

	isStorableFunction := func(funcNode, rhsNode *ast.Node) bool {
		node := funcNode
		parent := funcNode.Parent
		for parent != nil && isInside(parent, rhsNode) {
			switch parent.Type {
			case "SequenceExpression":
				if parent.Expressions[len(parent.Expressions)-1] != node {
					return false
				}
			case "CallExpression", "NewExpression":
				return parent.Callee != node
			case "AssignmentExpression", "TaggedTemplateExpression", "YieldExpression":
				return true
			default:
				if isStatementType(parent.Type) {
					return true
				}
			}
			node = parent
			parent = parent.Parent
		}
		return false
	}

	isInsideOfStorableFunction := func(id, rhsNode *ast.Node) bool {
		funcNode := getUpperFunction(id)
		return funcNode != nil && isInside(funcNode, rhsNode) && isStorableFunction(funcNode, rhsNode)
	}

	isReadForItself := func(ref *scope.Reference, rhsNode *ast.Node) bool {
		id := ref.Identifier
		parent := id.Parent
		return ref.IsRead() &&
			((parent.Type == "AssignmentExpression" && parent.Left == id && isUnusedExpression(parent) &&
				!isLogicalAssignmentOperator(parent.Operator)) ||
				(parent.Type == "UpdateExpression" && isUnusedExpression(parent)) ||
				(rhsNode != nil && isInside(id, rhsNode) && !isInsideOfStorableFunction(id, rhsNode)))
	}

	isForInOfRef := func(ref *scope.Reference) bool {
		target := ref.Identifier.Parent
		if target.Type == "VariableDeclarator" {
			target = target.Parent.Parent
		}
		if target.Type != "ForInStatement" && target.Type != "ForOfStatement" {
			return false
		}
		if target.Body.Type == "BlockStatement" {
			if len(target.Body.BodyList) == 0 {
				return false
			}
			target = target.Body.BodyList[0]
		} else {
			target = target.Body
		}
		return target.Type == "ReturnStatement"
	}

	isUsedVariable := func(variable *scope.Variable) bool {
		if variable.EslintUsed {
			return true
		}
		functionNodes := getFunctionDefinitions(variable)
		isFunctionDefinition := len(functionNodes) > 0
		var rhsNode *ast.Node
		for _, ref := range variable.References {
			if isForInOfRef(ref) {
				return true
			}
			forItself := isReadForItself(ref, rhsNode)
			rhsNode = getRhsNode(ref, rhsNode)
			if ref.IsRead() && !forItself && !(isFunctionDefinition && isSelfReference(ref, functionNodes)) {
				return true
			}
		}
		return false
	}

	isAfterLastUsedArg := func(variable *scope.Variable) bool {
		def := variable.Defs[0]
		params := sourceCode.GetDeclaredVariables(def.Node)
		index := -1
		for i, p := range params {
			if p == variable {
				index = i
				break
			}
		}
		for _, v := range params[index+1:] {
			if len(v.References) > 0 || v.EslintUsed {
				return false
			}
		}
		return true
	}

	reportUsedIgnored := func(def *scope.Definition, variable *scope.Variable, variableType string) {
		ctx.Report(rule.Descriptor{Node: def.Name, MessageID: "usedIgnoredVar", Data: getUsedIgnoredMessageData(variable, variableType)})
	}

	var collectUnusedVariables func(s *scope.Scope, unusedVars []*scope.Variable) []*scope.Variable
	collectUnusedVariables = func(s *scope.Scope, unusedVars []*scope.Variable) []*scope.Variable {
		if s.Type != "global" || config.vars == "all" {
		variables:
			for _, variable := range s.Variables {
				// skip a variable of class itself name in the class scope
				if s.Type == "class" && len(variable.Identifiers) > 0 && s.Block.ID == variable.Identifiers[0] {
					continue
				}
				// skip function expression names
				if s.FunctionExpressionScope {
					continue
				}
				// skip variables marked with markVariableAsUsed()
				if !config.reportUsedIgnorePattern && variable.EslintUsed {
					continue
				}
				// skip implicit "arguments" variable
				if s.Type == "function" && variable.Name == "arguments" && len(variable.Identifiers) == 0 {
					continue
				}
				// explicit global variables don't have definitions.
				if len(variable.Defs) > 0 {
					def := variable.Defs[0]
					typ := def.Type
					refUsedInArrayPatterns := false
					for _, ref := range variable.References {
						if ref.Identifier.Parent.Type == "ArrayPattern" {
							refUsedInArrayPatterns = true
							break
						}
					}
					// skip elements of array destructuring patterns
					if (def.Name.Parent.Type == "ArrayPattern" || refUsedInArrayPatterns) &&
						config.destructuredArrayIgnorePattern != nil &&
						config.destructuredArrayIgnorePattern.test(def.Name.Name) {
						if config.reportUsedIgnorePattern && isUsedVariable(variable) {
							reportUsedIgnored(def, variable, "array-destructure")
						}
						continue
					}
					if typ == "ClassName" {
						hasStaticBlock := false
						for _, n := range def.Node.Body.BodyList {
							if n.Type == "StaticBlock" {
								hasStaticBlock = true
								break
							}
						}
						if config.ignoreClassWithStaticInitBlock && hasStaticBlock {
							continue
						}
					}
					switch typ {
					case "CatchClause":
						// skip catch variables
						if config.caughtErrors == "none" {
							continue variables
						}
						if config.caughtErrorsIgnorePattern != nil && config.caughtErrorsIgnorePattern.test(def.Name.Name) {
							if config.reportUsedIgnorePattern && isUsedVariable(variable) {
								reportUsedIgnored(def, variable, "catch-clause")
							}
							continue variables
						}
					case "Parameter":
						// skip any setter argument
						if (def.Node.Parent.Type == "Property" || def.Node.Parent.Type == "MethodDefinition") && def.Node.Parent.Kind == "set" {
							continue variables
						}
						if config.args == "none" {
							continue variables
						}
						if config.argsIgnorePattern != nil && config.argsIgnorePattern.test(def.Name.Name) {
							if config.reportUsedIgnorePattern && isUsedVariable(variable) {
								reportUsedIgnored(def, variable, "parameter")
							}
							continue variables
						}
						// if "args" option is "after-used", skip used variables
						if config.args == "after-used" && isFunction(def.Name.Parent) && !isAfterLastUsedArg(variable) {
							continue variables
						}
					default:
						if config.varsIgnorePattern != nil && config.varsIgnorePattern.test(def.Name.Name) {
							if config.reportUsedIgnorePattern && isUsedVariable(variable) {
								reportUsedIgnored(def, variable, "variable")
							}
							continue variables
						}
					}
				}
				if !isUsedVariable(variable) &&
					!isExported(variable) &&
					!(config.ignoreUsingDeclarations && usesExplicitResourceManagement(variable)) &&
					!hasRestSpreadSibling(variable) {
					unusedVars = append(unusedVars, variable)
				}
			}
		}
		for _, c := range s.ChildScopes {
			unusedVars = collectUnusedVariables(c, unusedVars)
		}
		return unusedVars
	}

	return rule.Listeners{
		"Program:exit": func(programNode *ast.Node) {
			unusedVars := collectUnusedVariables(sourceCode.GetScope(programNode), nil)
			for _, unusedVar := range unusedVars {
				if len(unusedVar.Defs) > 0 {
					// report last write reference, https://github.com/eslint/eslint/issues/14324
					var referenceToReport *scope.Reference
					hasWrite := false
					for _, ref := range unusedVar.References {
						if ref.IsWrite() {
							hasWrite = true
							if ref.From.VariableScope == unusedVar.Scope.VariableScope {
								referenceToReport = ref
							}
						}
					}
					node := unusedVar.Identifiers[0]
					if referenceToReport != nil {
						node = referenceToReport.Identifier
					}
					data := getDefinedMessageData(unusedVar)
					if hasWrite {
						data = getAssignedMessageData(unusedVar)
					}
					v := unusedVar
					ctx.Report(rule.Descriptor{
						Node:      node,
						MessageID: "unusedVar",
						Data:      data,
						Suggest: []rule.Suggestion{{
							MessageID: "removeVar",
							Data:      rule.D("varName", unusedVar.Name),
							Fix: func(f *rule.Fixer) []rule.Fix {
								if fix := handleUnusedVarFixes(sourceCode, f, v); fix != nil {
									return rule.One(*fix)
								}
								return nil
							},
						}},
					})
				} else if len(unusedVar.EslintExplicitGlobalComments) > 0 {
					// If there are no regular declarations, report the first `/*globals*/`
					// comment directive.
					directiveComment := unusedVar.EslintExplicitGlobalComments[0]
					loc := getNameLocationInGlobalDirectiveComment(sourceCode, directiveComment, unusedVar.Name)
					ctx.Report(rule.Descriptor{Node: programNode, Loc: &loc, MessageID: "unusedVar", Data: getDefinedMessageData(unusedVar)})
				}
			}
		},
	}
}

// handleUnusedVarFixes is handleFixes(fixer, unusedVar): the suggestion's fix, nil for null.
// Where the JavaScript would read a property of a missing token (a TypeError), it bails.
func handleUnusedVarFixes(sourceCode *source.SourceCode, fixer *rule.Fixer, unusedVar *scope.Variable) *rule.Fix {
	id := unusedVar.Identifiers[0]
	parent := id.Parent
	parentType := parent.Type
	tokenBefore := sourceCode.GetTokenBefore(id)
	tokenAfter := sourceCode.GetTokenAfter(id)

	fix := func(f rule.Fix) *rule.Fix { return &f }
	must := func(t *ast.Token) *ast.Token {
		if t == nil {
			rule.Bail("no-unused-vars: handleFixes reads a missing token (TypeError)")
		}
		return t
	}
	removeRange := func(a, b int) *rule.Fix { return fix(fixer.RemoveRange([2]int{a, b})) }

	// getPreviousTokenStart, getNextTokenEnd, getTokenBeforeValue, getTokenAfterValue
	getPreviousTokenStart := func(node *ast.Node, skips ...int) int {
		if len(skips) > 0 {
			return must(sourceCode.GetTokenBefore(node, source.Skip(skips[0]))).Range[0]
		}
		return must(sourceCode.GetTokenBefore(node)).Range[0]
	}
	getNextTokenEnd := func(node *ast.Node) int { return must(sourceCode.GetTokenAfter(node)).Range[1] }
	getTokenBeforeValue := func(node *ast.Node) string { return must(sourceCode.GetTokenBefore(node)).Value }
	getTokenAfterValue := func(node *ast.Node) string { return must(sourceCode.GetTokenAfter(node)).Value }

	hasSingleElement := func(node *ast.Node) bool {
		n := 0
		for _, e := range node.Elements {
			if e != nil {
				n++
			}
		}
		return n == 1
	}
	hasImportOfCertainType := func(node *ast.Node, typ string) bool {
		for _, e := range node.Specifiers {
			if e.Type == typ {
				return true
			}
		}
		return false
	}
	isClosingBraceOfBlock := func(token *ast.Token) bool {
		if !isClosingBraceToken(token) {
			return false
		}
		node := sourceCode.GetNodeByRangeIndex(token.Range[0])
		if node == nil {
			rule.Bail("no-unused-vars: no node at a closing brace")
		}
		switch node.Type {
		case "BlockStatement":
			return node.Parent.Type != "FunctionExpression" && node.Parent.Type != "ArrowFunctionExpression"
		case "ClassBody":
			return node.Parent.Type == "ClassDeclaration"
		case "SwitchStatement":
			return true
		}
		return false
	}
	isDeclarationNotSafeToRemove := func(nextToken, prevToken *ast.Token) bool {
		return nextToken.Type == "String" ||
			(prevToken != nil && !isSemicolonToken(prevToken) && !isOpeningBraceToken(prevToken) && !isClosingBraceOfBlock(prevToken))
	}

	fixFunctionParameters := func(node *ast.Node) *rule.Fix {
		parentNode := node.Parent
		if isFunction(parentNode) {
			if len(parentNode.Params) == 1 {
				return removeRange(node.Range[0], node.Range[1])
			}
			if getTokenBeforeValue(node) == "(" && getTokenAfterValue(node) == "," {
				return removeRange(node.Range[0], getNextTokenEnd(node))
			}
			return removeRange(getPreviousTokenStart(node), node.Range[1])
		}
		return nil
	}

	// lastDeclaratorHazard is the ASI check for removing the last declarator after a comma.
	lastDeclaratorHazard := func(declarator *ast.Node) bool {
		decl := declarator.Parent
		if declarator == decl.Declarations[len(decl.Declarations)-1] {
			lastTokenOfDecl := sourceCode.GetLastToken(decl)
			if !isSemicolonToken(must(lastTokenOfDecl)) {
				nextToken := sourceCode.GetTokenAfter(decl)
				lastRemainingToken := sourceCode.GetTokenBefore(declarator, source.Skip(1))
				if nextToken != nil && isDeclarationNotSafeToRemove(nextToken, lastRemainingToken) {
					return true
				}
			}
		}
		return false
	}

	var fixObjectWithValueSeparator, fixNestedObjectVariable, fixNestedArrayVariable, fixRestInPattern, fixVariables func(node *ast.Node) *rule.Fix

	fixVariables = func(node *ast.Node) *rule.Fix {
		parentNode := node.Parent
		if parentNode.Type == "VariableDeclarator" {
			// skip variable in for (const [ foo ] of bar);
			if isLoop(parentNode.Parent.Parent) {
				return nil
			}
			if len(parentNode.Parent.Declarations) == 1 {
				nextToken := sourceCode.GetTokenAfter(parentNode.Parent)
				prevToken := sourceCode.GetTokenBefore(parentNode.Parent)
				if nextToken != nil && isDeclarationNotSafeToRemove(nextToken, prevToken) {
					return nil
				}
				return removeRange(parentNode.Parent.Range[0], parentNode.Parent.Range[1])
			}
			if getTokenBeforeValue(parentNode) == "," {
				if lastDeclaratorHazard(parentNode) {
					return nil
				}
				return removeRange(getPreviousTokenStart(parentNode), parentNode.Range[1])
			}
			return removeRange(parentNode.Range[0], getNextTokenEnd(parentNode))
		}
		// fixes [{a: {k}}], [{a: [k]}]
		if getTokenBeforeValue(node) == ":" {
			if parentNode.Parent.Type == "ObjectPattern" {
				return fixObjectWithValueSeparator(node)
			}
		}
		return fixFunctionParameters(node)
	}

	fixNestedObjectVariable = func(node *ast.Node) *rule.Fix {
		parentNode := node.Parent
		// fix for { a: { b: { c: { d } } } }
		if parentNode.Parent.Parent.Parent.Type == "ObjectPattern" && len(parentNode.Parent.Properties) == 1 {
			return fixNestedObjectVariable(parentNode.Parent)
		}
		// fix for { a: { b } }
		if parentNode.Parent.Type == "ObjectPattern" {
			if len(parentNode.Parent.Properties) == 1 {
				return fixVariables(parentNode.Parent)
			}
			if getTokenBeforeValue(parentNode) == "{" {
				return removeRange(parentNode.Range[0], getNextTokenEnd(parentNode))
			}
			return removeRange(getPreviousTokenStart(parentNode), parentNode.Range[1])
		}
		return nil
	}

	fixNestedArrayVariable = func(node *ast.Node) *rule.Fix {
		parentNode := node.Parent
		// fix for nested arrays [[ a ]]
		if parentNode.Parent.Type == "ArrayPattern" && hasSingleElement(parentNode) {
			return fixNestedArrayVariable(parentNode)
		}
		if hasSingleElement(parentNode) {
			// fixes { a: [{ b }] } or { a: [[ b ]] }
			if getTokenBeforeValue(parentNode) == ":" {
				return fixVariables(parentNode)
			}
			// fixes [a, ...[[ b ]]] or [a, ...[{ b }]]
			if parentNode.Parent.Type == "RestElement" {
				return fixRestInPattern(parentNode.Parent)
			}
			return fixVariables(parentNode)
		}
		// remove last unused array element
		if getTokenBeforeValue(node) == "," && getTokenAfterValue(node) == "]" {
			return removeRange(getPreviousTokenStart(node), node.Range[1])
		}
		// remove unused array element
		return removeRange(node.Range[0], node.Range[1])
	}

	fixObjectWithValueSeparator = func(node *ast.Node) *rule.Fix {
		parentNode := node.Parent.Parent
		// fix cases like [{a : { b }}] or [{a : [ b ]}]
		if parentNode.Parent.Type == "ArrayPattern" && len(parentNode.Properties) == 1 {
			return fixNestedArrayVariable(parentNode)
		}
		return fixNestedObjectVariable(node)
	}

	fixRestInPattern = func(node *ast.Node) *rule.Fix {
		parentNode := node.Parent
		if isFunction(parentNode) {
			if len(parentNode.Params) == 1 {
				return removeRange(node.Range[0], node.Range[1])
			}
			return removeRange(getPreviousTokenStart(node), node.Range[1])
		}
		if parentNode.Type == "ArrayPattern" {
			if hasSingleElement(parentNode) {
				if parentNode.Parent.Type == "ArrayPattern" {
					return fixNestedArrayVariable(parentNode)
				}
				return fixVariables(parentNode)
			}
			return removeRange(getPreviousTokenStart(node), node.Range[1])
		}
		return nil
	}

	// skip fix when variable has references that would be left behind
	for _, ref := range unusedVar.References {
		if ref.IsWrite() && ref.Identifier.Range[0] != id.Range[0] {
			return nil
		}
	}

	// remove declared variables such as var a; or var a, b;
	if parentType == "VariableDeclarator" {
		decl := parent.Parent
		if len(decl.Declarations) == 1 {
			// prevent fix of variable in forOf and forIn loops.
			if isLoop(decl.Parent) && decl.Parent.Body != decl {
				return nil
			}
			// removes only variable not semicolon in 'if (foo()) var bar;' or in 'loops' or
			// in 'with' statement.
			if decl.Parent.Type == "IfStatement" || isLoop(decl.Parent) ||
				(decl.Parent.Type == "WithStatement" && decl.Parent.Body == decl) {
				return fix(fixer.ReplaceText(decl, ";"))
			}
			nextToken := sourceCode.GetTokenAfter(decl)
			prevToken := sourceCode.GetTokenBefore(decl)
			if nextToken != nil && isDeclarationNotSafeToRemove(nextToken, prevToken) {
				return nil
			}
			return removeRange(decl.Range[0], decl.Range[1])
		}
		if must(tokenBefore).Value == "," {
			if lastDeclaratorHazard(parent) {
				return nil
			}
			return removeRange(tokenBefore.Range[0], parent.Range[1])
		}
		return removeRange(parent.Range[0], getNextTokenEnd(parent))
	}

	// remove variables in object patterns
	if parent.Parent.Type == "ObjectPattern" {
		if len(parent.Parent.Properties) == 1 {
			if parent.Parent.Parent.Type == "RestElement" {
				return fixRestInPattern(parent.Parent.Parent)
			}
			if parent.Parent.Parent.Type == "ArrayPattern" {
				return fixNestedArrayVariable(parent.Parent)
			}
			return fixVariables(parent.Parent)
		}
		// fix const { a:b } = foo;
		if must(tokenBefore).Value == ":" {
			if getTokenBeforeValue(parent) == "{" && getTokenAfterValue(parent) == "," {
				return removeRange(parent.Range[0], getNextTokenEnd(parent))
			}
			return removeRange(getPreviousTokenStart(parent), id.Range[1])
		}
	}

	// remove unused variables inside an array
	if parentType == "ArrayPattern" {
		if hasSingleElement(parent) {
			if parent.Parent.Type == "RestElement" {
				return fixRestInPattern(parent.Parent)
			}
			if parent.Parent.Type == "ArrayPattern" {
				return fixNestedArrayVariable(parent)
			}
			return fixVariables(parent)
		}
		// if "a" is unused in [a, b ,c] fixes to [, b, c]
		if must(tokenBefore).Value == "," && must(tokenAfter).Value == "," {
			return removeRange(id.Range[0], id.Range[1])
		}
	}

	// remove unused rest elements
	if parentType == "RestElement" {
		if parent.Parent.Type == "ArrayPattern" {
			if hasSingleElement(parent.Parent) {
				if parent.Parent.Parent.Type == "ArrayPattern" {
					return fixNestedArrayVariable(parent.Parent)
				}
				return fixVariables(parent.Parent)
			}
			return removeRange(getPreviousTokenStart(id, 1), id.Range[1])
		}
		if parent.Parent.Type == "ObjectPattern" {
			if len(parent.Parent.Properties) == 1 {
				return fixVariables(parent.Parent)
			}
			return removeRange(getPreviousTokenStart(id, 1), id.Range[1])
		}
		if isFunction(parent.Parent) {
			if len(parent.Parent.Params) == 1 {
				return removeRange(parent.Range[0], parent.Range[1])
			}
			return removeRange(getPreviousTokenStart(parent), parent.Range[1])
		}
	}

	if parentType == "AssignmentPattern" {
		// fix [a = aDefault]
		if parent.Parent.Type == "ArrayPattern" {
			return fixNestedArrayVariable(parent)
		}
		// fix {a = aDefault}
		if parent.Parent.Parent.Type == "ObjectPattern" {
			if len(parent.Parent.Parent.Properties) == 1 {
				if parent.Parent.Parent.Parent.Type == "ArrayPattern" {
					return fixNestedArrayVariable(parent.Parent.Parent)
				}
				return fixVariables(parent.Parent.Parent)
			}
			if getTokenBeforeValue(parent.Parent) == "{" && getTokenAfterValue(parent.Parent) == "," {
				return removeRange(parent.Parent.Range[0], getNextTokenEnd(parent.Parent))
			}
			return removeRange(getPreviousTokenStart(parent.Parent), parent.Parent.Range[1])
		}
		if isFunction(parent.Parent) {
			return fixFunctionParameters(parent)
		}
	}

	// remove unused functions and classes
	if (parentType == "FunctionDeclaration" && parent.ID == id) || parentType == "ClassDeclaration" {
		nextToken := sourceCode.GetTokenAfter(parent)
		prevToken := sourceCode.GetTokenBefore(parent)
		if nextToken != nil && isDeclarationNotSafeToRemove(nextToken, prevToken) {
			return nil
		}
		return removeRange(parent.Range[0], parent.Range[1])
	}

	// remove unused default import
	if parentType == "ImportDefaultSpecifier" {
		if !hasImportOfCertainType(parent.Parent, "ImportSpecifier") && !hasImportOfCertainType(parent.Parent, "ImportNamespaceSpecifier") {
			return removeRange(parent.Range[0], parent.Parent.Source.Range[0])
		}
		return removeRange(id.Range[0], must(tokenAfter).Range[1])
	}

	if parentType == "ImportSpecifier" {
		n := 0
		for _, e := range parent.Parent.Specifiers {
			if e.Type == "ImportSpecifier" {
				n++
			}
		}
		if n == 1 {
			if !hasImportOfCertainType(parent.Parent, "ImportDefaultSpecifier") {
				return removeRange(parent.Parent.Range[0], parent.Parent.Range[1])
			}
			// fixes "import foo from 'module';" to "import 'module';"
			return removeRange(getPreviousTokenStart(parent, 1), must(tokenAfter).Range[1])
		}
		if getTokenBeforeValue(parent) == "{" {
			return removeRange(parent.Range[0], getNextTokenEnd(parent))
		}
		return removeRange(getPreviousTokenStart(parent), parent.Range[1])
	}

	if parentType == "ImportNamespaceSpecifier" {
		if hasImportOfCertainType(parent.Parent, "ImportDefaultSpecifier") {
			return removeRange(getPreviousTokenStart(parent), parent.Range[1])
		}
		return removeRange(parent.Range[0], parent.Parent.Source.Range[0])
	}

	// skip error in catch(error) variable
	if parentType == "CatchClause" {
		return nil
	}

	// remove unused variable that is in a sequence [a,b] fixes to [a]
	if tokenBefore != nil && tokenBefore.Value == "," {
		return removeRange(tokenBefore.Range[0], id.Range[1])
	}

	// remove unused variable that is in a sequence inside function arguments and object pattern
	if must(tokenAfter).Value == "," {
		if must(tokenBefore).Value == "(" {
			return removeRange(id.Range[0], tokenAfter.Range[1])
		}
		if tokenBefore.Value == "{" {
			return removeRange(id.Range[0], tokenAfter.Range[1])
		}
	}

	if parentType == "ArrowFunctionExpression" && len(parent.Params) == 1 && (tokenAfter == nil || tokenAfter.Value != ")") {
		return fix(fixer.ReplaceText(id, "()"))
	}

	return removeRange(id.Range[0], id.Range[1])
}
