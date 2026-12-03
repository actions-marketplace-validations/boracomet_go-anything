/* Written for go-anything's ffmpeg demo (demo/real-world/ffmpeg-go), not part of FFmpeg: a thin
 * C entry point over libavutil that go-anything's C bridge can carry. It calls the real libavutil
 * (ffmpeg/libavutil), so it is LGPL-2.1-or-later like that code (ffmpeg/COPYING.LGPLv2.1). */
#include <stddef.h>
#include <stdint.h>

#include "libavutil/crc.h"

/* One of libavutil's predefined CRCs (av_crc_get_table(id)) over buf. */
uint32_t oneshot_crc(int id, uint32_t crc, const uint8_t *buf, size_t len)
{
    return av_crc(av_crc_get_table((AVCRCId)id), crc, buf, len);
}

/* A table built by av_crc_init (table_size entries: 257 or 1024, anything else is 1, which
 * av_crc_init refuses), then av_crc over buf; av_crc_init's error when it fails. */
int64_t oneshot_crc_custom(int le, int bits, uint32_t poly, int table_size, uint32_t crc,
                           const uint8_t *buf, size_t len)
{
    AVCRC table[1024];
    int entries = table_size == 257 || table_size == 1024 ? table_size : 1;
    int err = av_crc_init(table, le, bits, poly, entries * (int)sizeof(AVCRC));
    if (err < 0)
        return err;
    return av_crc(table, crc, buf, len);
}
