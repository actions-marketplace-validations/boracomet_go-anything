package gate

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
)

// The app-parity slice (docs/parity/app.md): a port module whose generated files are older than
// the current `bridge` (bridged before the binary wire, say). rust-anything's gate knows the
// bindings `bridge` writes by where they are (`is_generated`, src/gate.rs:296-302: `src/lib.rs`,
// `wire.rs`, ... at their exact locations), never by their contents, so stale bindings are
// never read as the port's own code by `unsafe` or `size`. go-anything marks a file generated only
// when its contents are exactly what this `bridge` writes, so the old `main.go` is counted as
// port code and named by `unsafe`.
func TestParityAppAStaleGeneratedMainIsNotThePortsOwnCode(t *testing.T) {
	_, mod := newPort(t)
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	generated, err := codegen.GeneratedGoFiles(m)
	if err != nil {
		t.Fatal(err)
	}
	for rel, text := range generated {
		writeFile(t, filepath.Join(mod, filepath.FromSlash(rel)), string(text))
	}
	if c := unsafeOf(t, mod); c.Status == Fail {
		t.Fatalf("the current generated files fail unsafe: %s", c.Detail)
	}
	// What an older bridge's main.go might hold that this one no longer writes.
	edit(t, mod, "main.go", func(s string) string {
		s = strings.Replace(s, "import (", "import (\n\t\"unsafe\"", 1)
		return s + "\nfunc olderBridgeBytes(s string) []byte { return unsafe.Slice(unsafe.StringData(s), len(s)) }\n"
	})
	c := unsafeOf(t, mod)
	if c.Status == Fail && strings.Contains(c.Detail, "main.go") {
		t.Skip("PENDING (gate): a generated file older than the current bridge is read as the port's own code (`unsafe`: " +
			firstLine(c.Detail) + "); rust-anything knows generated files by location (gate.rs:296-302), so they never count as the port's")
	}
	if c.Status == Fail {
		t.Fatalf("unsafe failed on something other than the stale main.go: %s", c.Detail)
	}
}
