// Package port is the Go port of av_base64_encode from FFmpeg's libavutil/base64.c and
// base64_internal.h (n9.1), behind the demo's wrapper goany_base64_encode (1 when it encoded,
// 0 when out is too small). LGPL-2.1-or-later like the code it ports (Copyright (c) 2006 Ryan
// Martell, with Michael Niedermayer).
package port

const b64 = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/"

// GoanyBase64Encode encodes in into out with '=' padding and a NUL, when out holds
// AV_BASE64_SIZE(len(in)) bytes.
func GoanyBase64Encode(out *[]byte, in []byte) (int64, error) {
	o := *out
	inSize := int32(len(in))
	if uint32(inSize) >= ^uint32(0)/4 || int32(len(o)) < (inSize+2)/3*4+1 {
		return 0, nil
	}
	dst := 0
	src := 0
	remaining := len(in)
	for remaining > 3 {
		bits := uint32(in[src])<<24 | uint32(in[src+1])<<16 | uint32(in[src+2])<<8 | uint32(in[src+3])
		src += 3
		remaining -= 3
		o[dst] = b64[bits>>26]
		o[dst+1] = b64[(bits>>20)&0x3F]
		o[dst+2] = b64[(bits>>14)&0x3F]
		o[dst+3] = b64[(bits>>8)&0x3F]
		dst += 4
	}
	var bits uint32
	shift := 0
	for remaining > 0 {
		bits = bits<<8 + uint32(in[src])
		src++
		remaining--
		shift += 8
	}
	for shift > 0 {
		o[dst] = b64[(bits<<6>>uint(shift))&0x3f]
		dst++
		shift -= 6
	}
	for dst&3 != 0 {
		o[dst] = '='
		dst++
	}
	o[dst] = 0
	return 1, nil
}
