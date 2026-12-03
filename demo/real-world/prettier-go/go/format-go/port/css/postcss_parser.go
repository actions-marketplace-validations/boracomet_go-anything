// This file ports postcss 8.5.32 lib/parser.js, with the overrides of postcss-scss 4.0.9
// (lib/scss-parser.js, lib/nested-declaration.js) and postcss-less 7.0.1 (lib/LessParser.js,
// lib/nodes/{inline-comment,interpolation,mixin,variable}.js).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// postcss is MIT licensed, Copyright 2013 Andrey Sitnik (LICENSE-postcss).
// postcss-scss is MIT licensed, Copyright 2013 Andrey Sitnik (LICENSE-postcss-scss).
// postcss-less is MIT licensed, Copyright (c) 2013 Andrey Sitnik, Copyright (c) 2016 Denys Kniazevych, Copyright (c) 2016 Pat Sissons, Copyright (c) 2017 Andrew Powell (LICENSE-postcss-less).

package css

import (
	"regexp"
	"strings"

	"format_go/port/options"
)

const (
	modeCSS = iota
	modeSCSS
	modeLess
)

type pcParser struct {
	mode      int
	css       string
	tk        *tokenizer
	root      *node
	current   *node
	spaces    string
	semicolon bool
	lastNode  *node
}

// jsOr is `a || b` for token positions (-1 is undefined, 0 is falsy).
func jsOr(a, b int) int {
	if a > 0 {
		return a
	}
	return b
}

func newPCNode(typ string) *node {
	return &node{typ: typ, srcStart: -1, srcEnd: -1, hasRaws: true}
}

func postcssParse(css string, mode int) (root *node, err error) {
	defer func() {
		if r := recover(); r != nil {
			if e, ok := r.(*cssSyntaxError); ok {
				root, err = nil, options.Unsupported("%s", e.Error())
				return
			}
			if e, ok := r.(unsupportedPanic); ok {
				root, err = nil, options.Unsupported("%s", string(e))
				return
			}
			panic(r)
		}
	}()
	p := &pcParser{mode: mode, css: css, tk: newTokenizer(css, mode == modeSCSS)}
	p.root = newPCNode("root")
	p.root.hasNodes = true
	p.root.srcStart = 0
	p.root.hasSource = true
	p.current = p.root
	p.parse()
	return p.root, nil
}

type unsupportedPanic string

func (p *pcParser) next() *tok { return p.tk.nextToken(false) }

func (p *pcParser) parse() {
	for !p.tk.endOfFile() {
		t := p.next()
		if t == nil {
			// A token given back as undefined (postcss-less) makes `token[0]` throw.
			throwCSS("undefined token")
		}
		switch t.t {
		case "space":
			p.spaces += t.v
		case ";":
			p.freeSemicolon(t)
		case "}":
			p.end(t)
		case "comment":
			p.comment(t)
		case "at-word":
			p.atrule(t)
		case "{":
			p.emptyRule(t)
		default:
			p.other(t)
		}
	}
	p.endFile()
}

func (p *pcParser) init(n *node, offset int) {
	n.parent = p.current
	p.current.nodes = append(p.current.nodes, n)
	n.srcStart = offset
	n.hasSource = true
	n.raws.before = p.spaces
	n.raws.hasBefore = true
	p.spaces = ""
	if n.typ != "comment" {
		p.semicolon = false
	}
	p.lastNode = n
}

func (p *pcParser) atrule(token *tok) {
	switch p.mode {
	case modeSCSS:
		name := token.v
		prev := token
		for !p.tk.endOfFile() {
			nx := p.next()
			if nx != nil && nx.t == "word" && nx.s == prev.e+1 {
				name += nx.v
				prev = nx
			} else {
				p.tk.back(nx)
				break
			}
		}
		p.atruleBase(newTok("at-word", name, token.s, prev.e))
		return
	case modeLess:
		if p.isInterpolation(token) {
			return
		}
		p.mergeParamsInterpolation()
		p.atruleBase(token)
		p.convertVariable(p.lastNode)
		return
	}
	p.atruleBase(token)
}

func (p *pcParser) atruleBase(token *tok) {
	n := newPCNode("atrule")
	n.name = token.v[1:]
	if n.name == "" {
		throwCSS("At-rule without name")
	}
	p.init(n, token.s)
	last := false
	open := false
	var params []*tok
	var brackets []string
	for !p.tk.endOfFile() {
		token = p.next()
		if token == nil {
			throwCSS("undefined token")
		}
		typ := token.t
		if typ == "(" || typ == "[" {
			if typ == "(" {
				brackets = append(brackets, ")")
			} else {
				brackets = append(brackets, "]")
			}
		} else if typ == "{" && len(brackets) > 0 {
			brackets = append(brackets, "}")
		} else if len(brackets) > 0 && typ == brackets[len(brackets)-1] {
			brackets = brackets[:len(brackets)-1]
		}
		if len(brackets) == 0 {
			if typ == ";" {
				n.srcEnd = token.s + 1
				p.semicolon = true
				break
			} else if typ == "{" {
				open = true
				break
			} else if typ == "}" {
				if len(params) > 0 {
					shift := len(params) - 1
					prev := params[shift]
					for prev != nil && prev.t == "space" {
						shift--
						if shift < 0 {
							prev = nil
						} else {
							prev = params[shift]
						}
					}
					if prev != nil {
						n.srcEnd = jsOr(prev.e, prev.s) + 1
					}
				}
				p.end(token)
				break
			} else {
				params = append(params, token)
			}
		} else {
			params = append(params, token)
		}
		if p.tk.endOfFile() {
			last = true
			break
		}
	}
	n.raws.between, params = spacesAndCommentsFromEnd(params)
	n.raws.hasBetween = true
	if len(params) > 0 {
		n.raws.afterName, params = spacesAndCommentsFromStart(params)
		n.raws.hasAfterName = true
		p.raw(n, "params", params, false)
		if last {
			token = params[len(params)-1]
			n.srcEnd = jsOr(token.e, token.s) + 1
			p.spaces = n.raws.between
			n.raws.between = ""
		}
	} else {
		n.raws.afterName = ""
		n.raws.hasAfterName = true
		n.params = ""
		n.hasParams = true
	}
	if open {
		n.hasNodes = true
		n.nodes = []*node{}
		p.current = n
	}
}

func (p *pcParser) checkMissedSemicolon(tokens []*tok) {
	colon := p.colon(tokens)
	if colon < 0 {
		return
	}
	throwCSS("Missed semicolon")
}

func (p *pcParser) colon(tokens []*tok) int {
	brackets := 0
	var prev *tok
	for i, token := range tokens {
		typ := token.t
		if typ == "(" {
			brackets++
		}
		if typ == ")" {
			brackets--
		}
		if brackets == 0 && typ == ":" {
			if prev == nil {
				throwCSS("Double colon")
			} else if prev.t == "word" && prev.v == "progid" {
				continue
			} else {
				return i
			}
		}
		prev = token
	}
	return -1
}

var reCommentText = regexp.MustCompile(`^(\s*)([\s\S]*\S)(\s*)$`)

func (p *pcParser) comment(token *tok) {
	if p.mode == modeSCSS && token.inline {
		n := newPCNode("comment")
		p.init(n, token.s)
		n.raws.inline = true
		n.srcEnd = token.e + 1
		text := token.v[2:]
		if isAllJSSpace(text) {
			n.text = ""
			n.raws.left = text
			n.raws.right = ""
		} else {
			m := reCommentText.FindStringSubmatch(text)
			n.text = scssFixComment(m[2])
			n.raws.left = m[1]
			n.raws.right = m[3]
			n.raws.text = m[2]
		}
		return
	}
	n := newPCNode("comment")
	p.init(n, token.s)
	n.srcEnd = jsOr(token.e, token.s) + 1
	text := token.v[2 : len(token.v)-2]
	if len(token.v) < 4 {
		text = ""
	}
	if jsTrim(text) == "" {
		n.text = ""
		n.raws.left = text
		n.raws.right = ""
	} else {
		m := reCommentText.FindStringSubmatch(text)
		n.text = m[2]
		n.raws.left = m[1]
		n.raws.right = m[3]
	}
}

// scssFixComment is `.replace(/(\*\/|\/\*)/g, '*//*')`.
func scssFixComment(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if i+1 < len(s) && ((s[i] == '*' && s[i+1] == '/') || (s[i] == '/' && s[i+1] == '*')) {
			b.WriteString("*//*")
			i++
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isAllJSSpace(s string) bool {
	for i := 0; i < len(s); i++ {
		if !isJSSpaceByte(s[i]) {
			return false
		}
	}
	return true
}

func isJSSpaceByte(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\f' || c == '\v'
}

func tokensToString(tokens []*tok, from, to int) string {
	var b strings.Builder
	for i := from; i < to; i++ {
		b.WriteString(tokens[i].v)
	}
	return b.String()
}

func findLastWithPosition(tokens []*tok) int {
	for i := len(tokens) - 1; i >= 0; i-- {
		pos := jsOr(tokens[i].e, tokens[i].s)
		if pos > 0 {
			return pos
		}
	}
	return -1
}

var reWordChar = regexp.MustCompile(`\w`)

func (p *pcParser) decl(tokens []*tok, customProperty bool) {
	n := newPCNode("decl")
	p.init(n, tokens[0].s)
	last := tokens[len(tokens)-1]
	if last.t == ";" {
		p.semicolon = true
		tokens = tokens[:len(tokens)-1]
	}
	end := last.e
	if end <= 0 {
		end = last.s
	}
	if end <= 0 {
		end = findLastWithPosition(tokens)
	}
	if end < 0 {
		throwCSS("no position")
	}
	n.srcEnd = end + 1

	start := 0
	for tokens[start].t != "word" {
		if start == len(tokens)-1 {
			throwCSS("Unknown word " + tokens[start].v)
		}
		start++
	}
	n.raws.before += tokensToString(tokens, 0, start)
	n.srcStart = tokens[start].s

	propStart := start
	for start < len(tokens) {
		typ := tokens[start].t
		if typ == ":" || typ == "space" || typ == "comment" {
			break
		}
		start++
	}
	n.prop = tokensToString(tokens, propStart, start)

	betweenStart := start
	for start < len(tokens) {
		token := tokens[start]
		start++
		if token.t == ":" {
			break
		}
		if token.t == "word" && reWordChar.MatchString(token.v) {
			throwCSS("Unknown word " + token.v)
		}
	}
	n.raws.between = tokensToString(tokens, betweenStart, start)
	n.raws.hasBetween = true

	if n.prop != "" && (n.prop[0] == '_' || n.prop[0] == '*') {
		n.raws.before += n.prop[:1]
		n.prop = n.prop[1:]
	}

	firstSpacesStart := start
	for start < len(tokens) {
		nx := tokens[start].t
		if nx != "space" && nx != "comment" {
			break
		}
		start++
	}
	firstSpaces := append([]*tok(nil), tokens[firstSpacesStart:start]...)
	tokens = append([]*tok(nil), tokens[start:]...)

	for i := len(tokens) - 1; i >= 0; i-- {
		token := tokens[i]
		if strings.ToLower(token.v) == "!important" {
			n.important = true
			var s string
			s, tokens = stringFrom(tokens, i)
			var sp string
			sp, tokens = spacesFromEnd(tokens)
			s = sp + s
			if s != " !important" {
				n.raws.important = s
			}
			break
		} else if strings.ToLower(token.v) == "important" {
			cache := append([]*tok(nil), tokens...)
			str := ""
			for j := i; j > 0; j-- {
				typ := cache[j].t
				if strings.HasPrefix(jsTrim(str), "!") && typ != "space" {
					break
				}
				str = cache[len(cache)-1].v + str
				cache = cache[:len(cache)-1]
			}
			if strings.HasPrefix(jsTrim(str), "!") {
				n.important = true
				n.raws.important = str
				tokens = cache
			}
		}
		if token.t != "space" && token.t != "comment" {
			break
		}
	}

	hasWord := false
	for _, t := range tokens {
		if t.t != "space" && t.t != "comment" {
			hasWord = true
			break
		}
	}
	if hasWord {
		n.raws.between += tokensToString(firstSpaces, 0, len(firstSpaces))
		firstSpaces = nil
	}
	p.raw(n, "value", append(firstSpaces, tokens...), customProperty)
	if strings.Contains(n.value, ":") && !customProperty {
		p.checkMissedSemicolon(tokens)
	}

	if p.mode == modeLess {
		if reLessExtendDecl.MatchString(n.value) {
			n.extend = true
		}
	}
}

var (
	reLessExtendDecl = regexp.MustCompile(`(?i)extend\(.+\)`)
	reLessExtendRule = regexp.MustCompile(`(?i):extend\(.+\)`)
)

func (p *pcParser) emptyRule(token *tok) {
	n := newPCNode("rule")
	p.init(n, token.s)
	n.selector = ""
	n.hasSelector = true
	n.raws.between = ""
	n.raws.hasBetween = true
	n.hasNodes = true
	n.nodes = []*node{}
	p.current = n
}

func (p *pcParser) end(token *tok) {
	if len(p.current.nodes) > 0 {
		p.current.raws.semicolon = p.semicolon
	}
	p.semicolon = false
	p.current.raws.after += p.spaces
	p.current.raws.hasAfter = true
	p.spaces = ""
	if p.current.parent != nil {
		p.current.srcEnd = token.s + 1
		p.current = p.current.parent
	} else {
		throwCSS("Unexpected }")
	}
}

func (p *pcParser) endFile() {
	if p.current.parent != nil {
		throwCSS("Unclosed block")
	}
	if len(p.current.nodes) > 0 {
		p.current.raws.semicolon = p.semicolon
	}
	p.current.raws.after += p.spaces
	p.current.raws.hasAfter = true
	p.root.srcEnd = p.tk.position()
}

func (p *pcParser) freeSemicolon(token *tok) {
	p.spaces += token.v
	if p.current.hasNodes {
		prev := p.current.last()
		if prev != nil && prev.typ == "rule" && prev.raws.ownSemicolon == "" {
			prev.raws.ownSemicolon = p.spaces
			p.spaces = ""
			prev.srcEnd = token.s + 1
		}
	}
}

func (p *pcParser) other(start *tok) {
	if p.mode == modeLess && p.isInlineComment(start) {
		return
	}
	end := false
	colon := false
	var bracket *tok
	var brackets []string
	customProperty := strings.HasPrefix(start.v, "--")
	var tokens []*tok
	token := start
	for token != nil {
		typ := token.t
		tokens = append(tokens, token)
		if typ == "(" || typ == "[" {
			if bracket == nil {
				bracket = token
			}
			if typ == "(" {
				brackets = append(brackets, ")")
			} else {
				brackets = append(brackets, "]")
			}
		} else if customProperty && colon && typ == "{" {
			if bracket == nil {
				bracket = token
			}
			brackets = append(brackets, "}")
		} else if len(brackets) == 0 {
			if typ == ";" {
				if colon {
					p.decl(tokens, customProperty)
					return
				}
				break
			} else if typ == "{" {
				p.rule(tokens)
				return
			} else if typ == "}" {
				p.tk.back(tokens[len(tokens)-1])
				tokens = tokens[:len(tokens)-1]
				end = true
				break
			} else if typ == ":" {
				colon = true
			}
		} else if typ == brackets[len(brackets)-1] {
			brackets = brackets[:len(brackets)-1]
			if len(brackets) == 0 {
				bracket = nil
			}
		}
		token = p.next()
	}
	if p.tk.endOfFile() {
		end = true
	}
	if len(brackets) > 0 {
		throwCSS("Unclosed bracket")
	}
	if end && colon {
		if !customProperty {
			for len(tokens) > 0 {
				tt := tokens[len(tokens)-1].t
				if tt != "space" && tt != "comment" {
					break
				}
				p.tk.back(tokens[len(tokens)-1])
				tokens = tokens[:len(tokens)-1]
			}
		}
		p.decl(tokens, customProperty)
	} else {
		p.unknownWord(tokens)
	}
}

var safeCommentNeighbor = map[string]bool{"empty": true, "space": true}

func (p *pcParser) raw(n *node, prop string, tokens []*tok, customProperty bool) {
	length := len(tokens)
	var value strings.Builder
	last := ""
	clean := true
	for i := 0; i < length; i++ {
		token := tokens[i]
		typ := token.t
		if typ == "space" && i == length-1 && !customProperty {
			clean = false
		} else if typ == "comment" {
			prev := "empty"
			if i > 0 {
				prev = tokens[i-1].t
			}
			next := "empty"
			if i+1 < length {
				next = tokens[i+1].t
			}
			if !safeCommentNeighbor[prev] && !safeCommentNeighbor[next] {
				if last == "," {
					clean = false
				} else {
					value.WriteString(token.v)
					last = lastChar(token.v)
				}
			} else {
				clean = false
			}
		} else {
			value.WriteString(token.v)
			last = lastChar(token.v)
		}
	}
	v := value.String()
	var rv *rawVal
	if !clean {
		rv = &rawVal{raw: tokensToString(tokens, 0, length), value: v}
	}
	if p.mode == modeSCSS && rv != nil {
		scss := rv.raw
		var b strings.Builder
		for _, t := range tokens {
			if t.t == "comment" && t.inline {
				b.WriteString("/*" + scssFixComment(t.v[2:]) + "*/")
			} else {
				b.WriteString(t.v)
			}
		}
		rv.raw = b.String()
		if scss != rv.raw {
			rv.scss = scss
			rv.hasScss = true
		}
	}
	switch prop {
	case "selector":
		n.selector, n.hasSelector, n.raws.selectorObj = v, true, rv
	case "value":
		n.value, n.hasValue, n.raws.valueObj = v, true, rv
	case "params":
		n.params, n.hasParams, n.raws.paramsObj = v, true, rv
	}
}

func lastChar(s string) string {
	if s == "" {
		return ""
	}
	return s[len(s)-1:]
}

func (p *pcParser) rule(tokens []*tok) {
	switch p.mode {
	case modeSCSS:
		p.scssRule(tokens)
		return
	case modeLess:
		last := tokens[len(tokens)-1]
		if len(tokens) < 2 {
			throwCSS("rule")
		}
		prev := tokens[len(tokens)-2]
		if prev.t == "at-word" && last.t == "{" {
			p.tk.back(last)
			if p.isInterpolation(prev) {
				newToken := p.next()
				tokens = append(append([]*tok(nil), tokens[:len(tokens)-2]...), newToken)
				for i := len(tokens) - 1; i >= 0; i-- {
					p.tk.back(tokens[i])
				}
				return
			}
		}
		p.ruleBase(tokens)
		if reLessExtendRule.MatchString(p.lastNode.selector) {
			p.lastNode.extend = true
		}
		return
	}
	p.ruleBase(tokens)
}

func (p *pcParser) ruleBase(tokens []*tok) {
	tokens = tokens[:len(tokens)-1]
	n := newPCNode("rule")
	p.init(n, tokens[0].s)
	n.raws.between, tokens = spacesAndCommentsFromEnd(tokens)
	n.raws.hasBetween = true
	p.raw(n, "selector", tokens, false)
	n.hasNodes = true
	n.nodes = []*node{}
	p.current = n
}

var reScssNestedStart = regexp.MustCompile(`^[#:A-Za-z-]`)

func (p *pcParser) scssRule(tokens []*tok) {
	withColon := false
	brackets := 0
	value := ""
	for _, i := range tokens {
		if withColon {
			if i.t != "comment" && i.t != "{" {
				value += i.v
			}
		} else if i.t == "space" && strings.Contains(i.v, "\n") {
			break
		} else if i.t == "(" {
			brackets++
		} else if i.t == ")" {
			brackets--
		} else if brackets == 0 && i.t == ":" {
			withColon = true
		}
	}
	if !withColon || jsTrim(value) == "" || reScssNestedStart.MatchString(value) {
		p.ruleBase(tokens)
		return
	}
	tokens = append([]*tok(nil), tokens[:len(tokens)-1]...)
	n := newPCNode("decl")
	n.isNested = true
	n.hasNodes = true
	n.nodes = []*node{}
	p.init(n, tokens[0].s)
	var last *tok
	for i := len(tokens) - 1; i >= 0; i-- {
		if tokens[i].t != "space" {
			last = tokens[i]
			break
		}
	}
	if last == nil {
		throwCSS("nested")
	}
	if last.e > 0 {
		n.srcEnd = last.e + 1
	} else {
		n.srcEnd = last.s + 1
	}
	for tokens[0].t != "word" {
		n.raws.before += tokens[0].v
		tokens = tokens[1:]
		if len(tokens) == 0 {
			throwCSS("nested")
		}
	}
	if tokens[0].s > 0 {
		n.srcStart = tokens[0].s
	}
	n.prop = ""
	for len(tokens) > 0 {
		typ := tokens[0].t
		if typ == ":" || typ == "space" || typ == "comment" {
			break
		}
		n.prop += tokens[0].v
		tokens = tokens[1:]
	}
	n.raws.between = ""
	n.raws.hasBetween = true
	for len(tokens) > 0 {
		token := tokens[0]
		tokens = tokens[1:]
		n.raws.between += token.v
		if token.t == ":" {
			break
		}
	}
	if n.prop != "" && (n.prop[0] == '_' || n.prop[0] == '*') {
		n.raws.before += n.prop[:1]
		n.prop = n.prop[1:]
	}
	var sp string
	sp, tokens = spacesAndCommentsFromStart(tokens)
	n.raws.between += sp
	for i := len(tokens) - 1; i > 0; i-- {
		token := tokens[i]
		if token.v == "!important" {
			n.important = true
			var s string
			s, tokens = stringFrom(tokens, i)
			var sp2 string
			sp2, tokens = spacesFromEnd(tokens)
			s = sp2 + s
			if s != " !important" {
				n.raws.important = s
			}
			break
		} else if token.v == "important" {
			cache := append([]*tok(nil), tokens...)
			str := ""
			for j := i; j > 0; j-- {
				typ := cache[j].t
				if strings.Index(jsTrim(str), "!") == 0 && typ != "space" {
					break
				}
				str = cache[len(cache)-1].v + str
				cache = cache[:len(cache)-1]
			}
			if strings.Index(jsTrim(str), "!") == 0 {
				n.important = true
				n.raws.important = str
				tokens = cache
			}
		}
		if token.t != "space" && token.t != "comment" {
			break
		}
	}
	p.raw(n, "value", tokens, false)
	if strings.Contains(n.value, ":") {
		p.checkMissedSemicolon(tokens)
	}
	p.current = n
}

func spacesAndCommentsFromEnd(tokens []*tok) (string, []*tok) {
	spaces := ""
	for len(tokens) > 0 {
		t := tokens[len(tokens)-1].t
		if t != "space" && t != "comment" {
			break
		}
		spaces = tokens[len(tokens)-1].v + spaces
		tokens = tokens[:len(tokens)-1]
	}
	return spaces, tokens
}

func spacesAndCommentsFromStart(tokens []*tok) (string, []*tok) {
	spaces := ""
	for len(tokens) > 0 {
		t := tokens[0].t
		if t != "space" && t != "comment" {
			break
		}
		spaces += tokens[0].v
		tokens = tokens[1:]
	}
	return spaces, tokens
}

func spacesFromEnd(tokens []*tok) (string, []*tok) {
	spaces := ""
	for len(tokens) > 0 {
		if tokens[len(tokens)-1].t != "space" {
			break
		}
		spaces = tokens[len(tokens)-1].v + spaces
		tokens = tokens[:len(tokens)-1]
	}
	return spaces, tokens
}

func stringFrom(tokens []*tok, from int) (string, []*tok) {
	s := tokensToString(tokens, from, len(tokens))
	return s, tokens[:from]
}

func (p *pcParser) unknownWord(tokens []*tok) {
	if p.mode == modeLess {
		if tokens[0].v == "each" && len(tokens) > 1 && tokens[1].t == "(" {
			p.lessEach(tokens)
			return
		}
		if len(tokens) > 0 && tokens[0].v == "each" && len(tokens) == 1 {
			throwCSS("each")
		}
		if isMixinToken(tokens[0]) {
			p.lessMixin(tokens)
			return
		}
	}
	throwCSS("Unknown word " + tokens[0].v)
}

// jsTrim is String.prototype.trim for ASCII whitespace (non-ASCII spaces are refused earlier).
func jsTrim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return r < 128 && isJSSpaceByte(byte(r)) })
}

// ---- postcss-less ----

var (
	reHashColor     = regexp.MustCompile(`^#[0-9a-fA-F]{6}$|^#[0-9a-fA-F]{3}$`)
	reUnpaddedFract = regexp.MustCompile(`\.[0-9]`)
)

func isMixinToken(t *tok) bool {
	if t.v == "" {
		return false
	}
	c := t.v[0]
	return (c == '.' || c == '#') && !reHashColor.MatchString(t.v) && !reUnpaddedFract.MatchString(t.v)
}

func (p *pcParser) isInterpolation(token *tok) bool {
	tokens := []*tok{token, p.next()}
	if len(tokens[0].v) > 1 || tokens[1] == nil || tokens[1].t != "{" {
		if len(tokens[0].v) <= 1 && tokens[1] == nil {
			throwCSS("undefined token")
		}
		p.tk.back(tokens[1])
		return false
	}
	token = p.next()
	for token != nil && (token.t == "word" || token.t == "}") {
		tokens = append(tokens, token)
		token = p.next()
	}
	var words strings.Builder
	for _, t := range tokens {
		words.WriteString(t.v)
	}
	first := tokens[0]
	last := tokens[len(tokens)-1]
	newToken := newTok("word", words.String(), first.s, last.s)
	p.tk.back(token)
	p.tk.back(newToken)
	return true
}

func (p *pcParser) mergeParamsInterpolation() {
	var tokens []*tok
	token := p.next()
	for token != nil {
		if token.t == "at-word" && token.v == "@" && p.isInterpolation(token) {
			token = p.next()
			if token == nil {
				break
			}
		}
		tokens = append(tokens, token)
		if token.t == "{" || token.t == "}" || token.t == ";" {
			break
		}
		token = p.next()
	}
	for i := len(tokens) - 1; i >= 0; i-- {
		p.tk.back(tokens[i])
	}
}

var reAfterVar = regexp.MustCompile(`:$`)
var reBeforeVar = regexp.MustCompile(`^:(\s+)?`)

func (p *pcParser) convertVariable(n *node) {
	name := n.name
	params := n.params
	if !strings.HasSuffix(n.name, ":") {
		return
	}
	if reAfterVar.MatchString(name) {
		n.name = strings.Replace(name, ":", "", 1)
		n.raws.afterName = ":" + n.raws.afterName
		n.variable = true
		n.value = n.params
		n.hasValue = true
	}
	if m := reBeforeVar.FindString(params); m != "" || reBeforeVar.MatchString(params) {
		n.value = strings.Replace(params, m, "", 1)
		n.hasValue = true
		n.raws.afterName += m
		n.variable = true
	}
}

func (p *pcParser) isInlineComment(token *tok) bool {
	if token.t == "word" && strings.HasPrefix(token.v, "//") {
		first := token
		var bits []string
		endOffset := -1
		for token != nil {
			if strings.Contains(token.v, "\n") {
				if regexp.MustCompile(`['"].*\r?\n`).MatchString(token.v) {
					// postcss-less retokenizes the rest of the input here; Prettier's
					// replaceQuotesInInlineComments normally prevents it.
					panic(unsupportedPanic("postcss-less retokenize"))
				}
				p.tk.back(token)
				break
			}
			bits = append(bits, token.v)
			endOffset = token.s
			token = p.tk.nextToken(true)
		}
		nt := newTok("comment", strings.Join(bits, ""), first.s, endOffset)
		p.lessInlineComment(nt)
		return true
	} else if token.v == "/" {
		next := p.tk.nextToken(true)
		if next == nil {
			throwCSS("undefined token")
		}
		if next.t == "comment" && strings.HasPrefix(next.v, "/*") {
			next.t = "word"
			next.v = next.v[1:]
			token.v = "//"
			p.tk.back(next)
			return p.isInlineComment(token)
		}
	}
	return false
}

var reLessCommentText = regexp.MustCompile(`^(\s*)([\s\S]*[^\s])(\s*)$`)

func (p *pcParser) lessInlineComment(token *tok) {
	n := newPCNode("comment")
	text := token.v[2:]
	p.init(n, token.s)
	n.srcEnd = jsOr(token.e, token.s)
	n.inline = true
	if isAllJSSpace(text) {
		n.text = ""
		n.raws.left = text
		n.raws.right = ""
	} else {
		m := reLessCommentText.FindStringSubmatch(text)
		if m == nil {
			panic(unsupportedPanic("less comment"))
		}
		n.raws.left, n.text, n.raws.right = m[1], m[2], m[3]
	}
}

func (p *pcParser) lessEach(tokens []*tok) {
	tokens[0].v = " " + tokens[0].v
	firstParenIndex := -1
	for i, t := range tokens {
		if t.t == "(" {
			firstParenIndex = i
			break
		}
	}
	lastParenIndex := -1
	for i := len(tokens) - 1; i >= 0; i-- {
		if tokens[i].t == ")" {
			lastParenIndex = i
			break
		}
	}
	if firstParenIndex < 0 || lastParenIndex < 0 {
		panic(unsupportedPanic("less each"))
	}
	endIdx := min(firstParenIndex+lastParenIndex, len(tokens))
	paramTokens := tokens[firstParenIndex:endIdx]
	params := tokensToString(paramTokens, 0, len(paramTokens))
	rest := append(append([]*tok(nil), tokens[:firstParenIndex]...), tokens[endIdx:]...)
	for i := len(rest) - 1; i >= 0; i-- {
		p.tk.back(rest[i])
	}
	p.atrule(p.next())
	p.lastNode.function = true
	p.lastNode.params = params
	p.lastNode.hasParams = true
}

var reImportant = regexp.MustCompile(`(?i)(!\s*important)$`)

func (p *pcParser) lessMixin(tokens []*tok) {
	first := tokens[0]
	identifier := first.v[:1]
	bracketsIndex, firstParenIndex := -1, -1
	for i, t := range tokens {
		if bracketsIndex < 0 && t.t == "brackets" {
			bracketsIndex = i
		}
		if firstParenIndex < 0 && t.t == "(" {
			firstParenIndex = i
		}
	}
	important := ""
	if (bracketsIndex < 0 || bracketsIndex > 3) && firstParenIndex > 0 {
		lastParenIndex := -1
		for i := 1; i < len(tokens); i++ {
			if tokens[i].t == ")" {
				lastParenIndex = i
			}
		}
		if lastParenIndex < 0 {
			panic(unsupportedPanic("less mixin parens"))
		}
		endIdx := min(lastParenIndex+firstParenIndex, len(tokens))
		var contents []*tok
		if endIdx > firstParenIndex {
			contents = tokens[firstParenIndex:endIdx]
		}
		brackets := tokensToString(contents, 0, len(contents))
		paren := tokens[firstParenIndex]
		last := tokens[lastParenIndex]
		nt := &tok{t: "brackets", v: brackets, s: paren.s, e: paren.e, x4: last.s, x5: last.e}
		nt2 := append([]*tok(nil), tokens[:firstParenIndex]...)
		nt2 = append(nt2, nt)
		nt2 = append(nt2, tokens[lastParenIndex+1:]...)
		tokens = nt2
	}
	var importantTokens []*tok
	for _, t := range tokens {
		if t.v == "!" || len(importantTokens) > 0 {
			importantTokens = append(importantTokens, t)
		}
		if t.v == "important" {
			break
		}
	}
	if len(importantTokens) > 0 {
		bang := importantTokens[0]
		bangIndex := -1
		for i, t := range tokens {
			if t == bang {
				bangIndex = i
				break
			}
		}
		last := importantTokens[len(importantTokens)-1]
		combined := tokensToString(importantTokens, 0, len(importantTokens))
		nt := &tok{t: "word", v: combined, s: bang.s, e: bang.e, x4: last.x4, x5: last.x5}
		nt2 := append([]*tok(nil), tokens[:bangIndex]...)
		nt2 = append(nt2, nt)
		nt2 = append(nt2, tokens[min(bangIndex+len(importantTokens), len(tokens)):]...)
		tokens = nt2
	}
	importantIndex := -1
	for i, t := range tokens {
		if reImportant.MatchString(t.v) {
			importantIndex = i
			break
		}
	}
	if importantIndex > 0 {
		important = tokens[importantIndex].v
		tokens = append(append([]*tok(nil), tokens[:importantIndex]...), tokens[importantIndex+1:]...)
	}
	for i := len(tokens) - 1; i >= 0; i-- {
		p.tk.back(tokens[i])
	}
	p.atrule(p.next())
	p.lastNode.mixin = true
	p.lastNode.raws.identifier = identifier
	if important != "" {
		p.lastNode.important = true
		p.lastNode.raws.important = important
	}
}
