/* Written for go-anything's ffmpeg demo (demo/real-world/ffmpeg-go), not part of FFmpeg: a thin
 * C entry point over libavutil that go-anything's C bridge can carry. It calls the real libavutil
 * (ffmpeg/libavutil), so it is LGPL-2.1-or-later like that code (ffmpeg/COPYING.LGPLv2.1). */
#include <stddef.h>
#include <stdint.h>

#include "../../ffmpeg/libavutil/adler32.h"

/* av_adler32_update with AVAdler spelled uint32_t: the bridge does not read the typedef. */
uint32_t goany_adler32_update(uint32_t adler, const uint8_t *buf, size_t len)
{
    return av_adler32_update(adler, buf, len);
}
