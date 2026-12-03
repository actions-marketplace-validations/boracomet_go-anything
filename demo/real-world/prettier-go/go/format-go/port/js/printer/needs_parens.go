// Port of Prettier 3.10.1 src/language-js/parentheses/needs-parentheses.js,
// parentheses/parent-needs-parentheses.js, parentheses/identifier.js and
// parentheses/chain-expression.js.
//
// Flow-only node types (TypeAnnotation, FunctionTypeAnnotation, ...), Angular (NG*) and the
// HTML interpolation option never occur in the typescript-estree AST this package prints, so
// their branches are left out. Babel-only shapes (extra.parenthesized, Optional* node types)
// do not exist here either; where Prettier's output with the babel parser could depend on
// them, the printer refuses.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"regexp"
	"strings"
	"unicode/utf8"

	"format_go/port/js/ast"
)

// needsParens is needsParentheses(path, options) for the current node.
func (p *printer) needsParens() bool {
	path := p.path
	if path.IsRoot() {
		p.refuseBabelTypeCastParentheses()
		return false
	}

	n, key, parent := path.Node(), path.Key(), path.Parent()
	if n == nil || parent == nil {
		return false
	}

	// options.__isInHtmlInterpolation is never set (no embedded formatting).

	// Only statements don't need parentheses.
	if isStatementNP(n) {
		return false
	}

	if n.Type == "Identifier" {
		return p.shouldAddParenthesesToIdentifier()
	}

	if n.Type == "ObjectExpression" || n.Type == "FunctionExpression" || n.Type == "ClassExpression" ||
		n.Type == "DoExpression" || (n.Type == "UnaryExpression" && n.S("operator") == "throw") {
		if st := path.FindAncestor(func(a *ast.Node) bool { return a != nil && a.Type == "ExpressionStatement" }); st != nil {
			if e := st.N("expression"); e != nil && startsWithNoLookaheadToken(e, func(l *ast.Node) bool { return l == n }) {
				return true
			}
		}
	}

	if n.Type == "ObjectExpression" {
		if arrow := path.FindAncestor(func(a *ast.Node) bool { return a != nil && a.Type == "ArrowFunctionExpression" }); arrow != nil {
			body := arrow.N("body")
			if body != nil && body.Type != "SequenceExpression" && // these have parens added anyway
				body.Type != "AssignmentExpression" &&
				startsWithNoLookaheadToken(body, func(l *ast.Node) bool { return l == n }) {
				return true
			}
		}
	}

	if r, ok := p.parentNeedsParentheses(); ok {
		return r
	}

	switch n.Type {
	case "UpdateExpression", "UnaryExpression":
		if n.Type == "UpdateExpression" && parent.Type == "UnaryExpression" {
			return n.B("prefix") &&
				((n.S("operator") == "++" && parent.S("operator") == "+") ||
					(n.S("operator") == "--" && parent.S("operator") == "-"))
		}
		switch parent.Type {
		case "UnaryExpression":
			return n.S("operator") == parent.S("operator") && (n.S("operator") == "+" || n.S("operator") == "-")
		case "BindExpression":
			return true
		case "MemberExpression", "OptionalMemberExpression":
			return key == "object"
		case "TaggedTemplateExpression":
			return true
		case "NewExpression", "CallExpression", "OptionalCallExpression":
			return key == "callee"
		case "BinaryExpression":
			// A user typing `!foo instanceof Bar` probably intended `!(foo instanceof Bar)`.
			if key == "left" && n.Type == "UnaryExpression" &&
				(parent.S("operator") == "in" || parent.S("operator") == "instanceof") {
				return true
			}
			return key == "left" && parent.S("operator") == "**"
		case "TSNonNullExpression", "NonNullExpression", "TSInstantiationExpression":
			return true
		default:
			return false
		}

	case "BinaryExpression", "TSTypeAssertion", "TSAsExpression", "TSSatisfiesExpression",
		"AsExpression", "AsConstExpression", "SatisfiesExpression", "LogicalExpression":
		if n.Type == "BinaryExpression" {
			if parent.Type == "UpdateExpression" {
				return true
			}
			// We add parentheses to any `a in b` inside `ForStatement` initializer
			if n.S("operator") == "in" && isPathInForStatementInitializer(path) {
				return true
			}
			if n.S("operator") == "|>" {
				// Babel's pipeline proposal (extra.parenthesized): not in this AST.
				p.unsupported("pipeline operator")
			}
		}
		switch parent.Type {
		case "TSAsExpression", "TSSatisfiesExpression", "AsExpression", "AsConstExpression", "SatisfiesExpression":
			return !isBinaryCastExpression(n)
		case "ConditionalExpression":
			return isBinaryCastExpression(n) || isNullishCoalescing(n)
		case "CallExpression", "NewExpression", "OptionalCallExpression":
			return key == "callee"
		case "ClassExpression", "ClassDeclaration", "StructDeclaration":
			return key == "superClass"
		case "TSTypeAssertion", "TaggedTemplateExpression", "JSXSpreadAttribute", "SpreadElement",
			"BindExpression", "AwaitExpression", "TSNonNullExpression", "NonNullExpression",
			"TSInstantiationExpression", "UpdateExpression":
			return true
		case "UnaryExpression":
			// `UnaryExpression` adds parentheses and indention when argument has comment
			if !hasComment(n, 0) {
				return true
			}
			return false
		case "MemberExpression", "OptionalMemberExpression":
			return key == "object"
		case "AssignmentExpression", "AssignmentPattern":
			return key == "left" && (n.Type == "TSTypeAssertion" || isBinaryCastExpression(n))
		case "LogicalExpression", "BinaryExpression":
			if parent.Type == "LogicalExpression" && n.Type == "LogicalExpression" {
				return parent.S("operator") != n.S("operator")
			}
			operator := n.S("operator")
			if operator == "" && n.Type != "TSTypeAssertion" {
				return true
			}
			// getPrecedence(undefined) is undefined in JS: every comparison with it is false.
			prec, hasPrec := precedence[operator]
			parentOperator := parent.S("operator")
			parentPrecedence, hasParentPrec := precedence2(parentOperator)
			if hasPrec && hasParentPrec {
				if parentPrecedence > prec {
					return true
				}
				if key == "right" && parentPrecedence == prec {
					return true
				}
				if parentPrecedence == prec && !shouldFlatten(parentOperator, operator) {
					return true
				}
				if parentPrecedence < prec && operator == "%" && (parentOperator == "+" || parentOperator == "-") {
					return true
				}
			}
			// Add parenthesis when working with bitwise operators
			if isBitwiseOperator(parentOperator) {
				return true
			}
			return false
		default:
			return false
		}

	case "SequenceExpression":
		if parent.Type == "ForStatement" {
			return false
		}
		return true

	case "YieldExpression", "AwaitExpression":
		if n.Type == "YieldExpression" && (parent.Type == "AwaitExpression" || parent.Type == "TSTypeAssertion") {
			return true
		}
		switch parent.Type {
		case "TaggedTemplateExpression", "UnaryExpression", "LogicalExpression", "SpreadElement",
			"TSAsExpression", "TSSatisfiesExpression", "TSNonNullExpression", "NonNullExpression",
			"AsExpression", "AsConstExpression", "SatisfiesExpression", "BindExpression":
			return true
		case "MemberExpression", "OptionalMemberExpression":
			return key == "object"
		case "NewExpression", "CallExpression", "OptionalCallExpression":
			return key == "callee"
		case "ConditionalExpression":
			return key == "test"
		case "BinaryExpression":
			if n.N("argument") == nil && parent.S("operator") == "|>" {
				return false
			}
			return true
		default:
			return false
		}

	case "TSFunctionType", "TSConditionalType", "TSConstructorType", "TSUnionType", "TSIntersectionType",
		"TSInferType", "TSTypeOperator":
		return p.typeNeedsParens(n, key, parent)

	case "TSTypeQuery":
		return (key == "objectType" && parent.Type == "TSIndexedAccessType") ||
			(key == "elementType" && parent.Type == "TSArrayType")

	case "StringLiteral", "NumericLiteral", "Literal":
		if isStringValue(n) && parent.Type == "ExpressionStatement" && !hasStringDirective(parent) {
			// To avoid becoming a directive
			gp := path.Grandparent()
			return gp != nil && (gp.Type == "Program" || gp.Type == "BlockStatement")
		}
		return key == "object" && isMemberExpression(parent) && isNumericLiteral(n)

	case "AssignmentExpression":
		if (key == "init" || key == "update") && parent.Type == "ForStatement" {
			return false
		}
		if key == "expression" && n.N("left") != nil && n.N("left").Type != "ObjectPattern" && parent.Type == "ExpressionStatement" {
			return false
		}
		if key == "key" && parent.Type == "TSPropertySignature" {
			return false
		}
		if parent.Type == "AssignmentExpression" {
			return false
		}
		if key == "expressions" && parent.Type == "SequenceExpression" &&
			path.Match(nil, nil, func(a *ast.Node, name string, _ int) bool {
				return (name == "init" || name == "update") && a.Type == "ForStatement"
			}) {
			return false
		}
		if key == "value" && parent.Type == "Property" &&
			path.Match(nil, nil, func(a *ast.Node, name string, _ int) bool {
				return name == "properties" && a.Type == "ObjectPattern"
			}) {
			// Babel's AST has ObjectProperty here, which does not take this branch.
			if p.o.Parser != "typescript" {
				p.unsupported("assignment expression as object pattern value (babel)")
			}
			return false
		}
		// NGChainedExpression and JsExpressionRoot do not occur here.
		return true

	case "ConditionalExpression":
		switch parent.Type {
		case "TaggedTemplateExpression", "UnaryExpression", "SpreadElement", "BinaryExpression",
			"LogicalExpression", "NGPipeExpression", "AwaitExpression", "JSXSpreadAttribute",
			"TSTypeAssertion", "TypeCastExpression", "TSAsExpression", "TSSatisfiesExpression",
			"AsExpression", "AsConstExpression", "SatisfiesExpression", "TSNonNullExpression",
			"NonNullExpression", "TSInstantiationExpression":
			return true
		case "NewExpression", "CallExpression", "OptionalCallExpression":
			return key == "callee"
		case "ConditionalExpression":
			if !p.o.ExperimentalTernaries {
				return key == "test"
			}
			return false
		case "MemberExpression", "OptionalMemberExpression":
			return key == "object"
		default:
			return false
		}

	case "FunctionExpression":
		switch parent.Type {
		case "NewExpression", "CallExpression", "OptionalCallExpression":
			// Not always necessary, but it's clearer to the reader if IIFEs are wrapped in parentheses.
			return key == "callee"
		case "TaggedTemplateExpression":
			return true // This is basically a kind of IIFE.
		case "ExportDefaultDeclaration":
			return key == "declaration"
		default:
			return false
		}

	case "ArrowFunctionExpression":
		switch parent.Type {
		case "BinaryExpression":
			// parent.operator !== "|>" || node.extra?.parenthesized
			if parent.S("operator") == "|>" {
				p.unsupported("pipeline operator")
			}
			return true
		case "NewExpression", "CallExpression", "OptionalCallExpression":
			return key == "callee"
		case "MemberExpression", "OptionalMemberExpression":
			return key == "object"
		case "TSAsExpression", "TSSatisfiesExpression", "AsExpression", "AsConstExpression",
			"SatisfiesExpression", "TSNonNullExpression", "NonNullExpression", "BindExpression",
			"TaggedTemplateExpression", "UnaryExpression", "LogicalExpression", "AwaitExpression",
			"TSTypeAssertion", "MatchExpressionCase":
			return true
		case "TSInstantiationExpression":
			return key == "expression"
		case "ConditionalExpression":
			return key == "test"
		default:
			return false
		}

	case "ClassExpression":
		switch parent.Type {
		case "NewExpression":
			return key == "callee"
		case "ExportDefaultDeclaration":
			return key == "declaration"
		default:
			return false
		}

	case "OptionalMemberExpression", "OptionalCallExpression", "ChainExpression", "TSNonNullExpression",
		"NonNullExpression", "CallExpression", "MemberExpression", "TaggedTemplateExpression", "ImportExpression":
		switch n.Type {
		case "OptionalMemberExpression", "OptionalCallExpression", "ChainExpression", "TSNonNullExpression", "NonNullExpression":
			if p.shouldAddParenthesesToChainElement() {
				return true
			}
		}
		if key == "callee" && (parent.Type == "BindExpression" || parent.Type == "NewExpression") {
			object := n
			for object != nil {
				switch object.Type {
				case "CallExpression", "ImportExpression":
					return true
				case "MemberExpression", "OptionalMemberExpression", "BindExpression":
					object = object.N("object")
				// tagged templates are basically member expressions from a grammar perspective
				case "TaggedTemplateExpression":
					object = object.N("tag")
				case "TSNonNullExpression", "NonNullExpression":
					object = object.N("expression")
				default:
					return false
				}
			}
		}
		return false

	case "BindExpression":
		return (key == "callee" && (parent.Type == "BindExpression" || parent.Type == "NewExpression")) ||
			(key == "object" && isMemberExpression(parent))

	case "JSXFragment", "JSXElement":
		return key == "callee" ||
			(key == "left" && parent.Type == "BinaryExpression" && parent.S("operator") == "<") ||
			(!isArrayExpression(parent) &&
				parent.Type != "ArrowFunctionExpression" &&
				parent.Type != "AssignmentExpression" &&
				parent.Type != "AssignmentPattern" &&
				parent.Type != "BinaryExpression" &&
				parent.Type != "ConditionalExpression" &&
				parent.Type != "ExpressionStatement" &&
				parent.Type != "JsExpressionRoot" &&
				parent.Type != "JSXAttribute" &&
				parent.Type != "JSXElement" &&
				parent.Type != "JSXExpressionContainer" &&
				parent.Type != "JSXFragment" &&
				parent.Type != "LogicalExpression" &&
				!isCallOrNewExpression(parent) &&
				!isObjectProperty(parent) &&
				!isReturnOrThrowStmt(parent) &&
				parent.Type != "TypeCastExpression" &&
				parent.Type != "VariableDeclarator" &&
				parent.Type != "YieldExpression" &&
				parent.Type != "MatchExpressionCase" &&
				!(key == "declaration" && parent.Type == "ExportDefaultDeclaration"))

	case "TSInstantiationExpression":
		if (key == "object" && isMemberExpression(parent)) ||
			(key == "callee" && parent.Type == "CallExpression") ||
			(key == "callee" && parent.Type == "NewExpression") ||
			(key == "tag" && parent.Type == "TaggedTemplateExpression") ||
			(key == "expression" && (isNonNullExpression(parent) || parent.Type == "TSInstantiationExpression")) ||
			(key == "superClass" && (isClass(parent) || parent.Type == "StructDeclaration")) {
			return true
		}
		return false
	}

	return false
}

// refuseBabelTypeCastParentheses: with the babel parsers, parse/postprocess keeps a
// ParenthesizedExpression when only whitespace separates it from a preceding Closure-style
// type cast comment (`/** @type {T} */ (x)`), and the printer prints those parentheses.
// typescript-estree has no ParenthesizedExpression, so such files are refused.
func (p *printer) refuseBabelTypeCastParentheses() {
	if p.o.Parser == "typescript" {
		return
	}
	for _, c := range p.comments {
		if !isTypeCastComment(c) {
			continue
		}
		i := locEnd(c)
		for i < len(p.text) {
			r, size := utf8.DecodeRuneInString(p.text[i:])
			if !isJSWhitespaceRune(r) {
				break
			}
			i += size
		}
		if i < len(p.text) && p.text[i] == '(' {
			p.unsupported("closure type cast parentheses (babel)")
		}
	}
}

// precedence2 is getPrecedence with JS's undefined as ok == false.
func precedence2(op string) (int, bool) {
	v, ok := precedence[op]
	return v, ok
}

// typeNeedsParens is the TSFunctionType ... TSTypeOperator fallthrough chain of
// needsParentheses.
func (p *printer) typeNeedsParens(n *ast.Node, key string, parent *ast.Node) bool {
	path := p.path
	t := n.Type
	switch t {
	case "TSFunctionType", "TSConditionalType", "TSConstructorType":
		if t == "TSFunctionType" && path.Match(
			func(a *ast.Node, _ string, _ int) bool { return a.Type == "TSFunctionType" },
			func(a *ast.Node, k string, _ int) bool { return k == "typeAnnotation" && a.Type == "TSTypeAnnotation" },
			func(a *ast.Node, k string, _ int) bool {
				return k == "returnType" && a.Type == "ArrowFunctionExpression"
			},
		) {
			return true
		}
		if key == "extendsType" && isConditionalType(n) && parent.Type == n.Type {
			return true
		}
		// `const foo = <Foo extends (Bar extends Baz ? A : B)>() => true;`
		if key == "constraint" && t == "TSConditionalType" && parent.Type == "TSTypeParameter" {
			return true
		}
		if key == "checkType" && isConditionalType(parent) {
			return true
		}
		if key == "extendsType" && parent.Type == "TSConditionalType" {
			ann := n.N("returnType")
			if ann == nil {
				ann = n.N("typeAnnotation")
			}
			if ann == nil {
				p.unsupported("conditional type extendsType without return type")
			}
			ta := ann.N("typeAnnotation")
			if ta != nil && ta.Type == "TSTypePredicate" && ta.N("typeAnnotation") != nil {
				ta = ta.N("typeAnnotation").N("typeAnnotation")
			}
			if ta != nil && ta.Type == "TSInferType" && ta.N("typeParameter") != nil && ta.N("typeParameter").N("constraint") != nil {
				return true
			}
		}
		fallthrough
	case "TSUnionType", "TSIntersectionType":
		if isUnionType(parent) || isIntersectionType(parent) {
			return true
		}
		fallthrough
	case "TSInferType":
		if t == "TSInferType" {
			if parent.Type == "TSRestType" {
				return false
			}
			tp := n.N("typeParameter")
			if key == "types" && (parent.Type == "TSUnionType" || parent.Type == "TSIntersectionType") &&
				tp != nil && tp.Type == "TSTypeParameter" && tp.N("constraint") != nil {
				return true
			}
		}
		fallthrough
	case "TSTypeOperator":
		gp := path.Grandparent()
		return parent.Type == "TSArrayType" ||
			isOptionalTupleMember(parent) ||
			parent.Type == "TSRestType" ||
			(key == "objectType" && parent.Type == "TSIndexedAccessType") ||
			parent.Type == "TSTypeOperator" ||
			(parent.Type == "TSTypeAnnotation" && gp != nil && strings.HasPrefix(gp.Type, "TSJSDoc"))
	}
	return false
}

var isStatementNP = typeCheck(
	"BlockStatement", "BreakStatement", "ComponentDeclaration", "ClassBody", "StructBody",
	"ClassDeclaration", "StructDeclaration", "ClassMethod", "ClassProperty", "PropertyDefinition",
	"ClassPrivateProperty", "ContinueStatement", "DebuggerStatement", "DeclareComponent",
	"DeclareClass", "DeclareExportAllDeclaration", "DeclareExportDeclaration", "DeclareFunction",
	"DeclareHook", "DeclareInterface", "DeclareModule", "DeclareModuleExports", "DeclareNamespace",
	"DeclareVariable", "DeclareEnum", "DoWhileStatement", "EnumDeclaration", "ExportAllDeclaration",
	"ExportDefaultDeclaration", "ExportNamedDeclaration", "ExpressionStatement", "ForInStatement",
	"ForOfStatement", "ForStatement", "FunctionDeclaration", "HookDeclaration", "IfStatement",
	"ImportDeclaration", "InterfaceDeclaration", "LabeledStatement", "MethodDefinition",
	"ReturnStatement", "SwitchStatement", "ThrowStatement", "TryStatement", "TSDeclareFunction",
	"TSEnumDeclaration", "ImportEqualsDeclaration", "TSImportEqualsDeclaration",
	"TSInterfaceDeclaration", "TSModuleDeclaration", "TSNamespaceExportDeclaration",
	"NamespaceExportDeclaration", "TypeAlias", "VariableDeclaration", "WhileStatement",
	"WithStatement",
)

// isNullishCoalescing is utilities/is-nullish-coalescing.js.
func isNullishCoalescing(n *ast.Node) bool {
	return n != nil && n.Type == "LogicalExpression" && n.S("operator") == "??"
}

// isStringValue is `typeof node.value === "string"`.
func isStringValue(n *ast.Node) bool {
	v, _ := n.Get("value")
	_, ok := v.(string)
	return ok
}

// hasStringDirective is `typeof node.directive === "string"`.
func hasStringDirective(n *ast.Node) bool {
	v, _ := n.Get("directive")
	_, ok := v.(string)
	return ok
}

func isPathInForStatementInitializer(path *AstPath) bool {
	i := 0
	n := path.Node()
	for n != nil {
		parent := path.GetParentNode(i)
		i++
		if parent != nil && parent.Type == "ForStatement" && parent.N("init") == n {
			return true
		}
		n = parent
	}
	return false
}

// parentNeedsParentheses is parent-needs-parentheses.js: ok is false for JS undefined.
func (p *printer) parentNeedsParentheses() (result bool, ok bool) {
	path := p.path
	n, key, parent := path.Node(), path.Key(), path.Parent()

	switch parent.Type {
	case "ReturnStatement", "ThrowStatement", "YieldExpression":
		if p.willArgumentBreakAndAddParentheses() {
			return false, true
		}
	case "ParenthesizedExpression":
		return false, true
	case "ClassDeclaration", "ClassExpression", "StructDeclaration":
		// Add parens around the extends clause of a class.
		if key == "superClass" {
			sc := stripChainElementWrappers(n)
			switch sc.Type {
			case "ArrowFunctionExpression", "AssignmentExpression", "AwaitExpression", "BinaryExpression",
				"ConditionalExpression", "LogicalExpression", "NewExpression", "ObjectExpression",
				"SequenceExpression", "TaggedTemplateExpression", "UnaryExpression", "UpdateExpression",
				"YieldExpression":
				return true, true
			case "ClassExpression":
				if isNonEmptyArray(sc.L("decorators")) {
					return true, true
				}
			}
		}
	case "ExportDefaultDeclaration":
		// `export default function` or `export default class` can't be followed by anything after.
		if p.shouldWrapFunctionForExportDefault() {
			return true, true
		}
	case "Decorator":
		if key == "expression" && !canDecoratorExpressionUnparenthesized(n) {
			return true, true
		}
	// "TypeAnnotation" is Flow's.
	case "VariableDeclarator":
		// Legacy syntax `for (var a = 1 in b);`
		if key == "init" && path.Match(nil, nil,
			func(a *ast.Node, k string, _ int) bool { return k == "declarations" && a.Type == "VariableDeclaration" },
			func(a *ast.Node, k string, _ int) bool { return k == "left" && a.Type == "ForInStatement" },
		) {
			return true, true
		}
	case "BinaryExpression":
		if !(key == "right" && n.Type == "TSInstantiationExpression" &&
			(parent.S("operator") == "instanceof" || parent.S("operator") == "in")) &&
			endsWithInstantiationExpression(n) {
			return true, true
		}
	case "TSInstantiationExpression":
		if key == "expression" && (n.Type == "AwaitExpression" || n.Type == "YieldExpression") {
			return true, true
		}
	}
	return false, false
}

func endsWithInstantiationExpression(n *ast.Node) bool {
	for n != nil {
		if n.Type == "UnaryExpression" || n.Type == "AwaitExpression" || n.Type == "YieldExpression" {
			n = n.N("argument")
		} else if n.Type == "TSTypeAssertion" {
			n = n.N("expression")
		} else {
			break
		}
	}
	return n != nil && n.Type == "TSInstantiationExpression"
}

func (p *printer) willArgumentBreakAndAddParentheses() bool {
	key, parent := p.path.Key(), p.path.Parent()
	if !(key == "argument" && (isReturnOrThrowStmt(parent) || parent.Type == "YieldExpression")) {
		return false
	}
	n := p.path.Node()
	if (n.Type == "SequenceExpression" || n.Type == "AssignmentExpression") && p.returnArgumentHasLeadingComment(n) {
		return true
	}
	return false
}

func (p *printer) shouldWrapFunctionForExportDefault() bool {
	path := p.path
	n, parent := path.Node(), path.Parent()

	if n.Type == "FunctionExpression" || n.Type == "ClassExpression" {
		return parent.Type == "ExportDefaultDeclaration" ||
			// in some cases the function is already wrapped
			// (e.g. `export default (function() {})();`)
			!p.needsParens()
	}

	if !hasNakedLeftSide(n) || (parent.Type != "ExportDefaultDeclaration" && p.needsParens()) {
		return false
	}

	return path.Call(func() any { return p.shouldWrapFunctionForExportDefault() }, getLeftSidePathName(n)...).(bool)
}

// canDecoratorExpressionUnparenthesized is based on babel's implementation.
func canDecoratorExpressionUnparenthesized(n *ast.Node) bool {
	if n.Type == "ChainExpression" {
		n = n.N("expression")
	}
	return isDecoratorMemberExpression(n) ||
		(isCallExpression(n) && !n.B("optional") && isDecoratorMemberExpression(n.N("callee")))
}

func isDecoratorMemberExpression(n *ast.Node) bool {
	if n == nil {
		return false
	}
	if n.Type == "Identifier" {
		return true
	}
	if isMemberExpression(n) {
		return !n.B("computed") && !n.B("optional") && n.N("property") != nil &&
			n.N("property").Type == "Identifier" && isDecoratorMemberExpression(n.N("object"))
	}
	return false
}

// identifier.js

var namesNeedParenthesesAsExpressionOfBinaryCastExpression = map[string]bool{
	"await": true, "interface": true, "module": true, "using": true, "yield": true, "let": true,
	"component": true, "hook": true, "type": true,
}

var htmlPlaceholderRe = regexp.MustCompile(`^PRETTIER_HTML_PLACEHOLDER_\d+_\d+_IN_JS$`)

func (p *printer) shouldAddParenthesesToIdentifier() bool {
	path := p.path
	n := path.Node()

	// Identifiers never need parentheses.
	if n.Type != "Identifier" {
		return false
	}
	name := n.S("name")

	// ...unless those identifiers are embed placeholders (node.extra.parenthesized: not here).
	if htmlPlaceholderRe.MatchString(name) {
		p.unsupported("html placeholder identifier")
	}

	key, parent := path.Key(), path.Parent()
	// `for ((async) of []);` and `for ((let) of []);`
	if key == "left" && ((name == "async" && !parent.B("await")) || name == "let") && parent.Type == "ForOfStatement" {
		return true
	}

	// `for ((let.a) of []);`
	// `for ((let.a) in []);`
	if name == "let" {
		st := path.FindAncestor(func(a *ast.Node) bool {
			return a != nil && (a.Type == "ForOfStatement" || a.Type == "ForInStatement")
		})
		if st != nil && startsWithNoLookaheadToken(st.N("left"), func(l *ast.Node) bool { return l == n }) {
			return true
		}
	}

	// `(let)[a] = 1`
	if key == "object" && name == "let" && parent.Type == "MemberExpression" && parent.B("computed") && !parent.B("optional") {
		st := path.FindAncestor(func(a *ast.Node) bool {
			return a != nil && (a.Type == "ExpressionStatement" || a.Type == "ForStatement" || a.Type == "ForInStatement")
		})
		if st != nil {
			var expr *ast.Node
			switch st.Type {
			case "ExpressionStatement":
				expr = st.N("expression")
			case "ForStatement":
				expr = st.N("init")
			default:
				expr = st.N("left")
			}
			if expr == nil {
				// startsWithNoLookaheadToken(null) throws in JS.
				p.unsupported("let member in for statement without init")
			}
			if startsWithNoLookaheadToken(expr, func(l *ast.Node) bool { return l == n }) {
				return true
			}
		}
	}

	if name == "await" {
		st := path.FindAncestor(func(a *ast.Node) bool { return a != nil && a.Type == "ExpressionStatement" })
		if st != nil && startsWithNoLookaheadToken(st.N("expression"), func(l *ast.Node) bool { return l == n }) {
			return true
		}
	}

	// `(type) satisfies never;` and similar cases
	if key == "expression" && isBinaryCastExpression(parent) && namesNeedParenthesesAsExpressionOfBinaryCastExpression[name] {
		a := path.FindAncestor(func(a *ast.Node) bool { return !isBinaryCastExpression(a) })
		if a != nil && a.Type == "ExpressionStatement" {
			return true
		}
	}

	return false
}

// chain-expression.js

func (p *printer) shouldAddParenthesesToChainExpression() bool {
	key, parent := p.path.Key(), p.path.Parent()
	return (key == "object" && parent.Type == "MemberExpression" && !parent.B("optional")) ||
		(key == "callee" && parent.Type == "CallExpression" && !parent.B("optional")) ||
		(key == "callee" && parent.Type == "NewExpression") ||
		(key == "tag" && parent.Type == "TaggedTemplateExpression") ||
		(key == "expression" && isNonNullExpression(parent))
}

var isBabelOptionalChainElement = typeCheck("OptionalCallExpression", "OptionalMemberExpression")

// isBabelOptionalChainRoot: extra.parenthesized never exists in this AST.
func (p *printer) isBabelOptionalChainRoot() bool {
	n := p.path.Node()
	child := n
	for isNonNullExpression(child) {
		child = child.N("expression")
	}
	if !isBabelOptionalChainElement(child) {
		return false
	}
	return !(p.path.Key() == "expression" && isNonNullExpression(p.path.Parent()))
}

func (p *printer) isChainExpressionRoot() bool {
	return p.path.Node().Type == "ChainExpression" || p.isBabelOptionalChainRoot()
}

func (p *printer) shouldAddParenthesesToChainElement() bool {
	return p.isChainExpressionRoot() && p.shouldAddParenthesesToChainExpression()
}
