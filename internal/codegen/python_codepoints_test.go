package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// rust-anything #1504 part 2: the Python wrapper's codec keeps a high surrogate followed by a low
// one as two code points ({"$codepoints": ..}), which {"$utf16": ..} would read back as one
// character; a recorded $utf16 still decodes as before.
func TestThePythonWrapperKeepsASurrogatePairOfCodePointsApart(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	runtime := filepath.Join(t.TempDir(), "runtime.py")
	if err := os.WriteFile(runtime, []byte(pyRuntime), 0o644); err != nil {
		t.Fatal(err)
	}
	script := `
import sys
ns = {}
exec(open(sys.argv[1]).read(), ns)
enc, dec = ns["_enc"], ns["_dec"]
pair = chr(0xDC00) + chr(0xD800) + chr(0xDC00)
astral = chr(0xDC00) + chr(0x10000)
two = chr(0xD800) + chr(0xDC00)
checks = {
    "differs": enc(pair) != enc(astral),
    "marker": enc(pair) == {"$codepoints": [0xDC00, 0xD800, 0xDC00]},
    "decodes": dec(enc(pair)) == pair and dec(enc(astral)) == astral,
    "two": dec(enc(two)) == two and len(dec(enc(two))) == 2,
    "lone_is_utf16": enc(chr(0xD800)) == {"$utf16": [0xD800]},
    "utf16_recording": dec({"$utf16": [55296, 56320]}) == chr(0x10000),
    "out_of_range": dec({"$codepoints": [0x110000]}) == {"$codepoints": [0x110000]},
}
print(" ".join(k for k, ok in checks.items() if not ok))
`
	out, err := exec.Command("python3", "-I", "-c", script, runtime).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf("failed checks: %s (%v)", out, err)
	}
}
