// Package port is the Go port of av_adler32_update from FFmpeg's libavutil/adler32.c (n9.1),
// behind the demo's wrapper goany_adler32_update (AVAdler spelled uint32_t). adler32.c is
// "a modified version based on adler32.c from the zlib library", Copyright (C) 1995 Mark Adler,
// under the zlib license, which this port keeps; altered from the original.
package port

const base = 65521 // largest prime smaller than 65536

// GoanyAdler32Update is the configuration the recording compiled (HAVE_FAST_64BIT,
// HAVE_FAST_UNALIGNED, little endian, not CONFIG_SMALL): eight interleaved sums over 8-byte
// words, at most 23 words before the sums are reduced, then one byte the plain way.
func GoanyAdler32Update(adler int64, buf []byte) (int64, error) {
	a := uint32(adler)
	s1 := uint64(a & 0xffff)
	s2 := uint64(a >> 16)
	n := uint64(len(buf))
	p := 0
	for n > 0 {
		len2 := uint64(uint32(min((n-1)&^7, 23*8)))
		if len2 != 0 {
			var a1, a2, b1, b2 uint64
			n -= len2
			s2 += s1 * len2
			for len2 >= 8 {
				v := uint64(buf[p]) | uint64(buf[p+1])<<8 | uint64(buf[p+2])<<16 | uint64(buf[p+3])<<24 |
					uint64(buf[p+4])<<32 | uint64(buf[p+5])<<40 | uint64(buf[p+6])<<48 | uint64(buf[p+7])<<56
				a2 += a1
				b2 += b1
				a1 += v & 0x00FF00FF00FF00FF
				b1 += (v >> 8) & 0x00FF00FF00FF00FF
				len2 -= 8
				p += 8
			}
			s1 += ((a1 + b1) * 0x1000100010001) >> 48
			s2 += ((((a2 & 0xFFFF0000FFFF) + (b2 & 0xFFFF0000FFFF) + ((a2 >> 16) & 0xFFFF0000FFFF) + ((b2 >> 16) & 0xFFFF0000FFFF)) * 0x800000008) >> 32) +
				2*((a1*0x4000300020001)>>48) +
				((b1 * 0x1000100010001) >> 48) +
				2*((b1*0x3000200010000)>>48)
		}
		s1 += uint64(buf[p])
		p++
		s2 += s1
		n--
		s1 %= base
		s2 %= base
	}
	return int64(uint32(s2<<16 | s1)), nil
}
