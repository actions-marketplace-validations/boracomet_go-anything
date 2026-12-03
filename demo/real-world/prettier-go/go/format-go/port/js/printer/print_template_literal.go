// Port of Prettier 3.10.1 src/language-js/print/template-literal.js, and the detection part
// of src/language-js/embed/index.js, css.js, graphql.js, html.js, markdown.js and
// utilities.js (embedded css/graphql/html/markdown templates are refused, not formatted).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"math"
	"regexp"
	"strings"

	"format_go/port/doc"
	"format_go/port/js/ast"
)

// isInJestEach is options.__inJestEach.
func (p *printer) isInJestEach() bool { return p.inJestEach }

// printTemplateLiteral prints TemplateLiteral and TSTemplateLiteralType.
func (p *printer) printTemplateLiteral() D {
	if p.o.EmbeddedLanguageFormatting == "auto" && p.isEmbeddedTemplateLiteral() {
		p.unsupported("embedded language in template literal")
	}

	if p.isJestEachTemplateLiteral() {
		if printed := p.printJestEachTemplateLiteral(); printed != nil {
			return printed
		}
	}

	expressionDocs := p.printTemplateExpressions()
	parts := []D{doc.LineSuffixBoundary, "`"}
	p.path.Each(func(index int) {
		var e D = ""
		if !p.path.IsLast() {
			e = expressionDocs[index]
		}
		parts = append(parts, []D{p.print(), e})
	}, "quasis")
	return append(parts, "`")
}

func (p *printer) printTaggedTemplateExpression() D {
	quasiDoc := p.print("quasi")
	n := p.path.Node()

	var space D = ""
	if lead := getComments(n.N("quasi"), cfLeading); len(lead) > 0 {
		quasiLeadingComment := lead[0]
		end := n.N("typeArguments")
		if end == nil {
			end = n.N("tag")
		}
		if hasNewlineInRange(p.text, locEnd(end), locStart(quasiLeadingComment)) {
			space = doc.Softline
		} else {
			space = " "
		}
	}

	// quasiDoc.label only comes from embedded templates, which are refused.
	return []D{
		p.print("tag"),
		p.print("typeArguments"),
		space,
		doc.LineSuffixBoundary,
		quasiDoc,
	}
}

var jestEachHeaderSplitRe = regexp.MustCompile(`\s*\|\s*`)

// printDocToStringInfinite is printDocToString(doc, {...options, printWidth: Infinity,
// endOfLine: "lf"}).formatted.
func (p *printer) printDocToStringInfinite(d D) string {
	o := p.o.DocOptions()
	o.PrintWidth = math.MaxInt32
	o.EndOfLine = "\n"
	return doc.PrintDocToString(d, o)
}

type jestEachRow struct {
	hasLineBreak bool
	cells        []string
}

func (p *printer) printJestEachTemplateLiteral() D {
	// a    | b    | expected
	// ${1} | ${1} | ${2}
	// ${1} | ${2} | ${3}
	// ${2} | ${1} | ${3}
	n := p.path.Node()
	quasis := n.L("quasis")
	headerNames := jestEachHeaderSplitRe.Split(trimJS(quasis[0].N("value").S("raw")), -1)
	some := false
	for _, h := range headerNames {
		if len(h) > 0 {
			some = true
		}
	}
	if !(len(headerNames) > 1 || some) {
		return nil
	}

	p.inJestEach = true
	expressions := p.printTemplateExpressions()
	p.inJestEach = false
	stringifiedExpressions := make([]string, len(expressions))
	for i, d := range expressions {
		stringifiedExpressions[i] = p.printDocToStringInfinite(d)
	}

	tableBody := []*jestEachRow{{}}
	for i := 1; i < len(quasis); i++ {
		row := tableBody[len(tableBody)-1]
		correspondingExpression := stringifiedExpressions[i-1]

		row.cells = append(row.cells, correspondingExpression)
		if strings.Contains(correspondingExpression, "\n") {
			row.hasLineBreak = true
		}

		if strings.Contains(quasis[i].N("value").S("raw"), "\n") {
			tableBody = append(tableBody, &jestEachRow{})
		}
	}

	maxColumnCount := len(headerNames)
	for _, row := range tableBody {
		maxColumnCount = max(maxColumnCount, len(row.cells))
	}

	maxColumnWidths := make([]int, maxColumnCount)
	table := []*jestEachRow{{cells: headerNames}}
	for _, row := range tableBody {
		if len(row.cells) > 0 {
			table = append(table, row)
		}
	}
	for _, row := range table {
		if row.hasLineBreak {
			continue
		}
		for index, cell := range row.cells {
			maxColumnWidths[index] = max(maxColumnWidths[index], doc.StringWidth(cell))
		}
	}

	rows := make([]D, len(table))
	for r, row := range table {
		cells := make([]D, len(row.cells))
		for index, cell := range row.cells {
			if row.hasLineBreak {
				cells[index] = cell
			} else {
				cells[index] = cell + strings.Repeat(" ", maxColumnWidths[index]-doc.StringWidth(cell))
			}
		}
		rows[r] = doc.Join(" | ", cells)
	}

	return []D{
		doc.LineSuffixBoundary,
		"`",
		doc.IndentB([]D{doc.Hardline, doc.Join(doc.Hardline, rows)}),
		doc.Hardline,
		"`",
	}
}

type templateExpressionIndent struct {
	indentSize        int
	previousQuasiText string
}

func (p *printer) getTemplateLiteralExpressionIndent() templateExpressionIndent {
	templateLiteral, index := p.path.Parent(), p.path.Index()
	tabWidth := p.o.TabWidth
	previousQuasiIndentSize := 0
	var sizes []templateExpressionIndent
	for _, quasi := range templateLiteral.L("quasis") {
		text := quasi.N("value").S("raw")
		indentSize := previousQuasiIndentSize
		if strings.Contains(text, "\n") {
			indentSize = getIndentSize(text, tabWidth)
		}
		previousQuasiIndentSize = indentSize
		sizes = append(sizes, templateExpressionIndent{indentSize, text})
	}
	return sizes[index]
}

// printTemplateExpression prints the expression at the path (in TemplateLiteral.expressions
// or TSTemplateLiteralType.types).
func (p *printer) printTemplateExpression(shouldPreserveIndentation bool) D {
	n, index := p.path.Node(), p.path.Index()
	expressionDoc := p.print()

	templateLiteral := p.path.Parent()
	quasis := templateLiteral.L("quasis")
	start := locEnd(quasis[index])
	end := locStart(quasis[index+1])

	interpolationHasNewline := hasNewlineInRange(p.text, start, end)

	if !interpolationHasNewline {
		// Never add a newline to an interpolation which didn't already have one...
		renderedExpression := p.printDocToStringInfinite(expressionDoc)

		// ... unless one will be introduced anyway, e.g. by a nested function.
		// This case is rare, so we can pay the cost of re-rendering.
		if strings.Contains(renderedExpression, "\n") {
			interpolationHasNewline = true
		} else {
			expressionDoc = renderedExpression
		}
	}

	// Breaks at the template element boundaries (${ and }) are preferred to breaking
	// in the middle of a MemberExpression
	if interpolationHasNewline &&
		(hasComment(n, 0) ||
			n.Type == "Identifier" ||
			isMemberExpression(stripChainElementWrappers(n)) ||
			n.Type == "ConditionalExpression" ||
			n.Type == "SequenceExpression" ||
			isBinaryCastExpression(n) ||
			isBinaryish(n)) {
		expressionDoc = []D{doc.IndentB([]D{doc.Softline, expressionDoc}), doc.Softline}
	}

	// There is no way to know how the quasis will be printed
	if !shouldPreserveIndentation {
		return doc.GroupB([]D{"${", expressionDoc, doc.LineSuffixBoundary, "}"})
	}

	// For a template literal of the following form:
	//   `someQuery {
	//     ${call({
	//       a,
	//       b,
	//     })}
	//   }`
	// the expression is on its own line (there is a \n in the previous
	// quasi literal), therefore we want to indent the JavaScript
	// expression inside at the beginning of ${ instead of the beginning
	// of the `.
	ind := p.getTemplateLiteralExpressionIndent()
	indentSize := ind.indentSize
	// In `jest.each`, we know expression will at least indent 2 level
	if p.isInJestEach() {
		indentSize = max(indentSize, p.o.TabWidth)
	}
	if indentSize == 0 && strings.HasSuffix(ind.previousQuasiText, "\n") {
		expressionDoc = doc.DedentToRoot(expressionDoc)
	} else {
		expressionDoc = addAlignmentToDoc(expressionDoc, indentSize, p.o.TabWidth)
	}

	return doc.GroupB([]D{"${", expressionDoc, doc.LineSuffixBoundary, "}"})
}

func (p *printer) printTemplateExpressions() []D {
	name := "expressions"
	if isTemplateLiteralType(p.path.Node()) {
		name = "types"
	}
	return p.path.Map(func(int) any { return p.printTemplateExpression(true) }, name)
}

func (p *printer) printEmbeddedTemplateExpressions() []D {
	return p.path.Map(func(int) any { return p.printTemplateExpression(false) }, "expressions")
}

var escapeTemplateRe = regexp.MustCompile("(\\\\*)`")

func escapeTemplateCharacters(d D, raw bool) D {
	return doc.MapDoc(d, func(cur D) D {
		if s, ok := cur.(string); ok {
			if raw {
				return escapeTemplateRe.ReplaceAllString(s, "$1$1\\`")
			}
			return uncookTemplateElementValue(s)
		}
		return cur
	})
}

var uncookTemplateRe = regexp.MustCompile("([\\\\`]|\\$\\{)")

func uncookTemplateElementValue(cookedValue string) string {
	return uncookTemplateRe.ReplaceAllString(cookedValue, `\$1`)
}

// jestEachTriggerRegex: describe.each`table`(name, fn), describe.only.each, describe.skip.each,
// test.each, test.only.each, test.skip.each (https://github.com/facebook/jest/pull/6102).
var jestEachTriggerRegex = regexp.MustCompile(`^[fx]?(?:describe|it|test)$`)

func (p *printer) isJestEachTemplateLiteral() bool {
	n, parent := p.path.Node(), p.path.Parent()
	if n.Type != "TemplateLiteral" || parent == nil || parent.Type != "TaggedTemplateExpression" ||
		parent.N("quasi") != n {
		return false
	}
	tag := parent.N("tag")
	if tag.Type != "MemberExpression" || tag.N("property").Type != "Identifier" || tag.N("property").S("name") != "each" {
		return false
	}
	obj := tag.N("object")
	if obj.Type == "Identifier" && jestEachTriggerRegex.MatchString(obj.S("name")) {
		return true
	}
	return obj.Type == "MemberExpression" &&
		obj.N("property").Type == "Identifier" &&
		(obj.N("property").S("name") == "only" || obj.N("property").S("name") == "skip") &&
		obj.N("object").Type == "Identifier" &&
		jestEachTriggerRegex.MatchString(obj.N("object").S("name"))
}

// --- embed/*.js detection -------------------------------------------------------------------

// isEmbeddedTemplateLiteral reports whether embed/index.js would format the template literal
// at the path as an embedded language (or as an empty template for a whitespace-only one).
func (p *printer) isEmbeddedTemplateLiteral() bool {
	n := p.path.Node()
	if n.Type != "TemplateLiteral" {
		return false
	}
	for _, q := range n.L("quasis") {
		v := q.N("value")
		if c, ok := v.Get("cooked"); ok && c == nil {
			return false
		}
	}
	return p.isEmbedCss() || p.isEmbedGraphQL() || p.isEmbedHtml() ||
		p.isAngularComponentTemplate() || p.isEmbedMarkdown()
}

var angularComponentObjectExpressionPredicates = []MatchPredicate{
	func(n *ast.Node, name string, _ int) bool {
		return name == "properties" && n.Type == "ObjectExpression"
	},
	func(n *ast.Node, name string, _ int) bool {
		return name == "arguments" && n.Type == "CallExpression" &&
			n.N("callee").Type == "Identifier" && n.N("callee").S("name") == "Component"
	},
	func(n *ast.Node, name string, _ int) bool { return name == "expression" && n.Type == "Decorator" },
}

func isObjectPropertyNamed(propName string) MatchPredicate {
	return func(n *ast.Node, key string, _ int) bool {
		return isObjectProperty(n) && !n.B("computed") && n.N("key").Type == "Identifier" &&
			n.N("key").S("name") == propName && key == "value"
	}
}

func isTemplateLiteralPred(n *ast.Node, _ string, _ int) bool { return n.Type == "TemplateLiteral" }

func (p *printer) isAngularComponentStyles() bool {
	a := append([]MatchPredicate{
		isTemplateLiteralPred,
		func(n *ast.Node, name string, _ int) bool { return isArrayExpression(n) && name == "elements" },
		isObjectPropertyNamed("styles"),
	}, angularComponentObjectExpressionPredicates...)
	b := append([]MatchPredicate{isTemplateLiteralPred, isObjectPropertyNamed("styles")},
		angularComponentObjectExpressionPredicates...)
	return p.path.Match(a...) || p.path.Match(b...)
}

func (p *printer) isAngularComponentTemplate() bool {
	a := append([]MatchPredicate{isTemplateLiteralPred, isObjectPropertyNamed("template")},
		angularComponentObjectExpressionPredicates...)
	return p.path.Match(a...)
}

func hasLeadingBlockCommentWithName(n *ast.Node, languageName string) bool {
	return hasComment(n, cfBlock|cfLeading, func(c *ast.Node) bool { return c.Value == " "+languageName+" " })
}

func (p *printer) hasLanguageComment(languageName string) bool {
	n, parent := p.path.Node(), p.path.Parent()
	return hasLeadingBlockCommentWithName(n, languageName) ||
		(isEmbedAsConstExpression(parent) && hasLeadingBlockCommentWithName(parent, languageName)) ||
		(parent != nil && parent.Type == "ExpressionStatement" && hasLeadingBlockCommentWithName(parent, languageName))
}

func isEmbedAsConstExpression(n *ast.Node) bool {
	return n != nil && (n.Type == "AsConstExpression" || isTsAsConstExpression(n))
}

func (p *printer) isStyledJsx() bool {
	return p.path.Match(
		nil,
		func(n *ast.Node, key string, _ int) bool {
			return key == "quasi" && n.Type == "TaggedTemplateExpression" &&
				isNodeMatches(n.N("tag"), []string{"css", "css.global", "css.resolve"})
		},
	) || p.path.Match(
		nil,
		func(n *ast.Node, key string, _ int) bool {
			return key == "expression" && n.Type == "JSXExpressionContainer"
		},
		func(n *ast.Node, key string, _ int) bool {
			if key != "children" || n.Type != "JSXElement" {
				return false
			}
			name := n.N("openingElement").N("name")
			if name.Type != "JSXIdentifier" || name.S("name") != "style" {
				return false
			}
			for _, a := range n.N("openingElement").L("attributes") {
				if a.Type == "JSXAttribute" && a.N("name").Type == "JSXIdentifier" && a.N("name").S("name") == "jsx" {
					return true
				}
			}
			return false
		},
	)
}

func isStyledIdentifier(n *ast.Node) bool {
	return n != nil && n.Type == "Identifier" && n.S("name") == "styled"
}

var startsWithUpperRe = regexp.MustCompile(`^[A-Z]`)

func isStyledExtend(n *ast.Node) bool {
	// /^[A-Z]/.test(node.object.name): undefined tests as "undefined".
	name := n.N("object").S("name")
	return startsWithUpperRe.MatchString(name) && n.N("property").S("name") == "extend"
}

func (p *printer) isStyledComponents() bool {
	parent := p.path.Parent()
	if parent == nil || parent.Type != "TaggedTemplateExpression" {
		return false
	}
	tag := parent.N("tag")
	if tag.Type == "ParenthesizedExpression" {
		tag = tag.N("expression")
	}
	switch tag.Type {
	case "MemberExpression":
		return isStyledIdentifier(tag.N("object")) || isStyledExtend(tag)
	case "CallExpression":
		callee := tag.N("callee")
		if isStyledIdentifier(callee) {
			return true
		}
		if callee.Type != "MemberExpression" {
			return false
		}
		obj := callee.N("object")
		return (obj.Type == "MemberExpression" && (isStyledIdentifier(obj.N("object")) || isStyledExtend(obj))) ||
			(obj.Type == "CallExpression" && isStyledIdentifier(obj.N("callee")))
	case "Identifier":
		return tag.S("name") == "css"
	}
	return false
}

func (p *printer) isCssProp() bool {
	parent, grandparent := p.path.Parent(), p.path.Grandparent()
	return grandparent != nil && grandparent.Type == "JSXAttribute" &&
		parent.Type == "JSXExpressionContainer" &&
		grandparent.N("name").Type == "JSXIdentifier" &&
		grandparent.N("name").S("name") == "css"
}

func (p *printer) isEmbedCss() bool {
	return p.isStyledJsx() || p.isStyledComponents() || p.isCssProp() || p.isAngularComponentStyles()
}

func (p *printer) isEmbedGraphQL() bool {
	parent := p.path.Parent()
	if p.hasLanguageComment("GraphQL") {
		return true
	}
	if parent == nil {
		return false
	}
	if parent.Type == "TaggedTemplateExpression" {
		tag := parent.N("tag")
		if tag.Type == "MemberExpression" && tag.N("object").S("name") == "graphql" && tag.N("property").S("name") == "experimental" {
			return true
		}
		if tag.Type == "Identifier" && (tag.S("name") == "gql" || tag.S("name") == "graphql") {
			return true
		}
	}
	return parent.Type == "CallExpression" && parent.N("callee").Type == "Identifier" && parent.N("callee").S("name") == "graphql"
}

func (p *printer) isEmbedHtml() bool {
	return p.hasLanguageComment("HTML") || p.path.Match(
		isTemplateLiteralPred,
		func(n *ast.Node, name string, _ int) bool {
			return n.Type == "TaggedTemplateExpression" && n.N("tag").Type == "Identifier" &&
				n.N("tag").S("name") == "html" && name == "quasi"
		},
	)
}

func (p *printer) isEmbedMarkdown() bool {
	n, parent := p.path.Node(), p.path.Parent()
	return parent != nil && parent.Type == "TaggedTemplateExpression" &&
		len(n.L("quasis")) == 1 &&
		parent.N("tag").Type == "Identifier" &&
		(parent.N("tag").S("name") == "md" || parent.N("tag").S("name") == "markdown")
}
