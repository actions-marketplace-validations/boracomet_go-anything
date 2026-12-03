/* Written for go-anything's ffmpeg demo (demo/real-world/ffmpeg-go), not part of FFmpeg: a thin
 * C entry point over libavutil that go-anything's C bridge can carry. It calls the real libavutil
 * (ffmpeg/libavutil), so it is LGPL-2.1-or-later like that code (ffmpeg/COPYING.LGPLv2.1). */
#include <stddef.h>
#include <stdint.h>

#include "../../ffmpeg/libavutil/base64.h"

/* av_base64_encode returns out, or NULL when out_size is too small: 1 or 0 here. */
int goany_base64_encode(char *out, int out_size, const uint8_t *in, int in_size)
{
    return av_base64_encode(out, out_size, in, in_size) != NULL;
}
