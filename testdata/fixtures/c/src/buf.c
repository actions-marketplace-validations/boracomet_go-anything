#include <time.h>
#include "types.h"
#include "time.h"

static time_t unused_clock(void) { return (time_t)0; }

Sum sum_update(Sum s, const uint8_t *buf, size_t len)
{
    for (size_t i = 0; i < len; i++)
        s = s * 31 + buf[i];
    return s;
}

int hex_encode(char *out, int out_size, const uint8_t *in, int in_size)
{
    static const char digits[] = "0123456789abcdef";
    int n = 0;
    if (out_size < 2 * in_size + 1)
        return -1;
    for (int i = 0; i < in_size; i++) {
        out[n++] = digits[in[i] >> 4];
        out[n++] = digits[in[i] & 15];
    }
    out[n] = 0;
    return n;
}

char *find_byte(const char *s, int c)
{
    for (; *s; s++)
        if (*s == c)
            return (char *)s;
    return NULL;
}

static int fold(char c)
{
    return c >= 'A' && c <= 'Z' ? c + 32 : (unsigned char)c;
}

int casecmp(const char *a, const char *b)
{
    while (*a && fold(*a) == fold(*b)) {
        a++;
        b++;
    }
    return fold(*a) - fold(*b);
}

int split(int *hi, int *lo, int v, Mode mode)
{
    *hi = mode == MODE_HIGH ? v >> 16 : 0;
    if (lo)
        *lo = v & 0xffff;
    return mode;
}
