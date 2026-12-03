/* Written for go-anything's ffmpeg demo (demo/real-world/ffmpeg-go), not part of FFmpeg: a thin
 * C entry point over libavutil that go-anything's C bridge can carry. It calls the real libavutil
 * (ffmpeg/libavutil), so it is LGPL-2.1-or-later like that code (ffmpeg/COPYING.LGPLv2.1). */
#include <stdint.h>

#include "../../ffmpeg/libavutil/mathematics.h"
#include "../../ffmpeg/libavutil/rational.h"

/* AVRational crosses as its two ints: arguments as num/den pairs, a result in out_num/out_den. */
static AVRational q(int num, int den)
{
    AVRational r = { num, den };
    return r;
}

static void put(AVRational r, int *out_num, int *out_den)
{
    *out_num = r.num;
    *out_den = r.den;
}

int goany_reduce(int *out_num, int *out_den, int64_t a, int64_t b, int64_t max)
{
    return av_reduce(out_num, out_den, a, b, max);
}

void goany_mul_q(int b_num, int b_den, int c_num, int c_den, int *out_num, int *out_den)
{
    put(av_mul_q(q(b_num, b_den), q(c_num, c_den)), out_num, out_den);
}

void goany_div_q(int b_num, int b_den, int c_num, int c_den, int *out_num, int *out_den)
{
    put(av_div_q(q(b_num, b_den), q(c_num, c_den)), out_num, out_den);
}

void goany_add_q(int b_num, int b_den, int c_num, int c_den, int *out_num, int *out_den)
{
    put(av_add_q(q(b_num, b_den), q(c_num, c_den)), out_num, out_den);
}

void goany_sub_q(int b_num, int b_den, int c_num, int c_den, int *out_num, int *out_den)
{
    put(av_sub_q(q(b_num, b_den), q(c_num, c_den)), out_num, out_den);
}

void goany_d2q(double d, int max, int *out_num, int *out_den)
{
    put(av_d2q(d, max), out_num, out_den);
}

int goany_nearer_q(int q_num, int q_den, int q1_num, int q1_den, int q2_num, int q2_den)
{
    return av_nearer_q(q(q_num, q_den), q(q1_num, q1_den), q(q2_num, q2_den));
}

uint32_t goany_q2intfloat(int q_num, int q_den)
{
    return av_q2intfloat(q(q_num, q_den));
}

int64_t goany_rescale_q_rnd(int64_t a, int bq_num, int bq_den, int cq_num, int cq_den, int rnd)
{
    return av_rescale_q_rnd(a, q(bq_num, bq_den), q(cq_num, cq_den), rnd);
}

int64_t goany_rescale_q(int64_t a, int bq_num, int bq_den, int cq_num, int cq_den)
{
    return av_rescale_q(a, q(bq_num, bq_den), q(cq_num, cq_den));
}
