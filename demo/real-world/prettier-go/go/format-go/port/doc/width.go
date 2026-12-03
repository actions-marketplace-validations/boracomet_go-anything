package doc

import (
	"strings"
	"unicode"
	"unicode/utf16"
	"unicode/utf8"
)

// shifted maps code units to the runes the generated patterns match: U+100000 + unit.
func shifted(units []uint16) string {
	var b strings.Builder
	b.Grow(len(units) * 4)
	for _, u := range units {
		b.WriteRune(0x100000 + rune(u))
	}
	return b.String()
}

// getStringWidth16 is src/utilities/get-string-width.js: the columns a string takes, counting
// emoji as 2 (1 for the narrow ones), wide and fullwidth characters as 2, and control
// characters and combining marks as 0.
func getStringWidth16(text []uint16) float64 {
	if len(text) == 0 {
		return 0
	}
	ascii := true
	for _, u := range text {
		if u < 0x20 || u > 0x7F {
			ascii = false
			break
		}
	}
	if ascii {
		return float64(len(text))
	}
	width := 0
	s := shifted(text)
	var rest []uint16
	last := 0
	for _, loc := range emojiRegex.FindAllStringIndex(s, -1) {
		if loc[0] == loc[1] {
			continue
		}
		if narrowEmojiRegex.MatchString(s[loc[0]:loc[1]]) {
			width++
		} else {
			width += 2
		}
		rest = appendUnits(rest, s[last:loc[0]])
		last = loc[1]
	}
	rest = appendUnits(rest, s[last:])
	for i := 0; i < len(rest); i++ {
		cp := rune(rest[i])
		if utf16.IsSurrogate(cp) && i+1 < len(rest) {
			if pair := utf16.DecodeRune(cp, rune(rest[i+1])); pair != utf8.RuneError {
				cp = pair
				i++
			}
		}
		if cp <= 31 || (cp >= 127 && cp <= 159) {
			continue
		}
		if unicode.In(cp, unicode.Mn, unicode.Me) {
			continue
		}
		if inRanges(fullwidthRanges, cp) || inRanges(wideRanges, cp) {
			width += 2
		} else {
			width++
		}
	}
	return float64(width)
}

// appendUnits reads a shifted string back into code units.
func appendUnits(dst []uint16, s string) []uint16 {
	for len(s) > 0 {
		r, n := utf8.DecodeRuneInString(s)
		dst = append(dst, uint16(r-0x100000))
		s = s[n:]
	}
	return dst
}

// inRanges is get-east-asian-width's isInRange: a binary search over pairs of first and last.
func inRanges(ranges []rune, cp rune) bool {
	low, high := 0, len(ranges)/2-1
	for low <= high {
		mid := (low + high) / 2
		i := mid * 2
		switch {
		case cp < ranges[i]:
			high = mid - 1
		case cp > ranges[i+1]:
			low = mid + 1
		default:
			return true
		}
	}
	return false
}

// StringWidth is getStringWidth for Go (UTF-8) text: ASCII is counted by bytes, anything else
// in UTF-16 code units as JavaScript holds it.
func StringWidth(s string) int {
	for i := 0; i < len(s); i++ {
		if c := s[i]; c < 0x20 || c > 0x7F {
			return int(getStringWidth16(utf16.Encode([]rune(s))))
		}
	}
	return len(s)
}
