// Package port is the Go port of the string helpers of apple/swift-argument-parser
// (Sources/ArgumentParser/Utilities/StringExtensions.swift), through the free functions of
// Functions.swift.
//
// Swift counts, compares and splits a String by Character, that is by extended grapheme cluster,
// and compares two Characters by canonical equivalence: `"é" == "e\u{301}"`. Go counts bytes and
// code points, so every function here first cuts the text into clusters (uniseg) and compares
// them in NFC (x/text). Swift stops the program where Go would wrap or go on; a port stops the
// same way with a panic, which the wrapper turns into the same trap.
package port

import (
	"math"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/rivo/uniseg"
	"golang.org/x/text/cases"
	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// clusters cuts text into Characters.
func clusters(text string) []string {
	var out []string
	g := uniseg.NewGraphemes(text)
	for g.Next() {
		out = append(out, g.Str())
	}
	return out
}

// same is Character ==: canonical equivalence.
func same(a, b string) bool { return a == b || norm.NFC.String(a) == norm.NFC.String(b) }

var (
	lower = cases.Lower(language.Und)
	upper = cases.Upper(language.Und)
)

// lowercased and uppercased are String.lowercased() and uppercased() of one Character: the full
// Unicode mapping, with no context (a lone capital sigma is σ).
func lowercased(c string) string { return lower.String(c) }
func uppercased(c string) string { return upper.String(c) }

// isUppercase is Character.isUppercase: the Unicode Uppercase property of its first scalar
// (Lu and Other_Uppercase). Not "changes under lowercasing": 𝐀, a mathematical capital with no
// lowercase mapping, is uppercase to Swift (found by `diff`).
func isUppercase(c string) bool {
	r, _ := utf8.DecodeRuneInString(c)
	return unicode.IsUpper(r) || unicode.Is(unicode.Other_Uppercase, r)
}

// isLowercase is Character.isLowercase: the Lowercase property of its first scalar.
func isLowercase(c string) bool {
	r, _ := utf8.DecodeRuneInString(c)
	return unicode.IsLower(r) || unicode.Is(unicode.Other_Lowercase, r)
}

// repeatSpaces is String(repeating: " ", count: n): Swift stops on a negative count, and cannot
// allocate a string beyond memory.
func repeatSpaces(n int64) string {
	if n < 0 {
		// INFALLIBLE: Swift stops the program on a negative count ("Negative count not allowed")
		panic("go-anything: negative count")
	}
	return strings.Repeat(" ", int(n))
}

// maxIndent is the largest indent Functions.swift accepts: above it the entry point stops the
// program, before the library allocates gigabytes.
const maxIndent = 1_000_000

func checkIndent(n int64) {
	if n > maxIndent {
		// INFALLIBLE: the entry point of Functions.swift stops the program on an indent this large
		panic("go-anything: the indent is above 1000000 spaces")
	}
}

// split is split(separator: "\n", omittingEmptySubsequences: false) of clusters, at most
// maxSplits times (negative: no limit).
func split(cs []string, maxSplits int) [][]string {
	var out [][]string
	start := 0
	for i, c := range cs {
		if c == "\n" && (maxSplits < 0 || len(out) < maxSplits) {
			out = append(out, cs[start:i])
			start = i + 1
		}
	}
	return append(out, cs[start:])
}

func lastIndex(cs []string, c string) int {
	for i := len(cs) - 1; i >= 0; i-- {
		if cs[i] == c {
			return i
		}
	}
	return -1
}

func firstIndex(cs []string, c string) int {
	for i, x := range cs {
		if x == c {
			return i
		}
	}
	return -1
}

// Wrapped is the port of `wrapped(to:wrappingIndent:)`.
func Wrapped(text string, columns int64, wrappingIndent int64) (string, error) {
	checkIndent(wrappingIndent)
	if (wrappingIndent < 0 && columns > math.MaxInt64+wrappingIndent) || (wrappingIndent > 0 && columns < math.MinInt64+wrappingIndent) {
		// INFALLIBLE: `columns - wrappingIndent` overflows Int, which Swift stops on
		panic("go-anything: arithmetic overflow")
	}
	width := columns - wrappingIndent
	if width <= 0 {
		// INFALLIBLE: Swift asserts here ("should be always be greater than 0"), which stops a debug build
		panic("go-anything: columns - wrappingIndent must be greater than 0")
	}
	cs := clusters(text)
	n := int64(len(cs))
	var lines []string
	join := func(from, to int64) string { return strings.Join(cs[from:to], "") }
	for cur := int64(0); ; {
		end := cur + width
		if end > n || end < cur {
			end = n
		}
		chunk := cs[cur:end]
		switch {
		case lastIndex(chunk, "\n") >= 0:
			at := cur + int64(lastIndex(chunk, "\n"))
			for _, piece := range split(cs[cur:at], -1) {
				lines = append(lines, strings.Join(piece, ""))
			}
			cur = at + 1
			continue
		case end == n:
			lines = append(lines, join(cur, n))
		case lastIndex(chunk, " ") >= 0:
			at := cur + int64(lastIndex(chunk, " "))
			lines = append(lines, join(cur, at))
			cur = at + 1
			continue
		case firstIndex(cs[cur:], " ") >= 0:
			at := cur + int64(firstIndex(cs[cur:], " "))
			lines = append(lines, join(cur, at))
			cur = at + 1
			continue
		default:
			lines = append(lines, join(cur, n))
		}
		break
	}
	for i, l := range lines {
		if l != "" {
			lines[i] = repeatSpaces(wrappingIndent) + l
		}
	}
	return strings.Join(lines, "\n"), nil
}

// ConvertedToSnakeCase is the port of `convertedToSnakeCase(separator:)`; the free function
// takes the separator as a String and uses its first Character, or "_" when there is none.
func ConvertedToSnakeCase(text string, separator string) (string, error) {
	sep := "_"
	if sc := clusters(separator); len(sc) > 0 {
		sep = sc[0]
	}
	cs := clusters(text)
	if len(cs) == 0 {
		return "", nil
	}
	var result strings.Builder
	separateOnUppercase := true
	for i, c := range cs {
		if isUppercase(c) {
			if separateOnUppercase && result.Len() > 0 {
				result.WriteString(sep)
			}
			// If the next character is uppercase and the one after it lowercase, like "L" in
			// "URLSession", the next word starts there.
			separateOnUppercase = i+2 < len(cs) && isUppercase(cs[i+1]) && isLowercase(cs[i+2])
		} else {
			// After the separator itself, another one is not wanted before an uppercase letter.
			separateOnUppercase = !same(c, sep)
		}
		result.WriteString(lowercased(c))
	}
	return result.String(), nil
}

// EditDistance is the port of `editDistance(to:)`: the Levenshtein distance over Characters.
func EditDistance(text string, target string) (int64, error) {
	a, b := clusters(text), clusters(target)
	for i := range a {
		a[i] = norm.NFC.String(a[i])
	}
	for i := range b {
		b[i] = norm.NFC.String(b[i])
	}
	if len(a) == 0 || len(b) == 0 {
		return int64(max(len(a), len(b))), nil
	}
	previous := make([]int, len(b)+1)
	current := make([]int, len(b)+1)
	for j := range current {
		current[j] = j
	}
	for i := 1; i <= len(a); i++ {
		previous, current = current, previous
		current[0] = i
		for j := 1; j <= len(b); j++ {
			if a[i-1] == b[j-1] {
				current[j] = previous[j-1]
			} else {
				current[j] = min(previous[j], current[j-1], previous[j-1]) + 1
			}
		}
	}
	return int64(current[len(b)]), nil
}

// AddingPrefixWithAutodetectedStyle is the port of `addingPrefixWithAutodetectedStyle(_:)`.
func AddingPrefixWithAutodetectedStyle(text string, prefix string) (string, error) {
	cs := clusters(text)
	contains := func(c string) bool { return firstIndex(cs, c) >= 0 }
	switch {
	case contains("-"):
		return prefix + "-" + text, nil
	case contains("_"):
		return prefix + "_" + text, nil
	}
	upperInside := false
	for _, c := range cs {
		upperInside = upperInside || isUppercase(c)
	}
	if len(cs) > 0 && isLowercase(cs[0]) && upperInside {
		return prefix + uppercased(cs[0]) + strings.Join(cs[1:], ""), nil
	}
	return prefix + "-" + text, nil
}

// IndentingEachLine is the port of `indentingEachLine(by:)`.
func IndentingEachLine(text string, n int64) (string, error) {
	checkIndent(n)
	spacer := repeatSpaces(n)
	return indent(clusters(text), spacer), nil
}

func indent(cs []string, spacer string) string {
	var lines []string
	for _, piece := range split(cs, -1) {
		l := strings.Join(piece, "")
		if l != "" {
			l = spacer + l
		}
		lines = append(lines, l)
	}
	return strings.Join(lines, "\n")
}

// HangingIndentingEachLine is the port of `hangingIndentingEachLine(by:)`.
func HangingIndentingEachLine(text string, n int64) (string, error) {
	checkIndent(n)
	pieces := split(clusters(text), 1)
	if len(pieces) != 2 {
		var all []string
		for _, p := range pieces {
			all = append(all, strings.Join(p, ""))
		}
		return strings.Join(all, ""), nil
	}
	return strings.Join(pieces[0], "") + "\n" + indent(pieces[1], repeatSpaces(n)), nil
}
