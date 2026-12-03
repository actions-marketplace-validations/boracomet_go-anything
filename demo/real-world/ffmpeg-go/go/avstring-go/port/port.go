// Package port is the Go port of string functions of FFmpeg's libavutil/avstring.c (n9.1):
// av_strlcpy, av_strlcat, av_strcasecmp, av_strncasecmp, av_match_name and av_match_list.
// LGPL-2.1-or-later like the code it ports (Copyright (c) 2000, 2001, 2002 Fabrice Bellard,
// Copyright (c) 2007 Mans Rullgard). A C string arrives as its bytes without the NUL; reading
// past its end reads the NUL. char is signed, as on the arm64 macOS the recording was made on.
package port

// at is the byte at i of a C string: 0 at and after its end.
func at(s []byte, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// strlen is the C strlen of a buffer: up to its first NUL.
func strlen(b []byte) int {
	for i, c := range b {
		if c == 0 {
			return i
		}
	}
	return len(b)
}

// tolower is av_tolower: ASCII only, locale independent.
func tolower(c byte) byte {
	if c >= 'A' && c <= 'Z' {
		c ^= 0x20
	}
	return c
}

// strlcpy is av_strlcpy into dst[off:] with size bytes.
func strlcpy(dst []byte, off int, src []byte, size uint64) uint64 {
	var n uint64
	i := 0
	for {
		n++
		if !(n < size && at(src, i) != 0) {
			break
		}
		dst[off] = src[i]
		off++
		i++
	}
	if n <= size {
		dst[off] = 0
	}
	return n + uint64(len(src)-i) - 1
}

// AvStrlcpy copies src into dst (size is len(dst)) and NUL-terminates it when size > 0; it
// returns the length of src.
func AvStrlcpy(dst *[]byte, src []byte) (int64, error) {
	return int64(strlcpy(*dst, 0, src, uint64(len(*dst)))), nil
}

// AvStrlcat appends src to the string in dst (size is len(dst)); it returns the length the
// result would have.
func AvStrlcat(dst *[]byte, src []byte) (int64, error) {
	d := *dst
	size := uint64(len(d))
	n := uint64(strlen(d))
	if size <= n+1 {
		return int64(n + uint64(len(src))), nil
	}
	return int64(n + strlcpy(d, int(n), src, size-n)), nil
}

func strncasecmp(a, b []byte, n uint64) int64 {
	if n == 0 {
		return 0
	}
	var c1, c2 byte
	for i := 0; ; i++ {
		c1 = tolower(at(a, i))
		c2 = tolower(at(b, i))
		n--
		if !(n != 0 && c1 != 0 && c1 == c2) {
			break
		}
	}
	return int64(int32(c1) - int32(c2))
}

// AvStrcasecmp compares a and b ignoring ASCII case.
func AvStrcasecmp(a []byte, b []byte) (int64, error) {
	var c1, c2 byte
	for i := 0; ; i++ {
		c1 = tolower(at(a, i))
		c2 = tolower(at(b, i))
		if !(c1 != 0 && c1 == c2) {
			break
		}
	}
	return int64(int32(c1) - int32(c2)), nil
}

// AvStrncasecmp compares at most n characters of a and b ignoring ASCII case.
func AvStrncasecmp(a []byte, b []byte, n int64) (int64, error) {
	return strncasecmp(a, b, uint64(n)), nil
}

// strncmp is C's strncmp on two strings (bytes compared unsigned).
func strncmp(a, b []byte, n int) int64 {
	for i := 0; i < n; i++ {
		c1, c2 := at(a, i), at(b, i)
		if c1 != c2 {
			return int64(int32(c1) - int32(c2))
		}
		if c1 == 0 {
			return 0
		}
	}
	return 0
}

// AvMatchName reports whether name is in the comma-separated names: case-insensitive, "ALL"
// matches anything, and a name after '-' is a negated match.
func AvMatchName(name []byte, names []byte) (int64, error) {
	namelen := len(name)
	i := 0
	for at(names, i) != 0 {
		negate := names[i] == '-'
		p := i
		for at(names, p) != 0 && names[p] != ',' {
			p++
		}
		if negate {
			i++
		}
		n := max(p-i, namelen)
		rest := names[i:]
		if strncasecmp(name, rest, uint64(n)) == 0 || strncmp([]byte("ALL"), rest, max(3, p-i)) == 0 {
			if negate {
				return 0, nil
			}
			return 1, nil
		}
		i = p
		if at(names, p) == ',' {
			i++
		}
	}
	return 0, nil
}

// strchr is C's strchr from i: the index of c, or -1. strchr finds the NUL too.
func strchr(s []byte, i int, c byte) int {
	for ; ; i++ {
		if at(s, i) == c {
			return i
		}
		if at(s, i) == 0 {
			return -1
		}
	}
}

// AvMatchList reports whether any of the separator-separated names in name is in list.
func AvMatchList(name []byte, list []byte, separator int64) (int64, error) {
	sep := byte(separator)
	sc := int32(int8(sep))
	sx := func(c byte) int32 { return int32(int8(c)) }
	for p := 0; p >= 0 && at(name, p) != 0; {
		for q := 0; q >= 0 && at(list, q) != 0; {
			for k := 0; ; k++ {
				pk, qk := sx(at(name, p+k)), sx(at(list, q+k))
				if !(pk == qk || (pk*qk == 0 && pk+qk == sc)) {
					break
				}
				if k != 0 && (pk == 0 || pk == sc) {
					return 1, nil
				}
			}
			q = strchr(list, q, sep)
			if q >= 0 {
				q++
			}
		}
		p = strchr(name, p, sep)
		if p >= 0 {
			p++
		}
	}
	return 0, nil
}
