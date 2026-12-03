/* A caller of the four musl functions, unchanged whichever library answers: it reads lines of
   two fields separated by a tab and prints what each function answers. check.sh builds it once
   with musl's sources and once against the Go port's C library, and compares the output. */
#include <stdio.h>
#include <string.h>

int strverscmp(const char *l0, const char *r0);
int atoi(const char *s);
long atol(const char *s);
long long atoll(const char *s);

static int sign(int x) { return (x > 0) - (x < 0); }

int main(void) {
	char line[4096];
	while (fgets(line, sizeof line, stdin)) {
		line[strcspn(line, "\n")] = 0;
		char *a = line, *b = strchr(a, '\t');
		if (!b) continue;
		*b++ = 0;
		printf("strverscmp=%d atoi=%d atol=%ld atoll=%lld\n", sign(strverscmp(a, b)), atoi(a), atol(b), atoll(a));
	}
	return 0;
}
