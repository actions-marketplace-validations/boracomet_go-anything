package python

import (
	"strings"
)

// tomlDoc is the small part of TOML `pyproject.toml` reading needs: tables, `key = value`
// pairs with their raw value text (arrays may span lines), no inline-table or date handling.
// go.mod has no TOML dependency, and the keys read are strings, string arrays and the keys of a
// table.
type tomlDoc struct {
	order    []string
	sections map[string]*tomlSection
}

type tomlSection struct {
	keys []string
	vals map[string]string
}

func (d *tomlDoc) section(name string) *tomlSection {
	if d.sections == nil {
		d.sections = map[string]*tomlSection{}
	}
	s := d.sections[name]
	if s == nil {
		s = &tomlSection{vals: map[string]string{}}
		d.sections[name] = s
		d.order = append(d.order, name)
	}
	return s
}

// value is the raw text of `key` in `[section]`.
func (d *tomlDoc) value(section, key string) (string, bool) {
	s := d.sections[section]
	if s == nil {
		return "", false
	}
	v, ok := s.vals[key]
	return v, ok
}

// keys are the names a table holds: its own keys, and the sub-tables written as
// `[table.name]`.
func (d *tomlDoc) keys(section string) []string {
	var out []string
	if s := d.sections[section]; s != nil {
		out = append(out, s.keys...)
	}
	for _, name := range d.order {
		if rest, ok := strings.CutPrefix(name, section+"."); ok {
			first := strings.SplitN(rest, ".", 2)[0]
			out = append(out, unquoteKey(first))
		}
	}
	return out
}

func unquoteKey(k string) string {
	k = strings.TrimSpace(k)
	if len(k) >= 2 && (k[0] == '"' || k[0] == '\'') && k[len(k)-1] == k[0] {
		return k[1 : len(k)-1]
	}
	return k
}

// bracketDepth is how many `[`/`{` stay open at the end of text, outside strings and comments.
func bracketDepth(text string) int {
	depth := 0
	var quote byte
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote != 0:
			if c == '\\' && quote == '"' {
				i++
			} else if c == quote {
				quote = 0
			}
		case c == '"' || c == '\'':
			quote = c
		case c == '#':
			for i < len(text) && text[i] != '\n' {
				i++
			}
		case c == '[' || c == '{':
			depth++
		case c == ']' || c == '}':
			depth--
		}
	}
	return depth
}

func parseTOML(text string) *tomlDoc {
	text = strings.TrimPrefix(text, "\ufeff")
	d := &tomlDoc{}
	cur := d.section("")
	lines := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && !strings.Contains(line, "=") || strings.HasPrefix(line, "[[") {
			name := strings.TrimSpace(strings.Trim(strings.SplitN(line, "#", 2)[0], "[] "))
			// Normalize quoted segments: `tool."poetry"` is rare, plain dotted names are not.
			cur = d.section(name)
			continue
		}
		eq := strings.Index(line, "=")
		if eq < 0 {
			continue
		}
		key := unquoteKey(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		// A value that opens a bracket continues until it closes.
		for bracketDepth(val) > 0 && i+1 < len(lines) {
			i++
			val += "\n" + lines[i]
		}
		if _, dup := cur.vals[key]; !dup {
			cur.keys = append(cur.keys, key)
		}
		cur.vals[key] = val
	}
	return d
}

// tomlString reads a basic or literal string value.
func tomlString(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	s, _, ok := readTOMLString(raw)
	return s, ok
}

func readTOMLString(raw string) (string, int, bool) {
	if raw == "" || (raw[0] != '"' && raw[0] != '\'') {
		return "", 0, false
	}
	q := raw[0]
	var b strings.Builder
	for i := 1; i < len(raw); i++ {
		c := raw[i]
		switch {
		case c == q:
			return b.String(), i + 1, true
		case c == '\\' && q == '"' && i+1 < len(raw):
			i++
			switch raw[i] {
			case 'n':
				b.WriteByte('\n')
			case 't':
				b.WriteByte('\t')
			default:
				b.WriteByte(raw[i])
			}
		default:
			b.WriteByte(c)
		}
	}
	return "", 0, false
}

// tomlStrings are the string items of an array value (nested values and comments are skipped).
func tomlStrings(raw string) []string {
	raw = strings.TrimSpace(raw)
	if !strings.HasPrefix(raw, "[") {
		return nil
	}
	var out []string
	depth := 0
	for i := 0; i < len(raw); i++ {
		switch c := raw[i]; c {
		case '[', '{':
			depth++
		case ']', '}':
			depth--
		case '#':
			for i < len(raw) && raw[i] != '\n' {
				i++
			}
		case '"', '\'':
			s, n, ok := readTOMLString(raw[i:])
			if !ok {
				return out
			}
			if depth == 1 {
				out = append(out, s)
			}
			i += n - 1
		}
	}
	return out
}
