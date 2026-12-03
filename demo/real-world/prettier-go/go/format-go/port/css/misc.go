// This file ports Prettier 3.10.1 src/language-css/print/misc.js, print/css-units.evaluate.js
// (with the unit list of css-units-list 2.2.0, MIT licensed, Copyright (c) fisker Cheung),
// and src/utilities/{print-string,make-string,get-preferred-quote,print-number}.js.
//
// Prettier is MIT licensed, Copyright © James Long and contributors (LICENSE-prettier).

package css

import (
	"strings"
)

var cssUnitList = []string{"em", "rem", "ex", "rex", "cap", "rcap", "ch", "rch", "ic", "ric", "lh", "rlh", "vw", "svw", "lvw", "dvw", "vh", "svh", "lvh", "dvh", "vi", "svi", "lvi", "dvi", "vb", "svb", "lvb", "dvb", "vmin", "svmin", "lvmin", "dvmin", "vmax", "svmax", "lvmax", "dvmax", "cm", "mm", "Q", "in", "pt", "pc", "px", "deg", "grad", "rad", "turn", "s", "ms", "Hz", "kHz", "dpi", "dpcm", "dppx", "x", "cqw", "cqh", "cqi", "cqb", "cqmin", "cqmax", "fr"}

var cssUnits = func() map[string]string {
	m := map[string]string{}
	for _, u := range cssUnitList {
		m[strings.ToLower(u)] = u
	}
	return m
}()

func printUnit(unit string) string {
	if u, ok := cssUnits[jsLower(unit)]; ok {
		return u
	}
	return unit
}

// jsLower is String.prototype.toLowerCase.
func jsLower(s string) string {
	for i := 0; i < len(s); i++ {
		if s[i] >= 0x80 {
			return strings.ToLower(s)
		}
	}
	b := []byte(s)
	changed := false
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
			changed = true
		}
	}
	if !changed {
		return s
	}
	return string(b)
}

// matchStringAt matches STRING_REGEX at i: the end of the match, or -1.
func matchStringAt(s string, i int) int {
	q := s[i]
	if q != '"' && q != '\'' {
		return -1
	}
	for j := i + 1; j < len(s); j++ {
		c := s[j]
		if c == q {
			return j + 1
		}
		if c == '\\' {
			if j+1 >= len(s) {
				return -1
			}
			j++
		}
	}
	return -1
}

func adjustStrings(value string, o *printOpts) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(value); i++ {
		if e := matchStringAt(value, i); e > 0 {
			b.WriteString(value[last:i])
			b.WriteString(printString(value[i:e], o))
			last = e
			i = e - 1
		}
	}
	if last == 0 {
		return value
	}
	b.WriteString(value[last:])
	return b.String()
}

func removeQuotedStrings(value string) string {
	var b strings.Builder
	last := 0
	for i := 0; i < len(value); i++ {
		if e := matchStringAt(value, i); e > 0 {
			b.WriteString(value[last:i])
			last = e
			i = e - 1
		}
	}
	b.WriteString(value[last:])
	return b.String()
}

func isJSWhitespace(c byte) bool { return isJSSpaceByte(c) }

func quoteAttributeValue(value string, o *printOpts) string {
	quote := "\""
	if o.singleQuote {
		quote = "'"
	}
	flag := ""
	if n := len(value); n >= 3 {
		last := value[n-1]
		if (last >= 'a' && last <= 'z') || (last >= 'A' && last <= 'Z') {
			rest := value[:n-1]
			k := len(rest)
			for k > 0 && isJSWhitespace(rest[k-1]) {
				k--
			}
			if k < len(rest) && k > 0 && !strings.ContainsAny(rest[:k], "\n\r") && !strings.Contains(rest[:k], "\u2028") && !strings.Contains(rest[:k], "\u2029") {
				value = rest[:k]
				flag = string(last)
			}
		}
	}
	out := value
	if !strings.ContainsAny(value, "\"'") {
		out = quote + value + quote
	}
	if flag != "" {
		out += " " + flag
	}
	return out
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func isLetter(c byte) bool { return (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') }

// matchNumber matches `(?:\d*\.\d+|\d+\.?)(?:e[+-]?\d+)?` at i: the end, or -1.
func matchNumber(s string, i int) int {
	j := i
	for j < len(s) && isDigit(s[j]) {
		j++
	}
	end := -1
	if j < len(s) && s[j] == '.' && j+1 < len(s) && isDigit(s[j+1]) {
		k := j + 1
		for k < len(s) && isDigit(s[k]) {
			k++
		}
		end = k
	} else if j > i {
		end = j
		if j < len(s) && s[j] == '.' {
			end = j + 1
		}
	}
	if end < 0 {
		return -1
	}
	if end < len(s) && (s[end] == 'e' || s[end] == 'E') {
		k := end + 1
		if k < len(s) && (s[k] == '+' || s[k] == '-') {
			k++
		}
		if k < len(s) && isDigit(s[k]) {
			for k < len(s) && isDigit(s[k]) {
				k++
			}
			end = k
		}
	}
	return end
}

func isWordStart(c byte) bool { return c == '_' || isLetter(c) || c >= 0x80 }
func isWordChar(c byte) bool  { return c == '_' || c == '-' || isLetter(c) || isDigit(c) || c >= 0x80 }

func adjustNumbers(value string) string {
	var b strings.Builder
	last := 0
	changed := false
	i := 0
	for i < len(value) {
		if e := matchStringAt(value, i); e > 0 {
			i = e
			continue
		}
		// (wordPart)?(number)(unit)?
		matched := false
		wp := i
		if wp < len(value) && (value[wp] == '$' || value[wp] == '@') {
			wp++
		}
		if wp < len(value) && isWordStart(value[wp]) {
			k := wp + 1
			for k < len(value) && isWordChar(value[k]) {
				k++
			}
			for e := k; e >= wp+1; e-- {
				if ne := matchNumber(value, e); ne >= 0 {
					u := ne
					for u < len(value) && isLetter(value[u]) {
						u++
					}
					// word part present: the match is kept as is
					i = u
					matched = true
					break
				}
			}
		}
		if matched {
			continue
		}
		if ne := matchNumber(value, i); ne >= 0 {
			u := ne
			for u < len(value) && isLetter(value[u]) {
				u++
			}
			number := value[i:ne]
			unit := jsLower(value[ne:u])
			if unit == "" || unit == "n" || cssUnits[unit] != "" {
				rep := printCSSNumber(number)
				if unit != "" {
					rep += printUnit(unit)
				}
				b.WriteString(value[last:i])
				b.WriteString(rep)
				last = u
				changed = true
			}
			i = u
			continue
		}
		i++
	}
	if !changed {
		return value
	}
	b.WriteString(value[last:])
	return b.String()
}

func printCSSNumber(raw string) string {
	s := printNumber(raw)
	// .replace(/\.0(?=$|e)/, "")
	for i := 0; i+1 < len(s); i++ {
		if s[i] == '.' && s[i+1] == '0' && (i+2 == len(s) || s[i+2] == 'e') {
			return s[:i] + s[i+2:]
		}
	}
	return s
}

func printNumber(raw string) string {
	if len(raw) == 1 {
		return raw
	}
	s := jsLower(raw)
	// 1: ^([+-]?[\d.]+e)(?:\+|(-))?0*(?=\d) -> $1$2
	{
		i := 0
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		j := i
		for j < len(s) && (isDigit(s[j]) || s[j] == '.') {
			j++
		}
		if j > i && j < len(s) && s[j] == 'e' {
			prefix := s[:j+1]
			k := j + 1
			sign := ""
			if k < len(s) && s[k] == '+' {
				k++
			} else if k < len(s) && s[k] == '-' {
				sign = "-"
				k++
			}
			z := k
			for z < len(s) && s[z] == '0' {
				z++
			}
			// 0* backtracks until a digit follows
			for z >= k {
				if z < len(s) && isDigit(s[z]) {
					break
				}
				z--
			}
			if z >= k {
				s = prefix + sign + s[z:]
			} else {
				// the optional sign group may be skipped too
				k2 := j + 1
				z2 := k2
				if z2 < len(s) && isDigit(s[z2]) {
					s = prefix + s[z2:]
				}
			}
		}
	}
	// 2: ^([+-]?[\d.]+)e[+-]?0+$ -> $1
	{
		i := 0
		if i < len(s) && (s[i] == '+' || s[i] == '-') {
			i++
		}
		j := i
		for j < len(s) && (isDigit(s[j]) || s[j] == '.') {
			j++
		}
		if j > i && j < len(s) && s[j] == 'e' {
			k := j + 1
			if k < len(s) && (s[k] == '+' || s[k] == '-') {
				k++
			}
			z := k
			for z < len(s) && s[z] == '0' {
				z++
			}
			if z > k && z == len(s) {
				s = s[:j]
			}
		}
	}
	// 3: ^([+-])?\. -> $10.
	if strings.HasPrefix(s, ".") {
		s = "0" + s
	} else if len(s) > 1 && (s[0] == '+' || s[0] == '-') && s[1] == '.' {
		s = s[:1] + "0" + s[1:]
	}
	// 4: (\.\d+?)0+(?=e|$) -> $1
	for i := 0; i < len(s); i++ {
		if s[i] != '.' {
			continue
		}
		k := i + 1
		for k < len(s) && isDigit(s[k]) {
			k++
		}
		if !(k == len(s) || s[k] == 'e') {
			continue
		}
		d := s[i+1 : k]
		if len(d) < 2 {
			continue
		}
		t := len(d)
		for t > 1 && d[t-1] == '0' {
			t--
		}
		if t == len(d) {
			continue
		}
		s = s[:i+1] + d[:t] + s[k:]
		break
	}
	// 5: \.(?=e|$) -> ""
	for i := 0; i < len(s); i++ {
		if s[i] == '.' && (i+1 == len(s) || s[i+1] == 'e') {
			s = s[:i] + s[i+1:]
			break
		}
	}
	return s
}

func printString(raw string, o *printOpts) string {
	content := raw[1 : len(raw)-1]
	preferred, alternate := byte('"'), byte('\'')
	if o.singleQuote {
		preferred, alternate = '\'', '"'
	}
	pc, ac := 0, 0
	for i := 0; i < len(content); i++ {
		if content[i] == preferred {
			pc++
		} else if content[i] == alternate {
			ac++
		}
	}
	enclosing := preferred
	if pc > ac {
		enclosing = alternate
	}
	if raw[0] == enclosing {
		return raw
	}
	return makeString(content, enclosing)
}

func makeString(raw string, enclosing byte) string {
	other := byte('\'')
	if enclosing == '\'' {
		other = '"'
	}
	var b strings.Builder
	b.WriteByte(enclosing)
	for i := 0; i < len(raw); i++ {
		c := raw[i]
		if c == '\\' && i+1 < len(raw) && (raw[i+1] == '"' || raw[i+1] == '\'' || raw[i+1] == '\\') {
			e := raw[i+1]
			if e == other {
				b.WriteByte(e)
			} else {
				b.WriteByte('\\')
				b.WriteByte(e)
			}
			i++
			continue
		}
		if c == '"' || c == '\'' {
			if c == enclosing {
				b.WriteByte('\\')
			}
			b.WriteByte(c)
			continue
		}
		b.WriteByte(c)
	}
	b.WriteByte(enclosing)
	return b.String()
}
