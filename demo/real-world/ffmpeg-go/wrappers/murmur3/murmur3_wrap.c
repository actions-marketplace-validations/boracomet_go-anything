/* Written for go-anything's ffmpeg demo (demo/real-world/ffmpeg-go), not part of FFmpeg: a thin
 * C entry point over libavutil that go-anything's C bridge can carry. It calls the real libavutil
 * (ffmpeg/libavutil), so it is LGPL-2.1-or-later like that code (ffmpeg/COPYING.LGPLv2.1). */
#include <stddef.h>
#include <stdint.h>

#include "../../ffmpeg/libavutil/mem.h"
#include "../../ffmpeg/libavutil/murmur3.h"

/* MurmurHash3 (x64, 128 bits) of src with seed, through the context API, fed in pieces of chunk
 * bytes (all at once when chunk is 0 or less). Writes 16 bytes to dst and returns 16; -1 when
 * dst is shorter. */
int oneshot_murmur3(uint8_t *dst, int dst_size, uint64_t seed, const uint8_t *src, size_t len,
                    int chunk)
{
    struct AVMurMur3 *ctx;
    size_t at = 0;
    if (dst_size < 16)
        return -1;
    if (!(ctx = av_murmur3_alloc()))
        return -2;
    av_murmur3_init_seeded(ctx, seed);
    for (;;) {
        size_t piece = len - at;
        if (chunk > 0 && (size_t)chunk < piece)
            piece = (size_t)chunk;
        av_murmur3_update(ctx, src + at, piece);
        at += piece;
        if (at >= len)
            break;
    }
    av_murmur3_final(ctx, dst);
    av_free(ctx);
    return 16;
}
