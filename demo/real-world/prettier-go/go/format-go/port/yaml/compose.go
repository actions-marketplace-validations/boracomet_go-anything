// Port of yaml 2.9.1 dist/compose/*.js (composer.js, compose-doc.js, compose-node.js,
// compose-scalar.js, compose-collection.js, resolve-props.js, resolve-end.js,
// resolve-block-map.js, resolve-block-seq.js, resolve-flow-collection.js,
// resolve-block-scalar.js, resolve-flow-scalar.js, util-*.js) and dist/doc/directives.js, as
// far as yaml-unist-parser 3.2.1 uses them (keepSourceTokens, uniqueKeys: false, merge: true,
// strict). Values are only kept where the printer reads them; every error the composer
// reports makes Prettier throw, so it makes Doc return ErrUnsupported.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// yaml is ISC licensed, Copyright Eemeli Aro (LICENSE-yaml).

package yaml

import (
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	nScalar = iota + 1
	nMap
	nSeq
	nAlias
	nPair // a seq item that !!omap / !!pairs turned into a Pair
)

const (
	tagMap       = "tag:yaml.org,2002:map"
	tagSeq       = "tag:yaml.org,2002:seq"
	tagSet       = "tag:yaml.org,2002:set"
	tagOmap      = "tag:yaml.org,2002:omap"
	tagPairs     = "tag:yaml.org,2002:pairs"
	tagTimestamp = "tag:yaml.org,2002:timestamp"
)

// ynode is a composed node (Scalar, YAMLMap, YAMLSeq or Alias).
type ynode struct {
	kind      int
	rng       [3]int
	source    string // Scalar.source (the resolved value) or Alias.source
	stype     string // PLAIN, QUOTE_DOUBLE, QUOTE_SINGLE, BLOCK_FOLDED, BLOCK_LITERAL
	tag       string
	anchor    string
	hasAnchor bool
	flow      bool
	items     []*ynode
	pairs     []*ypair
	src       *Token
	pair      *ypair
}

type ypair struct {
	key, value *ynode
	src        *Item
}

type ydoc struct {
	contents *ynode
	rng      [3]int
	docStart bool
	docEnd   bool
}

type directives struct {
	version        string
	explicit       bool
	tags           map[string]string
	atNextDocument bool
}

func newDirectives(version string, explicit bool, tags map[string]string) *directives {
	t := map[string]string{"!!": "tag:yaml.org,2002:"}
	for k, v := range tags {
		t[k] = v
	}
	return &directives{version: version, explicit: explicit, tags: t}
}

func (d *directives) atDocument() *directives {
	res := newDirectives(d.version, d.explicit, d.tags)
	switch d.version {
	case "1.1":
		d.atNextDocument = true
	case "1.2":
		d.atNextDocument = false
		d.explicit = false
		d.version = "1.2"
		d.tags = map[string]string{"!!": "tag:yaml.org,2002:"}
	}
	return res
}

var reWS = regexp.MustCompile(`[ \t]+`)

func (d *directives) add(line string, onError func(msg string, warning bool)) {
	if d.atNextDocument {
		d.explicit = false
		d.version = "1.1"
		d.tags = map[string]string{"!!": "tag:yaml.org,2002:"}
		d.atNextDocument = false
	}
	parts := reWS.Split(jsTrim(line), -1)
	name := parts[0]
	parts = parts[1:]
	switch name {
	case "%TAG":
		if len(parts) != 2 {
			onError("%TAG directive should contain exactly two parts", false)
			if len(parts) < 2 {
				return
			}
		}
		d.tags[parts[0]] = parts[1]
	case "%YAML":
		d.explicit = true
		if len(parts) != 1 {
			onError("%YAML directive should contain exactly one part", false)
			return
		}
		if parts[0] == "1.1" || parts[0] == "1.2" {
			d.version = parts[0]
		} else {
			valid := regexp.MustCompile(`^\d+\.\d+$`).MatchString(parts[0])
			onError("Unsupported YAML version "+parts[0], valid)
		}
	default:
		onError("Unknown directive "+name, true)
	}
}

var reTagHandle = regexp.MustCompile(`(?s)^(.*!)([^!]*)$`)

func (d *directives) tagName(source string, onError func(string)) string {
	if source == "!" {
		return "!"
	}
	if source == "" || source[0] != '!' {
		onError("Not a valid tag: " + source)
		return ""
	}
	if len(source) > 1 && source[1] == '<' {
		verbatim := ""
		if len(source) >= 3 {
			verbatim = source[2 : len(source)-1]
		}
		if verbatim == "!" || verbatim == "!!" {
			onError("Verbatim tags aren't resolved")
			return ""
		}
		if source[len(source)-1] != '>' {
			onError("Verbatim tags must end with a >")
		}
		return verbatim
	}
	m := reTagHandle.FindStringSubmatch(source)
	handle, suffix := m[1], m[2]
	if suffix == "" {
		onError("The " + source + " tag has no suffix")
	}
	if prefix, ok := d.tags[handle]; ok && prefix != "" {
		dec, ok := decodeURIComponent(suffix)
		if !ok {
			onError("URIError: URI malformed")
			return ""
		}
		return prefix + dec
	}
	if handle == "!" {
		return source
	}
	onError("Could not resolve tag: " + source)
	return ""
}

type composeCtx struct {
	atKey      bool
	atRoot     bool
	directives *directives
	version    string
}

type composer struct {
	directives   *directives
	atDirectives bool
	doc          *ydoc
	docs         []*ydoc
	err          string
}

func (c *composer) onError(msg string, warning bool) {
	if !warning && c.err == "" {
		c.err = msg
	}
}

func (c *composer) errf(msg string) { c.onError(msg, false) }

func compose(tokens []*Token, endOffset int) []*ydoc {
	c := &composer{directives: newDirectives("1.2", false, nil)}
	for _, t := range tokens {
		c.next(t)
	}
	if c.doc != nil {
		c.docs = append(c.docs, c.doc)
		c.doc = nil
	} else {
		c.directives.atDocument()
		if c.atDirectives {
			c.errf("Missing directives-end indicator line")
		}
		c.docs = append(c.docs, &ydoc{rng: [3]int{0, endOffset, endOffset}})
	}
	if c.err != "" {
		fail("YAML syntax error: %s", c.err)
	}
	return c.docs
}

func (c *composer) next(t *Token) {
	switch t.Type {
	case "directive":
		c.directives.add(t.Source, c.onError)
		c.atDirectives = true
	case "document":
		doc := c.composeDoc(t)
		if c.atDirectives && !doc.docStart {
			c.errf("Missing directives-end/doc-start indicator line")
		}
		if c.doc != nil {
			c.docs = append(c.docs, c.doc)
		}
		c.doc = doc
		c.atDirectives = false
	case "byte-order-mark", "space", "comment", "newline":
	case "error":
		c.errf(t.Message)
	case "doc-end":
		if c.doc == nil {
			c.errf("Unexpected doc-end without preceding document")
			return
		}
		c.doc.docEnd = true
		end := c.resolveEnd(t.End, t.Offset+len(t.Source), true)
		c.doc.rng[2] = end
	default:
		c.errf("Unsupported token " + t.Type)
	}
}

func (c *composer) composeDoc(t *Token) *ydoc {
	dirs := c.directives.atDocument()
	version := "1.2"
	if dirs.explicit {
		version = dirs.version
	}
	ctx := &composeCtx{atRoot: true, directives: dirs, version: version}
	doc := &ydoc{}
	next := t.Value
	if next == nil && len(t.End) > 0 {
		next = t.End[0]
	}
	props := c.resolveProps(t.Start, propsOpts{indicator: "doc-start", next: next, offset: t.Offset, parentIndent: 0, startOnNewline: true})
	if props.found != nil {
		doc.docStart = true
		if t.Value != nil && (t.Value.Type == "block-map" || t.Value.Type == "block-seq") && !props.hasNewline {
			c.errf("Block collection cannot start on same line with directives-end marker")
		}
	}
	if t.Value != nil {
		doc.contents = c.composeNode(ctx, t.Value, props)
	} else {
		doc.contents = c.composeEmptyNode(ctx, props.end, t.Start, -1, props)
	}
	contentEnd := doc.contents.rng[2]
	re := c.resolveEnd(t.End, contentEnd, false)
	doc.rng = [3]int{t.Offset, contentEnd, re}
	return doc
}

type propsOpts struct {
	flow           string
	indicator      string
	next           *Token
	offset         int
	parentIndent   int
	startOnNewline bool
}

type propsResult struct {
	comma, found     *Token
	comment          string
	hasNewline       bool
	anchor, tag      *Token
	newlineAfterProp *Token
	end, start       int
}

func (c *composer) resolveProps(tokens []*Token, o propsOpts) propsResult {
	atNewline := o.startOnNewline
	hasSpace := o.startOnNewline
	comment := ""
	commentSep := ""
	hasNewline := false
	reqSpace := false
	var tab, anchor, tag, newlineAfterProp, comma, found *Token
	start := -1
	for _, token := range tokens {
		if reqSpace {
			if token.Type != "space" && token.Type != "newline" && token.Type != "comma" {
				c.errf("Tags and anchors must be separated from the next token by white space")
			}
			reqSpace = false
		}
		if tab != nil {
			if atNewline && token.Type != "comment" && token.Type != "newline" {
				c.errf("Tabs are not allowed as indentation")
			}
			tab = nil
		}
		switch token.Type {
		case "space":
			if o.flow == "" && (o.indicator != "doc-start" || o.next == nil || o.next.Type != "flow-collection") && strings.Contains(token.Source, "\t") {
				tab = token
			}
			hasSpace = true
		case "comment":
			if !hasSpace {
				c.errf("Comments must be separated from other tokens by white space characters")
			}
			cb := token.Source[1:]
			if cb == "" {
				cb = " "
			}
			if comment == "" {
				comment = cb
			} else {
				comment += commentSep + cb
			}
			commentSep = ""
			atNewline = false
		case "newline":
			if atNewline {
				if comment != "" {
					comment += token.Source
				}
			} else {
				commentSep += token.Source
			}
			atNewline = true
			hasNewline = true
			if anchor != nil || tag != nil {
				newlineAfterProp = token
			}
			hasSpace = true
		case "anchor":
			if anchor != nil {
				c.errf("A node can have at most one anchor")
			}
			anchor = token
			if start == -1 {
				start = token.Offset
			}
			atNewline = false
			hasSpace = false
			reqSpace = true
		case "tag":
			if tag != nil {
				c.errf("A node can have at most one tag")
			}
			tag = token
			if start == -1 {
				start = token.Offset
			}
			atNewline = false
			hasSpace = false
			reqSpace = true
		case o.indicator:
			if anchor != nil || tag != nil {
				c.errf("Anchors and tags must be after the indicator")
			}
			if found != nil {
				c.errf("Unexpected indicator")
			}
			found = token
			atNewline = o.indicator == "seq-item-ind" || o.indicator == "explicit-key-ind"
			hasSpace = false
		case "comma":
			if o.flow != "" {
				if comma != nil {
					c.errf("Unexpected , in " + o.flow)
				}
				comma = token
				atNewline = false
				hasSpace = false
				break
			}
			c.errf("Unexpected " + token.Type + " token")
			atNewline = false
			hasSpace = false
		default:
			c.errf("Unexpected " + token.Type + " token")
			atNewline = false
			hasSpace = false
		}
	}
	end := o.offset
	if len(tokens) > 0 {
		last := tokens[len(tokens)-1]
		end = last.Offset + len(last.Source)
	}
	if reqSpace && o.next != nil && o.next.Type != "space" && o.next.Type != "newline" && o.next.Type != "comma" &&
		(o.next.Type != "scalar" || o.next.Source != "") {
		c.errf("Tags and anchors must be separated from the next token by white space")
	}
	if tab != nil && ((atNewline && tab.Indent <= o.parentIndent) || (o.next != nil && (o.next.Type == "block-map" || o.next.Type == "block-seq"))) {
		c.errf("Tabs are not allowed as indentation")
	}
	if start == -1 {
		start = end
	}
	return propsResult{comma: comma, found: found, comment: comment, hasNewline: hasNewline, anchor: anchor, tag: tag,
		newlineAfterProp: newlineAfterProp, end: end, start: start}
}

// resolveEnd returns the end offset.
func (c *composer) resolveEnd(end []*Token, offset int, reqSpace bool) int {
	hasSpace := false
	for _, token := range end {
		switch token.Type {
		case "space":
			hasSpace = true
		case "comment":
			if reqSpace && !hasSpace {
				c.errf("Comments must be separated from other tokens by white space characters")
			}
		case "newline":
			hasSpace = true
		default:
			c.errf("Unexpected " + token.Type + " at node end")
		}
		offset += len(token.Source)
	}
	return offset
}

func (c *composer) composeNode(ctx *composeCtx, token *Token, props propsResult) *ynode {
	var node *ynode
	isSrcToken := true
	switch token.Type {
	case "alias":
		node = c.composeAlias(token)
		if props.anchor != nil || props.tag != nil {
			c.errf("An alias node must not specify any properties")
		}
	case "scalar", "single-quoted-scalar", "double-quoted-scalar", "block-scalar":
		node = c.composeScalar(ctx, token, props.tag)
		if props.anchor != nil {
			node.anchor = props.anchor.Source[1:]
			node.hasAnchor = true
		}
	case "block-map", "block-seq", "flow-collection":
		node = c.composeCollection(ctx, token, props)
		if props.anchor != nil {
			node.anchor = props.anchor.Source[1:]
			node.hasAnchor = true
		}
	default:
		c.errf("Unsupported token (type: " + token.Type + ")")
		isSrcToken = false
	}
	if node == nil {
		node = c.composeEmptyNode(ctx, token.Offset, nil, -1, props)
	}
	if props.anchor != nil && node.anchor == "" {
		c.errf("Anchor cannot be an empty string")
	}
	if isSrcToken {
		node.src = token
	}
	return node
}

func (c *composer) composeEmptyNode(ctx *composeCtx, offset int, before []*Token, pos int, props propsResult) *ynode {
	token := &Token{Type: "scalar", Offset: emptyScalarPosition(offset, before, pos), Indent: -1}
	node := c.composeScalar(ctx, token, props.tag)
	if props.anchor != nil {
		node.anchor = props.anchor.Source[1:]
		node.hasAnchor = true
		if node.anchor == "" {
			c.errf("Anchor cannot be an empty string")
		}
	}
	if props.comment != "" {
		node.rng[2] = props.end
	}
	return node
}

func emptyScalarPosition(offset int, before []*Token, pos int) int {
	if before != nil {
		if pos < 0 {
			pos = len(before)
		}
		for i := pos - 1; i >= 0; i-- {
			st := before[i]
			switch st.Type {
			case "space", "comment", "newline":
				offset -= len(st.Source)
				continue
			}
			i++
			for i < len(before) && before[i].Type == "space" {
				offset += len(before[i].Source)
				i++
			}
			break
		}
	}
	return offset
}

func (c *composer) composeAlias(t *Token) *ynode {
	n := &ynode{kind: nAlias, source: t.Source[1:]}
	if n.source == "" {
		c.errf("Alias cannot be an empty string")
	}
	valueEnd := t.Offset + len(t.Source)
	re := c.resolveEnd(t.End, valueEnd, true)
	n.rng = [3]int{t.Offset, valueEnd, re}
	return n
}

var reTimestamp = regexp.MustCompile(`^([0-9]{4})-([0-9]{1,2})-([0-9]{1,2})(?:(?:t|T|[ \t]+)([0-9]{1,2}):([0-9]{1,2}):([0-9]{1,2}(\.[0-9]+)?)(?:[ \t]*(Z|[-+][012]?[0-9](?::[0-9]{2})?))?)?$`)

func (c *composer) composeScalar(ctx *composeCtx, token *Token, tagToken *Token) *ynode {
	var value, typ string
	var rng [3]int
	if token.Type == "block-scalar" {
		value, typ, rng = c.resolveBlockScalar(ctx, token)
	} else {
		value, typ, rng = c.resolveFlowScalar(token)
	}
	tagName := ""
	if tagToken != nil {
		tagName = ctx.directives.tagName(tagToken.Source, func(msg string) { c.errf(msg) })
	}
	if tagName != "" && tagName == tagTimestamp && ctx.version != "1.1" {
		// findScalarTagByName: the known tag's resolve throws on a non-date
		if !reTimestamp.MatchString(value) {
			c.errf("!!timestamp expects a date, starting with yyyy-mm-dd")
		}
	}
	if tagName == "tag:yaml.org,2002:binary" && !atobOK(value) {
		// binary.resolve: Prettier's bundle decodes with atob, which throws
		c.errf("Invalid character")
	}
	return &ynode{kind: nScalar, rng: rng, source: value, stype: typ, tag: tagName}
}

// atobOK reports whether atob(src.replace(/[\n\r]/g, "")) succeeds (forgiving-base64 decode).
func atobOK(src string) bool {
	var b []byte
	for i := 0; i < len(src); i++ {
		switch src[i] {
		case '\t', '\n', '\f', '\r', ' ':
			continue
		}
		b = append(b, src[i])
	}
	if len(b)%4 == 0 {
		if len(b) >= 2 && b[len(b)-1] == '=' && b[len(b)-2] == '=' {
			b = b[:len(b)-2]
		} else if len(b) >= 1 && b[len(b)-1] == '=' {
			b = b[:len(b)-1]
		}
	}
	if len(b)%4 == 1 {
		return false
	}
	for _, ch := range b {
		if !(ch >= 'A' && ch <= 'Z' || ch >= 'a' && ch <= 'z' || ch >= '0' && ch <= '9' || ch == '+' || ch == '/') {
			return false
		}
	}
	return true
}

func containsNewline(key *Token) bool {
	if key == nil {
		return false
	}
	switch key.Type {
	case "alias", "scalar", "double-quoted-scalar", "single-quoted-scalar":
		if strings.Contains(key.Source, "\n") {
			return true
		}
		for _, st := range key.End {
			if st.Type == "newline" {
				return true
			}
		}
		return false
	case "flow-collection":
		for _, it := range key.Items {
			for _, st := range it.Start {
				if st.Type == "newline" {
					return true
				}
			}
			for _, st := range it.Sep {
				if st.Type == "newline" {
					return true
				}
			}
			if containsNewline(it.Key) || containsNewline(it.Value) {
				return true
			}
		}
		return false
	}
	return true
}

func (c *composer) composeCollection(ctx *composeCtx, token *Token, props propsResult) *ynode {
	tagToken := props.tag
	tagName := ""
	if tagToken != nil {
		tagName = ctx.directives.tagName(tagToken.Source, func(msg string) { c.errf(msg) })
	}
	if token.Type == "block-seq" {
		anchor, nl := props.anchor, props.newlineAfterProp
		var lastProp *Token
		if anchor != nil && tagToken != nil {
			if anchor.Offset > tagToken.Offset {
				lastProp = anchor
			} else {
				lastProp = tagToken
			}
		} else if anchor != nil {
			lastProp = anchor
		} else {
			lastProp = tagToken
		}
		if lastProp != nil && (nl == nil || nl.Offset < lastProp.Offset) {
			c.errf("Missing newline after block sequence props")
		}
	}
	expType := "seq"
	if token.Type == "block-map" || (token.Type == "flow-collection" && token.FStart.Source == "{") {
		expType = "map"
	}
	var coll *ynode
	switch token.Type {
	case "block-map":
		coll = c.resolveBlockMap(ctx, token)
	case "block-seq":
		coll = c.resolveBlockSeq(ctx, token)
	default:
		coll = c.resolveFlowCollection(ctx, token)
	}
	collTag := tagMap
	if coll.kind == nSeq {
		collTag = tagSeq
	}
	if tagName == "!" || tagName == collTag {
		coll.tag = collTag
	} else if tagName != "" {
		coll.tag = tagName
	}
	if tagToken == nil || tagName == "" || tagName == "!" || (tagName == tagMap && expType == "map") || (tagName == tagSeq && expType == "seq") {
		return coll
	}
	switch {
	case tagName == tagSet && expType == "map":
		// set.resolve: map.hasAllNullValues(true)
		for _, p := range coll.pairs {
			if p.value != nil {
				fail("!!set with values")
			}
		}
	case (tagName == tagOmap || tagName == tagPairs) && expType == "seq":
		c.resolvePairs(coll, tagName == tagOmap)
	}
	return coll
}

const startColMsg = "All mapping items must start at the same column"

func (c *composer) resolveBlockMap(ctx *composeCtx, bm *Token) *ynode {
	m := &ynode{kind: nMap}
	if ctx.atRoot {
		ctx.atRoot = false
	}
	offset := bm.Offset
	commentEnd := -1
	for _, collItem := range bm.Items {
		start, key, sep, value := collItem.Start, collItem.Key, collItem.Sep, collItem.Value
		next := key
		if next == nil && len(sep) > 0 {
			next = sep[0]
		}
		keyProps := c.resolveProps(start, propsOpts{indicator: "explicit-key-ind", next: next, offset: offset, parentIndent: bm.Indent, startOnNewline: true})
		implicitKey := keyProps.found == nil
		if implicitKey {
			if key != nil {
				if key.Type == "block-seq" {
					c.errf("A block sequence may not be used as an implicit map key")
				} else if hasIndentProp(key) && key.Type != "error" && key.Indent != bm.Indent {
					c.errf(startColMsg)
				}
			}
			if keyProps.anchor == nil && keyProps.tag == nil && sep == nil {
				commentEnd = keyProps.end
				continue
			}
			if keyProps.newlineAfterProp != nil || containsNewline(key) {
				c.errf("Implicit keys need to be on a single line")
			}
		} else if keyProps.found.Indent != bm.Indent {
			c.errf(startColMsg)
		}
		ctx.atKey = true
		keyStart := keyProps.end
		var keyNode *ynode
		if key != nil {
			keyNode = c.composeNode(ctx, key, keyProps)
		} else {
			keyNode = c.composeEmptyNode(ctx, keyStart, start, -1, keyProps)
		}
		ctx.atKey = false
		sepList := sep
		if sepList == nil {
			sepList = []*Token{}
		}
		valueProps := c.resolveProps(sepList, propsOpts{indicator: "map-value-ind", next: value, offset: keyNode.rng[2], parentIndent: bm.Indent,
			startOnNewline: key == nil || key.Type == "block-scalar"})
		offset = valueProps.end
		if valueProps.found != nil {
			if implicitKey {
				if value != nil && value.Type == "block-map" && !valueProps.hasNewline {
					c.errf("Nested mappings are not allowed in compact mappings")
				}
				if keyProps.start < valueProps.found.Offset-1024 {
					c.errf("The : indicator must be at most 1024 chars after the start of an implicit block mapping key")
				}
			}
			var valueNode *ynode
			if value != nil {
				valueNode = c.composeNode(ctx, value, valueProps)
			} else {
				valueNode = c.composeEmptyNode(ctx, offset, sep, -1, valueProps)
			}
			offset = valueNode.rng[2]
			m.pairs = append(m.pairs, &ypair{key: keyNode, value: valueNode, src: collItem})
		} else {
			if implicitKey {
				c.errf("Implicit map keys need to be followed by map values")
			}
			m.pairs = append(m.pairs, &ypair{key: keyNode, src: collItem})
		}
	}
	if commentEnd != -1 && commentEnd < offset {
		c.errf("Map comment with trailing content")
	}
	ce := offset
	if commentEnd != -1 {
		ce = commentEnd
	}
	m.rng = [3]int{bm.Offset, offset, ce}
	return m
}

func (c *composer) resolveBlockSeq(ctx *composeCtx, bs *Token) *ynode {
	seq := &ynode{kind: nSeq}
	if ctx.atRoot {
		ctx.atRoot = false
	}
	if ctx.atKey {
		ctx.atKey = false
	}
	offset := bs.Offset
	commentEnd := -1
	for _, it := range bs.Items {
		start, value := it.Start, it.Value
		props := c.resolveProps(start, propsOpts{indicator: "seq-item-ind", next: value, offset: offset, parentIndent: bs.Indent, startOnNewline: true})
		if props.found == nil {
			if props.anchor != nil || props.tag != nil || value != nil {
				if value != nil && value.Type == "block-seq" {
					c.errf("All sequence items must start at the same column")
				} else {
					c.errf("Sequence item without - indicator")
				}
			} else {
				commentEnd = props.end
				continue
			}
		}
		var node *ynode
		if value != nil {
			node = c.composeNode(ctx, value, props)
		} else {
			node = c.composeEmptyNode(ctx, props.end, start, -1, props)
		}
		offset = node.rng[2]
		seq.items = append(seq.items, node)
	}
	ce := offset
	if commentEnd != -1 {
		ce = commentEnd
	}
	seq.rng = [3]int{bs.Offset, offset, ce}
	return seq
}

func isBlockToken(t *Token) bool {
	return t != nil && (t.Type == "block-map" || t.Type == "block-seq")
}

func (c *composer) resolveFlowCollection(ctx *composeCtx, fc *Token) *ynode {
	isMap := fc.FStart.Source == "{"
	fcName := "flow sequence"
	coll := &ynode{kind: nSeq, flow: true}
	if isMap {
		fcName = "flow map"
		coll.kind = nMap
	}
	atRoot := ctx.atRoot
	if atRoot {
		ctx.atRoot = false
	}
	if ctx.atKey {
		ctx.atKey = false
	}
	offset := fc.Offset + len(fc.FStart.Source)
	for i, collItem := range fc.Items {
		start, key, sep, value := collItem.Start, collItem.Key, collItem.Sep, collItem.Value
		next := key
		if next == nil && len(sep) > 0 {
			next = sep[0]
		}
		props := c.resolveProps(start, propsOpts{flow: fcName, indicator: "explicit-key-ind", next: next, offset: offset, parentIndent: fc.Indent})
		if props.found == nil {
			if props.anchor == nil && props.tag == nil && sep == nil && value == nil {
				if i == 0 && props.comma != nil {
					c.errf("Unexpected , in " + fcName)
				} else if i < len(fc.Items)-1 {
					c.errf("Unexpected empty item in " + fcName)
				}
				offset = props.end
				continue
			}
			if !isMap && containsNewline(key) {
				c.errf("Implicit keys of flow sequence pairs need to be on a single line")
			}
		}
		if i == 0 {
			if props.comma != nil {
				c.errf("Unexpected , in " + fcName)
			}
		} else if props.comma == nil {
			c.errf("Missing , between " + fcName + " items")
		}
		if !isMap && sep == nil && props.found == nil {
			var valueNode *ynode
			if value != nil {
				valueNode = c.composeNode(ctx, value, props)
			} else {
				valueNode = c.composeEmptyNode(ctx, props.end, sep, -1, props)
			}
			coll.items = append(coll.items, valueNode)
			offset = valueNode.rng[2]
			if isBlockToken(value) {
				c.errf("Block collections are not allowed within flow collections")
			}
		} else {
			ctx.atKey = true
			var keyNode *ynode
			if key != nil {
				keyNode = c.composeNode(ctx, key, props)
			} else {
				keyNode = c.composeEmptyNode(ctx, props.end, start, -1, props)
			}
			if isBlockToken(key) {
				c.errf("Block collections are not allowed within flow collections")
			}
			ctx.atKey = false
			sepList := sep
			if sepList == nil {
				sepList = []*Token{}
			}
			valueProps := c.resolveProps(sepList, propsOpts{flow: fcName, indicator: "map-value-ind", next: value, offset: keyNode.rng[2], parentIndent: fc.Indent})
			if valueProps.found != nil {
				if !isMap && props.found == nil {
					for _, st := range sep {
						if st == valueProps.found {
							break
						}
						if st.Type == "newline" {
							c.errf("Implicit keys of flow sequence pairs need to be on a single line")
							break
						}
					}
					if props.start < valueProps.found.Offset-1024 {
						c.errf("The : indicator must be at most 1024 chars after the start of an implicit flow sequence key")
					}
				}
			} else if value != nil {
				if strings.HasPrefix(value.Source, ":") && value.Type != "block-map" && value.Type != "block-seq" && value.Type != "flow-collection" && value.Type != "document" {
					c.errf("Missing space after : in " + fcName)
				} else {
					c.errf("Missing , or : between " + fcName + " items")
				}
			}
			var valueNode *ynode
			if value != nil {
				valueNode = c.composeNode(ctx, value, valueProps)
			} else if valueProps.found != nil {
				valueNode = c.composeEmptyNode(ctx, valueProps.end, sep, -1, valueProps)
			}
			if valueNode != nil && isBlockToken(value) {
				c.errf("Block collections are not allowed within flow collections")
			}
			pair := &ypair{key: keyNode, value: valueNode, src: collItem}
			if isMap {
				coll.pairs = append(coll.pairs, pair)
			} else {
				m := &ynode{kind: nMap, flow: true, pairs: []*ypair{pair}}
				endRange := keyNode.rng
				if valueNode != nil {
					endRange = valueNode.rng
				}
				m.rng = [3]int{keyNode.rng[0], endRange[1], endRange[2]}
				coll.items = append(coll.items, m)
			}
			if valueNode != nil {
				offset = valueNode.rng[2]
			} else {
				offset = valueProps.end
			}
		}
	}
	expectedEnd := "]"
	if isMap {
		expectedEnd = "}"
	}
	var ce *Token
	var ee []*Token
	if len(fc.End) > 0 {
		ce = fc.End[0]
		ee = append([]*Token{}, fc.End[1:]...)
	}
	cePos := offset
	if ce != nil && ce.Source == expectedEnd {
		cePos = ce.Offset + len(ce.Source)
	} else {
		c.errf("Flow collection must end with " + expectedEnd)
		if ce != nil && len(ce.Source) != 1 {
			ee = append([]*Token{ce}, ee...)
		}
	}
	if len(ee) > 0 {
		end := c.resolveEnd(ee, cePos, true)
		coll.rng = [3]int{fc.Offset, cePos, end}
	} else {
		coll.rng = [3]int{fc.Offset, cePos, cePos}
	}
	return coll
}

func (c *composer) resolveBlockScalar(ctx *composeCtx, scalar *Token) (string, string, [3]int) {
	start := scalar.Offset
	mode, indent, chomp, length, ok := c.parseBlockScalarHeader(scalar)
	if !ok {
		return "", "", [3]int{start, start, start}
	}
	typ := "BLOCK_LITERAL"
	if mode == '>' {
		typ = "BLOCK_FOLDED"
	}
	var lines [][2]string
	if scalar.Source != "" {
		lines = splitLines(scalar.Source)
	}
	chompStart := len(lines)
	for i := len(lines) - 1; i >= 0; i-- {
		content := lines[i][1]
		if content == "" || content == "\r" {
			chompStart = i
		} else {
			break
		}
	}
	if chompStart == 0 {
		value := ""
		if chomp == '+' && len(lines) > 0 {
			n := len(lines) - 1
			if n < 1 {
				n = 1
			}
			value = strings.Repeat("\n", n)
		}
		end := start + length + len(scalar.Source)
		return value, typ, [3]int{start, end, end}
	}
	trimIndent := scalar.Indent + indent
	offset := scalar.Offset + length
	contentStart := 0
	for i := 0; i < chompStart; i++ {
		ind, content := lines[i][0], lines[i][1]
		if content == "" || content == "\r" {
			if indent == 0 && len(ind) > trimIndent {
				trimIndent = len(ind)
			}
		} else {
			if len(ind) < trimIndent {
				c.errf("Block scalars with more-indented leading empty lines must use an explicit indentation indicator")
			}
			if indent == 0 {
				trimIndent = len(ind)
			}
			contentStart = i
			if trimIndent == 0 && !ctx.atRoot {
				c.errf("Block scalar values in collections must be indented")
			}
			break
		}
		offset += len(ind) + len(content) + 1
	}
	for i := len(lines) - 1; i >= chompStart; i-- {
		if len(lines[i][0]) > trimIndent {
			chompStart = i + 1
		}
	}
	sliceFrom := func(s string, n int) string {
		if n >= len(s) {
			return ""
		}
		return s[n:]
	}
	var value strings.Builder
	sep := ""
	prevMoreIndented := false
	for i := 0; i < contentStart; i++ {
		value.WriteString(sliceFrom(lines[i][0], trimIndent) + "\n")
	}
	for i := contentStart; i < chompStart; i++ {
		ind, content := lines[i][0], lines[i][1]
		offset += len(ind) + len(content) + 1
		crlf := strings.HasSuffix(content, "\r")
		if crlf {
			content = content[:len(content)-1]
		}
		if content != "" && len(ind) < trimIndent {
			c.errf("Block scalar lines must not be less indented than their first line")
			ind = ""
		}
		if typ == "BLOCK_LITERAL" {
			value.WriteString(sep + sliceFrom(ind, trimIndent) + content)
			sep = "\n"
		} else if len(ind) > trimIndent || (content != "" && content[0] == '\t') {
			if sep == " " {
				sep = "\n"
			} else if !prevMoreIndented && sep == "\n" {
				sep = "\n\n"
			}
			value.WriteString(sep + sliceFrom(ind, trimIndent) + content)
			sep = "\n"
			prevMoreIndented = true
		} else if content == "" {
			if sep == "\n" {
				value.WriteString("\n")
			} else {
				sep = "\n"
			}
		} else {
			value.WriteString(sep + content)
			sep = " "
			prevMoreIndented = false
		}
	}
	v := value.String()
	switch chomp {
	case '-':
	case '+':
		for i := chompStart; i < len(lines); i++ {
			v += "\n" + sliceFrom(lines[i][0], trimIndent)
		}
		if !strings.HasSuffix(v, "\n") {
			v += "\n"
		}
	default:
		v += "\n"
	}
	end := start + length + len(scalar.Source)
	return v, typ, [3]int{start, end, end}
}

func (c *composer) parseBlockScalarHeader(t *Token) (mode byte, indent int, chomp byte, length int, ok bool) {
	if len(t.Props) == 0 || t.Props[0].Type != "block-scalar-header" {
		c.errf("Block scalar header not found")
		return 0, 0, 0, 0, false
	}
	source := t.Props[0].Source
	mode = source[0]
	bad := false
	for i := 1; i < len(source); i++ {
		ch := source[i]
		if chomp == 0 && (ch == '-' || ch == '+') {
			chomp = ch
		} else {
			n := -1
			if ch >= '0' && ch <= '9' {
				n = int(ch - '0')
			}
			if indent == 0 && n > 0 {
				indent = n
			} else {
				bad = true
			}
		}
	}
	if bad {
		c.errf("Block scalar header includes extra characters: " + source)
	}
	hasSpace := false
	length = len(source)
	for _, token := range t.Props[1:] {
		switch token.Type {
		case "space":
			hasSpace = true
			length += len(token.Source)
		case "newline":
			length += len(token.Source)
		case "comment":
			if !hasSpace {
				c.errf("Comments must be separated from other tokens by white space characters")
			}
			length += len(token.Source)
		default:
			c.errf("Unexpected token in block scalar header: " + token.Type)
			length += len(token.Source)
		}
	}
	return mode, indent, chomp, length, true
}

// splitLines is source.split(/\n( *)/) paired as [indent, content].
func splitLines(source string) [][2]string {
	parts := strings.Split(source, "\n")
	lines := make([][2]string, 0, len(parts))
	for _, p := range parts {
		n := 0
		for n < len(p) && p[n] == ' ' {
			n++
		}
		lines = append(lines, [2]string{p[:n], p[n:]})
	}
	return lines
}

func (c *composer) resolveFlowScalar(t *Token) (string, string, [3]int) {
	var typ, value string
	source := t.Source
	switch t.Type {
	case "scalar":
		typ = "PLAIN"
		if source != "" {
			switch source[0] {
			case '\t', ',', '%', '|', '>', '@', '`':
				c.errf("Plain value cannot start with " + source[:1])
			}
		}
		value = unfoldLines(source)
	case "single-quoted-scalar":
		typ = "QUOTE_SINGLE"
		if source[len(source)-1] != '\'' || len(source) == 1 {
			c.errf("Missing closing 'quote")
		}
		inner := ""
		if len(source) >= 2 {
			inner = source[1 : len(source)-1]
		}
		value = strings.ReplaceAll(unfoldLines(inner), "''", "'")
	case "double-quoted-scalar":
		typ = "QUOTE_DOUBLE"
		value = c.doubleQuotedValue(source)
	default:
		c.errf("Expected a flow scalar value, but found: " + t.Type)
		e := t.Offset + len(source)
		return "", "", [3]int{t.Offset, e, e}
	}
	valueEnd := t.Offset + len(source)
	re := c.resolveEnd(t.End, valueEnd, true)
	return value, typ, [3]int{t.Offset, valueEnd, re}
}

func trimSpTab(s string, left, right bool) string {
	if left {
		s = strings.TrimLeft(s, " \t")
	}
	if right {
		s = strings.TrimRight(s, " \t")
	}
	return s
}

func unfoldLines(source string) string {
	idx := strings.IndexByte(source, '\n')
	if idx == -1 {
		return source
	}
	lineOf := func(from int) (string, int, bool) {
		j := indexFrom(source, '\n', from)
		if j == -1 {
			return "", 0, false
		}
		l := source[from:j]
		l = strings.TrimSuffix(l, "\r")
		return l, j + 1, true
	}
	first, pos, _ := lineOf(0)
	res := trimSpTab(first, false, true)
	sep := " "
	for {
		l, np, ok := lineOf(pos)
		if !ok {
			break
		}
		lm := trimSpTab(l, true, true)
		if lm == "" {
			if sep == "\n" {
				res += sep
			} else {
				sep = "\n"
			}
		} else {
			res += sep + lm
			sep = " "
		}
		pos = np
	}
	return res + sep + trimSpTab(source[pos:], true, false)
}

var escapeCodes = map[byte]string{
	'0': "\x00", 'a': "\x07", 'b': "\b", 'e': "\x1b", 'f': "\f", 'n': "\n", 'r': "\r", 't': "\t", 'v': "\v",
	'N': "\u0085", '_': " ", 'L': " ", 'P': " ", ' ': " ", '"': "\"", '/': "/", '\\': "\\", '\t': "\t",
}

func (c *composer) doubleQuotedValue(source string) string {
	var res strings.Builder
	s := func(i int) int { return at(source, i) }
	for i := 1; i < len(source)-1; i++ {
		ch := source[i]
		if ch == '\r' && s(i+1) == '\n' {
			continue
		}
		if ch == '\n' {
			fold := ""
			off := i
			c2 := s(off + 1)
			for c2 == ' ' || c2 == '\t' || c2 == '\n' || c2 == '\r' {
				if c2 == '\r' && s(off+2) != '\n' {
					break
				}
				if c2 == '\n' {
					fold += "\n"
				}
				off++
				c2 = s(off + 1)
			}
			if fold == "" {
				fold = " "
			}
			res.WriteString(fold)
			i = off
		} else if ch == '\\' {
			i++
			next := s(i)
			if cc, ok := escapeCodes[byte(next)]; ok && next != -1 {
				res.WriteString(cc)
			} else if next == '\n' {
				n := s(i + 1)
				for n == ' ' || n == '\t' {
					i++
					n = s(i + 1)
				}
			} else if next == '\r' && s(i+1) == '\n' {
				i++
				n := s(i + 1)
				for n == ' ' || n == '\t' {
					i++
					n = s(i + 1)
				}
			} else if next == 'x' || next == 'u' || next == 'U' {
				length := 2
				if next == 'u' {
					length = 4
				} else if next == 'U' {
					length = 8
				}
				cc := ""
				if i+1 < len(source) {
					cc = source[i+1 : min(len(source), i+1+length)]
				}
				code, err := strconv.ParseUint(cc, 16, 32)
				if len(cc) != length || err != nil || strings.ContainsAny(cc, "+-") || code > 0x10FFFF {
					c.errf("Invalid escape sequence")
				} else {
					res.WriteRune(rune(code))
				}
				i += length
			} else {
				c.errf("Invalid escape sequence")
			}
		} else if ch == ' ' || ch == '\t' {
			wsStart := i
			n := s(i + 1)
			for n == ' ' || n == '\t' {
				i++
				n = s(i + 1)
			}
			if n != '\n' && !(n == '\r' && s(i+2) == '\n') {
				res.WriteString(source[wsStart : i+1])
			}
		} else {
			res.WriteByte(ch)
		}
	}
	if source[len(source)-1] != '"' || len(source) == 1 {
		c.errf("Missing closing \"quote")
	}
	return res.String()
}

// decodeURIComponent reports false where JavaScript throws URIError.
func decodeURIComponent(s string) (string, bool) {
	if !strings.Contains(s, "%") {
		return s, true
	}
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] != '%' {
			b = append(b, s[i])
			continue
		}
		if i+2 >= len(s) || !isHexDigit(int(s[i+1])) || !isHexDigit(int(s[i+2])) {
			return "", false
		}
		v, _ := strconv.ParseUint(s[i+1:i+3], 16, 8)
		b = append(b, byte(v))
		i += 2
	}
	if !utf8.Valid(b) {
		return "", false
	}
	return string(b), true
}

var reMaybeNonString = regexp.MustCompile(`^(?:[-+.~0-9]|(?:null|Null|NULL|true|True|TRUE|false|False|FALSE|\.inf|\.Inf|\.INF|\.nan|\.NaN|\.NAN)$)`)

// resolvePairs is yaml-1.1/pairs.js resolvePairs (and the omap duplicate key check), for the
// shapes the port can follow: block sequences of single-pair block mappings.
func (c *composer) resolvePairs(seq *ynode, omap bool) {
	if seq.flow || seq.kind != nSeq {
		fail("!!omap / !!pairs on a flow collection")
	}
	seen := map[string]bool{}
	for i, item := range seq.items {
		if item.kind != nMap || item.flow || item.src == nil || item.src.Type != "block-map" {
			fail("!!omap / !!pairs item that is not a block mapping")
		}
		if len(item.pairs) > 1 {
			c.errf("Each pair must have its own sequence indicator")
			continue
		}
		pair := item.pairs[0]
		if pair.src == nil {
			fail("!!omap / !!pairs pair without source")
		}
		if omap && pair.key != nil && pair.key.kind == nScalar {
			k := pair.key
			if k.tag != "" || (k.stype == "PLAIN" && reMaybeNonString.MatchString(k.source)) || k.source == "" {
				fail("!!omap key that may not be a string")
			}
			if seen[k.source] {
				c.errf("Ordered maps must not include duplicate keys")
			}
			seen[k.source] = true
		}
		seq.items[i] = &ynode{kind: nPair, pair: pair, rng: item.rng}
	}
}
