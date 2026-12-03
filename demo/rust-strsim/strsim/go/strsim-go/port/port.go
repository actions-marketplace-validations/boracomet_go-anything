// Package port is the Go port of four functions of strsim 0.11.1 (`src/lib.rs`, Rust, MIT):
// Levenshtein and Jaro(-Winkler) similarity over the characters (Unicode scalar values) of two
// strings, as Rust's `chars()` reads them: Go's runes.
package port

// Jaro is the port of `jaro` (src/lib.rs:186), through `generic_jaro`.
func Jaro(a string, b string) (float64, error) {
	return jaro([]rune(a), []rune(b)), nil
}

func jaro(a, b []rune) float64 {
	aLen, bLen := len(a), len(b)
	if aLen == 0 && bLen == 0 {
		return 1.0
	} else if aLen == 0 || bLen == 0 {
		return 0.0
	}
	searchRange := max(aLen, bLen) / 2
	if searchRange > 0 {
		searchRange--
	}
	aFlags := make([]bool, aLen)
	bFlags := make([]bool, bLen)
	matches := 0
	for i, aElem := range a {
		minBound := 0
		if i > searchRange {
			minBound = i - searchRange
		}
		maxBound := min(bLen, i+searchRange+1)
		for j := 0; j < maxBound; j++ {
			if minBound <= j && aElem == b[j] && !bFlags[j] {
				aFlags[i] = true
				bFlags[j] = true
				matches++
				break
			}
		}
	}
	transpositions := 0
	if matches != 0 {
		j := 0
		for i, aFlag := range aFlags {
			if !aFlag {
				continue
			}
			for j < bLen && !bFlags[j] {
				j++
			}
			if j < bLen {
				if a[i] != b[j] {
					transpositions++
				}
				j++
			}
		}
	}
	transpositions /= 2
	if matches == 0 {
		return 0.0
	}
	m := float64(matches)
	return (m/float64(aLen) + m/float64(bLen) + float64(matches-transpositions)/m) / 3.0
}

// JaroWinkler is the port of `jaro_winkler` (src/lib.rs:221): Jaro, raised for a common prefix
// of up to four characters when above 0.7.
func JaroWinkler(a string, b string) (float64, error) {
	ar, br := []rune(a), []rune(b)
	sim := jaro(ar, br)
	if sim > 0.7 {
		prefix := 0
		for prefix < 4 && prefix < len(ar) && prefix < len(br) && ar[prefix] == br[prefix] {
			prefix++
		}
		// The explicit conversion rounds the product before the sum, as Rust does: without it Go
		// may fuse the multiply and the add into one FMA on arm64, which differs in the last digit.
		boost := float64(0.1 * float64(prefix) * (1.0 - sim))
		return sim + boost, nil
	}
	return sim, nil
}

// Levenshtein is the port of `levenshtein` (src/lib.rs:269), through `generic_levenshtein`.
func Levenshtein(a string, b string) (int64, error) {
	return int64(levenshtein([]rune(a), []rune(b))), nil
}

func levenshtein(a, b []rune) int {
	cache := make([]int, len(b))
	for i := range cache {
		cache[i] = i + 1
	}
	result := len(b)
	for i, aElem := range a {
		result = i + 1
		distanceB := i
		for j, bElem := range b {
			cost := 0
			if aElem != bElem {
				cost = 1
			}
			distanceA := distanceB + cost
			distanceB = cache[j]
			result = min(result+1, min(distanceA, distanceB+1))
			cache[j] = result
		}
	}
	return result
}

// NormalizedLevenshtein is the port of `normalized_levenshtein` (src/lib.rs:285).
func NormalizedLevenshtein(a string, b string) (float64, error) {
	if a == "" && b == "" {
		return 1.0, nil
	}
	ar, br := []rune(a), []rune(b)
	return 1.0 - float64(levenshtein(ar, br))/float64(max(len(ar), len(br))), nil
}
