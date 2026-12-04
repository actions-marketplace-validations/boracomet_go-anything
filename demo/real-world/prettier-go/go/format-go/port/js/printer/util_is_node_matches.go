// Port of Prettier 3.10.1 src/language-js/utilities/is-node-matches.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"

	"format_go/port/js/ast"
)

func isNodeMatchesNameOrPath(n *ast.Node, nameOrPath string) bool {
	names := strings.Split(nameOrPath, ".")
	for index := len(names) - 1; index >= 0; index-- {
		name := names[index]
		if index == 0 {
			return n.Type == "Identifier" && n.S("name") == name
		}
		if index == 1 && n.Type == "MetaProperty" && n.N("property").Type == "Identifier" && n.N("property").S("name") == name {
			n = n.N("meta")
			continue
		}
		if n.Type == "MemberExpression" && !n.B("optional") && !n.B("computed") &&
			n.N("property").Type == "Identifier" && n.N("property").S("name") == name {
			n = n.N("object")
			continue
		}
		return false
	}
	return false
}

// isNodeMatches is isNodeMatches(node, nameOrPaths).
func isNodeMatches(n *ast.Node, nameOrPaths []string) bool {
	for _, s := range nameOrPaths {
		if isNodeMatchesNameOrPath(n, s) {
			return true
		}
	}
	return false
}
