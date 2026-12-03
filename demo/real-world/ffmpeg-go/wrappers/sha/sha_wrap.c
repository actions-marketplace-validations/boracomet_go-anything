/* Written for go-anything's ffmpeg demo (demo/real-world/ffmpeg-go), not part of FFmpeg: a thin
 * C entry point over libavutil that go-anything's C bridge can carry. It calls the real libavutil
 * (ffmpeg/libavutil), so it is LGPL-2.1-or-later like that code (ffmpeg/COPYING.LGPLv2.1). */
#include <stddef.h>
#include <stdint.h>

#include "../../ffmpeg/libavutil/mem.h"
#include "../../ffmpeg/libavutil/sha.h"

/* SHA-1, SHA-224 or SHA-256 (bits) of src through the context API, fed in pieces of chunk bytes
 * (all at once when chunk is 0 or less). Writes bits/8 bytes to dst and returns that; -1 when
 * dst is shorter than 32 bytes, av_sha_init's error for another bits. */
int oneshot_sha(uint8_t *dst, int dst_size, int bits, const uint8_t *src, size_t len, int chunk)
{
    struct AVSHA *ctx;
    size_t at = 0;
    int err;
    if (dst_size < 32)
        return -1;
    if (!(ctx = av_sha_alloc()))
        return -2;
    if ((err = av_sha_init(ctx, bits)) < 0) {
        av_free(ctx);
        return err;
    }
    for (;;) {
        size_t piece = len - at;
        if (chunk > 0 && (size_t)chunk < piece)
            piece = (size_t)chunk;
        av_sha_update(ctx, src + at, piece);
        at += piece;
        if (at >= len)
            break;
    }
    av_sha_final(ctx, dst);
    av_free(ctx);
    return bits / 8;
}
