// This file ports postcss-media-query-parser 0.2.3 dist/index.js, dist/parsers.js and
// dist/nodes/{Node,Container}.js, with Prettier 3.10.1's addMissingType and the "media-"
// type prefix (src/language-css/parse/parse-media-query.js).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// postcss-media-query-parser is MIT licensed, Copyright (c) dryoma (LICENSE-postcss-media-query-parser).

package css

import (
	"regexp"
	"strings"
)

func leadingSpace(s string) string {
	i := 0
	for i < len(s) && isJSSpaceByte(s[i]) {
		i++
	}
	return s[:i]
}

func trailingSpace(s string) string {
	i := len(s)
	for i > 0 && isJSSpaceByte(s[i-1]) {
		i--
	}
	return s[i:]
}

// mediaError is a TypeError postcss-media-query-parser throws (Prettier catches it).
type mediaError string

type mnode struct {
	typ, value, before, after string
	sourceIndex               int
	nodes                     []*mnode
	isContainer               bool
}

func newMContainer(m *mnode) *mnode {
	m.isContainer = true
	if m.nodes == nil {
		m.nodes = []*mnode{}
	}
	return m
}

func parseMediaFeature(s string, index int) []*mnode {
	type mode struct {
		mode      string
		calc      bool
		character byte
	}
	modes := []mode{{mode: "normal"}}
	var result []*mnode
	last := 0
	feature := ""
	var colon, val *mnode
	indexLocal := index
	norm := s
	if len(s) > 0 && s[0] == '(' && s[len(s)-1] == ')' {
		norm = s[1 : len(s)-1]
		indexLocal++
	}
	for i := 0; i < len(norm); i++ {
		c := norm[i]
		if c == '\'' || c == '"' {
			if modes[last].calc {
				modes = append(modes, mode{mode: "string", character: c})
				last++
			} else if modes[last].mode == "string" && modes[last].character == c && (i == 0 || norm[i-1] != '\\') {
				modes = modes[:len(modes)-1]
				last--
			}
		}
		if c == '{' {
			modes = append(modes, mode{mode: "interpolation", calc: true})
			last++
		} else if c == '}' {
			modes = modes[:len(modes)-1]
			last--
		}
		if last < 0 {
			panic(mediaError("TypeError: modesEntered[-1] is undefined"))
		}
		if modes[last].mode == "normal" && c == ':' {
			vs := norm[i+1:]
			val = &mnode{typ: "value", before: leadingSpace(vs), after: trailingSpace(vs), value: jsTrim(vs)}
			val.sourceIndex = len(val.before) + i + 1 + indexLocal
			colon = &mnode{typ: "colon", sourceIndex: i + indexLocal, after: val.before, value: ":"}
			break
		}
		feature += norm[i : i+1]
	}
	f := &mnode{typ: "media-feature", before: leadingSpace(feature), after: trailingSpace(feature), value: jsTrim(feature)}
	f.sourceIndex = len(f.before) + indexLocal
	result = append(result, f)
	if colon != nil {
		colon.before = f.after
		result = append(result, colon)
	}
	if val != nil {
		result = append(result, val)
	}
	return result
}

func parseMediaQueryParts(s string, index int) []*mnode {
	var result []*mnode
	localLevel := 0
	inside := false
	cur := &mnode{}
	hasType := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !inside {
			if isJSSpaceByte(c) {
				cur.before += s[i : i+1]
			} else {
				if c == '(' {
					cur.typ = "media-feature-expression"
					hasType = true
					localLevel++
				}
				cur.value = s[i : i+1]
				cur.sourceIndex = index + i
				inside = true
			}
		} else {
			cur.value += s[i : i+1]
			if c == '{' || c == '(' {
				localLevel++
			}
			if c == ')' || c == '}' {
				localLevel--
			}
		}
		if inside && localLevel == 0 && (c == ')' || i == len(s)-1 || isJSSpaceByte(s[i+1])) {
			if cur.value == "not" || cur.value == "only" || cur.value == "and" {
				cur.typ = "keyword"
				hasType = true
			}
			if cur.typ == "media-feature-expression" {
				cur.nodes = parseMediaFeature(cur.value, cur.sourceIndex)
				cur.isContainer = true
			}
			_ = hasType
			result = append(result, cur)
			cur = &mnode{}
			hasType = false
			inside = false
		}
	}
	for i := 0; i < len(result); i++ {
		n := result[i]
		if i > 0 {
			result[i-1].after = n.before
		}
		if n.typ == "" {
			if i > 0 {
				if result[i-1].typ == "media-feature-expression" {
					n.typ = "keyword"
					continue
				}
				if result[i-1].value == "not" || result[i-1].value == "only" {
					n.typ = "media-type"
					continue
				}
				if result[i-1].value == "and" {
					n.typ = "media-feature-expression"
					continue
				}
				if result[i-1].typ == "media-type" {
					if i+1 >= len(result) {
						n.typ = "media-feature-expression"
					} else if result[i+1].typ == "media-feature-expression" {
						n.typ = "keyword"
					} else {
						n.typ = "media-feature-expression"
					}
				}
			}
			if i == 0 {
				if i+1 >= len(result) {
					n.typ = "media-type"
					continue
				}
				if result[i+1].typ == "media-feature-expression" || result[i+1].typ == "keyword" {
					n.typ = "media-type"
					continue
				}
				if i+2 < len(result) {
					if result[i+2].typ == "media-feature-expression" {
						n.typ = "media-type"
						result[i+1].typ = "keyword"
						continue
					}
					if result[i+2].typ == "keyword" {
						n.typ = "keyword"
						result[i+1].typ = "media-type"
						continue
					}
				}
				if i+3 < len(result) {
					if result[i+3].typ == "media-feature-expression" {
						n.typ = "keyword"
						result[i+1].typ = "media-type"
						result[i+2].typ = "keyword"
						continue
					}
				}
			}
		}
	}
	return result
}

var reMediaURL = regexp.MustCompile(`^(\s*)url\s*\(`)

func parseMediaList(s string) []*mnode {
	var result []*mnode
	interim := 0
	level := 0
	if m := reMediaURL.FindStringSubmatch(s); m != nil {
		i := len(m[0])
		lv := 1
		for lv > 0 {
			if i >= len(s) {
				// string[i] is undefined: the loop never ends in JS; refuse.
				panic(unsupportedPanic("media url"))
			}
			if s[i] == '(' {
				lv++
			}
			if s[i] == ')' {
				lv--
			}
			i++
		}
		result = append(result, &mnode{typ: "url", value: jsTrim(s[:i]), sourceIndex: len(m[1]), before: m[1], after: leadingSpace(s[i:])})
		interim = i
	}
	mk := func(q string, start int) *mnode {
		sb := leadingSpace(q)
		return newMContainer(&mnode{typ: "media-query", value: jsTrim(q), sourceIndex: start + len(sb),
			nodes: parseMediaQueryParts(q, start), before: sb, after: trailingSpace(q)})
	}
	for i := interim; i < len(s); i++ {
		c := s[i]
		if c == '(' {
			level++
		}
		if c == ')' {
			level--
		}
		if level == 0 && c == ',' {
			result = append(result, mk(s[interim:i], interim))
			interim = i + 1
		}
	}
	result = append(result, mk(s[interim:], interim))
	return result
}

// parseMediaQuery is Prettier's parse-media-query.js: the media-query-list node.
func parseMediaQuery(params string) *node {
	list := &mnode{typ: "media-query-list", value: jsTrim(params), nodes: parseMediaList(params), isContainer: true}
	return mediaToNode(list)
}

func mediaToNode(m *mnode) *node {
	n := &node{srcStart: -1, srcEnd: -1}
	typ := m.typ
	if typ == "" && m.value != "" {
		typ = "unknown"
	}
	if typ != "" && !strings.HasPrefix(typ, "media-") {
		typ = "media-" + typ
	}
	n.typ = typ
	n.value = m.value
	n.hasValue = true
	if m.isContainer {
		n.hasNodes = true
		n.nodes = []*node{}
		for _, c := range m.nodes {
			n.nodes = append(n.nodes, mediaToNode(c))
		}
	}
	return n
}
