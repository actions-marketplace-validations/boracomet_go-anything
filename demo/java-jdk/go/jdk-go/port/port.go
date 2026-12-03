// Package port is the Go port of `src/main/java/com/example/jdk/` (Java): java.net.URLEncoder,
// java.net.URLDecoder and static methods of java.lang.Integer from openjdk 27, ported by hand.
// Java's int is 32 bits and wraps, and its shifts take the count modulo 32: the port computes in
// int32 and masks shift counts as Java does.
package port

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf16"
)

// dontNeedEncoding is URLEncoder's DONT_NEED_ENCODING: a-z, A-Z, 0-9, space, `-_.*`.
func dontNeedEncoding(c rune) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune(" -_.*", c)
}

// FormEncode is the port of `formEncode`: URLEncoder.encode(text, UTF_8). A run of characters
// that need encoding becomes its UTF-8 bytes as %XX.
func FormEncode(text string) (string, error) {
	var b strings.Builder
	for _, c := range text {
		switch {
		case c == ' ':
			b.WriteByte('+')
		case dontNeedEncoding(c):
			b.WriteRune(c)
		default:
			for _, x := range []byte(string(c)) {
				fmt.Fprintf(&b, "%%%02X", x)
			}
		}
	}
	return b.String(), nil
}

// decodeUTF8 is `new String(bytes, UTF_8)`: each malformed sequence (its maximal valid prefix,
// or one byte) becomes one U+FFFD, as Java's decoder replaces it.
func decodeUTF8(p []byte) string {
	var b strings.Builder
	cont := func(i int, lo, hi byte) bool { return i < len(p) && p[i] >= lo && p[i] <= hi }
	for i := 0; i < len(p); {
		c := p[i]
		if c < 0x80 {
			b.WriteByte(c)
			i++
			continue
		}
		var n int
		lo, hi := byte(0x80), byte(0xBF)
		switch {
		case c >= 0xC2 && c <= 0xDF:
			n = 2
		case c == 0xE0:
			n, lo = 3, 0xA0
		case c >= 0xE1 && c <= 0xEC, c == 0xEE, c == 0xEF:
			n = 3
		case c == 0xED:
			n, hi = 3, 0x9F
		case c == 0xF0:
			n, lo = 4, 0x90
		case c >= 0xF1 && c <= 0xF3:
			n = 4
		case c == 0xF4:
			n, hi = 4, 0x8F
		default:
			b.WriteRune(unicode.ReplacementChar)
			i++
			continue
		}
		k := 1
		for ; k < n; k++ {
			l, h := byte(0x80), byte(0xBF)
			if k == 1 {
				l, h = lo, hi
			}
			if !cont(i+k, l, h) {
				break
			}
		}
		if k < n {
			b.WriteRune(unicode.ReplacementChar)
			i += k
			continue
		}
		b.Write(p[i : i+n])
		i += n
	}
	return b.String()
}

func hexValue(c uint16) int {
	switch {
	case c >= '0' && c <= '9':
		return int(c - '0')
	case c >= 'a' && c <= 'f':
		return int(c-'a') + 10
	case c >= 'A' && c <= 'F':
		return int(c-'A') + 10
	}
	return -1
}

// FormDecode is the port of `formDecode`: URLDecoder.decode(text, UTF_8), over UTF-16 units as
// Java indexes the string.
func FormDecode(text string) (string, error) {
	s := utf16.Encode([]rune(text))
	n := len(s)
	var out []uint16
	for i := 0; i < n; {
		c := s[i]
		switch c {
		case '+':
			out = append(out, ' ')
			i++
		case '%':
			var bytes []byte
			for i+2 < n && c == '%' {
				for _, d := range s[i+1 : i+3] {
					if hexValue(d) < 0 {
						return "", fmt.Errorf("IllegalArgumentException: URLDecoder: Illegal hex characters in escape (%%) pattern - not a hexadecimal digit: \"%s\" = %d", string(utf16.Decode([]uint16{d})), d)
					}
				}
				bytes = append(bytes, byte(hexValue(s[i+1])<<4|hexValue(s[i+2])))
				i += 3
				if i < n {
					c = s[i]
				}
			}
			if i < n && c == '%' {
				return "", errors.New("IllegalArgumentException: URLDecoder: Incomplete trailing escape (%) pattern")
			}
			out = append(out, utf16.Encode([]rune(decodeUTF8(bytes)))...)
		default:
			out = append(out, c)
			i++
		}
	}
	return string(utf16.Decode(out)), nil
}

const digits = "0123456789abcdefghijklmnopqrstuvwxyz"

// ToRadix is the port of `toRadix` (Integer.toString(int, int)).
func ToRadix(i64 int64, radix64 int64) (string, error) {
	i, radix := int32(i64), int32(radix64)
	if radix < 2 || radix > 36 {
		radix = 10
	}
	var buf [33]byte
	negative := i < 0
	pos := 32
	if !negative {
		i = -i
	}
	for i <= -radix {
		buf[pos] = digits[-(i % radix)]
		pos--
		i = i / radix
	}
	buf[pos] = digits[-i]
	if negative {
		pos--
		buf[pos] = '-'
	}
	return string(buf[pos:]), nil
}

// javaDigit is Character.digit(char, radix): any Unicode decimal digit, and the Latin letters
// (also fullwidth); -1 for anything else or a value not below radix.
func javaDigit(c uint16, radix int32) int32 {
	r := rune(c)
	v := int32(-1)
	switch {
	case unicode.IsDigit(r) && !utf16.IsSurrogate(r):
		zero := r
		for unicode.IsDigit(zero - 1) {
			zero--
		}
		v = int32(r-zero) % 10
	case r >= 'a' && r <= 'z':
		v = int32(r-'a') + 10
	case r >= 'A' && r <= 'Z':
		v = int32(r-'A') + 10
	case r >= 'ａ' && r <= 'ｚ':
		v = int32(r-'ａ') + 10
	case r >= 'Ａ' && r <= 'Ｚ':
		v = int32(r-'Ａ') + 10
	}
	if v >= radix {
		return -1
	}
	return v
}

// ParseInt is the port of `parseInt` (Integer.parseInt(String, int)).
func ParseInt(text string, radix64 int64) (int64, error) {
	radix := int32(radix64)
	if radix64 < 2 {
		return 0, fmt.Errorf("NumberFormatException: radix %d less than Character.MIN_RADIX", radix64)
	}
	if radix64 > 36 {
		return 0, fmt.Errorf("NumberFormatException: radix %d greater than Character.MAX_RADIX", radix64)
	}
	bad := func(s string) error {
		under := ""
		if radix != 10 {
			under = fmt.Sprintf(" under radix %d", radix)
		}
		return fmt.Errorf("NumberFormatException: For input string: \"%s\"%s", s, under)
	}
	s := utf16.Encode([]rune(text))
	n := len(s)
	if n == 0 {
		return 0, bad("")
	}
	const minValue = int32(-1 << 31)
	digit := int32(^0xFF)
	i := 0
	first := s[i]
	i++
	if first != '-' && first != '+' {
		digit = javaDigit(first, radix)
	}
	if digit >= 0 || digit == ^0xFF && n > 1 {
		limit := minValue + 1
		if first == '-' {
			limit = minValue
		}
		multmin := limit / radix
		result := -(digit & 0xFF)
		inRange := true
		for i < n {
			digit = javaDigit(s[i], radix)
			i++
			if digit < 0 {
				break
			}
			inRange = result > multmin || result == multmin && digit <= radix*multmin-limit
			if !inRange {
				break
			}
			result = radix*result - digit
		}
		if inRange && i == n && digit >= 0 {
			if first != '-' {
				return int64(-result), nil
			}
			return int64(result), nil
		}
	}
	return 0, bad(text)
}

// Reverse is the port of `reverse`.
func Reverse(i64 int64) (int64, error) {
	i := uint32(i64)
	i = (i&0x55555555)<<1 | (i>>1)&0x55555555
	i = (i&0x33333333)<<2 | (i>>2)&0x33333333
	i = (i&0x0f0f0f0f)<<4 | (i>>4)&0x0f0f0f0f
	return ReverseBytes(int64(int32(i)))
}

// ReverseBytes is the port of `reverseBytes`.
func ReverseBytes(i64 int64) (int64, error) {
	i := uint32(i64)
	return int64(int32(i<<24 | (i&0xff00)<<8 | (i>>8)&0xff00 | i>>24)), nil
}

// BitCount is the port of `bitCount`.
func BitCount(i64 int64) (int64, error) {
	i := uint32(i64)
	i = i - ((i >> 1) & 0x55555555)
	i = (i & 0x33333333) + ((i >> 2) & 0x33333333)
	i = (i + (i >> 4)) & 0x0f0f0f0f
	i = i + (i >> 8)
	i = i + (i >> 16)
	return int64(i & 0x3f), nil
}

// NumberOfLeadingZeros is the port of `numberOfLeadingZeros`.
func NumberOfLeadingZeros(i64 int64) (int64, error) { return leadingZeros(int32(i64)), nil }

func leadingZeros(i int32) int64 {
	if i <= 0 {
		if i == 0 {
			return 32
		}
		return 0
	}
	u := uint32(i)
	n := int64(31)
	if u >= 1<<16 {
		n -= 16
		u >>= 16
	}
	if u >= 1<<8 {
		n -= 8
		u >>= 8
	}
	if u >= 1<<4 {
		n -= 4
		u >>= 4
	}
	if u >= 1<<2 {
		n -= 2
		u >>= 2
	}
	return n - int64(u>>1)
}

// NumberOfTrailingZeros is the port of `numberOfTrailingZeros`.
func NumberOfTrailingZeros(i64 int64) (int64, error) {
	i := int32(i64)
	i = ^i & (i - 1)
	if i <= 0 {
		return int64(i & 32), nil
	}
	u := uint32(i)
	n := int64(1)
	if u > 1<<16 {
		n += 16
		u >>= 16
	}
	if u > 1<<8 {
		n += 8
		u >>= 8
	}
	if u > 1<<4 {
		n += 4
		u >>= 4
	}
	if u > 1<<2 {
		n += 2
		u >>= 2
	}
	return n + int64(u>>1), nil
}

// HighestOneBit is the port of `highestOneBit`.
func HighestOneBit(i64 int64) (int64, error) {
	return int64(int32(uint32(i64) & (uint32(1<<31) >> (uint(leadingZeros(int32(i64))) & 31)))), nil
}

// RotateLeft is the port of `rotateLeft`: Java takes a shift count modulo 32.
func RotateLeft(i64 int64, distance int64) (int64, error) {
	i, d := uint32(i64), uint(int32(distance))&31
	return int64(int32(i<<d | i>>((32-d)&31))), nil
}

// Signum is the port of `signum`.
func Signum(i64 int64) (int64, error) {
	i := int32(i64)
	return int64(i>>31 | int32(uint32(-i)>>31)), nil
}

// DivideUnsigned is the port of `divideUnsigned`.
func DivideUnsigned(dividend int64, divisor int64) (int64, error) {
	x, y := uint32(dividend), uint32(divisor)
	if y == 0 {
		return 0, errors.New("ArithmeticException: / by zero")
	}
	return int64(int32(x / y)), nil
}
