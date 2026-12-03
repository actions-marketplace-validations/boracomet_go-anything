// Package port is the Go port of FFmpeg's libavutil/sha.c (n9.1: SHA-1, SHA-224, SHA-256),
// behind the demo's wrapper oneshot_sha (init with bits, update in chunk-byte pieces, final).
// LGPL-2.1-or-later like the code it ports (Copyright (C) 2007 Michael Niedermayer, Copyright
// (C) 2009 Konstantin Shishkov, based on the public domain code of Steve Reid). The digests
// are Go's crypto/sha1 and crypto/sha256: they do not depend on how the input is split, and the
// recording feeds every input at several chunk sizes to check that ffmpeg's do not either.
package port

import (
	"crypto/sha1"
	"crypto/sha256"
)

// AVERROR(EINVAL) on the macOS the recording was made on: av_sha_init for another bits.
const errInval = -22

// OneshotSha writes the bits/8-byte digest of src to dst and returns bits/8; -1 when dst is
// shorter than 32 bytes, AVERROR(EINVAL) for bits other than 160, 224 and 256.
func OneshotSha(dst *[]byte, bits int64, src []byte, chunk int64) (int64, error) {
	if len(*dst) < 32 {
		return -1, nil
	}
	switch int32(bits) {
	case 160:
		sum := sha1.Sum(src)
		copy(*dst, sum[:])
		return 20, nil
	case 224:
		sum := sha256.Sum224(src)
		copy(*dst, sum[:])
		return 28, nil
	case 256:
		sum := sha256.Sum256(src)
		copy(*dst, sum[:])
		return 32, nil
	}
	return errInval, nil
}
