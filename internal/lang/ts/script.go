package ts

import "strings"

// ScriptOf is the code of a file as TS: the file itself, or only the `<script>` blocks of a
// `.vue`/`.svelte`/`.astro` component. Text outside scripts becomes blank lines so reported
// line numbers stay right.
func ScriptOf(path, text string) string {
	if !isSFC(path) {
		return text
	}
	var out strings.Builder
	rest := text
	for {
		open := strings.Index(rest, "<script")
		if open < 0 {
			break
		}
		out.WriteString(strings.Repeat("\n", strings.Count(rest[:open], "\n")))
		afterOpen := rest[open:]
		tagEnd := strings.Index(afterOpen, ">")
		if tagEnd < 0 {
			break
		}
		out.WriteString(strings.Repeat("\n", strings.Count(afterOpen[:tagEnd+1], "\n")))
		body := afterOpen[tagEnd+1:]
		closeAt := strings.Index(body, "</script>")
		if closeAt < 0 {
			closeAt = len(body)
		}
		out.WriteString(body[:closeAt])
		// Two blocks on one line (`<script>a</script><script>b</script>`) must not glue their
		// bodies together, and a newline here would push every later block down a line: a space
		// keeps them apart on the line they are already on.
		if !strings.HasSuffix(body[:closeAt], "\n") {
			out.WriteByte(' ')
		}
		rest = strings.TrimPrefix(body[closeAt:], "</script>")
	}
	return out.String()
}

func isSFC(path string) bool { return hasSuffix(path, ".vue", ".svelte", ".astro") }

// loc counts the lines of code of TS/JS text: lines that are neither blank nor a comment. A
// `/*` block opens only at the start of a line (a `/*` after code, or inside a string, is not
// looked for, because a wrong guess would turn the rest of the file into a comment), and every
// line up to the `*/` is a comment, with or without a leading `*`; code after the `*/` still
// counts. `analyze`, `map` and `gate`'s size check all count with it, so a unit's size means
// the same everywhere.
func loc(text string) int {
	prefixes := []string{"//", "/*", "* ", "*/"}
	inBlock := false
	count := 0
	for _, raw := range splitLines(text) {
		line := strings.TrimSpace(raw)
		// Drop the blocks at the start of what is left: `*/ /* b */ code` leaves `code`.
		for {
			if inBlock {
				end := strings.Index(line, "*/")
				if end < 0 {
					line = ""
					break
				}
				inBlock = false
				line = strings.TrimSpace(line[end+2:])
			} else if rest, ok := strings.CutPrefix(line, "/*"); ok {
				inBlock = true
				line = rest
			} else {
				break
			}
		}
		if line == "" {
			continue
		}
		comment := false
		for _, c := range prefixes {
			if strings.HasPrefix(line, c) || line == strings.TrimRight(c, " ") {
				comment = true
				break
			}
		}
		if !comment {
			count++
		}
	}
	return count
}

// splitLines splits like Rust's `str::lines`: on `\n`, with a trailing `\r` removed, and no
// empty last element for a final newline.
func splitLines(text string) []string {
	if text == "" {
		return nil
	}
	lines := strings.Split(text, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	for i, l := range lines {
		lines[i] = strings.TrimSuffix(l, "\r")
	}
	return lines
}
