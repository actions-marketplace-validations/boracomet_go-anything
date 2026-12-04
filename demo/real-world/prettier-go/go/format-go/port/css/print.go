// This file ports Prettier 3.10.1 src/language-css/printer-postcss.js, print/sequence.js,
// print/css-declaration.js, utilities/index.js, and the front matter printing of
// src/main/front-matter/{embed,print}.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package css

import (
	"errors"
	"regexp"
	"strings"

	"format_go/port/doc"
	"format_go/port/options"
)

type printOpts struct {
	parser        string
	singleQuote   bool
	originalText  string
	trailingComma string
	o             *options.Options
}

type printer struct {
	o    *printOpts
	path astPath
}

func (pr *printer) print() doc.Doc {
	return pr.genericPrint()
}

// call prints child n reached by key (print("key")).
func (pr *printer) call(n *node, key string) doc.Doc {
	if n == nil {
		return ""
	}
	pr.path.push(n, key)
	d := pr.print()
	pr.path.pop()
	return d
}

func (pr *printer) mapChildren(arr []*node, key string, f func(i int) doc.Doc) []doc.Doc {
	out := make([]doc.Doc, len(arr))
	for i, c := range arr {
		pr.path.pushIdx(c, key, arr, i)
		if f != nil {
			out[i] = f(i)
		} else {
			out[i] = pr.print()
		}
		pr.path.pop()
	}
	return out
}

func unsupported(format string, a ...any) {
	// The port of a JavaScript `throw`: Doc recovers it and returns the error.
	err := unsupportedPanic(sprintf(format, a...))
	panic(err)
}

func sprintf(format string, a ...any) string {
	if len(a) == 0 {
		return format
	}
	return options.Unsupported(format, a...).Error()
}

func lastLineHasInlineComment(text string) bool {
	i := strings.LastIndexAny(text, "\n\r")
	return strings.Contains(text[i+1:], "//")
}

func maybeToLowerCase(v string) string {
	if strings.ContainsAny(v, "$@#") || strings.HasPrefix(v, "%") || strings.HasPrefix(v, "--") || strings.HasPrefix(v, ":--") || (strings.Contains(v, "(") && strings.Contains(v, ")")) {
		return v
	}
	return jsLower(v)
}

func isWideKeywords(v string) bool {
	switch jsLower(v) {
	case "initial", "inherit", "unset", "revert":
		return true
	}
	return false
}

func (pr *printer) insideAtRuleNode(names ...string) bool {
	a := pr.path.findAncestor(func(n *node) bool { return n.typ == "css-atrule" })
	if a == nil {
		return false
	}
	l := jsLower(a.name)
	for _, n := range names {
		if l == n {
			return true
		}
	}
	return false
}

func (pr *printer) insideValueFunctionNode(name string) bool {
	f := pr.path.findAncestor(func(n *node) bool { return n.typ == "value-func" })
	return f != nil && jsLower(f.value) == name
}

func (pr *printer) insideIcssRuleNode() bool {
	return pr.path.findAncestor(func(n *node) bool {
		if n.typ != "css-rule" {
			return false
		}
		s := n.raws.selector
		return n.raws.hasSelector && s != "" && (strings.HasPrefix(s, ":import") || strings.HasPrefix(s, ":export"))
	}) != nil
}

func (pr *printer) getPropOfDeclNode() string {
	d := pr.path.findAncestor(func(n *node) bool { return n.typ == "css-decl" })
	if d == nil {
		return ""
	}
	return jsLower(d.prop)
}

func isKeyframeKeyword(pr *printer, v string) bool {
	a := pr.path.findAncestor(func(n *node) bool { return n.typ == "css-atrule" })
	if a == nil || !strings.HasSuffix(jsLower(a.name), "keyframes") {
		return false
	}
	l := jsLower(v)
	return l == "from" || l == "to"
}

var reDetached = regexp.MustCompile(`^@[^\n\r\x{2028}\x{2029}]+:[^\n\r\x{2028}\x{2029}]*$`)

func isDetachedRulesetDeclarationNode(n *node) bool {
	if n.selectorNode != nil {
		return n.selectorNode.hasValue && n.selectorNode.value != "" && reDetached.MatchString(n.selectorNode.value)
	}
	if n.hasSelector {
		if n.selector == "" {
			return false
		}
		return reDetached.MatchString(n.selector)
	}
	return false
}

var reDetachedCall = regexp.MustCompile(`^\(\s*\)$`)

func isDetachedRulesetCallNode(n *node) bool {
	return n.raws.hasParams && n.raws.params != "" && reDetachedCall.MatchString(n.raws.params)
}

func isSCSSControlDirectiveNode(n *node, o *printOpts) bool {
	if o.parser != "scss" || n.typ != "css-atrule" {
		return false
	}
	switch n.name {
	case "if", "else", "for", "each", "while":
		return true
	}
	return false
}

func hasParensAroundNode(n *node) bool {
	v := n.valueNode
	if v == nil || v.group == nil || v.group.group == nil {
		return false
	}
	g := v.group.group
	return g.typ == "value-paren_group" && g.open != nil && g.close != nil
}

func isMediaAndSupportsKeywords(n *node) bool {
	if !n.hasValue || n.value == "" {
		return false
	}
	switch jsLower(n.value) {
	case "not", "and", "or":
		return true
	}
	return false
}

// paramsTruthy is `node.params` truthiness.
func paramsTruthy(n *node) bool { return n.paramsNode != nil || (n.hasParams && n.params != "") }

func (pr *printer) printParams(n *node) doc.Doc {
	if n.paramsNode != nil {
		return pr.call(n.paramsNode, "params")
	}
	return n.params
}

func (pr *printer) genericPrint() doc.Doc {
	n := pr.path.node()
	o := pr.o
	switch n.typ {
	case "css-root":
		nodes := pr.printSequence(n)
		after := jsTrim(n.raws.after)
		if strings.HasPrefix(after, ";") {
			after = jsTrim(after[1:])
		}
		var fm doc.Doc = ""
		if n.frontMatter != nil {
			var nl doc.Doc = ""
			if len(n.nodes) > 0 {
				nl = doc.Hardline
			}
			fm = []doc.Doc{pr.printFrontMatter(n.frontMatter), doc.Hardline, nl}
		}
		var a doc.Doc = ""
		if after != "" {
			a = " " + after
		}
		var end doc.Doc = ""
		if len(n.nodes) > 0 {
			end = doc.Hardline
		}
		return []doc.Doc{fm, nodes, a, end}
	case "css-comment":
		text := o.originalText[locStart(n):locEnd(n)]
		if n.inline || n.raws.inline {
			return strings.TrimRight(text, " \t\n\r\f\v")
		}
		return text
	case "css-rule":
		if n.selectorNode == nil && n.hasSelector {
			unsupported("rule with an unparsed selector")
		}
		parts := []doc.Doc{pr.call(n.selectorNode, "selector")}
		if n.important {
			parts = append(parts, " !important")
		} else {
			parts = append(parts, "")
		}
		if n.hasNodes {
			var sep doc.Doc = ""
			if n.selectorNode != nil && n.selectorNode.typ == "selector-unknown" && lastLineHasInlineComment(n.selectorNode.value) {
				sep = doc.LineD
			} else if n.selectorNode != nil {
				sep = " "
			}
			var body doc.Doc = ""
			if len(n.nodes) > 0 {
				body = doc.IndentB([]doc.Doc{doc.Hardline, pr.printSequence(n)})
			}
			var semi doc.Doc = ""
			if isDetachedRulesetDeclarationNode(n) {
				semi = ";"
			}
			parts = append(parts, []doc.Doc{sep, "{", body, doc.Hardline, "}", semi})
		} else {
			parts = append(parts, ";")
		}
		return parts
	case "css-decl":
		return pr.printCSSDeclaration(n)
	case "css-atrule":
		return pr.printAtRule(n)
	case "media-query-list":
		var parts []doc.Doc
		for i, c := range n.nodes {
			if c.typ == "media-query" && c.value == "" {
				continue
			}
			pr.path.pushIdx(c, "nodes", n.nodes, i)
			parts = append(parts, pr.print())
			pr.path.pop()
		}
		return doc.GroupB(doc.IndentB(doc.Join(doc.LineD, parts)))
	case "media-query":
		var sep doc.Doc = ","
		if pr.path.isLast() {
			sep = ""
		}
		return []doc.Doc{doc.Join(" ", pr.mapChildren(n.nodes, "nodes", nil)), sep}
	case "media-type":
		return adjustNumbers(adjustStrings(n.value, o))
	case "media-feature-expression":
		if !n.hasNodes {
			return n.value
		}
		return []doc.Doc{"(", pr.mapChildren(n.nodes, "nodes", nil), ")"}
	case "media-feature":
		return maybeToLowerCase(adjustStrings(collapseSpaces(n.value), o))
	case "media-colon":
		return []doc.Doc{n.value, " "}
	case "media-value":
		return adjustNumbers(adjustStrings(n.value, o))
	case "media-keyword":
		return adjustStrings(n.value, o)
	case "media-url":
		v := reMediaURLStart.ReplaceAllString(n.value, "url(")
		v = reMediaURLEnd.ReplaceAllString(v, ")")
		return adjustStrings(v, o)
	case "media-unknown":
		return n.value
	case "selector-root":
		var prefix doc.Doc = ""
		if pr.insideAtRuleNode("custom-selector") {
			a := pr.path.findAncestor(func(x *node) bool { return x.typ == "css-atrule" })
			prefix = []doc.Doc{a.customSelector, doc.LineD}
		}
		var sep doc.Doc = doc.Hardline
		if pr.insideAtRuleNode("extend", "custom-selector", "nest") {
			sep = doc.LineD
		}
		return doc.GroupB([]doc.Doc{prefix, doc.Join([]doc.Doc{",", sep}, pr.mapChildren(n.nodes, "nodes", nil))})
	case "selector-selector":
		parts := pr.mapChildren(n.nodes, "nodes", nil)
		if len(n.nodes) > 2 {
			return doc.GroupB(doc.IndentB(parts))
		}
		return doc.GroupB(parts)
	case "selector-comment":
		return n.value
	case "selector-string":
		return adjustStrings(n.value, o)
	case "selector-tag":
		var v string
		if prev := pr.path.previous(); prev != nil && prev.typ == "selector-nesting" {
			v = n.value
		} else if isKeyframeKeyword(pr, n.value) {
			v = adjustNumbers(jsLower(n.value))
		} else {
			v = adjustNumbers(n.value)
		}
		return []doc.Doc{nsDoc(n), v}
	case "selector-id":
		return []doc.Doc{"#", n.value}
	case "selector-class":
		return []doc.Doc{".", adjustNumbers(adjustStrings(n.value, o))}
	case "selector-attribute":
		var val doc.Doc = ""
		if n.hasValue && n.value != "" {
			val = doc.ReplaceEndOfLine(quoteAttributeValue(adjustStrings(jsTrim(n.value), o), o), doc.LiterallineWithoutBreakParent)
		}
		var ins doc.Doc = ""
		if n.insensitive {
			ins = " i"
		}
		return []doc.Doc{"[", nsDoc(n), jsTrim(n.attribute), n.operator, val, ins, "]"}
	case "selector-combinator":
		if n.value == "+" || n.value == ">" || n.value == "~" || n.value == ">>>" {
			parent := pr.path.parent()
			isFirst := parent.typ == "selector-selector" && len(parent.nodes) > 0 && parent.nodes[0] == n
			var leading doc.Doc = doc.LineD
			if isFirst {
				leading = ""
			}
			isNthLeadingSign := false
			if isFirst && n.value == "+" {
				gp := pr.path.grandparent()
				if gp != nil && gp.typ == "selector-pseudo" {
					switch jsLower(gp.value) {
					case ":nth-child", ":nth-last-child", ":nth-of-type", ":nth-last-of-type":
						isNthLeadingSign = true
					}
				}
			}
			var trail doc.Doc = " "
			if pr.path.isLast() || isNthLeadingSign {
				trail = ""
			}
			return []doc.Doc{leading, n.value, trail}
		}
		var leading doc.Doc = ""
		if strings.HasPrefix(strings.TrimLeft(n.value, " \t\n\r\f\v"), "(") {
			leading = doc.LineD
		}
		var value doc.Doc = adjustNumbers(adjustStrings(jsTrim(n.value), o))
		if value == "" {
			value = doc.LineD
		}
		return []doc.Doc{leading, value}
	case "selector-universal":
		return []doc.Doc{nsDoc(n), n.value}
	case "selector-pseudo":
		var args doc.Doc = ""
		if len(n.nodes) > 0 {
			args = doc.GroupB([]doc.Doc{"(", doc.IndentB([]doc.Doc{doc.Softline, doc.Join([]doc.Doc{",", doc.LineD}, pr.mapChildren(n.nodes, "nodes", nil))}), doc.Softline, ")"})
		}
		return []doc.Doc{maybeToLowerCase(n.value), args}
	case "selector-nesting":
		return n.value
	case "selector-unknown":
		rule := pr.path.findAncestor(func(x *node) bool { return x.typ == "css-rule" })
		if rule != nil && rule.isScssNestedProperty {
			return adjustNumbers(adjustStrings(maybeToLowerCase(n.value), o))
		}
		parent := pr.path.parent()
		if parent != nil && parent.raws.hasSelector && parent.raws.selector != "" {
			start := locStart(parent)
			end := start + len(parent.raws.selector)
			if end > len(o.originalText) {
				end = len(o.originalText)
			}
			return jsTrim(o.originalText[start:end])
		}
		gp := pr.path.grandparent()
		if parent != nil && parent.typ == "value-paren_group" && gp != nil && gp.typ == "value-func" && gp.value == "selector" {
			start := locEnd(parent.open) + 1
			end := locStart(parent.close)
			if start > end {
				unsupported("selector() offsets")
			}
			sel := jsTrim(o.originalText[start:end])
			if lastLineHasInlineComment(sel) {
				return []doc.Doc{doc.BreakParent, sel}
			}
			return sel
		}
		return n.value
	case "value-value", "value-root":
		return pr.call(n.group, "group")
	case "value-comment":
		text := o.originalText[locStart(n):locEnd(n)]
		if n.inline {
			return doc.LineSuffixB(strings.TrimRight(text, " \t\n\r\f\v"))
		}
		return text
	case "value-comma_group":
		return pr.printCommaSeparatedValueGroup()
	case "value-paren_group":
		return pr.printParenthesizedValueGroup()
	case "value-func":
		var sp doc.Doc = ""
		if pr.insideAtRuleNode("supports") && isMediaAndSupportsKeywords(n) {
			sp = " "
		}
		return []doc.Doc{n.value, sp, pr.call(n.group, "group")}
	case "value-paren":
		return n.value
	case "value-number":
		return []doc.Doc{printCSSNumber(n.value), printUnit(n.unit)}
	case "value-operator":
		return n.value
	case "value-word":
		if (n.isColor && n.isHex) || isWideKeywords(n.value) {
			return jsLower(n.value)
		}
		return n.value
	case "value-colon":
		prev := pr.path.previous()
		var l doc.Doc = doc.LineD
		if (prev != nil && prev.hasValue && strings.HasSuffix(prev.value, "\\")) || pr.insideValueFunctionNode("url") {
			l = ""
		}
		return doc.GroupB([]doc.Doc{n.value, l})
	case "value-string":
		return printString(n.raws.quote+n.value+n.raws.quote, o)
	case "value-atword":
		return []doc.Doc{"@", n.value}
	case "value-unicode-range", "value-unknown":
		return n.value
	}
	unsupported("unexpected node %q", n.typ)
	return nil
}

var (
	reMediaURLStart = regexp.MustCompile(`(?i)^url\(\s+`)
	reMediaURLEnd   = regexp.MustCompile(`\s+\)$`)
	reSpaces        = regexp.MustCompile(` +`)
)

func collapseSpaces(s string) string { return reSpaces.ReplaceAllString(s, " ") }

func nsDoc(n *node) doc.Doc {
	if !n.hasNS {
		return ""
	}
	if n.nsTrue {
		return []doc.Doc{"", "|"}
	}
	return []doc.Doc{jsTrim(n.namespace), "|"}
}

func (pr *printer) printFrontMatter(fm *frontMatter) doc.Doc {
	if pr.o.o.EmbeddedLanguageFormatting == "auto" && (fm.language == "yaml" || fm.language == "toml") {
		value := jsTrim(fm.value)
		if fm.language == "yaml" {
			var d doc.Doc = ""
			if value != "" {
				if pr.o.o.Embed == nil {
					unsupported("front matter without Embed")
				}
				ed, err := pr.o.o.Embed("yaml", value, pr.o.o)
				if err != nil {
					if errors.Is(err, options.ErrUnsupported) {
						unsupported("front matter: %v", err)
					}
					unsupported("front matter: %v", err)
				}
				d = ed
			}
			var hl doc.Doc = ""
			if value != "" {
				hl = doc.Hardline
			}
			return doc.MarkAsRoot([]doc.Doc{fm.startDelimiter, fm.explicitLanguage, doc.Hardline, d, hl, fm.endDelimiter})
		}
		if value == "" {
			return doc.MarkAsRoot([]doc.Doc{fm.startDelimiter, fm.explicitLanguage, doc.Hardline, "", "", fm.endDelimiter})
		}
	}
	return fm.raw
}

func (pr *printer) printSequence(n *node) doc.Doc {
	var parts []doc.Doc
	text := pr.o.originalText
	for i, c := range n.nodes {
		pr.path.pushIdx(c, "nodes", n.nodes, i)
		var prev *node
		if i > 0 {
			prev = n.nodes[i-1]
		}
		if prev != nil && prev.typ == "css-comment" && jsTrim(prev.text) == "prettier-ignore" {
			parts = append(parts, text[locStart(c):locEnd(c)])
		} else {
			parts = append(parts, pr.print())
		}
		pr.path.pop()
		if i == len(n.nodes)-1 {
			break
		}
		next := n.nodes[i+1]
		if (next.typ == "css-comment" && !hasNewline(text, locStart(next), true)) || (next.typ == "css-atrule" && next.name == "else" && c.typ != "css-comment") {
			parts = append(parts, " ")
		} else {
			parts = append(parts, doc.Hardline)
			if isNextLineEmpty(text, locEnd(c)) {
				parts = append(parts, doc.Hardline)
			}
		}
	}
	return parts
}

var (
	reBeforeClean   = regexp.MustCompile(`[\s;]`)
	reImportantRaw  = regexp.MustCompile(`(?i)\s*!\s*important`)
	reDefaultRaw    = regexp.MustCompile(`(?i)\s*!default`)
	reGlobalRaw     = regexp.MustCompile(`(?i)\s*!global`)
	reAllSpaceValue = regexp.MustCompile(`^ *$`)
)

func replaceFirst(re *regexp.Regexp, s, rep string) string {
	loc := re.FindStringIndex(s)
	if loc == nil {
		return s
	}
	return s[:loc[0]] + rep + s[loc[1]:]
}

func hasComposesNode(n *node) bool {
	v := n.valueNode
	return v != nil && v.typ == "value-root" && v.group != nil && v.group.typ == "value-value" && jsLower(n.prop) == "composes"
}

func (pr *printer) printCSSDeclaration(n *node) doc.Doc {
	o := pr.o
	parent := pr.path.parent()
	rawBetween := n.raws.between
	trimmedBetween := jsTrim(rawBetween)
	isColon := trimmedBetween == ":"
	hasSpaceAfterColon := strings.HasSuffix(rawBetween, " ") && isColon
	isValueString := n.valueNode == nil && n.hasValue
	isValueAllSpace := isValueString && reAllSpaceValue.MatchString(n.value)
	var value doc.Doc
	if isValueString {
		value = n.value
	} else {
		value = pr.call(n.valueNode, "value")
	}
	if hasComposesNode(n) {
		value = doc.RemoveLines(value)
	}
	if !isColon && lastLineHasInlineComment(trimmedBetween) {
		if n.valueNode == nil || n.valueNode.group == nil {
			unsupported("path.call on a non-node value")
		}
		x := n.valueNode.group.group
		broke := false
		if x != nil {
			pr.path.push(n.valueNode, "value")
			pr.path.push(n.valueNode.group, "group")
			pr.path.push(x, "group")
			broke = pr.shouldBreakList()
			pr.path.pop()
			pr.path.pop()
			pr.path.pop()
		}
		if !broke {
			value = doc.IndentB([]doc.Doc{doc.Hardline, doc.Dedent(value)})
		}
	}
	prop := maybeToLowerCase(n.prop)
	if (parent.typ == "css-atrule" && parent.variable) || pr.insideIcssRuleNode() {
		prop = n.prop
	}
	parts := []doc.Doc{reBeforeClean.ReplaceAllString(n.raws.before, ""), prop}
	if strings.HasPrefix(trimmedBetween, "//") {
		parts = append(parts, " ")
	}
	parts = append(parts, trimmedBetween)
	noSpace := n.extend || isValueAllSpace
	if !noSpace && !hasSpaceAfterColon && n.isNested {
		v := n.valueNode
		if v == nil || v.group == nil || v.group.group == nil {
			unsupported("nested declaration value")
		}
		g := v.group.group
		if isAtWordPlaceholderNode(g) || (len(g.groups) > 0 && isAtWordPlaceholderNode(g.groups[0])) {
			noSpace = true
		}
	}
	if !noSpace {
		parts = append(parts, " ")
	}
	if o.parser == "less" && n.extend && n.selectorNode != nil {
		if !n.selectorNode.hasNodes {
			unsupported("extend selector without nodes")
		}
		if len(n.selectorNode.nodes) > 1 {
			parts = append(parts, doc.GroupB([]doc.Doc{"extend(", doc.IndentB([]doc.Doc{doc.Softline, pr.call(n.selectorNode, "selector")}), doc.Softline, ")"}))
		} else {
			parts = append(parts, []doc.Doc{"extend(", pr.call(n.selectorNode, "selector"), ")"})
		}
	}
	parts = append(parts, value)
	if n.raws.important != "" {
		directive := " !important"
		if isValueAllSpace {
			directive = "!important"
		}
		parts = append(parts, replaceFirst(reImportantRaw, n.raws.important, directive))
	} else if n.important {
		parts = append(parts, " !important")
	}
	if n.raws.scssDefault != "" {
		parts = append(parts, replaceFirst(reDefaultRaw, n.raws.scssDefault, " !default"))
	} else if n.scssDefault {
		parts = append(parts, " !default")
	}
	if n.raws.scssGlobal != "" {
		parts = append(parts, replaceFirst(reGlobalRaw, n.raws.scssGlobal, " !global"))
	} else if n.scssGlobal {
		parts = append(parts, " !global")
	}
	if n.hasNodes {
		var body doc.Doc = ""
		if len(n.nodes) > 0 {
			body = doc.IndentB([]doc.Doc{doc.Softline, pr.printSequence(n)})
		}
		parts = append(parts, []doc.Doc{" {", body, doc.Softline, "}"})
	} else {
		if strings.HasPrefix(n.prop, "@prettier-placeholder") {
			unsupported("template placeholder")
		}
		parts = append(parts, ";")
	}
	return parts
}

func isAtWordPlaceholderNode(n *node) bool {
	return n != nil && n.typ == "value-atword" && strings.HasPrefix(n.value, "prettier-placeholder-")
}

func (pr *printer) printAtRule(n *node) doc.Doc {
	o := pr.o
	if strings.HasPrefix(n.name, "prettier-placeholder") {
		unsupported("template placeholder")
	}
	if o.parser == "less" {
		if n.mixin {
			var imp doc.Doc = ""
			if n.important {
				imp = " !important"
			}
			return []doc.Doc{pr.call(n.selectorNode, "selector"), imp, ";"}
		}
		if n.function {
			return []doc.Doc{n.name, pr.printParams(n), ";"}
		}
		if n.variable {
			var v doc.Doc = ""
			if n.valueNode != nil {
				v = []doc.Doc{pr.call(n.valueNode, "value"), doc.LineSuffixBoundary}
			} else if n.hasValue && n.value != "" {
				unsupported("less variable with a string value")
			}
			var between doc.Doc = ""
			if b := jsTrim(n.raws.between); b != "" {
				between = b + " "
			}
			var body doc.Doc = ""
			if n.hasNodes {
				var inner doc.Doc = ""
				if len(n.nodes) > 0 {
					inner = doc.IndentB([]doc.Doc{doc.Softline, pr.printSequence(n)})
				}
				body = []doc.Doc{"{", inner, doc.Softline, "}"}
			}
			return []doc.Doc{"@", n.name, ": ", v, between, body, ";"}
		}
	}
	isImportUnknownSemi := n.name == "import" && n.paramsNode != nil && n.paramsNode.typ == "value-unknown" && strings.HasSuffix(n.paramsNode.value, ";")
	detachedCall := isDetachedRulesetCallNode(n)
	name := maybeToLowerCase(n.name)
	if detachedCall || strings.HasSuffix(n.name, ":") {
		name = n.name
	}
	parts := []doc.Doc{"@", name}
	if paramsTruthy(n) {
		var sp doc.Doc = " "
		if detachedCall {
			sp = ""
		}
		parts = append(parts, []doc.Doc{sp, pr.printParams(n)})
	} else {
		parts = append(parts, "")
	}
	if n.selectorNode != nil {
		parts = append(parts, doc.IndentB([]doc.Doc{" ", pr.call(n.selectorNode, "selector")}))
	} else {
		parts = append(parts, "")
	}
	control := isSCSSControlDirectiveNode(n, o)
	if n.valueNode != nil {
		var tail doc.Doc = ""
		if control {
			if hasParensAroundNode(n) {
				tail = " "
			} else {
				tail = doc.LineD
			}
		}
		parts = append(parts, doc.GroupB([]doc.Doc{" ", pr.call(n.valueNode, "value"), tail}))
	} else if n.hasValue && n.value != "" {
		unsupported("at-rule with a string value")
	} else if n.name == "else" {
		parts = append(parts, " ")
	} else {
		parts = append(parts, "")
	}
	if n.hasNodes {
		var sep doc.Doc = " "
		if control {
			sep = ""
		} else if (n.selectorNode != nil && !n.selectorNode.hasNodes && n.selectorNode.hasValue && lastLineHasInlineComment(n.selectorNode.value)) ||
			(n.selectorNode == nil && n.paramsNode == nil && n.hasParams && lastLineHasInlineComment(n.params)) {
			sep = doc.LineD
		}
		var body doc.Doc = ""
		if len(n.nodes) > 0 {
			body = doc.IndentB([]doc.Doc{doc.Softline, pr.printSequence(n)})
		}
		parts = append(parts, []doc.Doc{sep, "{", body, doc.Softline, "}"})
	} else if isImportUnknownSemi {
		parts = append(parts, "")
	} else {
		parts = append(parts, ";")
	}
	return parts
}
