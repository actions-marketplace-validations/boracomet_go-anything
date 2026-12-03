// Package port is the Go port of FFmpeg's libavutil/rational.c (n9.1: av_reduce, av_mul_q,
// av_div_q, av_add_q, av_sub_q, av_d2q, av_nearer_q, av_q2intfloat) and of the AVRational
// functions of mathematics.c (av_rescale_q_rnd, av_rescale_q), behind the demo's wrappers, which
// pass an AVRational as its two ints and return one in out_num and out_den. LGPL-2.1-or-later
// like the code it ports (Copyright (c) 2003 Michael Niedermayer). An int arrives as int64 bits
// and is cut to 32 bits; the arithmetic wraps as the C does.
package port

import (
	"math"
	"math/bits"
)

type rational struct{ num, den int32 }

func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

func gcd(a, b int64) int64 {
	if a == 0 {
		return b
	}
	if b == 0 {
		return a
	}
	za := bits.TrailingZeros64(uint64(a))
	zb := bits.TrailingZeros64(uint64(b))
	k := min(za, zb)
	u := abs64(a >> za)
	v := abs64(b >> zb)
	for u != v {
		if u > v {
			u, v = v, u
		}
		v -= u
		v >>= bits.TrailingZeros64(uint64(v))
	}
	return int64(uint64(u) << k)
}

// reduce is av_reduce: num/den as the nearest fraction whose terms are at most max, by
// continued fractions; it reports whether the result is exact.
func reduce(num, den, max int64) (rational, bool) {
	a0 := rational{0, 1}
	a1 := rational{1, 0}
	sign := (num < 0) != (den < 0)
	g := gcd(abs64(num), abs64(den))
	if g != 0 {
		num = abs64(num) / g
		den = abs64(den) / g
	}
	if num <= max && den <= max {
		a1 = rational{int32(num), int32(den)}
		den = 0
	}
	for den != 0 {
		x := uint64(num / den)
		nextDen := num - int64(uint64(den)*x)
		a2n := int64(x*uint64(int64(a1.num)) + uint64(int64(a0.num)))
		a2d := int64(x*uint64(int64(a1.den)) + uint64(int64(a0.den)))
		if a2n > max || a2d > max {
			if a1.num != 0 {
				x = uint64((max - int64(a0.num)) / int64(a1.num))
			}
			if a1.den != 0 {
				x = min(x, uint64((max-int64(a0.den))/int64(a1.den)))
			}
			// den * (2*x*a1.den + a0.den) is unsigned (x is), and so is the comparison.
			lhs := uint64(den) * (2*x*uint64(int64(a1.den)) + uint64(int64(a0.den)))
			rhs := uint64(num * int64(a1.den))
			if lhs > rhs {
				a1 = rational{int32(x*uint64(int64(a1.num)) + uint64(int64(a0.num))), int32(x*uint64(int64(a1.den)) + uint64(int64(a0.den)))}
			}
			break
		}
		a0 = a1
		a1 = rational{int32(a2n), int32(a2d)}
		num = den
		den = nextDen
	}
	if sign {
		a1.num = -a1.num
	}
	return a1, den == 0
}

// GoanyReduce is av_reduce.
func GoanyReduce(outNum *int64, outDen *int64, a int64, b int64, max int64) (int64, error) {
	r, exact := reduce(a, b, max)
	*outNum, *outDen = int64(r.num), int64(r.den)
	if exact {
		return 1, nil
	}
	return 0, nil
}

func q(n, d int64) rational { return rational{int32(n), int32(d)} }

func put(r rational, outNum, outDen *int64) {
	*outNum, *outDen = int64(r.num), int64(r.den)
}

func mulQ(b, c rational) rational {
	r, _ := reduce(int64(b.num)*int64(c.num), int64(b.den)*int64(c.den), math.MaxInt32)
	return r
}

// GoanyMulQ is av_mul_q.
func GoanyMulQ(bNum int64, bDen int64, cNum int64, cDen int64, outNum *int64, outDen *int64) error {
	put(mulQ(q(bNum, bDen), q(cNum, cDen)), outNum, outDen)
	return nil
}

// GoanyDivQ is av_div_q: av_mul_q by the inverse.
func GoanyDivQ(bNum int64, bDen int64, cNum int64, cDen int64, outNum *int64, outDen *int64) error {
	put(mulQ(q(bNum, bDen), q(cDen, cNum)), outNum, outDen)
	return nil
}

// GoanyAddQ is av_add_q.
func GoanyAddQ(bNum int64, bDen int64, cNum int64, cDen int64, outNum *int64, outDen *int64) error {
	b, c := q(bNum, bDen), q(cNum, cDen)
	r, _ := reduce(int64(b.num)*int64(c.den)+int64(c.num)*int64(b.den), int64(b.den)*int64(c.den), math.MaxInt32)
	put(r, outNum, outDen)
	return nil
}

// GoanySubQ is av_sub_q.
func GoanySubQ(bNum int64, bDen int64, cNum int64, cDen int64, outNum *int64, outDen *int64) error {
	b, c := q(bNum, bDen), q(cNum, cDen)
	r, _ := reduce(int64(b.num)*int64(c.den)-int64(c.num)*int64(b.den), int64(b.den)*int64(c.den), math.MaxInt32)
	put(r, outNum, outDen)
	return nil
}

// GoanyD2q is av_d2q: d as a fraction with terms at most max; {0,0} for NaN and {±1,0} beyond
// the int range.
func GoanyD2q(d float64, max int64, outNum *int64, outDen *int64) error {
	switch {
	case math.IsNaN(d):
		put(rational{0, 0}, outNum, outDen)
	case math.Abs(d) > math.MaxInt32+3:
		if d < 0 {
			put(rational{-1, 0}, outNum, outDen)
		} else {
			put(rational{1, 0}, outNum, outDen)
		}
	default:
		_, exponent := math.Frexp(d)
		exponent = maxInt(exponent-1, 0)
		den := int64(1) << uint(62-exponent)
		n := int64(math.Floor(float64(d*float64(den)) + 0.5))
		r, _ := reduce(n, den, int64(int32(max)))
		put(r, outNum, outDen)
	}
	return nil
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

// cmpQ is av_cmp_q.
func cmpQ(a, b rational) int32 {
	tmp := int64(a.num)*int64(b.den) - int64(b.num)*int64(a.den)
	switch {
	case tmp != 0:
		return int32((tmp^int64(a.den)^int64(b.den))>>63) | 1
	case b.den != 0 && a.den != 0:
		return 0
	case a.num != 0 && b.num != 0:
		return (a.num >> 31) - (b.num >> 31)
	}
	return math.MinInt32
}

// GoanyNearerQ is av_nearer_q: 1 when q1 is nearer to q than q2, -1 when q2 is, 0 when tied.
func GoanyNearerQ(qNum int64, qDen int64, q1Num int64, q1Den int64, q2Num int64, q2Den int64) (int64, error) {
	qq, q1, q2 := q(qNum, qDen), q(q1Num, q1Den), q(q2Num, q2Den)
	a := int64(q1.num)*int64(q2.den) + int64(q2.num)*int64(q1.den)
	b := 2 * int64(q1.den) * int64(q2.den)
	xUp := rescaleRnd(a, int64(qq.den), b, roundUp)
	xDown := rescaleRnd(a, int64(qq.den), b, roundDown)
	return int64(int32((b2i(xUp > int64(qq.num)) - b2i(xDown < int64(qq.num))) * cmpQ(q2, q1))), nil
}

func b2i(b bool) int32 {
	if b {
		return 1
	}
	return 0
}

// log2 is av_log2 of an unsigned int (0 for 0).
func log2(v uint32) int {
	return 31 - bits.LeadingZeros32(v|1)
}

// GoanyQ2intfloat is av_q2intfloat: q as the bits of the nearest float.
func GoanyQ2intfloat(qNum int64, qDen int64) (int64, error) {
	num, den := int64(int32(qNum)), int64(int32(qDen))
	var sign uint32
	if den < 0 {
		den = -den
		num = -num
	}
	if num < 0 {
		num = -num
		sign = 1 << 31
	}
	if num == 0 && den == 0 {
		return 0xFFC00000, nil
	}
	if num == 0 {
		return 0, nil
	}
	if den == 0 {
		return int64(sign | 0x7F800000), nil
	}
	shift := 23 + log2(uint32(den)) - log2(uint32(num))
	var n int64
	if shift >= 0 {
		n = rescaleRnd(num, int64(1)<<uint(shift), den, roundNearInf)
	} else {
		n = rescaleRnd(num, 1, den<<uint(-shift), roundNearInf)
	}
	if n >= 1<<24 {
		shift--
	}
	if n < 1<<23 {
		shift++
	}
	if shift >= 0 {
		n = rescaleRnd(num, int64(1)<<uint(shift), den, roundNearInf)
	} else {
		n = rescaleRnd(num, 1, den<<uint(-shift), roundNearInf)
	}
	return int64(uint32(int64(sign|uint32(int32(150-shift)<<23)) | (n - 1<<23))), nil
}

// GoanyRescaleQRnd is av_rescale_q_rnd: a from time base bq to cq.
func GoanyRescaleQRnd(a int64, bqNum int64, bqDen int64, cqNum int64, cqDen int64, rnd int64) (int64, error) {
	bq, cq := q(bqNum, bqDen), q(cqNum, cqDen)
	return rescaleRnd(a, int64(bq.num)*int64(cq.den), int64(cq.num)*int64(bq.den), int32(rnd)), nil
}

// GoanyRescaleQ is av_rescale_q: av_rescale_q_rnd rounding to nearest.
func GoanyRescaleQ(a int64, bqNum int64, bqDen int64, cqNum int64, cqDen int64) (int64, error) {
	return GoanyRescaleQRnd(a, bqNum, bqDen, cqNum, cqDen, roundNearInf)
}

const (
	roundDown       = 2
	roundUp         = 3
	roundNearInf    = 5
	roundPassMinMax = 8192
)

// rescaleRnd is av_rescale_rnd (mathematics.c), as in mathematics-go.
func rescaleRnd(a, b, c int64, rnd int32) int64 {
	var r int64
	m := rnd &^ roundPassMinMax
	if c <= 0 || b < 0 || !(uint32(m) <= 5 && m != 4) {
		return math.MinInt64
	}
	if rnd&roundPassMinMax != 0 {
		if a == math.MinInt64 || a == math.MaxInt64 {
			return a
		}
		rnd -= roundPassMinMax
	}
	if a < 0 {
		return int64(-uint64(rescaleRnd(-max(a, -math.MaxInt64), b, c, rnd^((rnd>>1)&1))))
	}
	if rnd == roundNearInf {
		r = c / 2
	} else if rnd&1 != 0 {
		r = c - 1
	}
	if b <= math.MaxInt32 && c <= math.MaxInt32 {
		if a <= math.MaxInt32 {
			return (a*b + r) / c
		}
		ad := a / c
		a2 := (a%c*b + r) / c
		if ad >= math.MaxInt32 && b != 0 && ad > (math.MaxInt64-a2)/b {
			return math.MinInt64
		}
		return ad*b + a2
	}
	a0 := uint64(a) & 0xFFFFFFFF
	a1 := uint64(a) >> 32
	b0 := uint64(b) & 0xFFFFFFFF
	b1 := uint64(b) >> 32
	t1 := a0*b1 + a1*b0
	t1a := t1 << 32
	a0 = a0*b0 + t1a
	a1 = a1*b1 + (t1 >> 32) + boolU(a0 < t1a)
	a0 += uint64(r)
	a1 += boolU(a0 < uint64(r))
	uc := uint64(c)
	for i := 63; i >= 0; i-- {
		a1 += a1 + ((a0 >> uint(i)) & 1)
		t1 += t1
		if uc <= a1 {
			a1 -= uc
			t1++
		}
	}
	if t1 > math.MaxInt64 {
		return math.MinInt64
	}
	return int64(t1)
}

func boolU(b bool) uint64 {
	if b {
		return 1
	}
	return 0
}
