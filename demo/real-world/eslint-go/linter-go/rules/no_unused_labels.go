// Ports eslint/lib/rules/no-unused-labels.js (ESLint 10.15.0).

package rules

import (
	"eslintgo/ast"
	"eslintgo/jsval"
	"eslintgo/rule"
	"eslintgo/source"
)

func init() {
	Register("no-unused-labels", &rule.Rule{
		Meta: rule.Meta{
			Type: "suggestion",
			Docs: rule.Docs{
				Description: "Disallow unused labels",
				Recommended: true,
				URL:         "https://eslint.org/docs/latest/rules/no-unused-labels",
			},
			Schema:   `[]`,
			Fixable:  "code",
			Messages: map[string]string{"unused": "'{{name}}:' is defined but never used."},
		},
		Create: noUnusedLabelsCreate,
	})
}

func noUnusedLabelsCreate(ctx *rule.Context) rule.Listeners {
	sourceCode := ctx.SourceCode
	type scopeInfo struct {
		label string
		used  bool
		upper *scopeInfo
	}
	var info *scopeInfo

	enterLabeledScope := func(node *ast.Node) {
		info = &scopeInfo{label: node.Label.Name, upper: info}
	}

	isFixable := func(node *ast.Node) bool {
		// Only perform a fix if there are no comments between the label and the body.
		if sourceCode.GetTokenAfter(node.Label, source.IncludeComments) != sourceCode.GetTokenBefore(node.Body, source.IncludeComments) {
			return false
		}
		// Looking for the node's deepest ancestor which is not a LabeledStatement.
		ancestor := node.Parent
		for ancestor.Type == "LabeledStatement" {
			ancestor = ancestor.Parent
		}
		if ancestor.Type == "Program" || (ancestor.Type == "BlockStatement" && isFunction(ancestor.Parent)) {
			body := node.Body
			if body.Type == "ExpressionStatement" &&
				((body.Expression.Type == "Literal" && body.Expression.LitKind == ast.LitString) ||
					isStaticTemplateLiteral(body.Expression)) {
				return false // potential directive
			}
		}
		// A fix is safe unless removing the label joins the body with the token before it.
		tokenBefore := sourceCode.GetTokenBefore(node)
		firstBodyToken := sourceCode.GetFirstToken(node.Body)
		if tokenBefore != nil && !isSafeTokenBefore(tokenBefore.Value) && isUnsafeFirstChar(firstBodyToken.Value) {
			return false
		}
		return true
	}

	exitLabeledScope := func(node *ast.Node) {
		if !info.used {
			d := rule.Descriptor{
				Node:      node.Label,
				MessageID: "unused",
				Data:      labelData(node.Label),
			}
			if isFixable(node) {
				d.Fix = func(f *rule.Fixer) []rule.Fix {
					return rule.One(f.RemoveRange([2]int{node.Range[0], node.Body.Range[0]}))
				}
			}
			ctx.Report(d)
		}
		info = info.upper
	}

	markAsUsed := func(node *ast.Node) {
		if node.Label == nil {
			return
		}
		label := node.Label.Name
		for i := info; i != nil; i = i.upper {
			if i.label == label {
				i.used = true
				break
			}
		}
	}

	return rule.Listeners{
		"LabeledStatement":      enterLabeledScope,
		"LabeledStatement:exit": exitLabeledScope,
		"BreakStatement":        markAsUsed,
		"ContinueStatement":     markAsUsed,
	}
}

// labelData is the label Identifier used as message data (`data: node.label`): its own
// enumerable properties are type, name, range, loc (and parent, set by the traversal).
func labelData(label *ast.Node) *jsval.Object { return rule.D("type", label.Type, "name", label.Name) }

// isSafeTokenBefore is SAFE_TOKENS_BEFORE (/^[:;{]$/u).
func isSafeTokenBefore(v string) bool { return v == ":" || v == ";" || v == "{" }

// isUnsafeFirstChar is UNSAFE_FIRST_CHARS (/^[([\-+/`]/u).
func isUnsafeFirstChar(v string) bool {
	return v != "" && (v[0] == '(' || v[0] == '[' || v[0] == '-' || v[0] == '+' || v[0] == '/' || v[0] == '`')
}
