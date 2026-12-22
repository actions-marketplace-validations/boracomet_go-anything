package shrink

import (
	"cmp"
	"math"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// size is what "smaller" means: first the number of values and characters, then how plain they
// are. Every accepted input is smaller than the one before, so a search ends.
type size struct {
	parts int
	plain []weight
}

// weight is how plain one value is: a whole number, a boolean or a text (0), a number with a
// fraction (1), NaN and the infinities (2), digits too long for a 128-bit integer (3); then the
// digits it takes to write, then its distance from zero as a 128-bit number.
type weight struct {
	kind   uint8
	digits int
	hi, lo uint64
}

func (a weight) compare(b weight) int {
	return cmp.Or(cmp.Compare(a.kind, b.kind), cmp.Compare(a.digits, b.digits), cmp.Compare(a.hi, b.hi), cmp.Compare(a.lo, b.lo))
}

func (a size) less(b size) bool {
	if a.parts != b.parts {
		return a.parts < b.parts
	}
	return slices.CompareFunc(a.plain, b.plain, weight.compare) < 0
}

// sizeOf is the size of an input's arguments.
func sizeOf(input jsonv.Value) size {
	var s size
	for _, k := range parts {
		if v, ok := input.Get(k); ok {
			s.add(v)
		}
	}
	return s
}

func sizeOfValue(v jsonv.Value) size {
	var s size
	s.add(v)
	return s
}

func (s *size) add(v jsonv.Value) {
	s.parts += 2
	switch name, inner := form(v); {
	case name == "$undefined":
		s.parts--
		return
	case name == "$num":
		s.plain = append(s.plain, weight{kind: 2})
		return
	case (name == "$int" || name == "$bigint") && inner.Kind() == jsonv.String:
		if n, ok := integer(inner.Str()); ok {
			s.plain = append(s.plain, wholeWeight(n))
		} else {
			s.plain = append(s.plain, weight{kind: 3, digits: len(inner.Str())})
		}
		return
	}
	switch v.Kind() {
	case jsonv.Bool:
		w := weight{}
		if v.Bool() {
			w.lo = 1
		}
		s.plain = append(s.plain, w)
	case jsonv.Number:
		s.plain = append(s.plain, numberWeight(v))
	case jsonv.String:
		s.parts += utf8.RuneCountInString(v.Str())
		w := weight{}
		for _, r := range v.Str() {
			if r != 'a' {
				w.lo += uint64(r) + 1
			}
		}
		s.plain = append(s.plain, w)
	case jsonv.Array:
		for _, item := range v.Items() {
			s.add(item)
		}
	case jsonv.Object:
		for _, m := range v.Members() {
			s.parts += utf8.RuneCountInString(m.Key)
			s.add(m.Value)
		}
	}
}

// integer reads an integer of at most 127 bits, the most the weights hold.
func integer(text string) (*big.Int, bool) {
	n, ok := new(big.Int).SetString(text, 10)
	return n, ok && n.BitLen() <= 127
}

// wholeWeight is twice the distance from zero, and one more for a negative number.
func wholeWeight(n *big.Int) weight {
	d := new(big.Int).Abs(n)
	d.Lsh(d, 1)
	if n.Sign() < 0 {
		d.Add(d, big.NewInt(1))
	}
	lo := new(big.Int).And(d, new(big.Int).SetUint64(math.MaxUint64)).Uint64()
	return weight{hi: d.Rsh(d, 64).Uint64(), lo: lo}
}

// whole is a number written as an integer (`7`, not `7.0`).
func whole(v jsonv.Value) (*big.Int, bool) {
	if strings.ContainsAny(v.Literal(), ".eE") {
		return nil, false
	}
	return integer(v.Literal())
}

func numberWeight(v jsonv.Value) weight {
	if n, ok := whole(v); ok {
		return wholeWeight(n)
	}
	x, ok := v.Float()
	if !ok {
		x = math.MaxFloat64
	}
	bits := math.Float64bits(math.Abs(x))
	w := weight{hi: bits >> 63, lo: bits << 1}
	if math.Signbit(x) {
		w.lo |= 1
	}
	if x != math.Trunc(x) {
		w.kind, w.digits = 1, len(strconv.FormatFloat(x, 'e', -1, 64))
	}
	return w
}
