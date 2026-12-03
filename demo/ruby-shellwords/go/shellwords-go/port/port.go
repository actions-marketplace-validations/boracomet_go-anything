// Package port is the Go port of Ruby's `shellwords.rb` (Ruby 4.0.7's copy, Shellwords 0.2.2):
// splitting a line the way the Bourne shell does, and escaping words for it.
package port

import (
	"errors"
	"strconv"
	"strings"
)

// space is Onigmo's `\s` in a Ruby regex: ASCII whitespace.
func space(r rune) bool { return r == ' ' || r >= '\t' && r <= '\r' }

// Shellsplit is the port of `shellsplit`: the scan of
//
//	/\G\s*(?>([^\0\s\\\'\"]+)|'([^\0\']*)'|"((?:[^\0\"\\]|\\[^\0])*)"|(\\[^\0]?)|(\S))(\s|\z)?/m
//
// done by hand, one match after another from where the last one ended.
func Shellsplit(line string) ([]string, error) {
	rs := []rune(line)
	words := []string{}
	var field strings.Builder
	pos := 0
	for {
		start := pos
		i := pos
		for i < len(rs) && space(rs[i]) {
			i++
		}
		if i >= len(rs) {
			return words, nil // no alternative matches: the scan ends
		}
		var piece string
		switch c := rs[i]; {
		case c != 0 && !space(c) && c != '\\' && c != '\'' && c != '"':
			j := i
			for j < len(rs) && rs[j] != 0 && !space(rs[j]) && rs[j] != '\\' && rs[j] != '\'' && rs[j] != '"' {
				j++
			}
			piece, i = string(rs[i:j]), j
		case c == '\'' && closes(rs, i+1, '\''):
			j := i + 1
			for rs[j] != '\'' {
				j++
			}
			piece, i = string(rs[i+1:j]), j+1
		case c == '"' && doubleEnd(rs, i+1) >= 0:
			j := doubleEnd(rs, i+1)
			piece, i = unescapeDouble(rs[i+1:j]), j+1
		case c == '\\':
			j := i + 1
			if j < len(rs) && rs[j] != 0 {
				j++
			}
			esc := rs[i:j]
			// esc.gsub(/\\(.)/, '\1'): `.` is not a newline.
			if len(esc) == 2 && esc[1] != '\n' {
				piece = string(esc[1])
			} else {
				piece = string(esc)
			}
			i = j
		default:
			// (\S): the garbage alternative; the match runs on over one separator.
			end := i + 1
			if end < len(rs) && space(rs[end]) {
				end++
			}
			text := string(rs[start:end])
			if start > 0 {
				text = "..." + text
			}
			what := "Unmatched quote"
			if c == 0 {
				what = "Nul character"
			}
			return nil, errors.New("ArgumentError: " + what + " at " + strconv.Itoa(start) + ": " + text)
		}
		field.WriteString(piece)
		switch {
		case i >= len(rs): // \z
			words = append(words, field.String())
			field.Reset()
		case space(rs[i]):
			words = append(words, field.String())
			field.Reset()
			i++
		}
		pos = i
	}
}

// closes reports a closing quote q at or after i with no NUL before it.
func closes(rs []rune, i int, q rune) bool {
	for ; i < len(rs); i++ {
		switch rs[i] {
		case q:
			return true
		case 0:
			return false
		}
	}
	return false
}

// doubleEnd is where the double-quoted text starting at i ends (its closing quote), or -1: the
// body is characters other than NUL, `"` and `\`, or `\` and any character but NUL.
func doubleEnd(rs []rune, i int) int {
	for i < len(rs) {
		switch rs[i] {
		case '"':
			return i
		case 0:
			return -1
		case '\\':
			if i+1 >= len(rs) || rs[i+1] == 0 {
				return -1
			}
			i += 2
		default:
			i++
		}
	}
	return -1
}

// unescapeDouble is dq.gsub(/\\([$`"\\\n])/, '\1').
func unescapeDouble(rs []rune) string {
	var b strings.Builder
	for i := 0; i < len(rs); i++ {
		if rs[i] == '\\' && i+1 < len(rs) && strings.ContainsRune("$`\"\\\n", rs[i+1]) {
			b.WriteRune(rs[i+1])
			i++
			continue
		}
		b.WriteRune(rs[i])
	}
	return b.String()
}

// Shellescape is the port of `shellescape`.
func Shellescape(str string) (string, error) {
	if str == "" {
		return "''", nil
	}
	if strings.ContainsRune(str, 0) {
		return "", errors.New("ArgumentError: NUL character")
	}
	var b strings.Builder
	for _, r := range str {
		switch {
		case r == '\n':
			b.WriteString("'\n'")
		case r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z', r >= '0' && r <= '9', strings.ContainsRune("_-.,:+/@", r):
			b.WriteRune(r)
		default:
			b.WriteByte('\\')
			b.WriteRune(r)
		}
	}
	return b.String(), nil
}

// Shelljoin is the port of `shelljoin`.
func Shelljoin(array []string) (string, error) {
	parts := make([]string, len(array))
	for i, a := range array {
		s, err := Shellescape(a)
		if err != nil {
			return "", err
		}
		parts[i] = s
	}
	return strings.Join(parts, " "), nil
}
