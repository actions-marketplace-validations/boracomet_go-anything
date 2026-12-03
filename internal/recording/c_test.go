package recording

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The C counterpart of a_changed_helper_makes_the_recording_stale: a unit's fingerprint follows
// the project headers it includes with quotes and the implementation beside each, not `<...>`
// headers or files it does not include.
func TestCFingerprintFollowsQuotedIncludes(t *testing.T) {
	root := t.TempDir()
	write := func(rel, text string) {
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("src/unit.c", "#include <stdio.h>\n#include \"helper.h\"\nint f(int x) { return helper(x); }\n")
	write("src/helper.h", "int helper(int x);\n")
	write("src/helper.c", "#include \"helper.h\"\nint helper(int x) { return x + 1; }\n")
	write("src/other.c", "int other(void) { return 0; }\n")
	got := ImportedClosure(core.LangC, root, []string{filepath.Join(root, "src/unit.c")})
	var rel []string
	for _, f := range got {
		r, _ := filepath.Rel(root, f)
		rel = append(rel, filepath.ToSlash(r))
	}
	sort.Strings(rel)
	if strings.Join(rel, ",") != "src/helper.c,src/helper.h,src/unit.c" {
		t.Errorf("closure %v", rel)
	}
	if g, ok := Grammar(filepath.Join(root, "src/unit.c")); !ok || g != "c" {
		t.Errorf("grammar %q %v", g, ok)
	}
}
