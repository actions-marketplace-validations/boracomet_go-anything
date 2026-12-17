package ruby

import (
	"regexp"
	"strings"
	"unicode"
)

// The Gemfile and gemspec reader (rust-anything's `gem_names` in `lang/ruby.rs`): `gem "name"`
// and `spec.add_dependency "name"` lines, with the gems of a `group` block, or of a `gem` line
// with a `group:` option, read as development dependencies.

// opensABlock is whether a Ruby line opens a block that its own `end` closes.
func opensABlock(line string) bool {
	keyword := line == "begin"
	for _, kw := range []string{"if ", "unless ", "while ", "until ", "case ", "begin "} {
		keyword = keyword || strings.HasPrefix(line, kw)
	}
	if keyword {
		return blockBalance(line) > 0
	}
	return strings.HasSuffix(line, " do") || strings.Contains(line, " do |")
}

// blockBalance is how many more blocks a line opens than its `end`s close: `if`, `unless`,
// `while`, `until`, `case` and `begin` where a statement starts, and `do` outside a loop's own
// condition.
func blockBalance(line string) int {
	var code strings.Builder
	var quote rune
	rs := []rune(line)
scan:
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
		case quote != 0:
		case c == '\'' || c == '"':
			quote = c
			code.WriteByte(' ')
		case c == '#':
			break scan
		case c == ';' || c == '(':
			code.WriteString(" ; ")
		default:
			code.WriteRune(c)
		}
	}
	balance, statementStart, inLoop := 0, true, false
	for _, word := range strings.FieldsFunc(code.String(), func(c rune) bool {
		return !(unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' || c == '?' || c == '!' || c == ';')
	}) {
		switch {
		case (word == "if" || word == "unless" || word == "case" || word == "begin") && statementStart:
			balance++
		case (word == "while" || word == "until") && statementStart:
			balance++
			inLoop = true
		case word == "do" && inLoop:
			inLoop = false
		case word == "do":
			balance++
		case word == "end":
			balance--
		}
		if word == ";" {
			inLoop = false
		}
		statementStart = word == ";" || word == "then" || word == "else" || word == "do" || word == "begin"
	}
	return balance
}

var inlineGroupRe = regexp.MustCompile(`(?:^|[,\s(])(?:groups?:(?:[^:]|$)|:groups?\s*=>)`)

// hasInlineGroup is whether the options of a `gem` line put it in a Bundler group (`group:`,
// `groups:`, `:group =>`, `:groups =>`) outside string literals and `#` comments.
func hasInlineGroup(rest string) bool {
	var code strings.Builder
	var quote rune
	rs := []rune(rest)
scan:
	for i := 0; i < len(rs); i++ {
		c := rs[i]
		switch {
		case quote != 0 && c == '\\':
			i++
		case quote != 0 && c == quote:
			quote = 0
			code.WriteByte(' ')
		case quote != 0:
		case c == '\'' || c == '"':
			quote = c
			code.WriteByte(' ')
		case c == '#':
			break scan
		default:
			code.WriteRune(c)
		}
	}
	return inlineGroupRe.MatchString(code.String())
}

type braceEvent struct {
	pos   int // byte offset
	brace byte
}

// braceEvents are the structural braces of a line in source order, leaving out braces inside
// quoted strings or after a `#` comment.
func braceEvents(line string) []braceEvent {
	var out []braceEvent
	var quote rune
	skip := false
	for i, c := range line {
		if skip {
			skip = false
			continue
		}
		if quote != 0 {
			if c == '\\' {
				skip = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '#':
			return out
		case '\'', '"':
			quote = c
		case '{', '}':
			out = append(out, braceEvent{i, byte(c)})
		}
	}
	return out
}

func wordRune(c rune) bool { return unicode.IsLetter(c) || unicode.IsDigit(c) || c == '_' }

// inlineGems are the gem names called with `gem` in a stretch of a line: only calls in code
// count, so a `gem` inside a comment or an unrelated string is skipped.
func inlineGems(body string) []string {
	rs := []rune(body)
	var out []string
	for i := 0; i < len(rs); {
		c := rs[i]
		if c == '#' {
			break
		}
		if c == '\'' || c == '"' {
			q := c
			i++
			for i < len(rs) {
				ch := rs[i]
				i++
				if ch == '\\' {
					i++
				} else if ch == q {
					break
				}
			}
			continue
		}
		if i+3 <= len(rs) && string(rs[i:i+3]) == "gem" && (i == 0 || !wordRune(rs[i-1])) && (i+3 >= len(rs) || !wordRune(rs[i+3])) {
			j := i + 3
			for j < len(rs) && unicode.IsSpace(rs[j]) {
				j++
			}
			if j < len(rs) && rs[j] == '(' {
				j++
				for j < len(rs) && unicode.IsSpace(rs[j]) {
					j++
				}
			}
			if j < len(rs) && (rs[j] == '\'' || rs[j] == '"') {
				q := rs[j]
				j++
				var name strings.Builder
				for j < len(rs) {
					ch := rs[j]
					j++
					if ch == '\\' && j < len(rs) {
						name.WriteRune(rs[j])
						j++
					} else if ch == q {
						break
					} else {
						name.WriteRune(ch)
					}
				}
				if name.Len() > 0 {
					out = append(out, name.String())
				}
				i = j
				continue
			}
			i += 3
			continue
		}
		i++
	}
	return out
}

// codeBeforeComment is the part of a line before its comment, quoted strings kept whole.
func codeBeforeComment(line string) string {
	var quote rune
	skip := false
	for i, c := range line {
		if skip {
			skip = false
			continue
		}
		if quote != 0 {
			if c == '\\' {
				skip = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '#':
			return line[:i]
		case '\'', '"':
			quote = c
		}
	}
	return line
}

// isGroupOpener is whether the `{` after before opens a `group` body: a `group` call since the
// last delimiter. A `do` group's braces are ordinary hash braces.
func isGroupOpener(before string, doBlock bool) bool {
	if doBlock {
		return false
	}
	var quote rune
	skip := false
	for i, c := range before {
		if skip {
			skip = false
			continue
		}
		if quote != 0 {
			if c == '\\' {
				skip = true
			} else if c == quote {
				quote = 0
			}
			continue
		}
		switch {
		case c == '#':
			return false
		case c == '\'' || c == '"':
			quote = c
		case c == 'g' && strings.HasPrefix(before[i:], "group"):
			prev := []rune(before[:i])
			beforeOK := i == 0 || !wordRune(prev[len(prev)-1])
			after := []rune(before[i+5:])
			if beforeOK && (len(after) == 0 || !wordRune(after[0])) {
				return true
			}
		}
	}
	return false
}

func addSegmentGems(segment string, inGroup bool, deps, dev *[]string) {
	grouped := inGroup || hasInlineGroup(segment)
	for _, name := range inlineGems(segment) {
		if grouped {
			*dev = append(*dev, name)
		} else {
			*deps = append(*deps, name)
		}
	}
}

func anyGroup(frames ...[]bool) bool {
	for _, f := range frames {
		for _, g := range f {
			if g {
				return true
			}
		}
	}
	return false
}

var gemStart = regexp.MustCompile(`(?m)^[ \t]*gem[ \t]*\(\s*\n\s*`)

// runtimeGroupRe is a `group` line whose first group is one Bundler installs in production:
// `:production`, `:default`, `'production'`.
var runtimeGroupRe = regexp.MustCompile(`^group[\s(]+(?::(?:production|default)\b|['"](?:production|default)['"])`)

func runtimeGroup(line string) bool { return runtimeGroupRe.MatchString(strings.TrimLeft(line, " \t")) }

var specRe = regexp.MustCompile(`\badd_(runtime_|development_)?dependency\s*\(?\s*['"]([^'"]+)['"]`)

// gemNames are the runtime and development gems of a Gemfile or a gemspec. A gem inside a `group`
// block (`do ... end` or braces, nested blocks counted) or with a `group:` option is a development
// one.
func gemNames(text string) (deps, dev []string) {
	// Join only a bare gem call before its first argument, preserving group scope.
	text = gemStart.ReplaceAllString(text, "gem(")
	var doFrames, braceFrames []bool
	for _, line := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			continue
		}
		events := braceEvents(t)
		groupLine := (strings.HasPrefix(t, "group ") || strings.HasPrefix(t, "group(")) && !runtimeGroup(t)
		doBlock := opensABlock(strings.TrimRight(codeBeforeComment(t), " \t"))
		if (t == "end" || strings.HasPrefix(t, "end ")) && len(doFrames) > 0 {
			doFrames = doFrames[:len(doFrames)-1]
		}
		if doBlock {
			doFrames = append(doFrames, groupLine)
		}
		cursor := 0
		for _, e := range events {
			segment := t[cursor:e.pos]
			addSegmentGems(segment, anyGroup(doFrames, braceFrames), &deps, &dev)
			if e.brace == '{' {
				braceFrames = append(braceFrames, isGroupOpener(segment, doBlock) && !runtimeGroup(segment))
			} else if len(braceFrames) > 0 {
				braceFrames = braceFrames[:len(braceFrames)-1]
			}
			cursor = e.pos + 1
		}
		addSegmentGems(t[cursor:], anyGroup(doFrames, braceFrames), &deps, &dev)
		if c := specRe.FindStringSubmatch(t); c != nil {
			if c[1] == "development_" {
				dev = append(dev, c[2])
			} else {
				deps = append(deps, c[2])
			}
		}
	}
	return deps, dev
}
