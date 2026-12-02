package setup

import (
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"

	"github.com/pelletier/go-toml/v2"
)

// codexServer is `[mcp_servers.go-anything]` in Codex's config.toml, keeping the rest of the file
// as it is: comments, order and spacing. rust-anything edits the document with toml_edit, which
// keeps formatting; Go has no such library in this module, so the file is parsed once to check it
// and to read the entry, and the entry's own text (its table, its subtables, or a key written
// inline or dotted) is cut out and written again where it was.
func codexServer(a Agent, path string, run Launcher, opts Options) (Change, error) {
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return Change{}, fmt.Errorf("reading %s: %w", path, err)
	}
	text := string(data)
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return Change{}, fmt.Errorf("%s is not valid TOML; fix it or add the server by hand", path)
	}
	var existing map[string]any
	had := false
	if v, ok := doc["mcp_servers"]; ok {
		servers, ok := v.(map[string]any)
		if !ok {
			return Change{}, fmt.Errorf("`mcp_servers` in %s is not a table", path)
		}
		if e, ok := servers[Name]; ok {
			had = true
			existing, _ = e.(map[string]any)
		}
	}
	spans := entrySpans(text)
	var action, out string
	switch {
	case opts.Remove && had:
		action, out = "removed", splice(text, spans, "")
	case opts.Remove:
		action, out = "absent", text
	case had && codexSame(existing, run):
		action, out = "unchanged", text
	default:
		action = "added"
		if had {
			action = "updated"
		}
		out = splice(text, spans, codexSection(existing, run))
	}
	return finish(a, path, action, out, opts)
}

func codexSame(entry map[string]any, run Launcher) bool {
	if entry == nil || entry["command"] != run.Command {
		return false
	}
	if _, url := entry["url"]; url {
		return false
	}
	args, ok := entry["args"].([]any)
	if !ok || len(args) != len(run.Args) {
		return false
	}
	for i, v := range args {
		if v != run.Args[i] {
			return false
		}
	}
	return true
}

// codexSection is the entry as a table: command and args first, then every other key the entry
// had, written by the TOML encoder.
func codexSection(existing map[string]any, run Launcher) string {
	var b strings.Builder
	b.WriteString("[mcp_servers." + Name + "]\n")
	b.WriteString("command = " + tomlString(run.Command) + "\n")
	quoted := make([]string, len(run.Args))
	for i, arg := range run.Args {
		quoted[i] = tomlString(arg)
	}
	b.WriteString("args = [" + strings.Join(quoted, ", ") + "]\n")
	rest := map[string]any{}
	for k, v := range existing {
		if k != "command" && k != "args" && k != "url" {
			rest[k] = v
		}
	}
	if len(rest) > 0 {
		enc, err := toml.Marshal(map[string]any{"mcp_servers": map[string]any{Name: rest}})
		if err == nil {
			for _, line := range strings.SplitAfter(string(enc), "\n") {
				switch strings.TrimSpace(line) {
				case "[mcp_servers]", "[mcp_servers." + Name + "]":
					continue
				}
				b.WriteString(line)
			}
		}
	}
	return b.String()
}

func tomlString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteRune(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r == '\t':
			b.WriteString(`\t`)
		case r < 0x20 || r == 0x7f:
			b.WriteString(`\u` + fmt.Sprintf("%04X", r))
		default:
			b.WriteRune(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// span is a byte range of the file.
type span struct {
	start, end int
	header     bool // a table section, not a key
}

// splice removes the spans and writes section where the first one was (at the end when there is
// none and section is not empty).
func splice(text string, spans []span, section string) string {
	// A section replaces a table in place. A key written inline or dotted sits among the keys of
	// its parent table, where a table header would swallow the keys after it: the section goes at
	// the end of the file instead.
	if len(spans) > 0 && !spans[0].header && section != "" {
		text = splice(text, spans, "")
		spans = nil
	}
	if len(spans) == 0 {
		if section == "" {
			return text
		}
		if text != "" {
			if !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			text += "\n"
		}
		return text + section
	}
	var b strings.Builder
	pos := 0
	for i, s := range spans {
		b.WriteString(text[pos:s.start])
		if i == 0 && section != "" {
			b.WriteString(section)
			if s.end < len(text) {
				b.WriteString("\n")
			}
		}
		pos = s.end
	}
	b.WriteString(text[pos:])
	return b.String()
}

// entrySpans finds the text of every part of the `mcp_servers.go-anything` entry: its table and
// the tables below it, from the header to the next header, and each key that is written inline
// or dotted (`go-anything = {...}` in `[mcp_servers]`, `mcp_servers.go-anything.command = ...`).
func entrySpans(text string) []span {
	prefix := []string{"mcp_servers", Name}
	var spans []span
	var table []string
	var item *span // the header section or key being read
	itemIsHeader := false
	closeItem := func(end int) {
		if item != nil {
			item.end = end
			spans = append(spans, *item)
			item = nil
		}
	}
	state := tomlState{}
	pos := 0
	for pos < len(text) {
		lineEnd := strings.IndexByte(text[pos:], '\n')
		next := len(text)
		if lineEnd >= 0 {
			next = pos + lineEnd + 1
		}
		line := text[pos:next]
		if state.clean() {
			trimmed := strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(trimmed, "["):
				if itemIsHeader {
					closeItem(pos)
				}
				path, _ := parseKey(strings.TrimLeft(trimmed, "["))
				table = path
				if hasPrefix(path, prefix) {
					item, itemIsHeader = &span{start: pos, header: true}, true
				} else {
					itemIsHeader = false
				}
			case trimmed != "" && !strings.HasPrefix(trimmed, "#"):
				if item == nil || itemIsHeader == false {
					key, _ := parseKey(trimmed)
					if hasPrefix(append(append([]string(nil), table...), key...), prefix) && !itemIsHeader {
						item = &span{start: pos}
					}
				}
			}
		}
		state.feed(line)
		if state.clean() && item != nil && !itemIsHeader {
			closeItem(next)
		}
		pos = next
	}
	if itemIsHeader {
		closeItem(len(text))
	}
	sort.Slice(spans, func(i, j int) bool { return spans[i].start < spans[j].start })
	return spans
}

func hasPrefix(path, prefix []string) bool {
	if len(path) < len(prefix) {
		return false
	}
	for i := range prefix {
		if path[i] != prefix[i] {
			return false
		}
	}
	return true
}

// parseKey reads a dotted key (bare, "basic" or 'literal' parts) from the start of s.
func parseKey(s string) (path []string, rest string) {
	for {
		s = strings.TrimLeft(s, " \t")
		var part string
		switch {
		case strings.HasPrefix(s, `"`):
			end := 1
			for end < len(s) && s[end] != '"' {
				if s[end] == '\\' {
					end++
				}
				end++
			}
			if end >= len(s) {
				return path, ""
			}
			unquoted, err := strconv.Unquote(s[:end+1])
			if err != nil {
				unquoted = s[1:end]
			}
			part, s = unquoted, s[end+1:]
		case strings.HasPrefix(s, "'"):
			end := strings.IndexByte(s[1:], '\'')
			if end < 0 {
				return path, ""
			}
			part, s = s[1:1+end], s[end+2:]
		default:
			end := 0
			for end < len(s) && (s[end] == '-' || s[end] == '_' || s[end] >= '0' && s[end] <= '9' ||
				s[end] >= 'a' && s[end] <= 'z' || s[end] >= 'A' && s[end] <= 'Z') {
				end++
			}
			part, s = s[:end], s[end:]
		}
		path = append(path, part)
		s = strings.TrimLeft(s, " \t")
		if !strings.HasPrefix(s, ".") {
			return path, s
		}
		s = s[1:]
	}
}

// tomlState follows what a line leaves open: a multi-line string, or brackets of an array or
// inline table that go on in the next line. A `[` at the start of a line is a header only when
// nothing is open.
type tomlState struct {
	multi string // `"""` or `'''` while inside one
	depth int
}

func (s *tomlState) clean() bool { return s.multi == "" && s.depth == 0 }

func (s *tomlState) feed(line string) {
	for i := 0; i < len(line); i++ {
		c := line[i]
		if s.multi != "" {
			if s.multi == `"""` && c == '\\' {
				i++
			} else if strings.HasPrefix(line[i:], s.multi) {
				s.multi = ""
				i += 2
			}
			continue
		}
		switch {
		case c == '#':
			return
		case strings.HasPrefix(line[i:], `"""`), strings.HasPrefix(line[i:], `'''`):
			s.multi = line[i : i+3]
			i += 2
		case c == '"':
			for i++; i < len(line) && line[i] != '"'; i++ {
				if line[i] == '\\' {
					i++
				}
			}
		case c == '\'':
			for i++; i < len(line) && line[i] != '\''; i++ {
			}
		case c == '[' || c == '{':
			s.depth++
		case c == ']' || c == '}':
			if s.depth > 0 {
				s.depth--
			}
		}
	}
}
