package syntax

import (
	"strings"
	"unicode"
)

// powerShellCodeLines counts the lines of PowerShell that hold code outside its comments: a
// `<#` block runs to its `#>`, on the same line or a later one, and a `#` runs to the end of the
// line (rust-anything's `code_lines` for PowerShell).
func powerShellCodeLines(text string, comment []string) int {
	inBlock := false
	var quote rune
	n := 0
	for _, raw := range strings.Split(text, "\n") {
		if isCode(strings.TrimSpace(PowerShellOutside(raw, &inBlock, &quote)), comment) {
			n++
		}
	}
	return n
}

// PowerShellOutside is the part of a PowerShell line outside its comments (rust-anything's
// `powershell_outside`): a `<#` block runs to its `#>`, across lines or on the same one, and a
// `#` runs to the end of the line, trailing code included. Quoted strings are kept as written
// and scanned first, so a delimiter inside one does not open a block. A comment opens only at a
// token boundary (the line's start, whitespace, an expression terminator or a closing quote), so
// `foo<#bar` and `foo#bar` stay text. A `--%` stop-parsing token at a boundary makes the rest
// of the line literal: its quotes, comments and delimiters change no state. inBlock and quote
// carry the open block and string from one line to the next.
func PowerShellOutside(line string, inBlock *bool, quote *rune) string {
	var out strings.Builder
	r := []rune(line)
	boundary := true
	for i := 0; i < len(r); i++ {
		c := r[i]
		peek := rune(0)
		if i+1 < len(r) {
			peek = r[i+1]
		}
		if *inBlock {
			if c == '#' && peek == '>' {
				i++
				*inBlock = false
				out.WriteRune(' ')
				boundary = true
			}
			continue
		}
		if q := *quote; q != 0 {
			out.WriteRune(c)
			switch {
			case q == '\'' && c == '\'':
				if peek == '\'' {
					i++
					out.WriteRune(r[i])
				} else {
					*quote = 0
					boundary = true
				}
			case q == '"' && c == '`':
				if i+1 < len(r) {
					i++
					out.WriteRune(r[i])
				}
			case q == '"' && c == '"':
				*quote = 0
				boundary = true
			}
			continue
		}
		if c == '`' {
			out.WriteRune(c)
			if i+1 < len(r) {
				i++
				out.WriteRune(r[i])
			}
			boundary = false
			continue
		}
		if c == '-' && boundary && i+2 < len(r) && r[i+1] == '-' && r[i+2] == '%' {
			out.WriteString(string(r[i:]))
			break
		}
		if c == '#' && boundary {
			break
		}
		if c == '<' && boundary && peek == '#' {
			i++
			*inBlock = true
			out.WriteRune(' ')
			boundary = true
			continue
		}
		if c == '\'' || c == '"' {
			*quote = c
			boundary = false
			out.WriteRune(c)
			continue
		}
		out.WriteRune(c)
		boundary = unicode.IsSpace(c) || strings.ContainsRune(";|(){}=,&:", c)
	}
	return out.String()
}
