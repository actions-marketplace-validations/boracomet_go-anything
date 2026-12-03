// Port of Prettier 3.10.1 src/language-js/utilities/test-libraries.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import "format_go/port/js/ast"

var testCallCalleePatterns = []string{
	"it", "it.only", "it.skip", "describe", "describe.only", "describe.skip", "test", "test.only",
	"test.skip", "test.fixme", "test.step", "test.describe", "test.describe.only",
	"test.describe.skip", "test.describe.fixme", "test.describe.parallel",
	"test.describe.parallel.only", "test.describe.serial", "test.describe.serial.only", "skip",
	"xit", "xdescribe", "xtest", "fit", "fdescribe", "ftest",
}

func isTestCallCallee(n *ast.Node) bool { return isNodeMatches(n, testCallCalleePatterns) }

func isUnitTestSetupIdentifier(n *ast.Node) bool {
	if n.Type != "Identifier" {
		return false
	}
	switch n.S("name") {
	case "beforeEach", "beforeAll", "afterEach", "afterAll":
		return true
	}
	return false
}

func isAngularTestWrapper(n *ast.Node) bool {
	if !isCallExpression(n) || n.N("callee").Type != "Identifier" {
		return false
	}
	switch n.N("callee").S("name") {
	case "async", "inject", "fakeAsync", "waitForAsync":
		return true
	}
	return false
}

func isFunctionOrArrowExpressionWithBody(n *ast.Node) bool {
	return n.Type == "FunctionExpression" || (n.Type == "ArrowFunctionExpression" && n.N("body").Type == "BlockStatement")
}

// isTestCall is isTestCall(node, parent); parent may be nil.
func isTestCall(n, parent *ast.Node) bool {
	if n == nil || n.Type != "CallExpression" || n.B("optional") {
		return false
	}
	args := getCallArguments(n)
	for _, a := range args {
		if hasComment(a, 0) {
			return false
		}
	}
	if len(args) == 1 {
		if isAngularTestWrapper(n) && isTestCall(parent, nil) {
			return isFunctionOrArrowExpr(args[0])
		}
		if isUnitTestSetupIdentifier(n.N("callee")) {
			return isAngularTestWrapper(args[0])
		}
	} else if (len(args) == 2 || len(args) == 3) &&
		(args[0].Type == "TemplateLiteral" || isStringLiteral(args[0])) &&
		isTestCallCallee(n.N("callee")) {
		if len(args) == 3 && !isNumericLiteral(args[2]) {
			return false
		}
		var ok bool
		if len(args) == 2 {
			ok = isFunctionOrArrowExpr(args[1])
		} else {
			ok = isFunctionOrArrowExpressionWithBody(args[1]) && len(getFunctionParameters(args[1])) <= 1
		}
		return ok || isAngularTestWrapper(args[1])
	}
	return false
}
