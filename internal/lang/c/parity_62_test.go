package c

import (
	"strings"
	"testing"
)

// Upstream 5.2.0..6.2.0 C effects (#2229, #2186, #2153, #1929, #1957, #1640): a function that
// reads the machine, the process or randomness, or prints through a same-file helper, stays in C.
func TestParity62CEffectsStayInC(t *testing.T) {
	src := "#include <stdio.h>\n#include <stdlib.h>\n#include <unistd.h>\n" +
		"int f_gid(int x) { return x + (int)getgid(); }\n" +
		"int f_egid(int x) { return x + (int)getegid(); }\n" +
		"int f_real(const char *p) { char b[64]; return realpath(p, b) != 0; }\n" +
		"int f_sys(int x) { return (int)sysconf(x); }\n" +
		"int f_mk(char *t) { return mkstemp(t); }\n" +
		"int f_mkd(char *t) { return mkdtemp(t) != 0; }\n" +
		"int f_ent(unsigned char *b) { return getentropy(b, 4); }\n" +
		"int f_rnd(unsigned char *b) { return (int)getrandom(b, 4, 0); }\n" +
		"static void show(int x) { printf(\"%d\", x); }\n" +
		"int f_help(int x) { show(x); return x; }\n" +
		"int pure(int x) { return x + 1; }\n"
	got := map[string]string{}
	for _, p := range Prototypes(t.TempDir(), "u.c", []byte(src)) {
		got[p.Name] = p.Blocker
	}
	for _, n := range []string{"f_gid", "f_egid", "f_real", "f_sys", "f_mk", "f_mkd", "f_ent", "f_rnd", "f_help"} {
		if got[n] == "" {
			t.Errorf("%s should stay in C", n)
		}
	}
	if got["pure"] != "" {
		t.Errorf("pure: %q", got["pure"])
	}
	if !strings.Contains(got["f_help"], "print") {
		t.Errorf("f_help: %q", got["f_help"])
	}
}

func TestParity62CIfdefFunctionsAreListedWithABlocker(t *testing.T) {
	src := "int plain(int x) { return x; }\n#ifdef TEST_MAIN\nint only_test(int x) { return x; }\nint main(void) { return 0; }\n#endif\n" +
		"#ifndef GUARD_H\n#define GUARD_H\nint guarded(int x) { return x; }\n#endif\n#if 1\nint one(int x) { return x; }\n#endif\n"
	got := map[string]string{}
	for _, p := range Prototypes(t.TempDir(), "u.c", []byte(src)) {
		got[p.Name] = p.Blocker
	}
	if got["plain"] != "" || got["guarded"] != "" || got["one"] != "" {
		t.Errorf("%+v", got)
	}
	if b, ok := got["only_test"]; !ok || b == "" {
		t.Errorf("only_test: %+v", got)
	}
}
