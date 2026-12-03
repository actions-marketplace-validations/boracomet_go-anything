// Ports the estree printer's comment hooks of Prettier 3.10.1 as they apply to the JSON node
// types: src/language-js/comments/handle-comments.js (handleOwnLineComment,
// handleEndOfLineComment, handleRemainingComment: of their handlers only
// handleClosureTypeCastComments and handlePropertyComments can match a JSON AST, every other one
// tests for a node type JSON never has), can-attach-comment.js (every JSON node but
// TemplateElement), will-print-own-comments.js (false for JSON nodes), print/comment.js
// (printComment), utilities/indentable-block-comment.js, utilities/is-type-cast-comment.js,
// utilities/comments.js (hasComment, CommentCheckFlags) and utilities/is-prettier-ignore-comment.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
package json

import (
	"regexp"
	"strings"

	"format_go/port/doc"
)

var typeCastRe = regexp.MustCompile(`@(?:type|satisfies)\b`)

func isTypeCastComment(c *Comment) bool {
	return c.Block && strings.HasPrefix(c.Value, "*") && typeCastRe.MatchString(c.Value)
}

func handleClosureTypeCastComments(ctx *commentContext) bool {
	if ctx.following != nil && isTypeCastComment(ctx.comment) {
		return addLeading(ctx.following, ctx.comment)
	}
	return false
}

func handlePropertyComments(ctx *commentContext) bool {
	if ctx.enclosingNode != nil && ctx.enclosingNode.Type == "ObjectProperty" {
		return addLeading(ctx.enclosingNode, ctx.comment)
	}
	return false
}

func handleOwnLineComment(ctx *commentContext) bool { return handleClosureTypeCastComments(ctx) }

func handleEndOfLineComment(ctx *commentContext) bool {
	return handleClosureTypeCastComments(ctx) || handlePropertyComments(ctx)
}

func handleRemainingComment(ctx *commentContext) bool { return handleClosureTypeCastComments(ctx) }

func isPrettierIgnoreComment(c *Comment) bool { return jsTrim(c.Value) == "prettier-ignore" }

// Comment check flags (CommentCheckFlags).
const (
	cfLeading = 1 << (iota + 1)
	cfTrailing
	cfDangling
	cfBlock
	cfLine
	cfPrettierIgnore
)

func hasComment(n *Node, flags int, fn func(*Comment) bool) bool {
	if n == nil {
		return false
	}
	for _, c := range n.Comments {
		if flags&cfLeading != 0 && !c.Leading ||
			flags&cfTrailing != 0 && !c.Trailing ||
			flags&cfDangling != 0 && (c.Leading || c.Trailing) ||
			flags&cfBlock != 0 && !c.Block ||
			flags&cfLine != 0 && c.Block ||
			flags&cfPrettierIgnore != 0 && !isPrettierIgnoreComment(c) ||
			fn != nil && !fn(c) {
			continue
		}
		return true
	}
	return false
}

func indentableBlockCommentLines(c *Comment) []string {
	if !c.Block || !strings.Contains(c.Value, "\n") {
		return nil
	}
	var lines []string
	for _, line := range strings.Split("*"+c.Value+"*", "\n") {
		line = jsTrimStart(line)
		if !strings.HasPrefix(line, "*") {
			return nil
		}
		lines = append(lines, line)
	}
	return lines
}

func isIndentableBlockComment(c *Comment) bool { return len(indentableBlockCommentLines(c)) > 0 }

// printCommentContents is the estree printComment.
func (p *printer) printCommentContents(c *Comment) doc.Doc {
	if !c.Block {
		return jsTrimEnd(string(p.text[c.Start:c.End]))
	}
	if lines := indentableBlockCommentLines(c); len(lines) > 0 {
		isJsdoc := c.Value[0] == '*' && (len(c.Value) < 2 || c.Value[1] != '*')
		parts := make([]doc.Doc, len(lines))
		for i, line := range lines {
			switch {
			case i == 0:
				parts[i] = []doc.Doc{jsTrimEnd(line), doc.Hardline}
			case i == len(lines)-1:
				parts[i] = []doc.Doc{" ", line}
			default:
				trimmed := jsTrimEnd(line)
				content := []doc.Doc{" ", trimmed}
				if isJsdoc && trimmed != "*" && strings.HasSuffix(line, "  ") {
					parts[i] = []doc.Doc{content, "  ", doc.MarkAsRoot(doc.Literalline)}
				} else {
					parts[i] = []doc.Doc{content, doc.Hardline}
				}
			}
		}
		return []doc.Doc{"/", parts, "/"}
	}
	return []doc.Doc{"/*", doc.ReplaceEndOfLine(c.Value, nil), "*/"}
}
