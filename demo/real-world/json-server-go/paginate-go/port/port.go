// Package port is the Go port of `src/paginate.ts` of json-server (MIT, see LICENSE-json-server
// next to this module).
package port

import (
	"errors"
	"math"
	"strconv"
	"unicode/utf16"

	"paginate_go/goany"
)

// Paginate is the port of `paginate` (src/paginate.ts:11). `paginate<T>(items: T[], ...)` is
// generic; the bridge hands `items` over as the JS value the caller passed, so this answers what
// the original answers to any of them: an array or a string is sliced, `null` and `undefined`
// throw on `.length`, anything else throws on `.slice`.
func Paginate(items goany.Value, page float64, perPage float64) (goany.Value, error) {
	var total float64
	var units []uint16
	switch {
	case items.IsNull():
		return goany.Value{}, errors.New("TypeError: Cannot read properties of null (reading 'length')")
	case items.IsUndefined():
		return goany.Value{}, errors.New("TypeError: Cannot read properties of undefined (reading 'length')")
	case items.Kind() == goany.KindArray:
		total = float64(len(items.Items()))
	default:
		var ok bool
		if units, ok = stringUnits(items); !ok {
			// `items.length` is undefined, so the page arithmetic runs on NaN; `items.slice`
			// then throws.
			return goany.Value{}, errors.New("TypeError: items.slice is not a function")
		}
		total = float64(len(units))
	}

	safePerPage := 1.0
	if !math.IsInf(perPage, 0) && !math.IsNaN(perPage) && perPage > 0 {
		safePerPage = math.Floor(perPage)
	}
	pages := jsMax(1, math.Ceil(total/safePerPage))
	safePage := 1.0
	if !math.IsInf(page, 0) && !math.IsNaN(page) {
		safePage = math.Floor(page)
	}
	current := jsMax(1, jsMin(safePage, pages))
	prev, next := goany.Null(), goany.Null()
	if current > 1 {
		prev = goany.Float(current - 1)
	}
	if current < pages {
		next = goany.Float(current + 1)
	}
	start := (current - 1) * safePerPage
	end := start + safePerPage

	var data goany.Value
	if items.Kind() == goany.KindArray {
		s, e := sliceBounds(len(items.Items()), start, end)
		data = goany.Array(items.Items()[s:e]...)
	} else {
		s, e := sliceBounds(len(units), start, end)
		data = jsString(units[s:e])
	}
	return goany.Object(
		goany.Member{Key: "first", Value: goany.Float(1)},
		goany.Member{Key: "prev", Value: prev},
		goany.Member{Key: "next", Value: next},
		goany.Member{Key: "last", Value: goany.Float(pages)},
		goany.Member{Key: "pages", Value: goany.Float(pages)},
		goany.Member{Key: "items", Value: goany.Float(total)},
		goany.Member{Key: "data", Value: data},
	), nil
}

// jsMax and jsMin are Math.max and Math.min of two numbers: NaN wins.
func jsMax(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Max(a, b)
}

func jsMin(a, b float64) float64 {
	if math.IsNaN(a) || math.IsNaN(b) {
		return math.NaN()
	}
	return math.Min(a, b)
}

// sliceBounds is how `slice(start, end)` turns its arguments into offsets on a length: NaN is 0,
// a negative offset counts from the end, and both are clamped to the length.
func sliceBounds(n int, start, end float64) (int, int) {
	clamp := func(x float64) int {
		if math.IsNaN(x) {
			return 0
		}
		x = math.Trunc(x)
		if x < 0 {
			return int(math.Max(float64(n)+x, 0))
		}
		return int(math.Min(x, float64(n)))
	}
	s, e := clamp(start), clamp(end)
	return s, max(s, e)
}

// stringUnits returns the UTF-16 code units of a JS string: a plain string, or one with a lone
// surrogate, which crosses as {"$utf16": [units]}.
func stringUnits(v goany.Value) ([]uint16, bool) {
	if s, ok := v.AsString(); ok {
		return utf16.Encode([]rune(s)), true
	}
	m := v.Members()
	if v.Kind() != goany.KindObject || len(m) != 1 || m[0].Key != "$utf16" || m[0].Value.Kind() != goany.KindArray {
		return nil, false
	}
	units := make([]uint16, 0, m[0].Value.Len())
	for _, u := range m[0].Value.Items() {
		n, err := strconv.ParseUint(u.Literal(), 10, 16)
		if err != nil {
			return nil, false
		}
		units = append(units, uint16(n))
	}
	return units, true
}

// jsString is a JS string from UTF-16 code units: a plain string when they are well-formed, else
// the {"$utf16": [units]} marker, which the wrapper turns back into the exact JS string.
func jsString(units []uint16) goany.Value {
	for i := 0; i < len(units); i++ {
		u := units[i]
		if u >= 0xD800 && u < 0xDC00 && i+1 < len(units) && units[i+1] >= 0xDC00 && units[i+1] < 0xE000 {
			i++
			continue
		}
		if u >= 0xD800 && u < 0xE000 {
			out := make([]goany.Value, len(units))
			for j, u := range units {
				out[j] = goany.Int(int64(u))
			}
			return goany.Object(goany.Member{Key: "$utf16", Value: goany.Array(out...)})
		}
	}
	return goany.Str(string(utf16.Decode(units)))
}
