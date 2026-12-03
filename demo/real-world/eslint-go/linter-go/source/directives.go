// Ports @eslint/plugin-kit 0.7.3's ConfigCommentParser (dist/cjs/index.cjs) and
// eslint/lib/shared/directives.js.

package source

import (
	"strings"
	"unicode/utf8"

	"eslintgo/jsval"
)

// DirectiveComment is plugin-kit's DirectiveComment: a parsed directive comment.
type DirectiveComment struct {
	Label         string
	Value         string
	Justification string
}

// StringConfigEntry is one entry of parseStringConfig's result: the value is "" with
// IsNull when the entry has no `:value`.
type StringConfigEntry struct {
	Key    string
	Value  string
	IsNull bool
}

// ParseStringConfig is ConfigCommentParser#parseStringConfig ("a:true b, c"), as an ordered
// list of entries with JavaScript object semantics (a repeated key keeps its first position
// and takes the last value).
func ParseStringConfig(s string) []StringConfigEntry {
	trimmed := collapseSeparators(jsval.Trim(s))
	var out []StringConfigEntry
	index := map[string]int{}
	for _, name := range splitSpaceOrCommas(trimmed) {
		if name == "" {
			continue
		}
		parts := strings.Split(name, ":")
		e := StringConfigEntry{Key: parts[0], IsNull: true}
		if len(parts) > 1 {
			e.Value, e.IsNull = parts[1], false
		}
		if i, ok := index[e.Key]; ok {
			out[i] = e
		} else {
			index[e.Key] = len(out)
			out = append(out, e)
		}
	}
	return out
}

// collapseSeparators is `.replace(/(?<!\s)\s*([:,])\s*/gu, "$1")`.
func collapseSeparators(s string) string {
	var b strings.Builder
	i := 0
	prevSpace := false // whether the character before i is \s
	for i < len(s) {
		if !prevSpace {
			// try a match at i
			j := i
			for j < len(s) {
				r, n := utf8.DecodeRuneInString(s[j:])
				if !jsval.IsJSSpace(r) {
					break
				}
				j += n
			}
			if j < len(s) && (s[j] == ':' || s[j] == ',') {
				sep := s[j]
				k := j + 1
				for k < len(s) {
					r, n := utf8.DecodeRuneInString(s[k:])
					if !jsval.IsJSSpace(r) {
						break
					}
					k += n
				}
				b.WriteByte(sep)
				i = k
				// the character before k: a separator or a space consumed; a following match
				// needs it not to be \s: the last consumed char is a space only if k > j+1.
				prevSpace = k > j+1
				continue
			}
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		b.WriteString(s[i : i+n])
		prevSpace = jsval.IsJSSpace(r)
		i += n
	}
	return b.String()
}

// splitSpaceOrCommas is `.split(/\s|,+/u)`.
func splitSpaceOrCommas(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if jsval.IsJSSpace(r) {
			out = append(out, s[start:i])
			i += n
			start = i
			continue
		}
		if r == ',' {
			out = append(out, s[start:i])
			for i < len(s) && s[i] == ',' {
				i++
			}
			start = i
			continue
		}
		i += n
	}
	return append(out, s[start:])
}

// ParseListConfig is ConfigCommentParser#parseListConfig ("a, 'b'"): the names in order,
// without duplicates.
func ParseListConfig(s string) []string {
	var out []string
	seen := map[string]bool{}
	for _, name := range strings.Split(s, ",") {
		t := jsval.Trim(name)
		if len(t) >= 2 && (t[0] == '\'' || t[0] == '"') && t[len(t)-1] == t[0] {
			t = t[1 : len(t)-1]
		}
		if t != "" && !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// extractDirectiveComment splits the directive from its justification at /\s-{2,}\s/u.
func extractDirectiveComment(value string) (directive, justification string) {
	for i := 0; i < len(value); {
		r, n := utf8.DecodeRuneInString(value[i:])
		if jsval.IsJSSpace(r) {
			j := i + n
			k := j
			for k < len(value) && value[k] == '-' {
				k++
			}
			if k-j >= 2 && k < len(value) {
				r2, n2 := utf8.DecodeRuneInString(value[k:])
				if jsval.IsJSSpace(r2) {
					return jsval.Trim(value[:i]), jsval.Trim(value[k+n2:])
				}
			}
		}
		i += n
	}
	return jsval.Trim(value), ""
}

// ParseDirective is ConfigCommentParser#parseDirective; ok is false when the comment is not a
// directive (its first word is not /^[a-z]+(?:-[a-z]+)*$/).
func ParseDirective(s string) (DirectiveComment, bool) {
	directivePart, justificationPart := extractDirectiveComment(s)
	// /^([a-z]+(?:-[a-z]+)*)(?:\s|$)/u
	i := 0
	for {
		start := i
		for i < len(directivePart) && directivePart[i] >= 'a' && directivePart[i] <= 'z' {
			i++
		}
		if i == start {
			if start == 0 {
				return DirectiveComment{}, false
			}
			// a trailing '-' without letters: back off to before it
			i = start - 1
			break
		}
		if i < len(directivePart) && directivePart[i] == '-' && i+1 < len(directivePart) && directivePart[i+1] >= 'a' && directivePart[i+1] <= 'z' {
			i++
			continue
		}
		break
	}
	if i < len(directivePart) {
		r, _ := utf8.DecodeRuneInString(directivePart[i:])
		if !jsval.IsJSSpace(r) {
			return DirectiveComment{}, false
		}
	}
	label := directivePart[:i]
	return DirectiveComment{Label: label, Value: jsval.Trim(directivePart[i:]), Justification: justificationPart}, true
}

// IsDirectiveLabel is ESLint's directivesPattern (lib/shared/directives.js) on a label.
func IsDirectiveLabel(label string) bool {
	switch label {
	case "eslint", "eslint-env", "eslint-enable", "eslint-disable", "eslint-disable-line",
		"eslint-disable-next-line", "exported", "global", "globals":
		return true
	}
	return false
}
