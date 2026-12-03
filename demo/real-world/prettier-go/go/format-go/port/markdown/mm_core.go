// Port of micromark 4.0.3 (lib/create-tokenizer.js, lib/parse.js, lib/preprocess.js,
// lib/postprocess.js), micromark-util-chunked 2.0.1, micromark-util-combine-extensions 2.0.1,
// micromark-util-resolve-all 2.0.1 and micromark-util-subtokenize 2.1.0.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).
// micromark is MIT licensed, Copyright (c) Titus Wormer <tituswormer@gmail.com>
// (LICENSE-micromark).
//
// Codes are runes; the special codes of micromark-util-symbol are negative. A JS string is
// UTF-16: to keep micromark's behaviour, a code above U+FFFF (two code units in JS) counts two
// columns and is neither whitespace nor punctuation (micromark looks at one code unit).
// Offsets are byte offsets into the Go string.
package markdown

import (
	"unicode/utf8"
)

// Special codes (micromark-util-symbol codes.js).
const (
	codeEOF  = -100
	codeCR   = -5
	codeLF   = -4
	codeCRLF = -3
	codeHT   = -2
	codeVS   = -1
)

type state func(code int) state

type point struct {
	line, column, offset int
	index, bufIndex      int
}

type token struct {
	typ         string
	start, end  point
	contentType string
	previous    *token
	next        *token
	tokenizer   *tokenizer

	container                  bool
	isInFirstContentOfListItem bool
	spread                     bool
	open, close                bool // attention
	balanced, inactive         bool // label start
	walkedInto                 bool // gfm autolink literal
	align                      []string
}

type event struct {
	enter bool
	tok   *token
	ctx   *tokenizer
}

type chunk struct {
	s     string
	code  int
	isStr bool
}

type resolver struct {
	fn func(events []event, c *tc) []event
}

type construct struct {
	name         string
	tokenize     func(c *tc, e *effects, ok, nok state) state
	continuation *construct
	exit         func(c *tc, e *effects)
	previous     func(c *tc, code int) bool
	resolve      func(events []event, c *tc) []event
	resolveTo    func(events []event, c *tc) []event
	resolveAll   *resolver
	concrete     bool
	partial      bool
	addAfter     bool
}

// constructRecord maps a code (codeEOF stands for JS `null`: all codes) to constructs.
type constructRecord map[int][]*construct

type parser struct {
	constructs struct {
		document, contentInitial, flowInitial, flow, str, text constructRecord
		attentionMarkers                                       []int
		disable                                                []string
		insideSpan                                             []*resolver
	}
	defined      []string
	gfmFootnotes []string
	lazy         map[int]bool
}

// tc is the `this` of a tokenize function: the tokenizer, or a view of it with its own
// `interrupt` (Object.create(context) with {interrupt: true}).
type tc struct {
	*tokenizer
	derived      bool
	ownInterrupt bool
}

func (c *tc) interrupt() bool {
	if c.derived {
		return c.ownInterrupt
	}
	return c.tokenizer.interruptFlag
}

func (c *tc) setInterrupt(v bool) {
	if c.derived {
		c.ownInterrupt = v
		return
	}
	c.tokenizer.interruptFlag = v
}

type containerState struct {
	closeFlow         bool
	typ               string
	marker            int
	size              int
	initialBlankLine  bool
	furtherBlankLines bool
	open              bool // blockquote
}

type tokenizer struct {
	parser   *parser
	initial  *construct
	contentT string

	pt                   point
	columnStart          map[int]int
	resolveAllConstructs []*construct
	chunks               []chunk
	stack                []*token
	consumed             bool
	expectedCode         int
	st                   state

	code             int
	previous         int
	events           []event
	containerState   *containerState
	currentConstruct *construct
	interruptFlag    bool

	labelStarts []*token

	gfmTasklistFirstContentOfListItem bool
	gfmTableDynamicInterruptHack      bool

	base *tc
	eff  *effects
}

type effects struct {
	t *tokenizer
}

func newTokenizer(p *parser, initial *construct, from *point) *tokenizer {
	t := &tokenizer{parser: p, initial: initial, columnStart: map[int]int{}, consumed: true, code: codeEOF, previous: codeEOF}
	t.pt = point{bufIndex: -1, line: 1, column: 1}
	if from != nil {
		if from.line != 0 {
			t.pt.line = from.line
		}
		if from.column != 0 {
			t.pt.column = from.column
		}
		t.pt.offset = from.offset
	}
	t.containerState = &containerState{}
	t.base = &tc{tokenizer: t}
	t.eff = &effects{t: t}
	t.st = initial.tokenize(t.base, t.eff, nil, nil)
	if initial.resolveAll != nil {
		t.resolveAllConstructs = append(t.resolveAllConstructs, initial)
	}
	return t
}

func (t *tokenizer) write(slice []chunk) []event {
	t.chunks = append(t.chunks, slice...)
	t.main()
	if n := len(t.chunks); n == 0 || t.chunks[n-1].isStr || t.chunks[n-1].code != codeEOF {
		return nil
	}
	t.addResult(t.initial, 0)
	t.events = resolveAll(t.resolveAllConstructs, t.events, t.base)
	return t.events
}

func (t *tokenizer) sliceSerialize(tok *token, expandTabs bool) string {
	return serializeChunks(t.sliceStream(tok), expandTabs)
}

func (t *tokenizer) sliceStream(tok *token) []chunk {
	return sliceChunks(t.chunks, tok)
}

func (t *tokenizer) now() point { return t.pt }

func (t *tokenizer) defineSkip(value point) {
	t.columnStart[value.line] = value.column
	t.accountForPotentialSkip()
}

func (t *tokenizer) main() {
	for t.pt.index < len(t.chunks) {
		ch := t.chunks[t.pt.index]
		if ch.isStr {
			chunkIndex := t.pt.index
			if t.pt.bufIndex < 0 {
				t.pt.bufIndex = 0
			}
			for t.pt.index == chunkIndex && t.pt.bufIndex < len(ch.s) {
				r, _ := utf8.DecodeRuneInString(ch.s[t.pt.bufIndex:])
				t.goCode(int(r))
			}
		} else {
			t.goCode(ch.code)
		}
	}
}

func (t *tokenizer) goCode(code int) {
	t.consumed = false
	t.expectedCode = code
	if t.st == nil {
		panic(errParse("expected state"))
	}
	t.st = t.st(code)
}

func (e *effects) consume(code int) {
	t := e.t
	if code != t.expectedCode || t.consumed {
		panic(errParse("unexpected consume"))
	}
	if markdownLineEnding(code) {
		t.pt.line++
		t.pt.column = 1
		if code == codeCRLF {
			t.pt.offset += 2
		} else {
			t.pt.offset++
		}
		t.accountForPotentialSkip()
	} else if code != codeVS {
		if t.pt.bufIndex >= 0 && code >= 0 {
			n := utf8.RuneLen(rune(code))
			if n < 0 {
				n = 1
			}
			t.pt.offset += n
			if code > 0xFFFF {
				t.pt.column += 2
			} else {
				t.pt.column++
			}
		} else {
			t.pt.column++
			t.pt.offset++
		}
	}
	if t.pt.bufIndex < 0 {
		t.pt.index++
	} else {
		ch := t.chunks[t.pt.index].s
		_, n := utf8.DecodeRuneInString(ch[t.pt.bufIndex:])
		t.pt.bufIndex += n
		if t.pt.bufIndex == len(ch) {
			t.pt.bufIndex = -1
			t.pt.index++
		}
	}
	t.previous = code
	t.consumed = true
}

func (e *effects) enter(typ string) *token {
	t := e.t
	tok := &token{typ: typ, start: t.now()}
	t.events = append(t.events, event{enter: true, tok: tok, ctx: t})
	t.stack = append(t.stack, tok)
	return tok
}

func (e *effects) enterTok(tok *token) *token {
	t := e.t
	tok.start = t.now()
	t.events = append(t.events, event{enter: true, tok: tok, ctx: t})
	t.stack = append(t.stack, tok)
	return tok
}

func (e *effects) exit(typ string) *token {
	t := e.t
	if len(t.stack) == 0 {
		panic(errParse("cannot close w/o open tokens"))
	}
	tok := t.stack[len(t.stack)-1]
	t.stack = t.stack[:len(t.stack)-1]
	tok.end = t.now()
	if tok.typ != typ {
		panic(errParse("expected exit token to match current token"))
	}
	t.events = append(t.events, event{enter: false, tok: tok, ctx: t})
	return tok
}

type info struct {
	from    int
	restore func()
}

func (t *tokenizer) store() info {
	startPoint := t.now()
	startPrevious := t.previous
	startCurrentConstruct := t.currentConstruct
	startEventsIndex := len(t.events)
	startStack := append([]*token(nil), t.stack...)
	return info{from: startEventsIndex, restore: func() {
		t.pt = startPoint
		t.previous = startPrevious
		t.currentConstruct = startCurrentConstruct
		t.events = t.events[:startEventsIndex]
		t.stack = startStack
		t.accountForPotentialSkip()
	}}
}

func (t *tokenizer) accountForPotentialSkip() {
	if c, ok := t.columnStart[t.pt.line]; ok && t.pt.column < 2 {
		t.pt.column = c
		t.pt.offset += c - 1
	}
}

func (t *tokenizer) addResult(c *construct, from int) {
	if c.resolveAll != nil {
		found := false
		for _, x := range t.resolveAllConstructs {
			if x == c {
				found = true
				break
			}
		}
		if !found {
			t.resolveAllConstructs = append(t.resolveAllConstructs, c)
		}
	}
	if c.resolve != nil {
		tail := append([]event(nil), t.events[from:]...)
		res := c.resolve(tail, t.base)
		t.events = spliceEvents(t.events, from, len(t.events)-from, res)
	}
	if c.resolveTo != nil {
		t.events = c.resolveTo(t.events, t.base)
	}
}

// hook kinds
const (
	hookAttempt = iota
	hookCheck
	hookInterrupt
)

func (e *effects) attempt(cs any, returnState, bogusState state) state {
	return e.t.hook(hookAttempt, cs, returnState, bogusState)
}

func (e *effects) check(cs any, returnState, bogusState state) state {
	return e.t.hook(hookCheck, cs, returnState, bogusState)
}

func (e *effects) interrupt(cs any, returnState, bogusState state) state {
	return e.t.hook(hookInterrupt, cs, returnState, bogusState)
}

// hook is constructFactory's hook: cs is a *construct, a []*construct or a constructRecord.
func (t *tokenizer) hook(kind int, cs any, returnState, bogusState state) state {
	var listOfConstructs []*construct
	var constructIndex int
	var currentConstruct *construct
	var inf info

	var handleConstruct func(c *construct) state
	var ok, nok state

	handleListOfConstructs := func(list []*construct) state {
		listOfConstructs = list
		constructIndex = 0
		if len(list) == 0 {
			if bogusState == nil {
				panic(errParse("expected bogusState"))
			}
			return bogusState
		}
		return handleConstruct(list[constructIndex])
	}

	handleConstruct = func(c *construct) state {
		return func(code int) state {
			inf = t.store()
			currentConstruct = c
			if !c.partial {
				t.currentConstruct = c
			}
			if c.name != "" {
				for _, d := range t.parser.constructs.disable {
					if d == c.name {
						return nok(code)
					}
				}
			}
			ctx := t.base
			if kind == hookInterrupt {
				ctx = &tc{tokenizer: t, derived: true, ownInterrupt: true}
			}
			return c.tokenize(ctx, t.eff, ok, nok)(code)
		}
	}

	ok = func(code int) state {
		if code != t.expectedCode {
			panic(errParse("expected code"))
		}
		t.consumed = true
		if kind == hookAttempt {
			t.addResult(currentConstruct, inf.from)
		} else {
			inf.restore()
		}
		return returnState
	}

	nok = func(code int) state {
		if code != t.expectedCode {
			panic(errParse("expected code"))
		}
		t.consumed = true
		inf.restore()
		constructIndex++
		if constructIndex < len(listOfConstructs) {
			return handleConstruct(listOfConstructs[constructIndex])
		}
		return bogusState
	}

	switch v := cs.(type) {
	case *construct:
		return handleListOfConstructs([]*construct{v})
	case []*construct:
		return handleListOfConstructs(v)
	case constructRecord:
		return func(code int) state {
			var list []*construct
			if code != codeEOF {
				list = append(list, v[code]...)
				list = append(list, v[codeEOF]...)
			}
			return handleListOfConstructs(list)(code)
		}
	}
	panic(errParse("bad constructs"))
}

func sliceChunks(chunks []chunk, tok *token) []chunk {
	startIndex := tok.start.index
	startBufferIndex := tok.start.bufIndex
	endIndex := tok.end.index
	endBufferIndex := tok.end.bufIndex
	var view []chunk
	if startIndex == endIndex {
		view = []chunk{{s: jsSlice(chunks[startIndex].s, startBufferIndex, endBufferIndex), isStr: true}}
	} else {
		view = append([]chunk(nil), chunks[startIndex:endIndex]...)
		if startBufferIndex > -1 {
			head := view[0]
			if head.isStr {
				view[0] = chunk{s: head.s[startBufferIndex:], isStr: true}
			} else {
				view = view[1:]
			}
		}
		if endBufferIndex > 0 {
			view = append(view, chunk{s: chunks[endIndex].s[:endBufferIndex], isStr: true})
		}
	}
	return view
}

// jsSlice is String#slice on byte indices (a negative start counts from the end).
func jsSlice(s string, a, b int) string {
	if a < 0 {
		if !utf8.RuneStart(s[len(s)-1]) || s[len(s)-1] >= 0x80 {
			panic(errParse("slice from the end of a non-ASCII chunk"))
		}
		a = len(s) + a
		if a < 0 {
			a = 0
		}
	}
	if b > len(s) {
		b = len(s)
	}
	if b < a {
		return ""
	}
	return s[a:b]
}

func serializeChunks(chunks []chunk, expandTabs bool) string {
	var b []byte
	atTab := false
	for _, ch := range chunks {
		if ch.isStr {
			b = append(b, ch.s...)
			atTab = false
			continue
		}
		switch ch.code {
		case codeCR:
			b = append(b, '\r')
		case codeLF:
			b = append(b, '\n')
		case codeCRLF:
			b = append(b, '\r', '\n')
		case codeHT:
			if expandTabs {
				b = append(b, ' ')
			} else {
				b = append(b, '\t')
			}
		case codeVS:
			if !expandTabs && atTab {
				continue
			}
			b = append(b, ' ')
		default:
			b = utf8.AppendRune(b, rune(ch.code))
		}
		atTab = ch.code == codeHT
	}
	return string(b)
}

func spliceEvents(list []event, start, remove int, items []event) []event {
	end := len(list)
	if start < 0 {
		if -start > end {
			start = 0
		} else {
			start = end + start
		}
	} else if start > end {
		start = end
	}
	if remove < 0 {
		remove = 0
	}
	if start+remove > end {
		remove = end - start
	}
	out := make([]event, 0, len(list)-remove+len(items))
	out = append(out, list[:start]...)
	out = append(out, items...)
	out = append(out, list[start+remove:]...)
	return out
}

func resolveAll(constructs []*construct, events []event, c *tc) []event {
	var called []*resolver
	for _, x := range constructs {
		r := x.resolveAll
		if r == nil {
			continue
		}
		seen := false
		for _, y := range called {
			if y == r {
				seen = true
			}
		}
		if !seen {
			events = r.fn(events, c)
			called = append(called, r)
		}
	}
	return events
}

// preprocess is micromark's preprocess for a whole document (end = true).
func preprocess(value string) []chunk {
	column := 1
	var chunks []chunk
	start := 0
	atCR := false
	if len(value) >= 3 && value[:3] == "\uFEFF" {
		start = 3
	}
	for start < len(value) {
		end := start
		for end < len(value) {
			c := value[end]
			if c == 0 || c == '\t' || c == '\n' || c == '\r' {
				break
			}
			end++
		}
		if end == len(value) {
			if atCR {
				chunks = append(chunks, chunk{code: codeCR})
				atCR = false
			}
			chunks = append(chunks, chunk{s: value[start:], isStr: true})
			break
		}
		c := value[end]
		if c == '\n' && start == end && atCR {
			chunks = append(chunks, chunk{code: codeCRLF})
			atCR = false
		} else {
			if atCR {
				chunks = append(chunks, chunk{code: codeCR})
				atCR = false
			}
			if start < end {
				chunks = append(chunks, chunk{s: value[start:end], isStr: true})
				column += utf16Len(value[start:end])
			}
			switch c {
			case 0:
				chunks = append(chunks, chunk{code: 0xFFFD})
				column++
			case '\t':
				next := ((column + 3) / 4) * 4
				chunks = append(chunks, chunk{code: codeHT})
				for column < next {
					column++
					chunks = append(chunks, chunk{code: codeVS})
				}
				column++
			case '\n':
				chunks = append(chunks, chunk{code: codeLF})
				column = 1
			default:
				atCR = true
				column = 1
			}
		}
		start = end + 1
	}
	if atCR {
		chunks = append(chunks, chunk{code: codeCR})
	}
	chunks = append(chunks, chunk{code: codeEOF})
	return chunks
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

// postprocess runs subtokenize until done.
func postprocess(events []event) []event {
	for {
		var done bool
		events, done = subtokenize(events)
		if done {
			return events
		}
	}
}

// spliceBuffer is micromark-util-subtokenize's SpliceBuffer: a gap buffer (left, and right
// reversed) so that splices near a moving cursor are cheap.
type spliceBuffer struct {
	left, right []event
}

func (b *spliceBuffer) length() int { return len(b.left) + len(b.right) }

func (b *spliceBuffer) get(i int) event {
	if i < len(b.left) {
		return b.left[i]
	}
	return b.right[len(b.right)-i+len(b.left)-1]
}

func (b *spliceBuffer) setCursor(n int) {
	if n == len(b.left) || (n > len(b.left) && len(b.right) == 0) || (n < 0 && len(b.left) == 0) {
		return
	}
	if n < len(b.left) {
		for i := len(b.left) - 1; i >= n; i-- {
			b.right = append(b.right, b.left[i])
		}
		b.left = b.left[:n]
	} else {
		k := len(b.left) + len(b.right) - n
		if k < 0 {
			k = 0
		}
		for i := len(b.right) - 1; i >= k; i-- {
			b.left = append(b.left, b.right[i])
		}
		b.right = b.right[:k]
	}
}

// slice returns the events [start, end).
func (b *spliceBuffer) slice(start, end int) []event {
	out := make([]event, 0, max(end-start, 0))
	for i := start; i < end; i++ {
		out = append(out, b.get(i))
	}
	return out
}

func (b *spliceBuffer) splice(start, deleteCount int, items []event) {
	b.setCursor(start)
	if deleteCount > len(b.right) {
		deleteCount = len(b.right)
	}
	b.right = b.right[:len(b.right)-deleteCount]
	b.left = append(b.left, items...)
}

func (b *spliceBuffer) all() []event {
	out := make([]event, 0, b.length())
	out = append(out, b.left...)
	for i := len(b.right) - 1; i >= 0; i-- {
		out = append(out, b.right[i])
	}
	return out
}

func subtokenize(eventsArray []event) ([]event, bool) {
	jumps := map[int]int{}
	more := false
	events := &spliceBuffer{left: append([]event(nil), eventsArray...)}
	for index := 0; index < events.length(); index++ {
		for {
			j, ok := jumps[index]
			if !ok {
				break
			}
			index = j
		}
		if index >= events.length() {
			break
		}
		ev := events.get(index)
		if index > 0 && ev.tok.typ == tChunkFlow && events.get(index-1).tok.typ == tListItemPrefix {
			subevents := ev.tok.tokenizer.events
			otherIndex := 0
			if otherIndex < len(subevents) && subevents[otherIndex].tok.typ == tLineEndingBlank {
				otherIndex += 2
			}
			if otherIndex < len(subevents) && subevents[otherIndex].tok.typ == tContent {
				for {
					otherIndex++
					if otherIndex >= len(subevents) {
						break
					}
					if subevents[otherIndex].tok.typ == tContent {
						break
					}
					if subevents[otherIndex].tok.typ == tChunkText {
						subevents[otherIndex].tok.isInFirstContentOfListItem = true
						otherIndex++
					}
				}
			}
		}
		if ev.enter {
			if ev.tok.contentType != "" {
				for k, v := range subcontent(events, index) {
					jumps[k] = v
				}
				index = jumps[index]
				more = true
			}
		} else if ev.tok.container {
			otherIndex := index
			lineIndex := -1
			for otherIndex > 0 {
				otherIndex--
				other := events.get(otherIndex)
				if other.tok.typ == tLineEnding || other.tok.typ == tLineEndingBlank {
					if other.enter {
						if lineIndex > 0 {
							events.get(lineIndex).tok.typ = tLineEndingBlank
						}
						other.tok.typ = tLineEnding
						lineIndex = otherIndex
					}
				} else if other.tok.typ == tLinePrefix || other.tok.typ == tListItemIndent {
					// Move past.
				} else {
					break
				}
			}
			if lineIndex > 0 {
				ev.tok.end = events.get(lineIndex).tok.start
				params := []event{ev}
				params = append(params, events.slice(lineIndex, index)...)
				events.splice(lineIndex, index-lineIndex+1, params)
			}
		}
	}
	return events.all(), !more
}

func subcontent(events *spliceBuffer, eventIndex int) map[int]int {
	tok := events.get(eventIndex).tok
	context := events.get(eventIndex).ctx
	startPosition := eventIndex - 1
	var startPositions []int
	tz := tok.tokenizer
	if tz == nil {
		tz = context.parser.create(tok.contentType, &tok.start)
	}
	var jumps [][2]int
	gaps := map[int]int{}
	var previous *token
	current := tok
	adjust := 0
	breaks := []int{0}
	for current != nil {
		for {
			startPosition++
			if events.get(startPosition).tok == current {
				break
			}
		}
		startPositions = append(startPositions, startPosition)
		if current.tokenizer == nil {
			stream := context.sliceStream(current)
			if current.next == nil {
				stream = append(stream, chunk{code: codeEOF})
			}
			if previous != nil {
				tz.defineSkip(current.start)
			}
			if current.isInFirstContentOfListItem {
				tz.gfmTasklistFirstContentOfListItem = true
			}
			tz.write(stream)
			if current.isInFirstContentOfListItem {
				tz.gfmTasklistFirstContentOfListItem = false
			}
		}
		previous = current
		current = current.next
	}
	childEvents := tz.events
	current = tok
	for index := 0; index < len(childEvents); index++ {
		if !childEvents[index].enter && index > 0 && childEvents[index-1].enter &&
			childEvents[index].tok.typ == childEvents[index-1].tok.typ &&
			childEvents[index].tok.start.line != childEvents[index].tok.end.line {
			breaks = append(breaks, index+1)
			current.tokenizer = nil
			current.previous = nil
			current = current.next
		}
	}
	tz.events = nil
	if current != nil {
		current.tokenizer = nil
		current.previous = nil
	} else {
		breaks = breaks[:len(breaks)-1]
	}
	for index := len(breaks) - 1; index >= 0; index-- {
		var slice []event
		if index+1 < len(breaks) {
			slice = childEvents[breaks[index]:breaks[index+1]]
		} else {
			slice = childEvents[breaks[index]:]
		}
		start := startPositions[len(startPositions)-1]
		startPositions = startPositions[:len(startPositions)-1]
		jumps = append(jumps, [2]int{start, start + len(slice) - 1})
		events.splice(start, 2, slice)
	}
	for i, j := 0, len(jumps)-1; i < j; i, j = i+1, j-1 {
		jumps[i], jumps[j] = jumps[j], jumps[i]
	}
	for _, j := range jumps {
		gaps[adjust+j[0]] = adjust + j[1]
		adjust += j[1] - j[0] - 1
	}
	return gaps
}

func (p *parser) create(contentType string, from *point) *tokenizer {
	var initial *construct
	switch contentType {
	case "document":
		initial = documentInitial
	case "flow":
		initial = flowInitialConstruct
	case "content":
		initial = contentInitialConstruct
	case "string":
		initial = stringInitialConstruct
	case "text":
		initial = textInitialConstruct
	default:
		panic(errParse("unknown content type " + contentType))
	}
	t := newTokenizer(p, initial, from)
	t.contentT = contentType
	return t
}

type extension struct {
	document, contentInitial, flowInitial, flow, str, text map[int][]*construct
	attentionMarkers                                       []int
	insideSpan                                             []*resolver
}

// combineExtensions merges syntax extensions (micromark-util-combine-extensions).
func combineInto(all *constructRecord, right map[int][]*construct) {
	if *all == nil {
		*all = constructRecord{}
	}
	// JS objects iterate integer-like keys in ascending order; order of codes does not
	// matter for the result.
	for code, list := range right {
		existing := (*all)[code]
		var before []*construct
		for _, c := range list {
			if c.addAfter {
				existing = append(existing, c)
			} else {
				before = append(before, c)
			}
		}
		(*all)[code] = append(before, existing...)
	}
}

type parseError string

func errParse(s string) parseError { return parseError(s) }
