// Package block is the text `enable` puts into an original source file and takes out again.
//
// It is a package of its own, with no dependency on the rest of go-anything, because two other
// areas need the same two facts: `recording` hashes a unit's files as the original wrote them
// (so an enabled unit is not "changed since record"), and `harness` sets the unit's switch when
// it runs the original. Both ask this package instead of copying the rules.
//
// A block is a run of whole lines, from a start line to an end line, each naming the port module:
//
//	# >>> go-anything: textkit-go is on. `go-anything disable go/textkit-go` removes this block.
//	...
//	# <<< go-anything: textkit-go
//
// Remove cuts exactly those lines, and Insert is built so that cutting them gives the file back
// byte for byte, including a file without a final newline (the newline Insert adds is marked on
// the start line) and a file with CRLF line endings (the block's own lines end in LF, and nothing
// else is touched).
package block

import (
	"strings"

	"github.com/boracomet/go-anything/internal/core"
)

const (
	// Start and End open and close a block's marker lines.
	Start = ">>> go-anything:"
	End   = "<<< go-anything:"
	// EOFNote ends the start line of a block that put a newline at the end of a file that had
	// none, so Remove knows to take that newline out too.
	EOFNote = " (newline added)"
)

// Lang says where a block goes: before a Python file's `if __name__ == "__main__":`, or after
// a JS file's shebang and "use strict".
type Lang int

const (
	Python Lang = iota
	JS
)

// KillSwitch is `GO_ANYTHING_UNIT_<NAME>`, the variable that sends one unit back to the original
// for one run: NAME is the module name without `-go`, upper case, other characters as `_`.
func KillSwitch(module string) string {
	return core.EnvUnitPrefix + strings.ToUpper(Ident(strings.TrimSuffix(module, core.ModuleSuffix)))
}

// Ident is a name as a source identifier: ASCII letters and digits lower-cased, anything else `_`.
func Ident(name string) string {
	var b strings.Builder
	for _, c := range name {
		switch {
		case c >= 'a' && c <= 'z', c >= '0' && c <= '9':
			b.WriteRune(c)
		case c >= 'A' && c <= 'Z':
			b.WriteRune(c + ('a' - 'A'))
		default:
			b.WriteByte('_')
		}
	}
	return b.String()
}

// Find is the byte range of the module's block in text, from the start of its first line to the
// end of its last, and whether that block put a newline at the end of the file.
func Find(text, module string) (start, end int, added, ok bool) {
	startTag := Start + " " + module + " is on."
	endTag := End + " " + module
	found := false
	for i := 0; i < len(text) || i == 0; {
		line := text[i:]
		if nl := strings.IndexByte(line, '\n'); nl >= 0 {
			line = line[:nl]
		}
		switch {
		case !found && strings.Contains(line, startTag):
			start, added, found = i, strings.HasSuffix(line, EOFNote), true
		case found && strings.HasSuffix(strings.TrimRight(line, " \t\r\n\v\f"), endTag):
			end = min(i+len(line)+1, len(text))
			return start, end, added, true
		}
		next := strings.IndexByte(text[i:], '\n')
		if next < 0 {
			break
		}
		i += next + 1
	}
	return 0, 0, false, false
}

// Remove is text without the module's block, and false when there is none. Removing the blocks of
// several modules in the reverse order they were added gives the file back byte for byte.
func Remove(text, module string) (string, bool) {
	start, end, added, ok := Find(text, module)
	if !ok {
		return "", false
	}
	if added && end == len(text) && start > 0 {
		return text[:start-1], true
	}
	rest := text[end:]
	next, _, _ := strings.Cut(rest, "\n")
	// The block that added the newline sat before another block's: that block now ends the file's
	// own last line, so it takes the note over.
	if added && strings.Contains(next, Start) && !strings.HasSuffix(next, EOFNote) {
		return text[:start] + next + EOFNote + rest[len(next):], true
	}
	return text[:start] + rest, true
}

// Insert puts the block on lines of its own: in Python before a top-level
// `if __name__ == "__main__":` (else at the end, after every `def`), in JS after a shebang and
// "use strict", where hoisted function declarations can already be rebound.
func Insert(text, blk string, lang Lang) string {
	at := len(text)
	for _, i := range lineStarts(text) {
		line := text[i:]
		if lang == Python {
			if strings.HasPrefix(line, `if __name__ == "__main__"`) || strings.HasPrefix(line, `if __name__ == '__main__'`) {
				at = i
				break
			}
			continue
		}
		first, _, _ := strings.Cut(line, "\n")
		switch strings.TrimSpace(first) {
		case "'use strict'", `"use strict"`, "'use strict';", `"use strict";`:
			continue
		}
		if strings.HasPrefix(strings.TrimSpace(first), "#!") {
			continue
		}
		at = i
		break
	}
	return InsertAt(text, blk, at)
}

// InsertAt puts the block on lines of its own at the byte offset at, the start of a line or the
// end of the text (a language that knows its own place for the block: PowerShell's after the
// last function). Remove gives text back byte for byte.
func InsertAt(text, blk string, at int) string {
	var b strings.Builder
	b.Grow(len(text) + len(blk) + 1)
	b.WriteString(text[:at])
	if at == len(text) && text != "" && !strings.HasSuffix(text, "\n") {
		b.WriteByte('\n')
		first, rest, _ := strings.Cut(blk, "\n")
		b.WriteString(first)
		b.WriteString(EOFNote)
		b.WriteByte('\n')
		b.WriteString(rest)
	} else {
		b.WriteString(blk)
	}
	b.WriteString(text[at:])
	return b.String()
}

// lineStarts are the offsets where a line begins, leaving out the end of a final newline.
func lineStarts(text string) []int {
	var out []int
	for i := 0; i < len(text); {
		out = append(out, i)
		next := strings.IndexByte(text[i:], '\n')
		if next < 0 {
			break
		}
		i += next + 1
	}
	return out
}

// Original is text as the original wrote it: without any block `enable` put there, this unit's
// or another's whose file it imports, so switching a unit on or off never makes a recording look
// stale. The last block goes first, as `disable` in the reverse order of `enable` does.
func Original(text string) string {
	for {
		owner, ok := lastOwner(text)
		if !ok {
			return text
		}
		restored, ok := Remove(text, owner)
		if !ok {
			return text
		}
		text = restored
	}
}

// lastOwner is the module whose block starts last in text.
func lastOwner(text string) (string, bool) {
	lines := strings.Split(text, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		at := strings.Index(lines[i], Start+" ")
		if at < 0 {
			continue
		}
		after := lines[i][at+len(Start)+1:]
		if owner, _, ok := strings.Cut(after, " is on."); ok {
			return owner, true
		}
	}
	return "", false
}

// Has reports whether text holds the module's block.
func Has(text, module string) bool {
	_, _, _, ok := Find(text, module)
	return ok
}
