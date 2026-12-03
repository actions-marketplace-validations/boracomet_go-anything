package port

import (
	"errors"
	"math"
	"strings"
	"unicode/utf16"
)

// The doc types of src/document/builders/types.js that an object can carry.
var validObjectTypes = []string{
	"cursor", "indent", "align", "trim", "group", "fill", "if-break", "indent-if-break",
	"line-suffix", "line-suffix-boundary", "line", "label", "break-parent",
}

// docType is getDocType: "string", "array", an object's valid type, or "" for anything else.
func docType(d *jv) string {
	switch d.kind {
	case kString:
		return "string"
	case kArray:
		return "array"
	case kObject:
		t := d.get("type")
		if t.kind == kString {
			for _, name := range validObjectTypes {
				if t.isString(name) {
					return name
				}
			}
		}
	}
	return ""
}

// invalidDoc is `new InvalidDocError(doc)`.
func invalidDoc(d *jv) error {
	var msg string
	switch t := d.typeOf(); {
	case d.kind == kNull:
		msg = "Unexpected doc 'null', \nExpected it to be 'string' or 'object'."
	case t != "string" && t != "object":
		msg = "Unexpected doc '" + t + "', \nExpected it to be 'string' or 'object'."
	case d.kind == kSpecial:
		msg = "Unexpected doc '" + d.tag + "'."
	default:
		quoted := make([]string, len(validObjectTypes))
		for i, name := range validObjectTypes {
			quoted[i] = "'" + name + "'"
		}
		list := strings.Join(quoted[:len(quoted)-1], ", ") + ", or " + quoted[len(quoted)-1]
		msg = "Unexpected doc.type '" + d.get("type").toJSString() + "'.\nExpected it to be " + list + "."
	}
	return errors.New("InvalidDocError: " + msg)
}

func typeErrorReading(of *jv, key string) error {
	return errors.New("TypeError: Cannot read properties of " + of.toJSString() + " (reading '" + key + "')")
}

// readProp is `v.key` where JavaScript throws on null and undefined.
func readProp(v *jv, key string) (*jv, error) {
	if v.kind == kUndefined || v.kind == kNull {
		return nil, typeErrorReading(v, key)
	}
	return v.get(key), nil
}

// items is what `for (i = parts.length - 1; i >= 0; i--) parts[i]` reads.
func items(parts *jv) ([]*jv, error) {
	switch parts.kind {
	case kUndefined, kNull:
		return nil, typeErrorReading(parts, "length")
	case kArray:
		return parts.arr, nil
	case kString:
		out := make([]*jv, len(parts.str))
		for i, u := range parts.str {
			out[i] = newString([]uint16{u})
		}
		return out, nil
	}
	return nil, nil
}

// propagateBreaks is src/document/utilities: every group holding a hard break, or a group that
// breaks, is marked `break: "propagated"`, unless it has expandedStates or already breaks. It
// walks the doc with traverseDoc, which throws InvalidDocError on anything that is not a doc.
func propagateBreaks(doc *jv) error {
	var groups []*jv
	breakParent := func() {
		if len(groups) > 0 {
			g := groups[len(groups)-1]
			if !g.get("expandedStates").truthy() && !g.get("break").truthy() {
				g.set("break", newString([]uint16{'p', 'r', 'o', 'p', 'a', 'g', 'a', 't', 'e', 'd'}))
			}
		}
	}
	type frame struct {
		doc  *jv
		exit bool
	}
	stack := []frame{{doc: doc}}
	for len(stack) > 0 {
		f := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		d := f.doc
		if f.exit {
			if d.get("type").isString("group") {
				g := groups[len(groups)-1]
				groups = groups[:len(groups)-1]
				if g.get("break").truthy() {
					breakParent()
				}
			}
			continue
		}
		stack = append(stack, frame{doc: d, exit: true})
		t := docType(d)
		if t == "" {
			return invalidDoc(d)
		}
		if t == "break-parent" {
			breakParent()
		}
		if t == "group" {
			groups = append(groups, d)
		}
		var children []*jv
		switch t {
		case "array":
			children = d.arr
		case "fill":
			parts, err := items(d.get("parts"))
			if err != nil {
				return err
			}
			children = parts
		case "if-break":
			// Pushed flatContents first, so breakContents is visited first.
			children = []*jv{d.get("breakContents"), d.get("flatContents")}
		case "group":
			if es := d.get("expandedStates"); es.truthy() {
				states, err := items(es)
				if err != nil {
					return err
				}
				children = states
			} else {
				children = []*jv{d.get("contents")}
			}
		case "align", "indent", "indent-if-break", "label", "line-suffix":
			children = []*jv{d.get("contents")}
		}
		for i := len(children) - 1; i >= 0; i-- {
			stack = append(stack, frame{doc: children[i]})
		}
	}
	return nil
}

type mode uint8

const (
	modeNone mode = iota // undefined: a groupId no group has set
	modeBreak
	modeFlat
)

// indentation is the printer's indent object: its text, its width, the commands it was built
// from, and the root that `markAsRoot` set.
type indentation struct {
	value  []uint16
	length float64
	queue  []indentCommand
	root   *indentation
}

type indentCommand struct {
	kind   uint8 // 0 indent, 2 width, 3 string
	width  float64
	string []uint16
}

var rootIndent = func() *indentation {
	r := &indentation{}
	r.root = r
	return r
}()

type printOptions struct {
	useTabs  bool
	tabWidth float64
}

// generateIndent is src/document/printer/indent.js's generateIndent.
func generateIndent(ind *indentation, cmd *indentCommand, o printOptions) *indentation {
	var queue []indentCommand
	if cmd == nil { // dedent
		if len(ind.queue) > 0 {
			queue = append(queue, ind.queue[:len(ind.queue)-1]...)
		}
	} else {
		queue = append(append(queue, ind.queue...), *cmd)
	}
	var value []uint16
	length := 0.0
	lastTabs, lastSpaces := 0.0, 0.0
	addTabs := func(n float64) {
		for i := 0; i < int(n); i++ {
			value = append(value, '\t')
		}
		length += o.tabWidth * n
	}
	addSpaces := func(n float64) {
		for i := 0; i < int(n); i++ {
			value = append(value, ' ')
		}
		length += n
	}
	flushSpaces := func() {
		if lastSpaces > 0 {
			addSpaces(lastSpaces)
		}
		lastTabs, lastSpaces = 0, 0
	}
	flush := func() {
		if o.useTabs {
			if lastTabs > 0 {
				addTabs(lastTabs)
			}
			lastTabs, lastSpaces = 0, 0
		} else {
			flushSpaces()
		}
	}
	for _, c := range queue {
		switch c.kind {
		case 0:
			flush()
			if o.useTabs {
				addTabs(1)
			} else {
				addSpaces(o.tabWidth)
			}
		case 3:
			flush()
			value = append(value, c.string...)
			length += float64(len(c.string))
		case 2:
			lastTabs++
			lastSpaces += c.width
		}
	}
	flushSpaces()
	return &indentation{value: value, length: length, queue: queue, root: ind.root}
}

// makeAlign is src/document/printer/indent.js's makeAlign.
func makeAlign(ind *indentation, n *jv, o printOptions) *indentation {
	if !n.truthy() {
		return ind
	}
	if n.kind == kObject && n.get("type").isString("root") {
		c := *ind
		c.root = ind
		return &c
	}
	if n.kind == kNumber && math.IsInf(n.num, -1) {
		return ind.root
	}
	if n.kind == kNumber {
		if n.num < 0 {
			return generateIndent(ind, nil, o)
		}
		return generateIndent(ind, &indentCommand{kind: 2, width: n.num}, o)
	}
	return generateIndent(ind, &indentCommand{kind: 3, string: []uint16(utf16Of(n))}, o)
}

func utf16Of(v *jv) []uint16 {
	if v.kind == kString {
		return v.str
	}
	return encodeUnits(v.toJSString())
}

// command is one entry of the printer's stack: a doc with its indentation and mode. fillOffset
// is the DOC_FILL_PRINTED_LENGTH of a fill already partly printed.
type command struct {
	indent     *indentation
	mode       mode
	doc        *jv
	fillOffset int
}

// printResult is src/document/printer/print-result.js.
type printResult struct {
	settled    []uint16
	unsettled  []uint16
	settledPos []int
	pending    []int
}

func (r *printResult) settle() {
	r.settled = append(r.settled, r.unsettled...)
	r.unsettled = r.unsettled[:0]
	for _, p := range r.pending {
		r.settledPos = append(r.settledPos, min(p, len(r.settled)))
	}
	r.pending = r.pending[:0]
}

func (r *printResult) markPosition() error {
	if len(r.settledPos)+len(r.pending) >= 2 {
		return errors.New("Error: There are too many 'cursor' in doc.")
	}
	r.pending = append(r.pending, len(r.settled)+len(r.unsettled))
	return nil
}

func (r *printResult) write(text []uint16) { r.unsettled = append(r.unsettled, text...) }

func (r *printResult) trim() float64 {
	n := trailingIndentation(r.unsettled)
	r.unsettled = r.unsettled[:len(r.unsettled)-n]
	r.settle()
	return float64(n)
}

func trailingIndentation(text []uint16) int {
	n := 0
	for i := len(text) - 1; i >= 0 && (text[i] == ' ' || text[i] == '\t'); i-- {
		n++
	}
	return n
}

// atLast is `list.at(-1)`.
func atLast(v *jv) (*jv, error) {
	list, err := items(v)
	if err != nil || len(list) == 0 {
		return undefinedV, err
	}
	return list[len(list)-1], nil
}

// fits is the printer's fits: whether next, then the rest of the stack in its own modes, fits
// in width columns up to the first line break.
func fits(next command, rest []command, width float64, hasLineSuffix bool, groupModes map[string]mode, mustBeFlat bool) (bool, error) {
	if math.IsInf(width, 1) {
		return true, nil
	}
	restIndex := len(rest)
	hasPendingSpace := false
	cmds := []command{next}
	trailing := 0 // the spaces and tabs at the end of what fits has printed
	for width >= 0 {
		if len(cmds) == 0 {
			if restIndex == 0 {
				return true, nil
			}
			restIndex--
			cmds = append(cmds, rest[restIndex])
			continue
		}
		c := cmds[len(cmds)-1]
		cmds = cmds[:len(cmds)-1]
		d := c.doc
		switch t := docType(d); t {
		case "string":
			if len(d.str) > 0 {
				if hasPendingSpace {
					trailing++
					width--
					hasPendingSpace = false
				}
				if n := trailingIndentation(d.str); n == len(d.str) {
					trailing += n
				} else {
					trailing = n
				}
				width -= getStringWidth(d.str)
			}
		case "array", "fill":
			var parts []*jv
			end := 0
			if t == "array" {
				parts = d.arr
			} else {
				var err error
				if parts, err = items(d.get("parts")); err != nil {
					return false, err
				}
				end = c.fillOffset
			}
			for i := len(parts) - 1; i >= end; i-- {
				cmds = append(cmds, command{mode: c.mode, doc: parts[i]})
			}
		case "indent", "align", "indent-if-break", "label":
			cmds = append(cmds, command{mode: c.mode, doc: d.get("contents")})
		case "trim":
			width += float64(trailing)
			trailing = 0
		case "group":
			brk := d.get("break").truthy()
			if mustBeFlat && brk {
				return false, nil
			}
			groupMode := c.mode
			if brk {
				groupMode = modeBreak
			}
			contents := d.get("contents")
			if es := d.get("expandedStates"); es.truthy() && groupMode == modeBreak {
				var err error
				if contents, err = atLast(es); err != nil {
					return false, err
				}
			}
			cmds = append(cmds, command{mode: groupMode, doc: contents})
		case "if-break":
			groupMode := c.mode
			if id := d.get("groupId"); id.truthy() {
				groupMode = groupModes[id.toJSString()]
				if groupMode == modeNone {
					groupMode = modeFlat
				}
			}
			contents := d.get("flatContents")
			if groupMode == modeBreak {
				contents = d.get("breakContents")
			}
			if contents.truthy() {
				cmds = append(cmds, command{mode: c.mode, doc: contents})
			}
		case "line":
			if c.mode == modeBreak || d.get("hard").truthy() {
				return true, nil
			}
			if !d.get("soft").truthy() {
				hasPendingSpace = true
			}
		case "line-suffix":
			hasLineSuffix = true
		case "line-suffix-boundary":
			if hasLineSuffix {
				return false, nil
			}
		}
	}
	return false, nil
}

var hardlineWithoutBreakParent = newObject(member{"type", newString(encodeUnits("line"))}, member{"hard", &jv{kind: kBool, b: true}})

func indentDoc(contents *jv) *jv {
	return newObject(member{"type", newString(encodeUnits("indent"))}, member{"contents", contents})
}

func encodeUnits(s string) []uint16 { return utf16.Encode([]rune(s)) }

// printDocToString is src/document/printer/printer.js's printDocToString.
func printDocToString(doc, options *jv) (*jv, error) {
	widthV, err := readProp(options, "printWidth")
	if err != nil {
		return nil, err
	}
	width := widthV.toNumber()
	eol := options.get("endOfLine")
	newLine := []uint16{'\n'}
	if eol.isString("cr") {
		newLine = []uint16{'\r'}
	} else if eol.isString("crlf") {
		newLine = []uint16{'\r', '\n'}
	}
	o := printOptions{useTabs: options.get("useTabs").truthy(), tabWidth: options.get("tabWidth").toNumber()}
	groupModes := map[string]mode{}
	position := 0.0
	cmds := []command{{indent: rootIndent, mode: modeBreak, doc: doc}}
	shouldRemeasure := false
	var lineSuffix []command
	result := &printResult{}
	if err := propagateBreaks(doc); err != nil {
		return nil, err
	}
	reversed := func(list []command) []command {
		out := make([]command, len(list))
		for i, c := range list {
			out[len(list)-1-i] = c
		}
		return out
	}
	for len(cmds) > 0 {
		c := cmds[len(cmds)-1]
		cmds = cmds[:len(cmds)-1]
		ind, m, d := c.indent, c.mode, c.doc
		switch t := docType(d); t {
		case "string":
			formatted := d.str
			if len(newLine) != 1 || newLine[0] != '\n' {
				formatted = replaceNewlines(d.str, newLine)
			}
			if len(formatted) > 0 {
				result.write(formatted)
				if len(cmds) > 0 {
					position += getStringWidth(formatted)
				}
			}
		case "array":
			for i := len(d.arr) - 1; i >= 0; i-- {
				cmds = append(cmds, command{indent: ind, mode: m, doc: d.arr[i]})
			}
		case "cursor":
			if err := result.markPosition(); err != nil {
				return nil, err
			}
		case "indent":
			cmds = append(cmds, command{indent: generateIndent(ind, &indentCommand{kind: 0}, o), mode: m, doc: d.get("contents")})
		case "align":
			cmds = append(cmds, command{indent: makeAlign(ind, d.get("n"), o), mode: m, doc: d.get("contents")})
		case "trim":
			position -= result.trim()
		case "group":
			cmd, err := func() (command, error) {
				brk := d.get("break").truthy()
				contents := d.get("contents")
				if m == modeFlat && !shouldRemeasure {
					if brk {
						return command{indent: ind, mode: modeBreak, doc: contents}, nil
					}
					return command{indent: ind, mode: modeFlat, doc: contents}, nil
				}
				shouldRemeasure = false
				remaining := width - position
				hasLineSuffix := len(lineSuffix) > 0
				flat := command{indent: ind, mode: modeFlat, doc: contents}
				if !brk {
					ok, err := fits(flat, cmds, remaining, hasLineSuffix, groupModes, false)
					if err != nil || ok {
						return flat, err
					}
				}
				es := d.get("expandedStates")
				if !es.truthy() {
					return command{indent: ind, mode: modeBreak, doc: contents}, nil
				}
				states, err := items(es)
				if err != nil {
					return command{}, err
				}
				if !brk {
					for i := 1; i < len(states)-1; i++ {
						flat := command{indent: ind, mode: modeFlat, doc: states[i]}
						ok, err := fits(flat, cmds, remaining, hasLineSuffix, groupModes, false)
						if err != nil || ok {
							return flat, err
						}
					}
				}
				last, err := atLast(es)
				return command{indent: ind, mode: modeBreak, doc: last}, err
			}()
			if err != nil {
				return nil, err
			}
			cmds = append(cmds, cmd)
			if id := d.get("id"); id.truthy() {
				groupModes[id.toJSString()] = cmd.mode
			}
		case "fill":
			remaining := width - position
			offset := c.fillOffset
			parts, err := items(d.get("parts"))
			if err != nil {
				return nil, err
			}
			length := len(parts) - offset
			if length <= 0 {
				break
			}
			part := func(i int) *jv {
				if i < len(parts) {
					return parts[i]
				}
				return undefinedV
			}
			content, whitespace := part(offset), part(offset+1)
			contentFlat := command{indent: ind, mode: modeFlat, doc: content}
			contentBreak := command{indent: ind, mode: modeBreak, doc: content}
			contentFits, err := fits(contentFlat, nil, remaining, len(lineSuffix) > 0, groupModes, true)
			if err != nil {
				return nil, err
			}
			if length == 1 {
				if contentFits {
					cmds = append(cmds, contentFlat)
				} else {
					cmds = append(cmds, contentBreak)
				}
				break
			}
			whitespaceFlat := command{indent: ind, mode: modeFlat, doc: whitespace}
			whitespaceBreak := command{indent: ind, mode: modeBreak, doc: whitespace}
			if length == 2 {
				if contentFits {
					cmds = append(cmds, whitespaceFlat, contentFlat)
				} else {
					cmds = append(cmds, whitespaceBreak, contentBreak)
				}
				break
			}
			second := part(offset + 2)
			remainingCmd := command{indent: ind, mode: m, doc: d, fillOffset: offset + 2}
			both := command{indent: ind, mode: modeFlat, doc: &jv{kind: kArray, arr: []*jv{content, whitespace, second}}}
			bothFit, err := fits(both, nil, remaining, len(lineSuffix) > 0, groupModes, true)
			if err != nil {
				return nil, err
			}
			cmds = append(cmds, remainingCmd)
			switch {
			case bothFit:
				cmds = append(cmds, whitespaceFlat, contentFlat)
			case contentFits:
				cmds = append(cmds, whitespaceBreak, contentFlat)
			default:
				cmds = append(cmds, whitespaceBreak, contentBreak)
			}
		case "if-break", "indent-if-break":
			groupMode := m
			if id := d.get("groupId"); id.truthy() {
				groupMode = groupModes[id.toJSString()]
			}
			if groupMode == modeBreak {
				var contents *jv
				switch {
				case t == "if-break":
					contents = d.get("breakContents")
				case d.get("negate").truthy():
					contents = d.get("contents")
				default:
					contents = indentDoc(d.get("contents"))
				}
				if contents.truthy() {
					cmds = append(cmds, command{indent: ind, mode: m, doc: contents})
				}
			}
			if groupMode == modeFlat {
				var contents *jv
				switch {
				case t == "if-break":
					contents = d.get("flatContents")
				case d.get("negate").truthy():
					contents = indentDoc(d.get("contents"))
				default:
					contents = d.get("contents")
				}
				if contents.truthy() {
					cmds = append(cmds, command{indent: ind, mode: m, doc: contents})
				}
			}
		case "line-suffix":
			lineSuffix = append(lineSuffix, command{indent: ind, mode: m, doc: d.get("contents")})
		case "line-suffix-boundary":
			if len(lineSuffix) > 0 {
				cmds = append(cmds, command{indent: ind, mode: m, doc: hardlineWithoutBreakParent})
			}
		case "line":
			if m == modeFlat && !d.get("hard").truthy() {
				if !d.get("soft").truthy() {
					result.write([]uint16{' '})
					position++
				}
				break
			}
			if m == modeFlat {
				shouldRemeasure = true
			}
			if len(lineSuffix) > 0 {
				cmds = append(cmds, command{indent: ind, mode: m, doc: d})
				cmds = append(cmds, reversed(lineSuffix)...)
				lineSuffix = nil
				break
			}
			if d.get("literal").truthy() {
				result.write(newLine)
				position = 0
				if len(ind.root.value) > 0 {
					result.write(ind.root.value)
				}
				position = ind.root.length
			} else {
				result.trim()
				result.write(newLine)
				result.write(ind.value)
				position = ind.length
			}
		case "label":
			cmds = append(cmds, command{indent: ind, mode: m, doc: d.get("contents")})
		case "break-parent":
		default:
			return nil, invalidDoc(d)
		}
		if len(cmds) == 0 && len(lineSuffix) > 0 {
			cmds = append(cmds, reversed(lineSuffix)...)
			lineSuffix = nil
		}
	}
	result.settle()
	formatted := newString(result.settled)
	if len(result.settledPos) != 2 {
		return newObject(member{"formatted", formatted}), nil
	}
	start, end := result.settledPos[0], result.settledPos[1]
	text := []uint16{}
	if end > start {
		text = result.settled[start:end]
	}
	return newObject(
		member{"formatted", formatted},
		member{"cursorNodeStart", &jv{kind: kNumber, num: float64(start)}},
		member{"cursorNodeText", newString(text)},
	), nil
}

func replaceNewlines(s, newLine []uint16) []uint16 {
	out := make([]uint16, 0, len(s))
	for _, u := range s {
		if u == '\n' {
			out = append(out, newLine...)
		} else {
			out = append(out, u)
		}
	}
	return out
}
