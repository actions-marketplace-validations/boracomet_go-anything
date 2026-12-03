// Ports @eslint-community/eslint-utils 4.10.1 index.js: getPropertyName,
// getFunctionNameWithKind (with hasId) and hasSideEffect (with its visitor).

package eslintutils

import (
	"strings"

	"eslintgo/ast"
	"eslintgo/scope"
)

// GetPropertyName gets the property name of a MemberExpression, Property, MethodDefinition or
// PropertyDefinition node; ok is false where the JavaScript returns null or undefined.
// initialScope may be nil.
func GetPropertyName(node *ast.Node, initialScope *scope.Scope) (name string, ok bool, err error) {
	switch node.Type {
	case "MemberExpression":
		if node.Computed {
			return GetStringIfConstant(node.Property, initialScope)
		}
		if node.Property.Type == "PrivateIdentifier" {
			return "", false, nil
		}
		return node.Property.Name, true, nil
	case "Property", "MethodDefinition", "PropertyDefinition":
		if node.Computed {
			return GetStringIfConstant(node.Key, initialScope)
		}
		if node.Key.Type == "Literal" {
			return protect(func() string { return toString(literalValue(node.Key)) })
		}
		if node.Key.Type == "PrivateIdentifier" {
			return "", false, nil
		}
		return node.Key.Name, true, nil
	}
	return "", false, nil
}

// GetFunctionNameWithKind gets the name and kind of the given function node ("method 'foo'",
// "arrow function", ...). sc may be nil (the JavaScript's sourceCode argument is optional).
func GetFunctionNameWithKind(node *ast.Node, sc TextSource) (string, error) {
	parent := node.Parent
	if parent == nil {
		return "", nil
	}
	var tokens []string
	isObjectMethod := parent.Type == "Property" && parent.Value == node
	isClassMethod := parent.Type == "MethodDefinition" && parent.Value == node
	isClassFieldMethod := parent.Type == "PropertyDefinition" && parent.Value == node

	// Modifiers.
	if isClassMethod || isClassFieldMethod {
		if parent.Static {
			tokens = append(tokens, "static")
		}
		if parent.Key.Type == "PrivateIdentifier" {
			tokens = append(tokens, "private")
		}
	}
	if node.Async {
		tokens = append(tokens, "async")
	}
	if node.Generator {
		tokens = append(tokens, "generator")
	}

	// Kinds.
	if isObjectMethod || isClassMethod {
		if parent.Kind == "constructor" {
			return "constructor", nil
		}
		switch parent.Kind {
		case "get":
			tokens = append(tokens, "getter")
		case "set":
			tokens = append(tokens, "setter")
		default:
			tokens = append(tokens, "method")
		}
	} else if isClassFieldMethod {
		tokens = append(tokens, "method")
	} else {
		if node.Type == "ArrowFunctionExpression" {
			tokens = append(tokens, "arrow")
		}
		tokens = append(tokens, "function")
	}

	// Names.
	if isObjectMethod || isClassMethod || isClassFieldMethod {
		if parent.Key.Type == "PrivateIdentifier" {
			tokens = append(tokens, "#"+parent.Key.Name)
		} else {
			name, ok, err := GetPropertyName(parent, nil)
			if err != nil {
				return "", err
			}
			if ok && name != "" {
				tokens = append(tokens, "'"+name+"'")
			} else if sc != nil {
				keyText := sc.GetText(parent.Key)
				if !strings.Contains(keyText, "\n") {
					tokens = append(tokens, "["+keyText+"]")
				}
			}
		}
	} else if node.ID != nil {
		tokens = append(tokens, "'"+node.ID.Name+"'")
	} else if parent.Type == "VariableDeclarator" && parent.ID != nil && parent.ID.Type == "Identifier" {
		tokens = append(tokens, "'"+parent.ID.Name+"'")
	} else if (parent.Type == "AssignmentExpression" || parent.Type == "AssignmentPattern") && parent.Left != nil &&
		parent.Left.Type == "Identifier" {
		tokens = append(tokens, "'"+parent.Left.Name+"'")
	} else if parent.Type == "ExportDefaultDeclaration" && parent.Declaration == node {
		tokens = append(tokens, "'default'")
	}
	return strings.Join(tokens, " "), nil
}

// HasSideEffectOptions are hasSideEffect's options.
type HasSideEffectOptions struct {
	ConsiderGetters                bool
	ConsiderImplicitTypeConversion bool
}

// HasSideEffect checks whether a given node has any side effect or not. visitorKeys may be nil
// (ast.VisitorKeys, which is what ESLint's sourceCode.visitorKeys holds for espree).
func HasSideEffect(node *ast.Node, visitorKeys map[string][]string, options HasSideEffectOptions) bool {
	if visitorKeys == nil {
		visitorKeys = ast.VisitorKeys
	}
	v := sideEffectVisitor{options, visitorKeys}
	return v.visit(node)
}

type sideEffectVisitor struct {
	options HasSideEffectOptions
	keys    map[string][]string
}

func (v sideEffectVisitor) visit(node *ast.Node) bool {
	o := v.options
	switch node.Type {
	case "ArrowFunctionExpression", "FunctionExpression":
		return false
	case "AssignmentExpression", "AwaitExpression", "CallExpression", "ImportExpression", "NewExpression",
		"UpdateExpression", "YieldExpression":
		return true
	case "BinaryExpression":
		if o.ConsiderImplicitTypeConversion && typeConversionBinaryOps[node.Operator] &&
			(node.Left.Type != "Literal" || node.Right.Type != "Literal") {
			return true
		}
	case "MemberExpression":
		if o.ConsiderGetters {
			return true
		}
		if o.ConsiderImplicitTypeConversion && node.Computed && node.Property.Type != "Literal" {
			return true
		}
	case "MethodDefinition", "Property", "PropertyDefinition":
		if o.ConsiderImplicitTypeConversion && node.Computed && node.Key.Type != "Literal" {
			return true
		}
	case "UnaryExpression":
		if node.Operator == "delete" {
			return true
		}
		if o.ConsiderImplicitTypeConversion && typeConversionUnaryOps[node.Operator] && node.Argument.Type != "Literal" {
			return true
		}
	}
	return v.visitChildren(node)
}

func (v sideEffectVisitor) visitChildren(node *ast.Node) bool {
	for _, k := range v.keys[node.Type] {
		one, many, isList := node.Field(k)
		if isList {
			for _, c := range many {
				if c != nil && v.visit(c) {
					return true
				}
			}
		} else if one != nil && v.visit(one) {
			return true
		}
	}
	return false
}

var typeConversionBinaryOps = map[string]bool{
	"==": true, "!=": true, "<": true, "<=": true, ">": true, ">=": true, "<<": true, ">>": true, ">>>": true,
	"+": true, "-": true, "*": true, "/": true, "%": true, "|": true, "^": true, "&": true, "in": true,
}

var typeConversionUnaryOps = map[string]bool{"-": true, "+": true, "!": true, "~": true}
