/* Written for go-anything's ffmpeg demo (demo/real-world/ffmpeg-go), not part of FFmpeg: a thin
 * C entry point over libavutil that go-anything's C bridge can carry. It calls the real libavutil
 * (ffmpeg/libavutil), so it is LGPL-2.1-or-later like that code (ffmpeg/COPYING.LGPLv2.1). */
#include <stddef.h>
#include <string.h>

#include "../../ffmpeg/libavutil/avstring.h"

/* A pointer into str crosses as its offset from str; -1 for NULL or a pointer left unwritten. */
int goany_strstart(const char *str, const char *pfx, int *rest)
{
    const char *p = NULL;
    int r = av_strstart(str, pfx, &p);
    *rest = p ? (int)(p - str) : -1;
    return r;
}

int goany_stristart(const char *str, const char *pfx, int *rest)
{
    const char *p = NULL;
    int r = av_stristart(str, pfx, &p);
    *rest = p ? (int)(p - str) : -1;
    return r;
}

int goany_stristr(const char *s1, const char *s2)
{
    const char *p = av_stristr(s1, s2);
    return p ? (int)(p - s1) : -1;
}

/* limit is av_strnstr's hay_length, which must not reach past the haystack: a negative limit or
 * one beyond strlen(haystack) is passed as strlen(haystack). */
int goany_strnstr(const char *haystack, const char *needle, int limit)
{
    size_t n = strlen(haystack);
    const char *p = av_strnstr(haystack, needle, limit < 0 || (size_t)limit > n ? n : (size_t)limit);
    return p ? (int)(p - haystack) : -1;
}
