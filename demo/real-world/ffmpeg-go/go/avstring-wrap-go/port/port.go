// Package port is the Go port of av_strstart, av_stristart, av_stristr and av_strnstr from
// FFmpeg's libavutil/avstring.c (n9.1), behind the demo's wrappers, which return a pointer into
// the string as its offset (-1 for NULL). LGPL-2.1-or-later like the code it ports (Copyright
// (c) 2000, 2001, 2002 Fabrice Bellard, Copyright (c) 2007 Mans Rullgard).
package port

// at is the byte at i of a C string: 0 at and after its end.
func at(s []byte, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// toupper is av_toupper: ASCII only.
func toupper(c byte) byte {
	if c >= 'a' && c <= 'z' {
		c ^= 0x20
	}
	return c
}

// start is av_strstart (fold false) or av_stristart (fold true) on str from off: the offset
// after the prefix, or -1 when pfx is not a prefix.
func start(str []byte, off int, pfx []byte, fold bool) int {
	i := 0
	for at(pfx, i) != 0 {
		a, b := at(pfx, i), at(str, off+i)
		if fold {
			a, b = toupper(a), toupper(b)
		}
		if a != b {
			return -1
		}
		i++
	}
	return off + i
}

func prefix(str, pfx []byte, rest *int64, fold bool) int64 {
	r := start(str, 0, pfx, fold)
	if r < 0 {
		*rest = -1
		return 0
	}
	*rest = int64(r)
	return 1
}

// GoanyStrstart is av_strstart: 1 and the offset after pfx when str starts with pfx.
func GoanyStrstart(str []byte, pfx []byte, rest *int64) (int64, error) {
	return prefix(str, pfx, rest, false), nil
}

// GoanyStristart is av_stristart: av_strstart ignoring ASCII case.
func GoanyStristart(str []byte, pfx []byte, rest *int64) (int64, error) {
	return prefix(str, pfx, rest, true), nil
}

// GoanyStristr is av_stristr: the first offset where s2 occurs in s1 ignoring ASCII case; an
// empty s2 is found at 0, and the NUL of s1 is tried too.
func GoanyStristr(s1 []byte, s2 []byte) (int64, error) {
	if at(s2, 0) == 0 {
		return 0, nil
	}
	for i := 0; ; i++ {
		if start(s1, i, s2, true) >= 0 {
			return int64(i), nil
		}
		if at(s1, i) == 0 {
			return -1, nil
		}
	}
}

// GoanyStrnstr is av_strnstr: the first offset where needle occurs in the first limit bytes of
// haystack (at most all of it).
func GoanyStrnstr(haystack []byte, needle []byte, limit int64) (int64, error) {
	n := uint64(len(needle))
	if n == 0 {
		return 0, nil
	}
	hay := uint64(int32(limit))
	// The wrapper passes a negative limit, or one past the string's end, as the string's length.
	if hay > uint64(len(haystack)) {
		hay = uint64(len(haystack))
	}
	for i := 0; hay >= n; i++ {
		hay--
		match := true
		for j := 0; j < int(n); j++ {
			if at(haystack, i+j) != needle[j] {
				match = false
				break
			}
		}
		if match {
			return int64(i), nil
		}
	}
	return -1, nil
}
