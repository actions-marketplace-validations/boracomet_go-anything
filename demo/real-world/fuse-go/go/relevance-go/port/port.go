// Package port is the Go port of `src/go/relevance.ts` (TypeScript/JavaScript): Fuse.js v7.5.0's
// score for one string of a string list, built from `BitapSearch` (src/search/bitap/), the field
// norm (src/tools/fieldNorm.ts) and `computeScoreSingle` (src/core/computeScore.ts).
//
// Text is handled as Fuse handles it, in UTF-16 code units: an emoji is two positions, and the
// pattern alphabet is keyed by code unit. Bitap's bit arrays hold what JavaScript's bitwise
// operators see (ToInt32 of each value, 0 for a hole). JavaScript's `toLowerCase`, `trim` and
// `normalize('NFD')` are in js.go.
package port

import (
	"errors"
	"math"
	"strconv"
	"unicode/utf16"

	"relevance_go/goany"
)

// maxBits is MAX_BITS of src/search/bitap/constants.ts.
const maxBits = 32

// options are the RelevanceOptions after checkOptions, with Config's defaults.
type options struct {
	isCaseSensitive    bool
	ignoreDiacritics   bool
	ignoreLocation     bool
	findAllMatches     bool
	ignoreFieldNorm    bool
	threshold          float64
	location           float64
	distance           float64
	minMatchCharLength float64
	fieldNormWeight    float64
}

func defaults() options {
	return options{threshold: 0.6, location: 0, distance: 100, minMatchCharLength: 1, fieldNormWeight: 1}
}

func typeError(message string) error { return errors.New("TypeError: " + message) }

// marker is the key and value of a one-key `{"$...": x}` object: how the bridge carries a
// JavaScript value JSON cannot show.
func marker(v goany.Value) (string, goany.Value, bool) {
	m := v.Members()
	if v.Kind() == goany.KindObject && len(m) == 1 && len(m[0].Key) > 0 && m[0].Key[0] == '$' {
		return m[0].Key, m[0].Value, true
	}
	return "", goany.Value{}, false
}

// number is a JavaScript number: a plain one or a `{"$num": ...}` marker.
func number(v goany.Value) (float64, bool) {
	if v.Kind() == goany.KindNumber {
		f, err := strconv.ParseFloat(v.Literal(), 64)
		return f, err == nil || errors.Is(err, strconv.ErrRange)
	}
	if key, _, ok := marker(v); ok && key == "$num" {
		f, err := goany.Float64(v)
		return f, err == nil
	}
	return 0, false
}

// parseOptions is `checkOptions` of the adapter, and the defaults BitapSearch and relevance fill.
func parseOptions(v goany.Value) (options, error) {
	o := defaults()
	notObject := typeError("options must be an object")
	if v.Kind() != goany.KindObject {
		return o, notObject
	}
	if key, inner, ok := marker(v); ok {
		switch key {
		case "$undefined", "$num", "$bigint", "$utf16":
			return o, notObject
		case "$bytes", "$buffer":
			// A Uint8Array: Object.entries lists its indexes.
			if inner.Kind() == goany.KindArray && len(inner.Items()) > 0 {
				return o, typeError("unsupported option 0")
			}
			return o, nil
		case "$date", "$map", "$set":
			// Objects with no own enumerable properties.
			return o, nil
		}
	}
	for _, m := range v.Members() {
		if m.Value.IsUndefined() {
			continue
		}
		var flag *bool
		switch m.Key {
		case "isCaseSensitive":
			flag = &o.isCaseSensitive
		case "ignoreDiacritics":
			flag = &o.ignoreDiacritics
		case "ignoreLocation":
			flag = &o.ignoreLocation
		case "findAllMatches":
			flag = &o.findAllMatches
		case "ignoreFieldNorm":
			flag = &o.ignoreFieldNorm
		}
		if flag != nil {
			b, ok := m.Value.AsBool()
			if !ok {
				return o, typeError(m.Key + " must be a boolean")
			}
			*flag = b
			continue
		}
		var slot *float64
		switch m.Key {
		case "threshold":
			slot = &o.threshold
		case "location":
			slot = &o.location
		case "distance":
			slot = &o.distance
		case "minMatchCharLength":
			slot = &o.minMatchCharLength
		case "fieldNormWeight":
			slot = &o.fieldNormWeight
		default:
			return o, typeError("unsupported option " + m.Key)
		}
		n, ok := number(m.Value)
		if !ok || math.IsNaN(n) || math.IsInf(n, 0) {
			return o, typeError(m.Key + " must be a finite number")
		}
		if m.Key == "location" && n != math.Trunc(n) {
			return o, typeError("location must be an integer")
		}
		*slot = n
	}
	return o, nil
}

// chunk is a BitapChunk: up to 32 units of the pattern, its alphabet and where it starts.
type chunk struct {
	pattern    []uint16
	alphabet   map[uint16]int32
	startIndex int
}

// createPatternAlphabet is src/search/bitap/createPatternAlphabet.ts.
func createPatternAlphabet(pattern []uint16) map[uint16]int32 {
	mask := make(map[uint16]int32, len(pattern))
	n := len(pattern)
	for i, c := range pattern {
		mask[c] |= shl(1, n-i-1)
	}
	return mask
}

// shl is JavaScript's `a << b`: the shift count is taken mod 32.
func shl(a int32, b int) int32 { return int32(uint32(a) << (uint(b) & 31)) }

// prepare lowercases and strips diacritics as BitapSearch does with the pattern and the text.
func prepare(s string, o options) []uint16 {
	if !o.isCaseSensitive {
		s = toLowerCase(s)
	}
	if o.ignoreDiacritics {
		s = stripDiacritics(s)
	}
	return utf16.Encode([]rune(s))
}

// newChunks is the constructor of BitapSearch.
func newChunks(pattern []uint16) []chunk {
	var chunks []chunk
	add := func(p []uint16, start int) {
		chunks = append(chunks, chunk{pattern: p, alphabet: createPatternAlphabet(p), startIndex: start})
	}
	n := len(pattern)
	switch {
	case n == 0:
	case n > maxBits:
		remainder := n % maxBits
		end := n - remainder
		for i := 0; i < end; i += maxBits {
			add(pattern[i:i+maxBits], i)
		}
		if remainder != 0 {
			start := n - maxBits
			add(pattern[start:], start)
		}
	default:
		add(pattern, 0)
	}
	return chunks
}

// searchIn is BitapSearch.searchIn without includeMatches (the adapter never sets it).
func searchIn(pattern []uint16, chunks []chunk, text []uint16, o options) (bool, float64) {
	if equalUnits(pattern, text) {
		if float64(len(text)) < o.minMatchCharLength {
			return false, 1
		}
		return true, 0
	}
	total := 0.0
	hasMatches := false
	for _, c := range chunks {
		isMatch, score := search(text, c.pattern, c.alphabet, o.location+float64(c.startIndex), o)
		if isMatch {
			hasMatches = true
		}
		total += score
	}
	if !hasMatches {
		return false, 1
	}
	return true, total / float64(len(chunks))
}

func equalUnits(a, b []uint16) bool {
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

// indexOf is String.prototype.indexOf on code units, for a non-empty pattern.
func indexOf(text, pattern []uint16, from int) int {
	if from < 0 {
		from = 0
	}
	for i := from; i+len(pattern) <= len(text); i++ {
		if equalUnits(text[i:i+len(pattern)], pattern) {
			return i
		}
	}
	return -1
}

// bits is a JavaScript array of numbers as bitwise operators read it: a hole or an index past
// the end is undefined, which is 0.
type bits []int32

func (b bits) at(i int) int32 {
	if i < 0 || i >= len(b) {
		return 0
	}
	return b[i]
}

// search is src/search/bitap/search.ts with includeMatches false.
func search(text, pattern []uint16, alphabet map[uint16]int32, location float64, o options) (bool, float64) {
	patternLen := len(pattern)
	textLen := len(text)
	expectedLocation := math.Max(0, math.Min(location, float64(textLen)))
	currentThreshold := o.threshold
	bestLocation := expectedLocation

	calcScore := func(errs int, currentLocation float64) float64 {
		accuracy := float64(errs) / float64(patternLen)
		if o.ignoreLocation {
			return accuracy
		}
		proximity := math.Abs(expectedLocation - currentLocation)
		if o.distance == 0 {
			if proximity != 0 {
				return 1.0
			}
			return accuracy
		}
		return accuracy + proximity/o.distance
	}

	computeMatches := o.minMatchCharLength > 1
	var matchMask []bool
	if computeMatches {
		matchMask = make([]bool, textLen)
	}

	for {
		index := indexOf(text, pattern, int(bestLocation))
		if index < 0 {
			break
		}
		score := calcScore(0, float64(index))
		currentThreshold = math.Min(score, currentThreshold)
		bestLocation = float64(index + patternLen)
		if computeMatches {
			for i := 0; i < patternLen; i++ {
				matchMask[index+i] = true
			}
		}
	}

	best := -1
	var lastBitArr bits
	finalScore := 1.0
	bestErrors := 0
	binMax := patternLen + textLen
	mask := shl(1, patternLen-1)
	expected := int(expectedLocation)

	for i := 0; i < patternLen; i++ {
		binMin := 0
		binMid := binMax
		for binMin < binMid {
			score := calcScore(i, float64(expected+binMid))
			if score <= currentThreshold {
				binMin = binMid
			} else {
				binMax = binMid
			}
			binMid = (binMax-binMin)/2 + binMin
		}
		binMax = binMid

		start := max(1, expected-binMid+1)
		var finish int
		if o.findAllMatches {
			finish = textLen
		} else {
			finish = min(expected+binMid, textLen) + patternLen
		}

		bitArr := make(bits, finish+2)
		// (1 << i) - 1 is a double; every later read goes through ToInt32.
		bitArr[finish+1] = toInt32(float64(shl(1, i)) - 1)

		for j := finish; j >= start; j-- {
			currentLocation := j - 1
			var charMatch int32
			if currentLocation >= 0 && currentLocation < textLen {
				charMatch = alphabet[text[currentLocation]]
			}
			bitArr[j] = (shl(bitArr.at(j+1), 1) | 1) & charMatch
			if i != 0 {
				bitArr[j] |= shl(lastBitArr.at(j+1)|lastBitArr.at(j), 1) | 1 | lastBitArr.at(j+1)
			}
			if bitArr[j]&mask != 0 {
				finalScore = calcScore(i, float64(currentLocation))
				if finalScore <= currentThreshold {
					currentThreshold = finalScore
					best = currentLocation
					bestErrors = i
					if best <= expected {
						break
					}
					start = max(1, 2*expected-best)
				}
			}
		}

		if calcScore(i+1, expectedLocation) > currentThreshold {
			break
		}
		lastBitArr = bitArr
	}

	if computeMatches && best >= 0 {
		matchEnd := min(textLen-1, best+patternLen-1+bestErrors)
		for k := best; k <= matchEnd; k++ {
			if alphabet[text[k]] != 0 {
				matchMask[k] = true
			}
		}
	}

	isMatch := best >= 0
	score := math.Max(0.001, finalScore)
	if computeMatches && !hasIndices(matchMask, o.minMatchCharLength) {
		isMatch = false
	}
	return isMatch, score
}

// toInt32 is JavaScript's ToInt32 for a finite integer-valued double.
func toInt32(f float64) int32 {
	return int32(uint32(int64(math.Mod(f, 4294967296))))
}

// hasIndices says whether convertMaskToIndices finds at least one run of at least min matches.
func hasIndices(mask []bool, min float64) bool {
	start := -1
	i := 0
	for ; i < len(mask); i++ {
		if mask[i] && start == -1 {
			start = i
		} else if !mask[i] && start != -1 {
			if float64(i-1-start+1) >= min {
				return true
			}
			start = -1
		}
	}
	return i > 0 && mask[i-1] && float64(i-start) >= min
}

// countTokens is the word count of src/tools/fieldNorm.ts: runs of anything but ASCII
// whitespace and NBSP, at least 1.
func countTokens(units []uint16) int {
	tokens := 0
	inWord := false
	for _, c := range units {
		if (c >= 9 && c <= 13) || c == 32 || c == 160 {
			inWord = false
		} else if !inWord {
			tokens++
			inWord = true
		}
	}
	return max(tokens, 1)
}

// fieldNorm is norm(weight, 3).get for a value of the given word count.
func fieldNorm(tokens int, weight float64) float64 {
	return mathRound(1000/pow(float64(tokens), 0.5*weight)) / 1000
}

// mathRound is Math.round: the nearest integer, halves up.
func mathRound(x float64) float64 {
	if math.IsNaN(x) || math.IsInf(x, 0) || x == math.Trunc(x) {
		return x
	}
	r := math.Floor(x)
	if x-r >= 0.5 {
		r++
	}
	if r == 0 && math.Signbit(x) {
		return math.Copysign(0, -1)
	}
	return r
}

// Relevance is the port of `relevance` (src/go/relevance.ts:27).
func Relevance(text string, pattern string, options goany.Value) (float64, error) {
	o, err := parseOptions(options)
	if err != nil {
		return 0, err
	}
	if isBlank(text) {
		return math.Inf(-1), nil
	}
	p := prepare(pattern, o)
	units := utf16.Encode([]rune(text))
	isMatch, score := searchIn(p, newChunks(p), prepare(text, o), o)
	if !isMatch {
		return math.Inf(-1), nil
	}
	norm := fieldNorm(countTokens(units), o.fieldNormWeight)
	exponent := norm
	if o.ignoreFieldNorm {
		exponent = 1
	}
	return -pow(score, exponent), nil
}
