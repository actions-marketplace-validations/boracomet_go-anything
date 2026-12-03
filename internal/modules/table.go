package modules

import (
	_ "embed"
	"fmt"
	"strconv"
	"strings"
	"sync"
)

//go:embed modules.toml
var tableText string

type entry struct {
	names    []string
	prefixes []string
	match    Match
}

var (
	once    sync.Once
	parsed  map[string][]entry
	loadErr error
)

func table() map[string][]entry {
	once.Do(func() {
		parsed, loadErr = parse(tableText)
		if loadErr != nil {
			panic("internal/modules/modules.toml is embedded and must parse: " + loadErr.Error())
		}
	})
	return parsed
}

// Find returns the first entry of `lang` ("ts", "python", "ruby", "c", "php" or "swift") whose names hold `name` or whose
// prefixes start it.
func Find(lang, name string) (Match, bool) {
	for row, e := range table()[lang] {
		hit := false
		for _, n := range e.names {
			if n == name {
				hit = true
				break
			}
		}
		if !hit {
			for _, p := range e.prefixes {
				if strings.HasPrefix(name, p) {
					hit = true
					break
				}
			}
		}
		if hit {
			m := e.match
			m.Row = row
			return m, true
		}
	}
	return Match{}, false
}

// LongestPrefix is the longest configured prefix of `lang` that starts `name`. A prefix ending
// in `.` covers a whole namespace, not one module, so it is never returned.
func LongestPrefix(lang, name string) (string, bool) {
	best := ""
	for _, e := range table()[lang] {
		for _, p := range e.prefixes {
			if !strings.HasSuffix(p, ".") && strings.HasPrefix(name, p) && len(p) > len(best) {
				best = p
			}
		}
	}
	return best, best != ""
}

// Count is the number of entries of a language.
func Count(lang string) int { return len(table()[lang]) }

// parse reads the subset of TOML the table uses: `[[lang]]` array-of-tables headers,
// `key = "string"`, `key = ["a", "b"]` (possibly over several lines), `key = true`, `#` comments.
func parse(text string) (map[string][]entry, error) {
	out := map[string][]entry{}
	var lang string
	var cur *entry
	flush := func() {
		if cur != nil {
			out[lang] = append(out[lang], *cur)
			cur = nil
		}
	}
	lines := strings.Split(text, "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimSpace(lines[i])
		lineNo := i + 1
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[[") {
			flush()
			if !strings.HasSuffix(line, "]]") {
				return nil, fmt.Errorf("line %d: malformed header %q", lineNo, line)
			}
			lang = strings.TrimSpace(line[2 : len(line)-2])
			cur = &entry{}
			continue
		}
		if cur == nil {
			return nil, fmt.Errorf("line %d: a key outside any [[lang]] entry", lineNo)
		}
		key, val, ok := strings.Cut(line, "=")
		if !ok {
			return nil, fmt.Errorf("line %d: expected key = value", lineNo)
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		// An array continues until its closing bracket.
		for strings.HasPrefix(val, "[") && !arrayClosed(val) {
			i++
			if i >= len(lines) {
				return nil, fmt.Errorf("line %d: unterminated array", lineNo)
			}
			val += " " + strings.TrimSpace(lines[i])
		}
		switch key {
		case "names", "prefixes":
			items, err := parseArray(val)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNo, err)
			}
			if key == "names" {
				cur.names = items
			} else {
				cur.prefixes = items
			}
		case "go", "fit", "note":
			s, err := parseString(val)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNo, err)
			}
			switch key {
			case "go":
				cur.match.Go = s
			case "note":
				cur.match.Note = s
			default:
				switch Fit(s) {
				case Good, Partial, None:
					cur.match.Fit = Fit(s)
				default:
					return nil, fmt.Errorf("line %d: [[%s]] fit %q", lineNo, lang, s)
				}
			}
		case "tooling":
			b, err := strconv.ParseBool(val)
			if err != nil {
				return nil, fmt.Errorf("line %d: tooling must be true or false", lineNo)
			}
			cur.match.Tooling = b
		default:
			return nil, fmt.Errorf("line %d: unknown key %q", lineNo, key)
		}
	}
	flush()
	return out, nil
}

// arrayClosed reports whether the `]` that ends an array has been read (outside strings).
func arrayClosed(v string) bool {
	inStr, esc := false, false
	for _, c := range v {
		switch {
		case esc:
			esc = false
		case inStr && c == '\\':
			esc = true
		case c == '"':
			inStr = !inStr
		case !inStr && c == ']':
			return true
		}
	}
	return false
}

func parseString(v string) (string, error) {
	if len(v) < 2 || v[0] != '"' || v[len(v)-1] != '"' {
		return "", fmt.Errorf("expected a quoted string, got %q", v)
	}
	s, err := strconv.Unquote(v)
	if err != nil {
		return "", fmt.Errorf("bad string %s: %w", v, err)
	}
	return s, nil
}

func parseArray(v string) ([]string, error) {
	v = strings.TrimSpace(v)
	if !strings.HasPrefix(v, "[") || !strings.HasSuffix(v, "]") {
		return nil, fmt.Errorf("expected an array, got %q", v)
	}
	inner := v[1 : len(v)-1]
	var items []string
	for {
		inner = strings.TrimLeft(inner, " \t,")
		if inner == "" {
			return items, nil
		}
		if inner[0] != '"' {
			return nil, fmt.Errorf("array items are quoted strings, got %q", inner)
		}
		end := -1
		for j := 1; j < len(inner); j++ {
			if inner[j] == '\\' {
				j++
			} else if inner[j] == '"' {
				end = j
				break
			}
		}
		if end < 0 {
			return nil, fmt.Errorf("unterminated string in %q", v)
		}
		s, err := strconv.Unquote(inner[:end+1])
		if err != nil {
			return nil, err
		}
		items = append(items, s)
		inner = inner[end+1:]
	}
}

// PackageName is the package part of a bare import specifier: `@scope/name/sub` becomes
// `@scope/name`, `svelte/compiler` becomes `svelte`.
func PackageName(specifier string) string {
	first, rest, ok := strings.Cut(specifier, "/")
	if !ok {
		return specifier
	}
	if strings.HasPrefix(first, "@") {
		second, _, _ := strings.Cut(rest, "/")
		return first + "/" + second
	}
	return first
}
