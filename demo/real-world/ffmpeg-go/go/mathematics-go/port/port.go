// Package port is the Go port of the integer and rescaling functions of FFmpeg's
// libavutil/mathematics.c (n9.1): av_gcd, av_rescale_rnd, av_rescale, av_compare_mod and
// av_bessel_i0. LGPL-2.1-or-later like the code it ports (Copyright (c) 2005-2012 Michael
// Niedermayer; av_bessel_i0's coefficients are under the Boost Software License, as in the
// original). C integers arrive as int64 bits; the arithmetic wraps as the C does.
package port

import (
	"math"
	"math/bits"
)

const (
	roundZero       = 0
	roundInf        = 1
	roundDown       = 2
	roundUp         = 3
	roundNearInf    = 5
	roundPassMinMax = 8192
	int32Max        = math.MaxInt32
)

// AvGcd is Stein's binary GCD of av_gcd: u and v are the odd parts of |a| and |b|.
func AvGcd(a int64, b int64) (int64, error) {
	return gcd(a, b), nil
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

// abs64 is llabs: the lowest value stays itself, as the two's complement negation leaves it.
func abs64(x int64) int64 {
	if x < 0 {
		return -x
	}
	return x
}

// AvRescaleRnd is a*b/c rounded as rnd says, in 128 bits where the product needs them.
func AvRescaleRnd(a int64, b int64, c int64, rnd int64) (int64, error) {
	return rescaleRnd(a, b, c, int32(rnd)), nil
}

// AvRescale is av_rescale_rnd rounding to nearest, halves away from zero.
func AvRescale(a int64, b int64, c int64) (int64, error) {
	return rescaleRnd(a, b, c, roundNearInf), nil
}

func validRnd(rnd int32) bool {
	m := rnd &^ roundPassMinMax
	return uint32(m) <= 5 && m != 4
}

func rescaleRnd(a, b, c int64, rnd int32) int64 {
	var r int64
	if c <= 0 || b < 0 || !validRnd(rnd) {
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
	if b <= int32Max && c <= int32Max {
		if a <= int32Max {
			return (a*b + r) / c
		}
		ad := a / c
		a2 := (a%c*b + r) / c
		if ad >= int32Max && b != 0 && ad > (math.MaxInt64-a2)/b {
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

// AvCompareMod compares two timestamps that wrap at mod (a power of two).
func AvCompareMod(a int64, b int64, mod int64) (int64, error) {
	ua, ub, um := uint64(a), uint64(b), uint64(mod)
	c := int64((ua - ub) & (um - 1))
	// The C compares the int64 c with the uint64 mod>>1: c converts to uint64.
	if uint64(c) > um>>1 {
		c -= int64(um)
	}
	return c, nil
}

var (
	p1 = [...]float64{
		-2.2335582639474375249e+15,
		-5.5050369673018427753e+14,
		-3.2940087627407749166e+13,
		-8.4925101247114157499e+11,
		-1.1912746104985237192e+10,
		-1.0313066708737980747e+08,
		-5.9545626019847898221e+05,
		-2.4125195876041896775e+03,
		-7.0935347449210549190e+00,
		-1.5453977791786851041e-02,
		-2.5172644670688975051e-05,
		-3.0517226450451067446e-08,
		-2.6843448573468483278e-11,
		-1.5982226675653184646e-14,
		-5.2487866627945699800e-18,
	}
	q1 = [...]float64{
		-2.2335582639474375245e+15,
		7.8858692566751002988e+12,
		-1.2207067397808979846e+10,
		1.0377081058062166144e+07,
		-4.8527560179962773045e+03,
		1.0,
	}
	p2 = [...]float64{
		-2.2210262233306573296e-04,
		1.3067392038106924055e-02,
		-4.4700805721174453923e-01,
		5.5674518371240761397e+00,
		-2.3517945679239481621e+01,
		3.1611322818701131207e+01,
		-9.6090021968656180000e+00,
	}
	q2 = [...]float64{
		-5.5194330231005480228e-04,
		3.2547697594819615062e-02,
		-1.1151759188741312645e+00,
		1.3982595353892851542e+01,
		-6.0228002066743340583e+01,
		8.5539563258012929600e+01,
		-3.1446690275135491500e+01,
		1.0,
	}
)

// evalPoly is Horner's rule from the highest coefficient, each step a multiply then an add (no
// fused multiply-add, as the C compiled for the recording).
func evalPoly(coeff []float64, x float64) float64 {
	sum := coeff[len(coeff)-1]
	for i := len(coeff) - 2; i >= 0; i-- {
		sum = float64(sum * x)
		sum = float64(sum + coeff[i])
	}
	return sum
}

// AvBesselI0 is the modified Bessel function of the first kind of order zero (Blair and
// Edwards' minimax rational approximations).
func AvBesselI0(x float64) (float64, error) {
	if x == 0 {
		return 1.0, nil
	}
	x = math.Abs(x)
	if x <= 15 {
		y := float64(x * x)
		return evalPoly(p1[:], y) / evalPoly(q1[:], y), nil
	}
	y := float64(1/x) - 1.0/15
	r := evalPoly(p2[:], y) / evalPoly(q2[:], y)
	factor := math.Exp(x) / math.Sqrt(x)
	return factor * r, nil
}
