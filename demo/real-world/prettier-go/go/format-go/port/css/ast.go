// This file holds the AST every parser of the port builds: postcss's Root/Rule/AtRule/
// Declaration/Comment, postcss-values-parser's, postcss-selector-parser's and
// postcss-media-query-parser's nodes, in one struct, as Prettier 3.10.1's
// src/language-css/parser-postcss.js leaves them (type names prefixed).
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package css

// rawVal is postcss's raws[prop] = {raw, value} (postcss-scss adds scss).
type rawVal struct {
	raw, value, scss string
	hasScss          bool
}

type raws struct {
	before, after, between, afterName string
	hasBefore, hasAfter, hasBetween   bool
	hasAfterName                      bool
	semicolon                         bool
	ownSemicolon                      string
	important                         string
	left, right, text                 string
	inline                            bool
	identifier                        string

	// postcss raws.selector / value / params objects ({raw, value}).
	selectorObj, valueObj, paramsObj *rawVal
	// Prettier overwrites raws.selector / value / params with strings.
	selector, value, params          string
	hasSelector, hasValue, hasParams bool

	scssDefault, scssGlobal string

	// postcss-values-parser
	quote string
	// postcss-selector-parser
	insensitive, unquoted string
}

type lineCol struct{ line, column int }

// node is any AST node; typ says which fields are meaningful.
type node struct {
	typ string

	// postcss
	prop, name                                  string
	value                                       string
	hasValue                                    bool
	valueNode                                   *node
	params                                      string
	hasParams                                   bool
	paramsNode                                  *node
	selector                                    string
	hasSelector                                 bool
	selectorNode                                *node
	nodes                                       []*node
	hasNodes                                    bool
	text                                        string
	raws                                        raws
	hasRaws                                     bool
	important, scssDefault, scssGlobal          bool
	extend, mixin, function, variable, isImport bool
	isNested, inline, isScssNestedProperty      bool
	customSelector                              string
	frontMatter                                 *frontMatter
	parent                                      *node
	srcStart, srcEnd                            int // postcss offsets, -1 if none
	hasSource                                   bool
	inputLen                                    int // postcss-less: len of the input the node was made with
	lessEndInputLen                             int

	// postcss-values-parser
	group          *node
	groups         []*node
	open, close    *node
	unit           string
	isHex, isColor bool
	quoted         bool
	unbalanced     int
	sourceIndex    int
	hasSourceIndex bool
	lcStart, lcEnd *lineCol
	rootText       string // value-root .text
	hasRootText    bool
	isStr          bool // a plain string inside groups (url contents)

	// postcss-selector-parser
	namespace     string
	nsTrue, hasNS bool
	attribute     string
	operator      string
	hasOperator   bool
	insensitive   bool
	spacesBefore  string
	spacesAfter   string
	trailingComma bool

	// postcss-media-query-parser
	before, after string

	// Prettier's loc (source.startOffset / endOffset)
	startOffset, endOffset int
	hasStart, hasEnd       bool
}

// frontMatter is Prettier's front matter node.
type frontMatter struct {
	language, explicitLanguage, value string
	startDelimiter, endDelimiter, raw string
}

func (n *node) last() *node {
	if n == nil || len(n.nodes) == 0 {
		return nil
	}
	return n.nodes[len(n.nodes)-1]
}
