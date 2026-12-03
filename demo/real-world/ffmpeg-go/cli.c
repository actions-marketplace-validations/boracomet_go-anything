/* Written for go-anything's ffmpeg demo: a caller of libavutil's mathematics.c functions,
   unchanged whichever library answers. Each line of calls.txt is a function name and its
   arguments; it prints what the function answers. check.sh builds it once with ffmpeg's own
   sources and once against the Go port's C library (go/mathematics-go/build), and compares. */
#include <inttypes.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "libavutil/mathematics.h"

int main(void) {
	char fn[64];
	char line[512];
	while (fgets(line, sizeof line, stdin)) {
		long long a = 0, b = 0, c = 0, d = 0;
		double x = 0;
		if (sscanf(line, "%63s", fn) != 1)
			continue;
		if (!strcmp(fn, "av_bessel_i0") && sscanf(line, "%*s %lf", &x) == 1) {
			printf("av_bessel_i0(%.17g) = %.17g\n", x, av_bessel_i0(x));
			continue;
		}
		int n = sscanf(line, "%*s %lld %lld %lld %lld", &a, &b, &c, &d);
		if (!strcmp(fn, "av_gcd") && n == 2)
			printf("av_gcd(%lld, %lld) = %" PRId64 "\n", a, b, av_gcd(a, b));
		else if (!strcmp(fn, "av_rescale") && n == 3)
			printf("av_rescale(%lld, %lld, %lld) = %" PRId64 "\n", a, b, c, av_rescale(a, b, c));
		else if (!strcmp(fn, "av_rescale_rnd") && n == 4)
			printf("av_rescale_rnd(%lld, %lld, %lld, %lld) = %" PRId64 "\n", a, b, c, d,
			       av_rescale_rnd(a, b, c, (enum AVRounding)d));
		else if (!strcmp(fn, "av_compare_mod") && n == 3)
			printf("av_compare_mod(%lld, %lld, %lld) = %" PRId64 "\n", a, b, c,
			       av_compare_mod((uint64_t)a, (uint64_t)b, (uint64_t)c));
	}
	return 0;
}
