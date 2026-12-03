// Package port is the Go port of FFmpeg's libavutil/murmur3.c (n9.1: MurmurHash3, x64 128
// bits), behind the demo's wrapper oneshot_murmur3 (seeded init, update in chunk-byte pieces,
// final). LGPL-2.1-or-later like the code it ports (Copyright (C) 2013 Reimar Döffinger).
//
// It keeps a behavior of av_murmur3_update: a call that exactly completes a 16-byte block an
// earlier call started returns before mixing it, and if no update follows, av_murmur3_final
// hashes that block as the tail, so the digest depends on how the input was split.
package port

import (
	"encoding/binary"
	"math/bits"
)

const (
	c1 = 0x87c37b91114253d5
	c2 = 0x4cf5ad432745937f
)

type murmur3 struct {
	h1, h2   uint64
	state    [16]byte
	statePos int
	length   uint64
}

func getK1(b []byte) uint64 {
	k := binary.LittleEndian.Uint64(b)
	k *= c1
	k = bits.RotateLeft64(k, 31)
	k *= c2
	return k
}

func getK2(b []byte) uint64 {
	k := binary.LittleEndian.Uint64(b[8:])
	k *= c2
	k = bits.RotateLeft64(k, 33)
	k *= c1
	return k
}

func updateH1(k, h1, h2 uint64) uint64 {
	k ^= h1
	k = bits.RotateLeft64(k, 27)
	k += h2
	k *= 5
	k += 0x52dce729
	return k
}

func updateH2(k, h1, h2 uint64) uint64 {
	k ^= h2
	k = bits.RotateLeft64(k, 31)
	k += h1
	k *= 5
	k += 0x38495ab5
	return k
}

func (c *murmur3) update(src []byte) {
	h1, h2 := c.h1, c.h2
	n := len(src)
	if n == 0 {
		return
	}
	c.length += uint64(n)
	if c.statePos > 0 {
		for c.statePos < 16 {
			c.state[c.statePos] = src[0]
			c.statePos++
			src = src[1:]
			n--
			if n == 0 {
				// av_murmur3_update returns here, the block (when full) not mixed.
				return
			}
		}
		c.statePos = 0
		k1, k2 := getK1(c.state[:]), getK2(c.state[:])
		h1 = updateH1(k1, h1, h2)
		h2 = updateH2(k2, h1, h2)
	}
	for len(src) >= 16 {
		k1, k2 := getK1(src), getK2(src)
		h1 = updateH1(k1, h1, h2)
		h2 = updateH2(k2, h1, h2)
		src = src[16:]
	}
	c.h1, c.h2 = h1, h2
	if len(src) > 0 {
		copy(c.state[:], src)
		c.statePos = len(src)
	}
}

func fmix(k uint64) uint64 {
	k ^= k >> 33
	k *= 0xff51afd7ed558ccd
	k ^= k >> 33
	k *= 0xc4ceb9fe1a85ec53
	k ^= k >> 33
	return k
}

func (c *murmur3) final(dst []byte) {
	h1, h2 := c.h1, c.h2
	for i := c.statePos; i < 16; i++ {
		c.state[i] = 0
	}
	h1 ^= getK1(c.state[:]) ^ c.length
	h2 ^= getK2(c.state[:]) ^ c.length
	h1 += h2
	h2 += h1
	h1 = fmix(h1)
	h2 = fmix(h2)
	h1 += h2
	h2 += h1
	binary.LittleEndian.PutUint64(dst, h1)
	binary.LittleEndian.PutUint64(dst[8:], h2)
}

// OneshotMurmur3 writes the 16-byte hash of src with seed to dst, fed in pieces of chunk bytes
// (all at once when chunk is 0 or less), and returns 16; -1 when dst is shorter.
func OneshotMurmur3(dst *[]byte, seed int64, src []byte, chunk int64) (int64, error) {
	if len(*dst) < 16 {
		return -1, nil
	}
	c := murmur3{h1: uint64(seed), h2: uint64(seed)}
	ch := int32(chunk)
	at := 0
	for {
		piece := len(src) - at
		if ch > 0 && int(ch) < piece {
			piece = int(ch)
		}
		c.update(src[at : at+piece])
		at += piece
		if at >= len(src) {
			break
		}
	}
	c.final(*dst)
	return 16, nil
}
