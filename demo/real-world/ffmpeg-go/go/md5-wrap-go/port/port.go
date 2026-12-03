// Package port is the Go port of FFmpeg's libavutil/md5.c (n9.1), behind the demo's wrapper
// oneshot_md5 (init, update in chunk-byte pieces, final). LGPL-2.1-or-later like the code it
// ports (Copyright (C) 2006 Michael Niedermayer, based on the work of Sverre H. Huseby). The
// digest is Go's crypto/md5: MD5 does not depend on how the input is split, and the recording
// feeds every input at several chunk sizes to check that ffmpeg's does not either.
package port

import "crypto/md5"

// OneshotMd5 writes the 16-byte MD5 of src to dst and returns 16; -1 when dst is shorter.
func OneshotMd5(dst *[]byte, src []byte, chunk int64) (int64, error) {
	if len(*dst) < 16 {
		return -1, nil
	}
	sum := md5.Sum(src)
	copy(*dst, sum[:])
	return 16, nil
}
