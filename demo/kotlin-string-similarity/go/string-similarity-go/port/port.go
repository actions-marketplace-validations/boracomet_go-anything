// Package port is the Go port of `src/main/kotlin/com/aallam/similarity/Facade.kt` (Kotlin): the
// algorithms of string-similarity-kotlin (MIT, Mouaad Aallam) behind the facade's functions.
//
// Kotlin strings are UTF-16: every length, index and comparison below is on UTF-16 code units, so
// an emoji is two units and a pair of them can be "transposed" half by half, as in the original.
package port

import (
	"math"
	"unicode/utf16"
)

func units(s string) []uint16 { return utf16.Encode([]rune(s)) }

func equal(a, b []uint16) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// levenshtein is Levenshtein.distance (Wagner–Fischer with two rows, stopping at limit).
func levenshtein(first, second []uint16, limit int32) int32 {
	if equal(first, second) {
		return 0
	}
	if len(first) == 0 {
		return int32(len(second))
	}
	if len(second) == 0 {
		return int32(len(first))
	}
	cost := make([]int32, len(first)+1)
	for i := range cost {
		cost[i] = int32(i)
	}
	newCost := make([]int32, len(first)+1)
	for i := 1; i <= len(second); i++ {
		newCost[0] = int32(i)
		minCost := int32(i)
		for j := 1; j <= len(first); j++ {
			edit := int32(1)
			if first[j-1] == second[i-1] {
				edit = 0
			}
			newCost[j] = min(cost[j]+1, newCost[j-1]+1, cost[j-1]+edit)
			minCost = min(minCost, newCost[j])
		}
		if minCost >= limit {
			return limit
		}
		cost, newCost = newCost, cost
	}
	return cost[len(cost)-1]
}

// Levenshtein is the port of `levenshtein` (src/main/kotlin/com/aallam/similarity/Facade.kt:8).
//
// limit defaults to Int.MAX_VALUE in the original: nil means the caller left it out.
func Levenshtein(first string, second string, limit *int64) (int64, error) {
	l := int32(math.MaxInt32)
	if limit != nil {
		l = int32(*limit)
	}
	return int64(levenshtein(units(first), units(second), l)), nil
}

// NormalizedLevenshtein is the port of `normalizedLevenshtein` (Facade.kt:11).
func NormalizedLevenshtein(first string, second string) (float64, error) {
	a, b := units(first), units(second)
	maxLength := max(len(a), len(b))
	if maxLength == 0 {
		return 0, nil
	}
	return float64(levenshtein(a, b, math.MaxInt32)) / float64(maxLength), nil
}

// DamerauLevenshtein is the port of `damerauLevenshtein` (Facade.kt:14): the distance with
// adjacent transpositions, by the last row each character was seen on.
func DamerauLevenshtein(first string, second string) (int64, error) {
	a, b := units(first), units(second)
	n, m := len(a), len(b)
	infinity := n + m
	rowIndex := map[uint16]int{}
	d := make([][]int, n+2)
	for i := range d {
		d[i] = make([]int, m+2)
	}
	for i := range a {
		d[i+1][0] = infinity
		d[i+1][1] = i
	}
	for j := range b {
		d[0][j+1] = infinity
		d[1][j+1] = j
	}
	for i := 1; i <= n; i++ {
		lastMatch := 0
		for j := 1; j <= m; j++ {
			lastRow := rowIndex[b[j-1]]
			previousMatch := lastMatch
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
				lastMatch = j
			}
			substitution := d[i][j] + cost
			insertion := d[i+1][j] + 1
			deletion := d[i][j+1] + 1
			transposition := d[lastRow][previousMatch] + (i - lastRow - 1) + 1 + (j - previousMatch - 1)
			d[i+1][j+1] = min(substitution, insertion, deletion, transposition)
		}
		rowIndex[a[i-1]] = i
	}
	return int64(d[n+1][m+1]), nil
}

// OptimalStringAlignment is the port of `optimalStringAlignment` (Facade.kt:17).
func OptimalStringAlignment(first string, second string) (int64, error) {
	a, b := units(first), units(second)
	if equal(a, b) {
		return 0, nil
	}
	n, m := len(a), len(b)
	if n == 0 {
		return int64(m), nil
	}
	if m == 0 {
		return int64(n), nil
	}
	d := make([][]int, n+2)
	for i := range d {
		d[i] = make([]int, m+2)
	}
	for i := 0; i <= n; i++ {
		d[i][0] = i
	}
	for j := 0; j <= m; j++ {
		d[0][j] = j
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			cost := 1
			if a[i-1] == b[j-1] {
				cost = 0
			}
			d[i][j] = min(d[i-1][j-1]+cost, d[i][j-1]+1, d[i-1][j]+1)
			if i > 1 && j > 1 && a[i-1] == b[j-2] && a[i-2] == b[j-1] {
				d[i][j] = min(d[i][j], d[i-2][j-2]+cost)
			}
		}
	}
	return int64(d[n][m]), nil
}

func lcsLength(a, b []uint16) int {
	n, m := len(a), len(b)
	c := make([][]int, n+1)
	for i := range c {
		c[i] = make([]int, m+1)
	}
	for i := 1; i <= n; i++ {
		for j := 1; j <= m; j++ {
			if a[i-1] == b[j-1] {
				c[i][j] = c[i-1][j-1] + 1
			} else {
				c[i][j] = max(c[i][j-1], c[i-1][j])
			}
		}
	}
	return c[n][m]
}

// LcsLength is the port of `lcsLength` (Facade.kt:20).
func LcsLength(first string, second string) (int64, error) {
	return int64(lcsLength(units(first), units(second))), nil
}

// LcsDistance is the port of `lcsDistance` (Facade.kt:23).
func LcsDistance(first string, second string) (int64, error) {
	a, b := units(first), units(second)
	if equal(a, b) {
		return 0, nil
	}
	return int64(len(a) + len(b) - 2*lcsLength(a, b)), nil
}

// less is Kotlin's String.compareTo: UTF-16 units in order, then the shorter first.
func less(a, b []uint16) bool {
	for i := 0; i < len(a) && i < len(b); i++ {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return len(a) < len(b)
}

// JaroWinkler is the port of `jaroWinkler` (Facade.kt:26): JaroWinkler().similarity with the
// default threshold 0.7. As in the original, `min` and `max` are the strings in lexicographic
// order (minOf/maxOf of Strings), the match count is a Float (so the Jaro sum is computed in
// float32 before it widens), and the common prefix is not capped at four.
func JaroWinkler(first string, second string) (float64, error) {
	f, s := units(first), units(second)
	if equal(f, s) {
		return 1.0, nil
	}
	lo, hi := f, s
	if less(s, f) {
		lo, hi = s, f
	}
	rng := max(len(hi)/2-1, 0)
	matchIndexes := make([]int, len(lo))
	for i := range matchIndexes {
		matchIndexes[i] = -1
	}
	matchFlags := make([]bool, len(hi))
	matches := 0
	for i, c := range lo {
		xi := max(i-rng, 0)
		xn := min(i+rng+1, len(hi))
		for ; xi < xn; xi++ {
			if !matchFlags[xi] && c == hi[xi] {
				matchIndexes[i] = xi
				matchFlags[xi] = true
				matches++
				break
			}
		}
	}
	ms1 := make([]uint16, 0, matches)
	for i, c := range lo {
		if matchIndexes[i] != -1 {
			ms1 = append(ms1, c)
		}
	}
	ms2 := make([]uint16, 0, matches)
	for i, c := range hi {
		if matchFlags[i] {
			ms2 = append(ms2, c)
		}
	}
	transpositions := 0
	for i := range ms1 {
		if ms1[i] != ms2[i] {
			transpositions++
		}
	}
	transpositions /= 2
	prefix := 0
	for i := range lo {
		if lo[i] != hi[i] {
			break
		}
		prefix++
	}
	scaling := math.Min(0.1, 1.0/float64(len(hi)))
	m := float32(matches)
	if m == 0 {
		return 0, nil
	}
	t := float32(transpositions)
	sum := m/float32(len(f)) + m/float32(len(s)) + (m-t)/m
	sj := float64(sum) / 3.0
	if sj > 0.7 {
		// The JVM rounds the product before the sum; on arm64 Go would fuse `a + b*c` into one
		// multiply-add with one rounding, which can differ in the last bit. The explicit
		// conversion keeps the two roundings (the Go spec: it forbids fusing across it).
		bonus := float64(scaling * float64(prefix) * (1 - sj))
		return sj + bonus, nil
	}
	return sj, nil
}
