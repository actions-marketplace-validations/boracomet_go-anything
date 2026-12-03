package lift

import "strings"

// withoutComments is Go source with its comments blanked (strings are kept), so a scan reads
// code and not prose. Line numbers are kept.
func withoutComments(src string) string { return blanked(src, true) }

// codeOnly is Go source with its comments and the text of its string literals blanked.
func codeOnly(src string) string { return blanked(src, false) }

// blanked is rust-anything's `blanked`, for Go's lexical rules: `//` and `/* */` comments (not
// nested), interpreted strings, raw strings in backquotes (which span lines) and rune literals,
// where a quote does not open a string.
func blanked(src string, keepStrings bool) string {
	var out strings.Builder
	n := len(src)
	for i := 0; i < n; {
		c := src[i]
		switch {
		case c == '/' && i+1 < n && src[i+1] == '/':
			for i < n && src[i] != '\n' {
				i++
			}
		case c == '/' && i+1 < n && src[i+1] == '*':
			i += 2
			for i < n && !(src[i] == '*' && i+1 < n && src[i+1] == '/') {
				if src[i] == '\n' {
					out.WriteByte('\n')
				}
				i++
			}
			i = min(i+2, n)
		case c == '"' || c == '\'':
			j := i + 1
			for j < n && src[j] != c && src[j] != '\n' {
				if src[j] == '\\' && j+1 < n {
					j++
				}
				j++
			}
			if j < n && src[j] == c {
				j++
			}
			if keepStrings || c == '\'' {
				out.WriteString(src[i:j])
			} else {
				out.WriteByte('"')
				if j-i >= 2 && src[j-1] == '"' {
					out.WriteByte('"')
				}
			}
			i = j
		case c == '`':
			j := strings.IndexByte(src[i+1:], '`')
			end := n
			if j >= 0 {
				end = i + 1 + j + 1
			}
			if keepStrings {
				out.WriteString(src[i:end])
			} else {
				out.WriteString(strings.Repeat("\n", strings.Count(src[i:end], "\n")))
				out.WriteString(`""`)
			}
			i = end
		default:
			out.WriteByte(c)
			i++
		}
	}
	return out.String()
}
