// Port of Prettier 3.10.1 src/language-js/utilities/strip-comments.js and
// src/utilities/replace-non-line-breaks-with-space.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package printer

import (
	"strings"
	"unicode/utf8"
)

// stripComments is strip-comments.js stripComments(options): the original text with every
// comment's non-line-break characters replaced by spaces (one space per UTF-16 code unit, as
// in JavaScript, so that the byte offsets of the result differ only inside comments).
// Cached on the printer.
func (p *printer) stripComments() string {
	text := p.text
	if p.strippedDone {
		return p.stripped
	}
	var b strings.Builder
	prev := 0
	for _, c := range p.comments {
		start, end := locStart(c), locEnd(c)
		b.WriteString(text[prev:start])
		b.WriteString(replaceNonLineBreaksWithSpace(text[start:end]))
		prev = end
	}
	b.WriteString(text[prev:])
	s := b.String()
	p.stripped, p.strippedDone = s, true
	return s
}

// replaceNonLineBreaksWithSpace replaces every character but \r and \n by a space. Bytes are
// kept one for one (a multi-byte character becomes as many spaces as it has bytes) so the
// result stays aligned with the original text's byte offsets.
func replaceNonLineBreaksWithSpace(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if r == '\n' || r == '\r' {
			b.WriteRune(r)
		} else {
			b.WriteString(strings.Repeat(" ", size))
		}
		i += size
	}
	return b.String()
}
