package options

import (
	"fmt"
	"strings"
	"unicode/utf8"
)

// SyntaxError is a parse error Prettier 3.10.1 reports for the text, exactly as it reports it:
// the parser's message and where it points (src/common/parser-create-error.js createError,
// with the code frame src/main/parse.js handleParseError adds). A port returns it only when
// it is sure Prettier's parser fails there with that message; anything less certain is
// ErrUnsupported.
//
// The position is a byte offset into the text the parser was given (BOM stripped, line ends
// normalized); End is -1 when the error has no end (Babel's errors) and the code frame then
// marks one column.
type SyntaxError struct {
	Message    string
	Start, End int
	// Line and Column are Prettier's loc.start (1-based line, 1-based column in UTF-16
	// units), set by Locate.
	Line, Column int
	// Frame is @babel/code-frame's frame of the text around the error, set by Locate.
	Frame string
}

// NewSyntaxError returns a SyntaxError at a byte offset, without an end.
func NewSyntaxError(message string, start int) *SyntaxError {
	return &SyntaxError{Message: message, Start: start, End: -1}
}

// Error is the error's message as Prettier builds it: "message (line:column)" and the code
// frame on the following lines.
func (e *SyntaxError) Error() string {
	s := fmt.Sprintf("%s (%d:%d)", e.Message, e.Line, e.Column)
	if e.Frame != "" {
		s += "\n" + e.Frame
	}
	return s
}

// Locate sets Line, Column and Frame for text, the text the parser read.
func (e *SyntaxError) Locate(text string) {
	start := position(text, e.Start)
	e.Line, e.Column = start.line, start.column+1
	loc := frameLoc{start: start, end: start, hasEnd: false}
	if e.End >= 0 {
		loc.end = position(text, e.End)
		loc.hasEnd = true
	}
	e.Frame = codeFrameColumns(text, loc)
}

type pos struct{ line, column int } // 1-based line, 0-based column in UTF-16 units

// position is the line and column of a byte offset, lines split as Babel and TypeScript split
// them (and as @babel/code-frame does): "\n", "\r", "\r\n", U+2028 and U+2029.
func position(text string, offset int) pos {
	if offset > len(text) {
		offset = len(text)
	}
	line, col := 1, 0
	for i := 0; i < offset; {
		r, n := utf8.DecodeRuneInString(text[i:])
		switch {
		case r == '\r' && i+1 < len(text) && text[i+1] == '\n' && i+1 < offset:
			line, col = line+1, 0
			n = 2
		case r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029:
			line, col = line+1, 0
		default:
			col += utf16Len(r)
		}
		i += n
	}
	return pos{line, col}
}

func utf16Len(r rune) int {
	if r >= 0x10000 {
		return 2
	}
	return 1
}

type frameLoc struct {
	start, end pos
	hasEnd     bool
}

// splitLines is rawLines.split(/\r\n|[\n\r  ]/).
func splitLines(text string) []string {
	var lines []string
	last := 0
	for i := 0; i < len(text); {
		r, n := utf8.DecodeRuneInString(text[i:])
		if r == '\r' && i+1 < len(text) && text[i+1] == '\n' {
			lines = append(lines, text[last:i])
			i += 2
			last = i
			continue
		}
		if r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 {
			lines = append(lines, text[last:i])
			i += n
			last = i
			continue
		}
		i += n
	}
	return append(lines, text[last:])
}

// codeFrameColumns ports @babel/code-frame's codeFrameColumns (as Prettier 3.10.1 bundles it)
// without highlighting, with the default linesAbove 2 and linesBelow 3 and no message.
func codeFrameColumns(rawLines string, loc frameLoc) string {
	lines := splitLines(rawLines)
	// getMarkerLines
	startLine, startColumn := loc.start.line, loc.start.column
	endLine, endColumn := startLine, startColumn
	if loc.hasEnd {
		endLine, endColumn = loc.end.line, loc.end.column
	}
	const linesAbove, linesBelow = 2, 3
	start := max(startLine-(linesAbove+1), 0)
	end := min(len(lines), endLine+linesBelow)
	type marker struct{ col, n int }
	markerLines := map[int]marker{}
	lineDiff := endLine - startLine
	if lineDiff != 0 {
		for i := 0; i <= lineDiff; i++ {
			lineNumber := i + startLine
			switch {
			case i == 0:
				markerLines[lineNumber] = marker{startColumn, jsLen(lines[lineNumber-1]) - startColumn}
			case i == lineDiff:
				markerLines[lineNumber] = marker{0, endColumn}
			default:
				markerLines[lineNumber] = marker{0, jsLen(lines[lineNumber-1])}
			}
		}
	} else if startColumn == endColumn {
		markerLines[startLine] = marker{startColumn, 0}
	} else {
		markerLines[startLine] = marker{startColumn, endColumn - startColumn}
	}
	numberMaxWidth := len(fmt.Sprint(end))
	var frame []string
	for index, line := range lines[start:end] {
		number := start + 1 + index
		padded := fmt.Sprintf("%*d", numberMaxWidth, number)
		if len(padded) > numberMaxWidth {
			padded = padded[len(padded)-numberMaxWidth:]
		}
		gutter := " " + padded + " |"
		content := ""
		if line != "" {
			content = " " + line
		}
		m, hasMarker := markerLines[number]
		if !hasMarker {
			frame = append(frame, " "+gutter+content)
			continue
		}
		// line.slice(0, column).replace(/[^\t]/g, " "), in UTF-16 units.
		var spacing strings.Builder
		units := 0
		for _, r := range line {
			if units >= m.col {
				break
			}
			w := min(utf16Len(r), m.col-units)
			units += w
			if r == '\t' {
				spacing.WriteByte('\t')
			} else {
				spacing.WriteString(strings.Repeat(" ", w))
			}
		}
		n := m.n
		if n == 0 {
			n = 1
		}
		blankGutter := strings.Map(func(r rune) rune {
			if r >= '0' && r <= '9' {
				return ' '
			}
			return r
		}, gutter)
		markerLine := "\n " + blankGutter + " " + spacing.String() + strings.Repeat("^", n)
		frame = append(frame, ">"+gutter+content+markerLine)
	}
	return strings.Join(frame, "\n")
}

func jsLen(s string) int {
	n := 0
	for _, r := range s {
		n += utf16Len(r)
	}
	return n
}

// CLIMessage is what Prettier's CLI writes to stderr for the error of the file it was given
// as filename (src/cli/format.js handleError, `${filename}: ${String(error)}`, through the
// logger's error(), which starts every line with "[error] "), when colors are off.
func (e *SyntaxError) CLIMessage(filename string) string {
	msg := filename + ": SyntaxError: " + e.Error()
	var b strings.Builder
	b.WriteString("[error] ")
	for _, r := range msg {
		b.WriteRune(r)
		// /^/gm matches after every JavaScript line terminator.
		if r == '\n' || r == '\r' || r == 0x2028 || r == 0x2029 {
			b.WriteString("[error] ")
		}
	}
	b.WriteString("\n")
	return b.String()
}
