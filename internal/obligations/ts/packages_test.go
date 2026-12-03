package ts

import (
	"strings"
	"testing"
)

// The invariants of the inert list (the reference's `the_inert_list_holds_no_package_that_can_hide_a_surface`).
func TestTheInertListHoldsNoPackageThatCanHideASurface(t *testing.T) {
	forbidden := []string{"env", "conf", "setting", "rout", "debug", "middleware", "plugin", "argv", "args", "cli-parse", "express", "koa", "fastify", "hono", "yargs", "commander"}
	for _, p := range pkgKnownInert {
		for _, f := range forbidden {
			if strings.Contains(p, f) {
				t.Errorf("%s must not be inert (%s)", p, f)
			}
		}
		if pkgIsRead(p) {
			t.Errorf("%s is read by the detector", p)
		}
		if containsStr(pkgNodeBuiltins, p) {
			t.Errorf("%s is built in", p)
		}
	}
	seen := map[string]bool{}
	for _, p := range pkgKnownInert {
		if seen[p] {
			t.Errorf("%s is listed twice", p)
		}
		seen[p] = true
	}
	if n := len(pkgKnownInert); n < 150 || n > 250 {
		t.Errorf("the inert list has %d packages, want 150 to 250", n)
	}
}
