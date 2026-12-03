package port

import "math"

// pow is Math.pow. V8 on macOS calls the system's pow, which is correctly rounded except within
// about 0.01 ulp of a midpoint. Go's math.Pow is up to an ulp or two off and fdlibm (V8's own
// ieee754::pow) differs on about 5% of random pairs, so the port computes x**y in double-double
// (about 90 correct bits) and rounds once. The special values, and results next to the
// overflow and subnormal limits, go to fdlibm.
func pow(x, y float64) float64 {
	if x < 0 && !math.IsInf(x, 0) && y == math.Trunc(y) && math.Abs(y) < 1<<53 {
		// (-x)**y, negated for an odd y.
		r := pow(-x, y)
		if math.Mod(y, 2) != 0 {
			r = -r
		}
		return r
	}
	if !(x > 0) || math.IsInf(x, 0) || x == 1 || y == 0 || math.IsNaN(y) || math.IsInf(y, 0) || x < 0x1p-1022 {
		return fdlibmPow(x, y)
	}
	p := ddMul(dd{y, 0}, ddLog(x))
	if !(math.Abs(p.hi) <= 700) {
		return fdlibmPow(x, y)
	}
	r := ddExp(p)
	return r.hi + r.lo
}

// dd is a double-double: hi + lo with |lo| at most half an ulp of hi. Every product is rounded
// with float64(): Go may otherwise fuse a*b+c into an FMA, which breaks the error terms.
type dd struct{ hi, lo float64 }

func twoSum(a, b float64) (float64, float64) {
	s := a + b
	bb := s - a
	return s, (a - (s - bb)) + (b - bb)
}

func quickTwoSum(a, b float64) dd {
	s := a + b
	return dd{s, b - (s - a)}
}

func ddAdd(a, b dd) dd {
	s, e := twoSum(a.hi, b.hi)
	t, f := twoSum(a.lo, b.lo)
	e += t
	r := quickTwoSum(s, e)
	r.lo += f
	return quickTwoSum(r.hi, r.lo)
}

func ddNeg(a dd) dd { return dd{-a.hi, -a.lo} }

func ddMul(a, b dd) dd {
	p := float64(a.hi * b.hi)
	e := math.FMA(a.hi, b.hi, -p)
	e += float64(a.hi*b.lo) + float64(a.lo*b.hi)
	return quickTwoSum(p, e)
}

func ddDiv(a, b dd) dd {
	q1 := a.hi / b.hi
	r := ddAdd(a, ddNeg(ddMul(b, dd{q1, 0})))
	q2 := r.hi / b.hi
	r = ddAdd(r, ddNeg(ddMul(b, dd{q2, 0})))
	q3 := r.hi / b.hi
	return ddAdd(quickTwoSum(q1, q2), dd{q3, 0})
}

func ddScale(a dd, e int) dd { return dd{math.Ldexp(a.hi, e), math.Ldexp(a.lo, e)} }

// ln2 is log(2) to 159 bits, as three doubles.
var ln2 = [3]float64{0x1.62e42fefa39efp-1, 0x1.abc9e3b39803fp-56, 0x1.7b57a079a1934p-111}

func ln2Times(k float64) dd {
	return ddAdd(ddAdd(ddMul(dd{k, 0}, dd{ln2[0], 0}), ddMul(dd{k, 0}, dd{ln2[1], 0})), dd{float64(k * ln2[2]), 0})
}

// ddLog is log(x) for a positive normal x: e*log(2) + 2*atanh((m-1)/(m+1)).
func ddLog(x float64) dd {
	m, e := math.Frexp(x)
	if m < math.Sqrt2/2 {
		m *= 2
		e--
	}
	den := quickTwoSum(twoSum(m, 1))
	s := ddDiv(dd{m - 1, 0}, den)
	s2 := ddMul(s, s)
	const terms = 30
	acc := ddDiv(dd{1, 0}, dd{2*terms + 1, 0})
	for k := terms - 1; k >= 0; k-- {
		acc = ddAdd(ddMul(acc, s2), ddDiv(dd{1, 0}, dd{float64(2*k + 1), 0}))
	}
	lnM := ddScale(ddMul(s, acc), 1)
	return ddAdd(ln2Times(float64(e)), lnM)
}

// ddExp is exp(p) for |p| <= 700: 2^k * exp(r)^512 with |r| <= log(2)/1024.
func ddExp(p dd) dd {
	k := math.Round(p.hi / ln2[0])
	r := ddAdd(p, ddNeg(ln2Times(k)))
	r = ddScale(r, -9)
	// Taylor series of exp(r) - 1.
	sum := dd{0, 0}
	term := dd{1, 0}
	for n := 1; n <= 14; n++ {
		term = ddDiv(ddMul(term, r), dd{float64(n), 0})
		sum = ddAdd(sum, term)
	}
	// (1 + s)^2 - 1 = s*(2 + s), kept relative to 1 so no bits are lost.
	for i := 0; i < 9; i++ {
		sum = ddMul(sum, ddAdd(dd{2, 0}, sum))
	}
	res := ddAdd(dd{1, 0}, sum)
	return ddScale(res, int(k))
}
