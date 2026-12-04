package doc

import (
	"math"
	"strings"
)

// src/document/printer/printer.js, indent.js, print-result.js and trim-indentation.js.

// Options are the printer's options.
type Options struct {
	PrintWidth int
	TabWidth   int
	UseTabs    bool
	// EndOfLine is "\n", "\r\n" or "\r".
	EndOfLine string
}

type mode uint8

const (
	modeBreak mode = iota + 1
	modeFlat
)

type indentCmdKind uint8

const (
	indentCmdIndent indentCmdKind = iota
	indentCmdDedent
	indentCmdWidth
	indentCmdString
)

type indentCmd struct {
	kind  indentCmdKind
	width int
	str   string
}

type indentation struct {
	value  string
	length int
	queue  []indentCmd
	root   *indentation
}

var rootIndent = func() *indentation {
	r := &indentation{}
	r.root = r
	return r
}()

func generateIndent(ind *indentation, cmd indentCmd, o *Options) *indentation {
	var queue []indentCmd
	if cmd.kind == indentCmdDedent {
		if len(ind.queue) > 0 {
			queue = ind.queue[: len(ind.queue)-1 : len(ind.queue)-1]
		}
	} else {
		queue = make([]indentCmd, len(ind.queue)+1)
		copy(queue, ind.queue)
		queue[len(ind.queue)] = cmd
	}
	var value strings.Builder
	length, lastTabs, lastSpaces := 0, 0, 0
	addTabs := func(n int) {
		value.WriteString(strings.Repeat("\t", n))
		length += o.TabWidth * n
	}
	addSpaces := func(n int) {
		value.WriteString(strings.Repeat(" ", n))
		length += n
	}
	resetLast := func() { lastTabs, lastSpaces = 0, 0 }
	flushTabs := func() {
		if lastTabs > 0 {
			addTabs(lastTabs)
		}
		resetLast()
	}
	flushSpaces := func() {
		if lastSpaces > 0 {
			addSpaces(lastSpaces)
		}
		resetLast()
	}
	flush := func() {
		if o.UseTabs {
			flushTabs()
		} else {
			flushSpaces()
		}
	}
	for _, c := range queue {
		switch c.kind {
		case indentCmdIndent:
			flush()
			if o.UseTabs {
				addTabs(1)
			} else {
				addSpaces(o.TabWidth)
			}
		case indentCmdString:
			flush()
			value.WriteString(c.str)
			length += utf16Len(c.str)
		case indentCmdWidth:
			lastTabs++
			lastSpaces += c.width
		}
	}
	flushSpaces()
	return &indentation{value: value.String(), length: length, queue: queue, root: ind.root}
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r >= 0x10000 {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func makeIndent(ind *indentation, o *Options) *indentation {
	return generateIndent(ind, indentCmd{kind: indentCmdIndent}, o)
}

func makeAlign(ind *indentation, a *Align, o *Options) *indentation {
	switch a.Kind {
	case AlignRoot:
		c := *ind
		c.root = ind
		return &c
	case AlignDedentToRoot:
		return ind.root
	case AlignString:
		if a.S == "" {
			return ind
		}
		return generateIndent(ind, indentCmd{kind: indentCmdString, str: a.S}, o)
	}
	if a.N == 0 {
		return ind
	}
	if a.N < 0 {
		return generateIndent(ind, indentCmd{kind: indentCmdDedent}, o)
	}
	return generateIndent(ind, indentCmd{kind: indentCmdWidth, width: a.N}, o)
}

type command struct {
	ind  *indentation
	mode mode
	doc  Doc
}

// fillRest is a fill whose first Offset parts are printed (DOC_FILL_PRINTED_LENGTH).
type fillRest struct {
	fill   *Fill
	offset int
}

func trailingIndentLen(s string) int {
	n := 0
	for i := len(s) - 1; i >= 0; i-- {
		if s[i] == ' ' || s[i] == '\t' {
			n++
		} else {
			break
		}
	}
	return n
}

func fits(next command, rest []command, width float64, hasLineSuffix bool, groupModeMap map[*GroupID]mode, mustBeFlat bool) bool {
	if math.IsInf(width, 1) {
		return true
	}
	restIdx := len(rest)
	hasPendingSpace := false
	cmds := []command{next}
	var out []byte
	for width >= 0 {
		if len(cmds) == 0 {
			if restIdx == 0 {
				return true
			}
			restIdx--
			cmds = append(cmds, rest[restIdx])
			continue
		}
		c := cmds[len(cmds)-1]
		cmds = cmds[:len(cmds)-1]
		m := c.mode
		switch d := c.doc.(type) {
		case nil:
		case string:
			if d != "" {
				if hasPendingSpace {
					out = append(out, ' ')
					width--
					hasPendingSpace = false
				}
				out = append(out, d...)
				width -= float64(StringWidth(d))
			}
		case []Doc:
			for i := len(d) - 1; i >= 0; i-- {
				cmds = append(cmds, command{mode: m, doc: d[i]})
			}
		case *Fill:
			for i := len(d.Parts) - 1; i >= 0; i-- {
				cmds = append(cmds, command{mode: m, doc: d.Parts[i]})
			}
		case fillRest:
			for i := len(d.fill.Parts) - 1; i >= d.offset; i-- {
				cmds = append(cmds, command{mode: m, doc: d.fill.Parts[i]})
			}
		case *Indent:
			cmds = append(cmds, command{mode: m, doc: d.Contents})
		case *Align:
			cmds = append(cmds, command{mode: m, doc: d.Contents})
		case *IndentIfBreak:
			cmds = append(cmds, command{mode: m, doc: d.Contents})
		case *Label:
			cmds = append(cmds, command{mode: m, doc: d.Contents})
		case *Group:
			if mustBeFlat && d.Break {
				return false
			}
			gm := m
			if d.Break {
				gm = modeBreak
			}
			contents := d.Contents
			if d.ExpandedStates != nil && gm == modeBreak {
				contents = d.ExpandedStates[len(d.ExpandedStates)-1]
			}
			cmds = append(cmds, command{mode: gm, doc: contents})
		case *IfBreak:
			gm := m
			if d.GroupID != nil {
				gm = groupModeMap[d.GroupID]
				if gm == 0 {
					gm = modeFlat
				}
			}
			contents := d.FlatContents
			if gm == modeBreak {
				contents = d.BreakContents
			}
			if contents != nil {
				cmds = append(cmds, command{mode: m, doc: contents})
			}
		case *Line:
			if m == modeBreak || d.Hard {
				return true
			}
			if !d.Soft {
				hasPendingSpace = true
			}
		case *LineSuffix:
			hasLineSuffix = true
		case singleton:
			switch d {
			case trimKind:
				n := trailingIndentLen(string(out))
				out = out[:len(out)-n]
				width += float64(n)
			case lineSuffixBoundaryKind:
				if hasLineSuffix {
					return false
				}
			}
		}
	}
	return false
}

// PrintDocToString is printDocToString without cursor support: it returns the text.
func PrintDocToString(d Doc, o Options) string {
	groupModeMap := map[*GroupID]mode{}
	width := float64(o.PrintWidth)
	newLine := o.EndOfLine
	if newLine == "" {
		newLine = "\n"
	}
	position := 0
	cmds := []command{{ind: rootIndent, mode: modeBreak, doc: d}}
	shouldRemeasure := false
	var lineSuffix []command
	var out strings.Builder
	var unsettled []byte

	PropagateBreaks(d)

	trim := func() int {
		n := trailingIndentLen(string(unsettled))
		unsettled = unsettled[:len(unsettled)-n]
		out.Write(unsettled)
		unsettled = unsettled[:0]
		return n
	}

	for len(cmds) > 0 {
		c := cmds[len(cmds)-1]
		cmds = cmds[:len(cmds)-1]
		ind, m := c.ind, c.mode
		switch d := c.doc.(type) {
		case nil:
		case string:
			formatted := d
			if newLine != "\n" {
				formatted = strings.ReplaceAll(d, "\n", newLine)
			}
			if formatted != "" {
				unsettled = append(unsettled, formatted...)
				if len(cmds) > 0 {
					position += StringWidth(formatted)
				}
			}
		case []Doc:
			for i := len(d) - 1; i >= 0; i-- {
				cmds = append(cmds, command{ind, m, d[i]})
			}
		case *Indent:
			cmds = append(cmds, command{makeIndent(ind, &o), m, d.Contents})
		case *Align:
			cmds = append(cmds, command{makeAlign(ind, d, &o), m, d.Contents})
		case *Group:
			var next command
			switch {
			case m == modeFlat && !shouldRemeasure:
				nm := modeFlat
				if d.Break {
					nm = modeBreak
				}
				next = command{ind, nm, d.Contents}
			default:
				shouldRemeasure = false
				remaining := width - float64(position)
				hasLS := len(lineSuffix) > 0
				flat := command{ind, modeFlat, d.Contents}
				if !d.Break && fits(flat, cmds, remaining, hasLS, groupModeMap, false) {
					next = flat
				} else if d.ExpandedStates == nil {
					next = command{ind, modeBreak, d.Contents}
				} else {
					found := false
					if !d.Break {
						for i := 1; i < len(d.ExpandedStates)-1; i++ {
							fc := command{ind, modeFlat, d.ExpandedStates[i]}
							if fits(fc, cmds, remaining, hasLS, groupModeMap, false) {
								next = fc
								found = true
								break
							}
						}
					}
					if !found {
						next = command{ind, modeBreak, d.ExpandedStates[len(d.ExpandedStates)-1]}
					}
				}
			}
			cmds = append(cmds, next)
			if d.ID != nil {
				groupModeMap[d.ID] = next.mode
			}
		case *Fill:
			cmds = printFill(cmds, ind, m, d, 0, width-float64(position), len(lineSuffix) > 0, groupModeMap)
		case fillRest:
			cmds = printFill(cmds, ind, m, d.fill, d.offset, width-float64(position), len(lineSuffix) > 0, groupModeMap)
		case *IfBreak:
			gm := m
			if d.GroupID != nil {
				gm = groupModeMap[d.GroupID]
			}
			if gm == modeBreak && d.BreakContents != nil {
				cmds = append(cmds, command{ind, m, d.BreakContents})
			}
			if gm == modeFlat && d.FlatContents != nil {
				cmds = append(cmds, command{ind, m, d.FlatContents})
			}
		case *IndentIfBreak:
			gm := m
			if d.GroupID != nil {
				gm = groupModeMap[d.GroupID]
			}
			if gm == modeBreak {
				var bc Doc = &Indent{Contents: d.Contents}
				if d.Negate {
					bc = d.Contents
				}
				cmds = append(cmds, command{ind, m, bc})
			}
			if gm == modeFlat {
				var fc Doc = d.Contents
				if d.Negate {
					fc = &Indent{Contents: d.Contents}
				}
				cmds = append(cmds, command{ind, m, fc})
			}
		case *LineSuffix:
			lineSuffix = append(lineSuffix, command{ind, m, d.Contents})
		case *Label:
			cmds = append(cmds, command{ind, m, d.Contents})
		case *Line:
			handled := false
			if m == modeFlat {
				if !d.Hard {
					if !d.Soft {
						unsettled = append(unsettled, ' ')
						position++
					}
					handled = true
				} else {
					shouldRemeasure = true
				}
			}
			if !handled {
				if len(lineSuffix) > 0 {
					cmds = append(cmds, command{ind, m, d})
					for i := len(lineSuffix) - 1; i >= 0; i-- {
						cmds = append(cmds, lineSuffix[i])
					}
					lineSuffix = lineSuffix[:0]
					break
				}
				if d.Literal {
					unsettled = append(unsettled, newLine...)
					position = 0
					if ind.root != nil {
						if ind.root.value != "" {
							unsettled = append(unsettled, ind.root.value...)
						}
						position = ind.root.length
					}
				} else {
					trim()
					unsettled = append(unsettled, newLine...)
					unsettled = append(unsettled, ind.value...)
					position = ind.length
				}
			}
		case singleton:
			switch d {
			case trimKind:
				position -= trim()
			case lineSuffixBoundaryKind:
				if len(lineSuffix) > 0 {
					cmds = append(cmds, command{ind, m, HardlineWithoutBreakParent})
				}
			}
		}
		if len(cmds) == 0 && len(lineSuffix) > 0 {
			for i := len(lineSuffix) - 1; i >= 0; i-- {
				cmds = append(cmds, lineSuffix[i])
			}
			lineSuffix = lineSuffix[:0]
		}
	}
	out.Write(unsettled)
	return out.String()
}

func printFill(cmds []command, ind *indentation, m mode, f *Fill, offset int, remaining float64, hasLS bool, gmm map[*GroupID]mode) []command {
	parts := f.Parts
	length := len(parts) - offset
	if length <= 0 {
		return cmds
	}
	content := parts[offset]
	contentFlat := command{ind, modeFlat, content}
	contentBreak := command{ind, modeBreak, content}
	contentFits := fits(contentFlat, nil, remaining, hasLS, gmm, true)
	if length == 1 {
		if contentFits {
			return append(cmds, contentFlat)
		}
		return append(cmds, contentBreak)
	}
	ws := parts[offset+1]
	wsFlat := command{ind, modeFlat, ws}
	wsBreak := command{ind, modeBreak, ws}
	if length == 2 {
		if contentFits {
			return append(cmds, wsFlat, contentFlat)
		}
		return append(cmds, wsBreak, contentBreak)
	}
	second := parts[offset+2]
	rest := command{ind, m, fillRest{fill: f, offset: offset + 2}}
	both := command{ind, modeFlat, []Doc{content, ws, second}}
	bothFit := fits(both, nil, remaining, hasLS, gmm, true)
	cmds = append(cmds, rest)
	switch {
	case bothFit:
		cmds = append(cmds, wsFlat, contentFlat)
	case contentFits:
		cmds = append(cmds, wsBreak, contentFlat)
	default:
		cmds = append(cmds, wsBreak, contentBreak)
	}
	return cmds
}
