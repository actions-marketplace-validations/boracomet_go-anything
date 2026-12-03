// Package port is the Go port of av_parse_video_size and av_find_info_tag from FFmpeg's
// libavutil/parseutils.c (n9.1). LGPL-2.1-or-later like the code it ports. av_parse_time stays
// in C: it reads the clock and the local time zone.
package port

import "math"

// AVERROR(EINVAL) on the macOS the recording was made on.
const errInval = -22

type sizeAbbr struct {
	abbr          string
	width, height int32
}

// videoSizeAbbrs is parseutils.c's table of named sizes, in its order.
var videoSizeAbbrs = []sizeAbbr{
	{"ntsc", 720, 480},
	{"pal", 720, 576},
	{"qntsc", 352, 240},
	{"qpal", 352, 288},
	{"sntsc", 640, 480},
	{"spal", 768, 576},
	{"film", 352, 240},
	{"ntsc-film", 352, 240},
	{"sqcif", 128, 96},
	{"qcif", 176, 144},
	{"cif", 352, 288},
	{"4cif", 704, 576},
	{"16cif", 1408, 1152},
	{"qqvga", 160, 120},
	{"qvga", 320, 240},
	{"vga", 640, 480},
	{"svga", 800, 600},
	{"xga", 1024, 768},
	{"uxga", 1600, 1200},
	{"qxga", 2048, 1536},
	{"sxga", 1280, 1024},
	{"qsxga", 2560, 2048},
	{"hsxga", 5120, 4096},
	{"wvga", 852, 480},
	{"wxga", 1366, 768},
	{"wsxga", 1600, 1024},
	{"wuxga", 1920, 1200},
	{"woxga", 2560, 1600},
	{"wqhd", 2560, 1440},
	{"wqsxga", 3200, 2048},
	{"wquxga", 3840, 2400},
	{"whsxga", 6400, 4096},
	{"whuxga", 7680, 4800},
	{"cga", 320, 200},
	{"ega", 640, 350},
	{"hd480", 852, 480},
	{"hd720", 1280, 720},
	{"hd1080", 1920, 1080},
	{"quadhd", 2560, 1440},
	{"2k", 2048, 1080},
	{"2kdci", 2048, 1080},
	{"2kflat", 1998, 1080},
	{"2kscope", 2048, 858},
	{"4k", 4096, 2160},
	{"4kdci", 4096, 2160},
	{"4kflat", 3996, 2160},
	{"4kscope", 4096, 1716},
	{"nhd", 640, 360},
	{"hqvga", 240, 160},
	{"wqvga", 400, 240},
	{"fwqvga", 432, 240},
	{"hvga", 480, 320},
	{"qhd", 960, 540},
	{"uhd2160", 3840, 2160},
	{"uhd4320", 7680, 4320},
}

// at is the byte at i of a C string: 0 at and after its end.
func at(s []byte, i int) byte {
	if i < len(s) {
		return s[i]
	}
	return 0
}

// isspace is the C locale's.
func isspace(c byte) bool { return c == ' ' || c >= '\t' && c <= '\r' }

// strtol is C's strtol(s+i, &end, 10) in the C locale with a 64-bit long: the value (clamped to
// the long's range on overflow) and where the digits end (i itself when there are none).
func strtol(s []byte, i int) (int64, int) {
	j := i
	for isspace(at(s, j)) {
		j++
	}
	neg := false
	if c := at(s, j); c == '+' || c == '-' {
		neg = c == '-'
		j++
	}
	if c := at(s, j); c < '0' || c > '9' {
		return 0, i
	}
	var v uint64
	over := false
	limit := uint64(math.MaxInt64)
	if neg {
		limit++
	}
	for c := at(s, j); c >= '0' && c <= '9'; c = at(s, j) {
		d := uint64(c - '0')
		if !over && (v > (limit-d)/10) {
			over = true
		}
		if !over {
			v = v*10 + d
		}
		j++
	}
	switch {
	case over && neg:
		return math.MinInt64, j
	case over:
		return math.MaxInt64, j
	case neg:
		return int64(-v), j
	}
	return int64(v), j
}

// AvParseVideoSize reads a size as a name from the table or as WIDTHxHEIGHT (any one character
// between the two numbers); it writes them and returns 0 when both are positive.
func AvParseVideoSize(widthPtr *int64, heightPtr *int64, str []byte) (int64, error) {
	var width, height int32
	found := false
	for _, a := range videoSizeAbbrs {
		if a.abbr == string(str) {
			width, height, found = a.width, a.height, true
			break
		}
	}
	if !found {
		w, p := strtol(str, 0)
		width = int32(w)
		if at(str, p) != 0 {
			p++
		}
		h, p := strtol(str, p)
		height = int32(h)
		if at(str, p) != 0 {
			return errInval, nil
		}
	}
	if width <= 0 || height <= 0 {
		return errInval, nil
	}
	*widthPtr = int64(width)
	*heightPtr = int64(height)
	return 0, nil
}

// AvFindInfoTag looks for tag1 in an info string like "?tag1=val1&tag2=val2" and copies its
// value (with '+' as a space) into arg, cut to len(arg)-1 bytes and NUL-terminated. Every tag
// it passes is copied into arg too, as in the C, so arg holds the last value read.
func AvFindInfoTag(arg *[]byte, tag1 []byte, info []byte) (int64, error) {
	a := *arg
	argSize := len(a)
	p := 0
	if at(info, p) == '?' {
		p++
	}
	for {
		var tag []byte
		for c := at(info, p); c != 0 && c != '=' && c != '&'; c = at(info, p) {
			if len(tag) < 127 {
				tag = append(tag, c)
			}
			p++
		}
		q := 0
		if at(info, p) == '=' {
			p++
			for c := at(info, p); c != '&' && c != 0; c = at(info, p) {
				if q < argSize-1 {
					if c == '+' {
						a[q] = ' '
					} else {
						a[q] = c
					}
					q++
				}
				p++
			}
		}
		// With arg_size 0 the C writes this NUL one byte past arg (undefined behavior, outside
		// the caller's buffer); the port has no byte there to write.
		if q < argSize {
			a[q] = 0
		}
		if string(tag) == string(tag1) {
			return 1, nil
		}
		if at(info, p) != '&' {
			break
		}
		p++
	}
	return 0, nil
}
