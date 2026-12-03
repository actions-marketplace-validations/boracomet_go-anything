// Package port is the Go port of four functions of musl libc (MIT, see musl/COPYRIGHT):
// strverscmp, atoi, atol and atoll. A C string arrives as its bytes, without the NUL; reading
// past its end reads the NUL. C integers leave as their int64 bits, each computed in its C width.
package port

// at is the byte at i of a C string: 0 at and after its end.
func at(s []byte, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// isspace and isdigit are the C locale's, on a char (signed here: a byte from 0x80 is neither).
func isspace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }
func isdigit(c byte) bool { return c >= '0' && c <= '9' }

// Strverscmp is musl's strverscmp: compares like strcmp, but a run of digits as a number, and a
// run that starts with zeros as a fraction.
func Strverscmp(l0 []byte, r0 []byte) (int64, error) {
	var i, dp int
	z := true
	for ; at(l0, i) == at(r0, i); i++ {
		c := at(l0, i)
		if c == 0 {
			return 0, nil
		}
		if !isdigit(c) {
			dp, z = i+1, true
		} else if c != '0' {
			z = false
		}
	}
	l, r := at(l0, dp), at(r0, dp)
	switch {
	case l >= '1' && l <= '9' && r >= '1' && r <= '9':
		// Non-degenerate digit sequences starting with nonzero digits: the longer is greater.
		j := i
		for ; isdigit(at(l0, j)); j++ {
			if !isdigit(at(r0, j)) {
				return 1, nil
			}
		}
		if isdigit(at(r0, j)) {
			return -1, nil
		}
	case z && dp < i && (isdigit(at(l0, i)) || isdigit(at(r0, i))):
		// The common prefix of the digits is all zeros: digits order less than non-digits.
		return int64(int32(at(l0, i)-'0') - int32(at(r0, i)-'0')), nil
	}
	return int64(int32(at(l0, i)) - int32(at(r0, i))), nil
}

// parse is atoi's loop in a width of bits: n is kept negative, so the lowest value does not
// overflow, and wraps as the C arithmetic does.
func parse(s []byte, bits uint) int64 {
	i := 0
	for isspace(at(s, i)) {
		i++
	}
	neg := false
	switch at(s, i) {
	case '-':
		neg = true
		i++
	case '+':
		i++
	}
	var n int64
	for isdigit(at(s, i)) {
		n = 10*n - int64(at(s, i)-'0')
		if bits == 32 {
			n = int64(int32(n))
		}
		i++
	}
	if !neg {
		n = -n
	}
	if bits == 32 {
		n = int64(int32(n))
	}
	return n
}

// Atoi is musl's atoi: an int.
func Atoi(s []byte) (int64, error) { return parse(s, 32), nil }

// Atol is musl's atol: a long, 64 bits here.
func Atol(s []byte) (int64, error) { return parse(s, 64), nil }

// Atoll is musl's atoll.
func Atoll(s []byte) (int64, error) { return parse(s, 64), nil }
