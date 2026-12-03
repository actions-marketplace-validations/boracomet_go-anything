// This file ports Prettier 3.10.1 src/language-css/parser-postcss.js, parse/parse-value.js,
// parse/parse-selector.js, parse/utilities.js, utilities/is-scss-nested-property-node.js,
// utilities/has-scss-interpolation.js, has-string-or-function.js, is-scss-variable.js,
// get-function-arguments-text.js, and src/main/front-matter/parse.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package css

import (
	"regexp"
	"strings"

	"format_go/port/options"
)

type parseOpts struct {
	parser       string
	originalText string
}

// parseFrontMatter is src/main/front-matter/parse.js.
func parseFrontMatter(text string) (*frontMatter, string) {
	if len(text) < 3 {
		return nil, text
	}
	startDelimiter := text[:3]
	if startDelimiter != "---" && startDelimiter != "+++" {
		return nil, text
	}
	firstLineBreak := strings.IndexByte(text[3:], '\n')
	if firstLineBreak == -1 {
		return nil, text
	}
	firstLineBreak += 3
	explicitLanguage := jsTrim(text[3:firstLineBreak])
	endIdx := strings.Index(text[firstLineBreak:], "\n"+startDelimiter)
	if endIdx >= 0 {
		endIdx += firstLineBreak
	}
	language := explicitLanguage
	if language == "" {
		if startDelimiter == "+++" {
			language = "toml"
		} else {
			language = "yaml"
		}
	}
	if endIdx == -1 && startDelimiter == "---" && language == "yaml" {
		endIdx = strings.Index(text[firstLineBreak:], "\n...")
		if endIdx >= 0 {
			endIdx += firstLineBreak
		}
	}
	if endIdx == -1 {
		return nil, text
	}
	fmEnd := endIdx + 1 + 3
	raw := text[:fmEnd]
	fm := &frontMatter{
		language:         language,
		explicitLanguage: explicitLanguage,
		value:            text[min(firstLineBreak+1, endIdx):endIdx],
		startDelimiter:   startDelimiter,
		endDelimiter:     raw[len(raw)-3:],
		raw:              raw,
	}
	return fm, replaceNonLineBreaksWithSpace(raw) + text[len(raw):]
}

func replaceNonLineBreaksWithSpace(s string) string {
	b := []byte(s)
	for i := range b {
		if b[i] != '\n' {
			b[i] = ' '
		}
	}
	return string(b)
}

// parseCSSText is parseWithParser for o.parser: the css-root with locs.
func parseCSSText(text string, parser string) (*node, error) {
	fm, toParse := parseFrontMatter(text)
	mode := modeCSS
	switch parser {
	case "scss":
		mode = modeSCSS
	case "less":
		mode = modeLess
		toParse = replaceQuotesInInlineComments(toParse)
	}
	root, err := postcssParse(toParse, mode)
	if err != nil {
		return nil, err
	}
	o := &parseOpts{parser: parser, originalText: text}
	prefixCSS(root)
	if err := runGuarded(func() { parseNestedCSS(root, o) }); err != nil {
		return nil, err
	}
	if err := runGuarded(func() { calculateLoc(root, text) }); err != nil {
		return nil, err
	}
	root.frontMatter = fm
	return root, nil
}

// runGuarded turns an unsupportedPanic into ErrUnsupported (Prettier would throw there).
func runGuarded(f func()) (err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(unsupportedPanic); ok {
				err = options.Unsupported("%s", string(e))
				return
			}
			panic(r)
		}
	}()
	f()
	return nil
}

func prefixCSS(n *node) {
	n.typ = "css-" + n.typ
	for _, c := range n.nodes {
		prefixCSS(c)
	}
}

var (
	reDefaultDirective = regexp.MustCompile(`(\s*)(!default)[^\n\r\x{2028}\x{2029}]*$`)
	reGlobalDirective  = regexp.MustCompile(`(\s*)(!global)[^\n\r\x{2028}\x{2029}]*$`)
	reLessMerge        = regexp.MustCompile(`^\s*\+\s*:`)
	reAtRootWith       = regexp.MustCompile(`^\(\s*(?:without|with)\s*:[\s\S]+\)$`)
	reCustomSelector   = regexp.MustCompile(`:--\S+\s+`)
	reScssVarArgs      = regexp.MustCompile(`(\$\S+?)(\s+)?\.{3}`)
	reDirectiveParen   = regexp.MustCompile(`^([^"'\s(]+)(\s+)\(`)
)

var paramsAsValue = map[string]bool{
	"namespace": true, "supports": true, "if": true, "else": true, "for": true, "each": true,
	"while": true, "debug": true, "mixin": true, "include": true, "function": true,
	"return": true, "define-mixin": true, "add-mixin": true,
}

func rawsOrValue(rv *rawVal, v string) string {
	if rv == nil {
		return v
	}
	if rv.hasScss {
		return rv.scss
	}
	return rv.raw
}

func parseNestedCSS(n *node, o *parseOpts) {
	for _, c := range n.nodes {
		parseNestedCSS(c, o)
	}
	if n.typ == "css-decl" && strings.HasPrefix(n.prop, "--") && n.hasValue && n.valueNode == nil && strings.HasPrefix(n.value, "{") {
		var rules []*node
		hasRules := false
		if strings.HasSuffix(strings.TrimRight(n.value, " \t\n\r\f\v"), "}") {
			start := n.srcStart
			end := n.srcEnd
			if start < 0 || end < 0 || end > len(o.originalText) || start+len(n.prop) > end {
				panic(unsupportedPanic("custom property offsets"))
			}
			textBefore := o.originalText[:start]
			nodeText := strings.Repeat("a", len(n.prop)) + o.originalText[start+len(n.prop):end]
			fake := replaceNonLineBreaksWithSpace(textBefore) + nodeText
			ast, err := parseCSSText(fake, o.parser)
			if err == nil && len(ast.nodes) == 1 && ast.nodes[0].typ == "css-rule" {
				rules = ast.nodes[0].nodes
				hasRules = true
			}
		}
		if hasRules {
			r := &node{typ: "css-rule", nodes: rules, hasNodes: true, srcStart: -1, srcEnd: -1}
			n.valueNode = r
		} else {
			if n.raws.valueObj == nil {
				panic(unsupportedPanic("custom property raws.value is undefined"))
			}
			n.valueNode = &node{typ: "value-unknown", value: n.raws.valueObj.raw, hasValue: true, srcStart: -1, srcEnd: -1}
		}
		n.hasValue = false
		return
	}

	selector := ""
	if n.hasSelector && n.selectorNode == nil {
		selector = rawsOrValue(n.raws.selectorObj, n.selector)
		if n.raws.hasBetween && jsTrim(n.raws.between) != "" {
			selector += n.raws.between
		}
		n.raws.selector, n.raws.hasSelector = selector, true
	}
	value := ""
	if n.hasValue && n.valueNode == nil {
		value = rawsOrValue(n.raws.valueObj, n.value)
		n.raws.value, n.raws.hasValue = jsTrim(value), true
	}
	params := ""
	if n.hasParams && n.paramsNode == nil {
		params = rawsOrValue(n.raws.paramsObj, n.params)
		if n.raws.hasAfterName && jsTrim(n.raws.afterName) != "" {
			params = n.raws.afterName + params
		}
		if n.raws.hasBetween && jsTrim(n.raws.between) != "" {
			params += n.raws.between
		}
		params = jsTrim(params)
		n.raws.params, n.raws.hasParams = params, true
	}

	if jsTrim(selector) != "" {
		if strings.HasPrefix(selector, "@") && strings.HasSuffix(selector, ":") {
			return
		}
		if n.mixin {
			n.selectorNode = parseValue(selector, o)
			return
		}
		if isScssNestedPropertyNode(n, o) {
			n.isScssNestedProperty = true
		}
		n.selectorNode = parseSelector(selector)
		return
	}

	if jsTrim(value) != "" {
		if m := reDefaultDirective.FindStringSubmatchIndex(value); m != nil {
			whole := value[m[0]:]
			value = value[:m[0]]
			n.scssDefault = true
			if jsTrim(whole) != "!default" {
				n.raws.scssDefault = whole
			}
		}
		if m := reGlobalDirective.FindStringSubmatchIndex(value); m != nil {
			whole := value[m[0]:]
			value = value[:m[0]]
			n.scssGlobal = true
			if jsTrim(whole) != "!global" {
				n.raws.scssGlobal = whole
			}
		}
		if strings.HasPrefix(value, "progid:") {
			// The returned value-unknown is dropped by the caller: the node keeps its string value.
			return
		}
		n.valueNode = parseValue(value, o)
		n.hasValue = false
	}

	if o.parser == "less" && n.typ == "css-decl" && reLessMerge.MatchString(n.raws.between) {
		n.prop += "+"
		n.raws.between = strings.Replace(n.raws.between, "+", "", 1)
	}

	if o.parser == "less" && n.typ == "css-decl" && strings.HasPrefix(value, "extend(") {
		if !n.extend {
			n.extend = n.raws.between == ":"
		}
		if n.extend && n.selectorNode == nil && !n.hasSelector {
			n.valueNode = nil
			n.hasValue = false
			inner := value[len("extend("):]
			if len(inner) > 0 {
				inner = inner[:len(inner)-1]
			}
			n.selectorNode = parseSelector(inner)
		}
	}

	if n.typ == "css-atrule" {
		if o.parser == "less" {
			if n.mixin {
				source := n.raws.identifier + n.name + n.raws.afterName + n.raws.params
				n.selectorNode = parseSelector(source)
				n.hasParams = false
				n.paramsNode = nil
				return
			}
			if n.function {
				return
			}
		}
		if o.parser == "css" && n.name == "custom-selector" {
			m := reCustomSelector.FindString(n.params)
			if m == "" {
				panic(unsupportedPanic("custom-selector"))
			}
			cs := jsTrim(m)
			n.customSelector = cs
			n.selectorNode = parseSelector(jsTrim(n.params[len(cs):]))
			n.hasParams = false
			return
		}
		if o.parser == "less" {
			if strings.Contains(n.name, ":") {
				n.variable = true
				parts := strings.Split(n.name, ":")
				n.name = parts[0]
				v := strings.Join(parts[1:], ":")
				if n.hasParams && n.params != "" {
					v += n.params
				}
				n.valueNode = parseValue(v, o)
				n.hasValue = false
			}
			if n.name != "page" && n.name != "nest" && n.name != "keyframes" && n.hasParams && strings.HasPrefix(n.params, ":") {
				n.variable = true
				text := n.params[1:]
				if text != "" {
					n.valueNode = parseValue(text, o)
					n.hasValue = false
				}
				n.raws.afterName += ":"
			}
			if n.variable {
				n.hasParams = false
				n.paramsNode = nil
				if n.valueNode == nil && (!n.hasValue || n.value == "") {
					n.hasValue = false
				}
				return
			}
		}
	}

	if n.typ == "css-atrule" && len(params) > 0 {
		name := n.name
		if name == "warn" || name == "error" {
			n.paramsNode = &node{typ: "media-unknown", value: params, hasValue: true, srcStart: -1, srcEnd: -1}
			return
		}
		if name == "extend" || name == "nest" {
			n.selectorNode = parseSelector(params)
			n.hasParams = false
			return
		}
		if name == "at-root" {
			if reAtRootWith.MatchString(params) {
				n.paramsNode = parseValue(params, o)
			} else {
				n.selectorNode = parseSelector(params)
				n.hasParams = false
			}
			return
		}
		lower := strings.ToLower(name)
		if lower == "import" || lower == "use" || lower == "forward" {
			n.isImport = true
			n.paramsNode = parseValue(params, o)
			return
		}
		if paramsAsValue[name] {
			if m := reScssVarArgs.FindStringSubmatchIndex(params); m != nil {
				sp := ""
				if m[4] >= 0 {
					sp = params[m[4]:m[5]]
				}
				params = params[:m[0]] + params[m[2]:m[3]] + "..." + sp + params[m[1]:]
			}
			if !strings.HasPrefix(params, "if") {
				if m := reDirectiveParen.FindStringSubmatchIndex(params); m != nil {
					params = params[m[2]:m[3]] + "(" + params[m[4]:m[5]] + params[m[1]:]
				}
			}
			n.valueNode = parseValue(params, o)
			n.hasValue = false
			n.hasParams = false
			return
		}
		if lower == "media" || lower == "custom-media" {
			if strings.Contains(params, "#{") {
				// The returned media-unknown is dropped by the caller: node.params is postcss's.
				return
			}
			n.paramsNode = parseMediaQueryGuarded(params)
			return
		}
		n.params = params
		return
	}
}

func parseMediaQueryGuarded(params string) (res *node) {
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(mediaError); !ok {
				panic(r)
			}
			res = &node{typ: "selector-unknown", value: params, hasValue: true, srcStart: -1, srcEnd: -1}
		}
	}()
	return parseMediaQuery(params)
}

var (
	reNestedPropComment = regexp.MustCompile(`/\*[^\n\r\x{2028}\x{2029}]*?\*/`)
	reNestedPropInline  = regexp.MustCompile(`//[^\n\r\x{2028}\x{2029}]*\n`)
)

func isScssNestedPropertyNode(n *node, o *parseOpts) bool {
	if o.parser != "scss" || !n.hasSelector || n.selector == "" {
		return false
	}
	s := n.selector
	if loc := reNestedPropComment.FindStringIndex(s); loc != nil {
		s = s[:loc[0]] + s[loc[1]:]
	}
	if loc := reNestedPropInline.FindStringIndex(s); loc != nil {
		s = s[:loc[0]] + s[loc[1]:]
	}
	return strings.HasSuffix(strings.TrimRight(s, " \t\n\r\f\v"), ":")
}

// parseSelector is parse/parse-selector.js.
func parseSelector(selector string) (res *node) {
	rq := removeQuotedStrings(selector)
	if strings.Contains(rq, "//") || strings.Contains(rq, "/*") {
		return &node{typ: "selector-unknown", value: jsTrim(selector), hasValue: true, srcStart: -1, srcEnd: -1}
	}
	defer func() {
		if r := recover(); r != nil {
			if _, ok := r.(*selectorError); !ok {
				panic(r)
			}
			res = &node{typ: "selector-unknown", value: selector, hasValue: true, srcStart: -1, srcEnd: -1}
		}
	}()
	root := selectorParse(selector)
	prefixSelector(root)
	return root
}

func prefixSelector(n *node) {
	n.typ = "selector-" + n.typ
	for _, c := range n.nodes {
		prefixSelector(c)
	}
}

// parseValue is parse/parse-value.js.
func parseValue(value string, o *parseOpts) (res *node) {
	if o.parser == "less" && strings.HasPrefix(value, "~`") {
		return &node{typ: "value-unknown", value: value, hasValue: true, srcStart: -1, srcEnd: -1}
	}
	var root *node
	func() {
		defer func() {
			if r := recover(); r != nil {
				if _, ok := r.(*valueError); ok {
					root = nil
					return
				}
				panic(r)
			}
		}()
		root = valuesParse(value)
	}()
	if root == nil {
		return &node{typ: "value-unknown", value: value, hasValue: true, srcStart: -1, srcEnd: -1}
	}
	root.rootText = value
	root.hasRootText = true
	parseNestedValue(root, root, o)
	prefixValue(root)
	return root
}

func prefixValue(n *node) {
	if n == nil || n.isStr {
		return
	}
	if strings.HasPrefix(n.typ, "selector-") {
		return
	}
	if !strings.HasPrefix(n.typ, "value-") {
		n.typ = "value-" + n.typ
	}
	prefixValue(n.group)
	for _, g := range n.groups {
		prefixValue(g)
	}
	prefixValue(n.open)
	prefixValue(n.close)
}

func parseNestedValue(n, root *node, o *parseOpts) {
	if n == nil {
		return
	}
	if n.hasNodes {
		for _, c := range n.nodes {
			parseNestedValue(c, root, o)
		}
		if !(n.typ == "atword" && len(n.nodes) == 0) {
			n.group = flattenGroups(parseValueNode(n, root, o))
		}
		n.nodes = nil
		n.hasNodes = false
	}
}

func isClosingParen(n *node) bool { return n.typ == "paren" && n.value == ")" }

func parseValueNode(valueNode, root *node, o *parseOpts) *node {
	nodes := valueNode.nodes
	parenGroup := &node{typ: "paren_group", groups: []*node{}}
	parenStack := []*node{parenGroup}
	rootParen := parenGroup
	commaGroup := &node{typ: "comma_group", groups: []*node{}}
	commaStack := []*node{commaGroup}
	for i := 0; i < len(nodes); i++ {
		nd := nodes[i]
		if o.parser == "scss" && nd.typ == "number" && nd.unit == ".." && strings.HasSuffix(nd.value, ".") {
			nd.value = nd.value[:len(nd.value)-1]
			nd.unit = "..."
		}
		if nd.typ == "func" && nd.value == "selector" {
			if nd.group == nil || nd.group.open == nil || nd.group.close == nil {
				panic(unsupportedPanic("selector() without parens"))
			}
			a, b := nd.group.open.sourceIndex+1, nd.group.close.sourceIndex
			if a > b || b > len(root.rootText) {
				panic(unsupportedPanic("selector() offsets"))
			}
			sel := root.rootText[a:b]
			ps := parseSelector(sel)
			ps.sourceIndex, ps.hasSourceIndex = a, true
			ps.raws.selector, ps.raws.hasSelector = sel, true
			nd.group.groups = []*node{ps}
		}
		if nd.typ == "func" && nd.value == "url" {
			var groups []*node
			if nd.group != nil {
				groups = nd.group.groups
			}
			var list []*node
			for _, g := range groups {
				if g.typ == "comma_group" {
					list = append(list, g.groups...)
				} else {
					list = append(list, g)
				}
			}
			if nd.group == nil {
				panic(unsupportedPanic("url without group"))
			}
			if hasSCSSInterpolation(list) || (!hasStringOrFunction(list) && !isSCSSVariable(list, o)) {
				if nd.group.open == nil || nd.group.close == nil {
					panic(unsupportedPanic("url() without parens"))
				}
				a, b := nd.group.open.sourceIndex+1, nd.group.close.sourceIndex
				if a > b || b > len(root.rootText) {
					panic(unsupportedPanic("url() offsets"))
				}
				nd.group.groups = []*node{{isStr: true, value: jsTrim(root.rootText[a:b])}}
			}
		}
		if nd.typ == "paren" && nd.value == "(" {
			parenGroup = &node{typ: "paren_group", open: nd, groups: []*node{}}
			parenStack = append(parenStack, parenGroup)
			commaGroup = &node{typ: "comma_group", groups: []*node{}}
			commaStack = append(commaStack, commaGroup)
		} else if isClosingParen(nd) {
			if len(commaGroup.groups) > 0 {
				parenGroup.groups = append(parenGroup.groups, commaGroup)
			}
			parenGroup.close = nd
			if len(commaStack) == 1 {
				panic(unsupportedPanic("Unbalanced parenthesis"))
			}
			commaStack = commaStack[:len(commaStack)-1]
			commaGroup = commaStack[len(commaStack)-1]
			commaGroup.groups = append(commaGroup.groups, parenGroup)
			parenStack = parenStack[:len(parenStack)-1]
			parenGroup = parenStack[len(parenStack)-1]
		} else if nd.typ == "comma" {
			if i == len(nodes)-3 && nodes[i+1].typ == "comment" && isClosingParen(nodes[i+2]) {
				continue
			}
			parenGroup.groups = append(parenGroup.groups, commaGroup)
			commaGroup = &node{typ: "comma_group", groups: []*node{}}
			commaStack[len(commaStack)-1] = commaGroup
		} else {
			commaGroup.groups = append(commaGroup.groups, nd)
		}
	}
	if len(commaGroup.groups) > 0 {
		parenGroup.groups = append(parenGroup.groups, commaGroup)
	}
	return rootParen
}

func flattenGroups(n *node) *node {
	if n.typ == "paren_group" && n.open == nil && n.close == nil && len(n.groups) == 1 {
		return flattenGroups(n.groups[0])
	}
	if n.typ == "comma_group" && len(n.groups) == 1 {
		return flattenGroups(n.groups[0])
	}
	if n.typ == "paren_group" || n.typ == "comma_group" {
		c := *n
		c.groups = make([]*node, len(n.groups))
		for i, g := range n.groups {
			c.groups[i] = flattenGroups(g)
		}
		return &c
	}
	return n
}

func hasSCSSInterpolation(list []*node) bool {
	for i := len(list) - 1; i > 0; i-- {
		if list[i].typ == "word" && list[i].value == "{" && list[i-1].typ == "word" && strings.HasSuffix(list[i-1].value, "#") {
			return true
		}
	}
	return false
}

func hasStringOrFunction(list []*node) bool {
	for _, g := range list {
		if g.typ == "string" || (g.typ == "func" && !strings.HasSuffix(g.value, "\\")) {
			return true
		}
	}
	return false
}

func isSCSSVariable(list []*node, o *parseOpts) bool {
	return o.parser == "scss" && len(list) > 0 && list[0].typ == "word" && strings.HasPrefix(list[0].value, "$")
}

// replaceQuotesInInlineComments is loc.js's workaround for postcss-less.
func replaceQuotesInInlineComments(text string) string {
	const (
		initial = iota
		single
		double
		url
		block
		inline
	)
	state := initial
	ret := initial
	start := 0
	contains := false
	var spans [][2]int
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch state {
		case initial:
			if c == '\'' {
				state = single
				continue
			}
			if c == '"' {
				state = double
				continue
			}
			if (c == 'u' || c == 'U') && i+4 <= len(text) && strings.ToLower(text[i:i+4]) == "url(" {
				state = url
				i += 3
				continue
			}
			if c == '/' {
				var nx byte
				if i+1 < len(text) {
					nx = text[i+1]
				}
				if nx == '*' {
					state = block
					i++
				} else if nx == '/' {
					state = inline
					start = i
					i++
				}
				continue
			}
		case single, double:
			q := byte('\'')
			if state == double {
				q = '"'
			}
			if c == q && (i == 0 || text[i-1] != '\\') {
				state = ret
				ret = initial
			}
			if c == '\n' || c == '\r' {
				return text
			}
		case url:
			if c == ')' {
				state = initial
			} else if c == '\n' || c == '\r' {
				return text
			}
			if c == '\'' {
				state = single
				ret = url
				continue
			}
			if c == '"' {
				state = double
				ret = url
				continue
			}
		case block:
			if c == '/' && i > 0 && text[i-1] == '*' {
				state = initial
			}
		case inline:
			if c == '"' || c == '\'' || c == '*' {
				contains = true
			} else if c == '\n' || c == '\r' {
				if contains {
					spans = append(spans, [2]int{start, i})
				}
				state = initial
				contains = false
			}
		}
	}
	if len(spans) == 0 {
		return text
	}
	b := []byte(text)
	for _, s := range spans {
		for j := s[0]; j < s[1]; j++ {
			if b[j] == '"' || b[j] == '\'' || b[j] == '*' {
				b[j] = ' '
			}
		}
	}
	return string(b)
}
