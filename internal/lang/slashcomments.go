package lang

import "strings"

// WithoutSlashComments is text with its `//` and `/* */` comments removed, for reading a Gradle
// build script (rust-anything's `syntax::without_slash_comments`). A quoted string keeps what
// it holds (`"https://..."`, `"META-INF/*"`), and a `/*` inside a `//` comment opens nothing:
// the comment ends with its line, which stays.
func WithoutSlashComments(text string) string {
	var out strings.Builder
	out.Grow(len(text))
	runes := []rune(text)
	var quote rune
	for i := 0; i < len(runes); i++ {
		c := runes[i]
		next := rune(0)
		if i+1 < len(runes) {
			next = runes[i+1]
		}
		switch {
		case quote != 0:
			out.WriteRune(c)
			if c == '\\' && i+1 < len(runes) {
				i++
				out.WriteRune(runes[i])
			} else if c == quote || c == '\n' {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
			out.WriteRune(c)
		case c == '/' && next == '*':
			i += 2
			last := ' '
			for ; i < len(runes); i++ {
				if last == '*' && runes[i] == '/' {
					break
				}
				last = runes[i]
			}
		case c == '/' && next == '/':
			i += 2
			for ; i < len(runes); i++ {
				if runes[i] == '\n' {
					out.WriteRune('\n')
					break
				}
			}
		default:
			out.WriteRune(c)
		}
	}
	return out.String()
}
