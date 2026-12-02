package walk

import (
	"bufio"
	"os"
	"regexp"
	"strings"
)

// rule is one line of a .gitignore file.
type rule struct {
	re      *regexp.Regexp
	negate  bool
	dirOnly bool
}

// matcher is the rules of one ignore file, applying to paths below `base` (slash-separated,
// relative to the walk's root; "" for the root itself).
type matcher struct {
	base  string
	rules []rule
	// prefix is put before every path asked about, for an ignore file of a folder above the
	// walked one: the file's patterns are relative to its own folder.
	prefix string
}

// readIgnoreFile parses a .gitignore or .ignore file; nil when it cannot be read.
func readIgnoreFile(file, base string) *matcher {
	f, err := os.Open(file)
	if err != nil {
		return nil
	}
	defer f.Close()
	m := &matcher{base: base}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	first := true
	for sc.Scan() {
		line := sc.Text()
		if first {
			line = strings.TrimPrefix(line, "\ufeff")
			first = false
		}
		if r, ok := parseRule(line); ok {
			m.rules = append(m.rules, r)
		}
	}
	if len(m.rules) == 0 {
		return nil
	}
	return m
}

func parseRule(line string) (rule, bool) {
	line = strings.TrimRight(line, "\r")
	// Trailing spaces are ignored unless escaped with a backslash.
	for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, "\\ ") {
		line = line[:len(line)-1]
	}
	if line == "" || strings.HasPrefix(line, "#") {
		return rule{}, false
	}
	var r rule
	if strings.HasPrefix(line, "!") {
		r.negate = true
		line = line[1:]
	} else if strings.HasPrefix(line, "\\!") || strings.HasPrefix(line, "\\#") {
		line = line[1:]
	}
	if strings.HasSuffix(line, "/") {
		r.dirOnly = true
		line = strings.TrimRight(line, "/")
	}
	if line == "" {
		return rule{}, false
	}
	anchored := strings.Contains(line, "/")
	line = strings.TrimPrefix(line, "/")
	var b strings.Builder
	if anchored {
		b.WriteString("^")
	} else {
		b.WriteString("^(?:.*/)?")
	}
	rs := []rune(line)
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch c {
		case '*':
			if i+1 < len(rs) && rs[i+1] == '*' {
				// `**`: leading `**/`, trailing `/**`, or `a/**/b`.
				atStart := i == 0 || rs[i-1] == '/'
				atEnd := i+2 == len(rs)
				followedBySlash := i+2 < len(rs) && rs[i+2] == '/'
				switch {
				case atStart && followedBySlash:
					b.WriteString("(?:.*/)?")
					i += 2
				case atEnd && i > 0 && rs[i-1] == '/':
					b.WriteString(".*")
					i++
				default:
					b.WriteString("[^/]*")
					i++
				}
			} else {
				b.WriteString("[^/]*")
			}
		case '?':
			b.WriteString("[^/]")
		case '[':
			j := i + 1
			if j < len(rs) && (rs[j] == '!' || rs[j] == '^') {
				j++
			}
			if j < len(rs) && rs[j] == ']' {
				j++
			}
			for j < len(rs) && rs[j] != ']' {
				j++
			}
			if j >= len(rs) {
				b.WriteString(`\[`)
				continue
			}
			class := string(rs[i+1 : j])
			if strings.HasPrefix(class, "!") {
				class = "^" + class[1:]
			}
			b.WriteString("[" + strings.ReplaceAll(class, "\\", "\\\\") + "]")
			i = j
		case '\\':
			if i+1 < len(rs) {
				i++
				b.WriteString(regexp.QuoteMeta(string(rs[i])))
			}
		default:
			b.WriteString(regexp.QuoteMeta(string(c)))
		}
	}
	b.WriteString("$")
	re, err := regexp.Compile(b.String())
	if err != nil {
		return rule{}, false
	}
	r.re = re
	return r, true
}

// result of asking a matcher about a path.
type verdict int

const (
	none verdict = iota
	ignore
	whitelist
)

// match asks about a path relative to the walk's root; the last rule that matches wins.
func (m *matcher) match(rel string, isDir bool) verdict {
	if m.prefix != "" {
		if rel == "" {
			rel = m.prefix
		} else {
			rel = m.prefix + "/" + rel
		}
	}
	var sub string
	switch {
	case m.base == "":
		sub = rel
	case strings.HasPrefix(rel, m.base+"/"):
		sub = rel[len(m.base)+1:]
	default:
		return none
	}
	out := none
	for _, r := range m.rules {
		if r.dirOnly && !isDir {
			continue
		}
		if r.re.MatchString(sub) {
			if r.negate {
				out = whitelist
			} else {
				out = ignore
			}
		}
	}
	return out
}
