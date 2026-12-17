package c

import "testing"

// Upstream 5.3.0 (#1564 family): `getgroups()` reads the machine's group ids like `getgid`, so the
// function stays in C.
func TestGapCGetgroupsStaysInC(t *testing.T) {
	src := "#include <unistd.h>\nint f(int n) { gid_t g[8]; return getgroups(n, g); }\nint pure(int n) { return n + 1; }\n"
	got := map[string]string{}
	for _, p := range Prototypes(t.TempDir(), "u.c", []byte(src)) {
		got[p.Name] = p.Blocker
	}
	if got["f"] == "" || got["pure"] != "" {
		t.Errorf("%+v", got)
	}
}
