package codegen

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// The wrapper's panic class is private (_GoPanic), so an export of the original named GoPanic
// does not replace it: a Go panic still raises, and the export stays the original's function.
// Without such an export the module offers the class as GoPanic, as before.
func TestAnExportNamedGoPanicDoesNotReplaceThePythonPanic(t *testing.T) {
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not installed")
	}
	script := `
import ctypes
import sys
fails = []
for path, exported in ((sys.argv[1], True), (sys.argv[2], False)):
    ns = {"__file__": path, "__name__": "m_go"}
    exec(open(path).read(), ns)
    class Lib:
        # A library whose binary wire answers every call with a panic (status 2).
        def GoAnythingWire(self, op, handle, data, size, out, cap):
            ctypes.memmove(out, b"\x02boom", 5)
            return 5
    ns["_wire_lib"], ns["_wire_checked"] = Lib(), True
    try:
        ns["_wire"](0, b"")
        fails.append("no raise")
    except BaseException as e:
        if type(e) is not ns["_GoPanic"] or type(e).__name__ != "GoPanic" or str(e) != "boom":
            fails.append("raised %r" % (e,))
    if exported:
        if not callable(ns["GoPanic"]) or isinstance(ns["GoPanic"], type):
            fails.append("the export GoPanic was replaced")
    elif ns.get("GoPanic") is not ns["_GoPanic"]:
        fails.append("GoPanic is not offered")
print(" ".join(fails))
`
	var paths []string
	for i, names := range [][]string{{"GoPanic", "f"}, {"f"}} {
		var exports []core.Export
		for _, n := range names {
			exports = append(exports, core.Export{Name: n, File: "src/m.py", Line: 1, Returns: "string", Params: []core.Param{{Name: "x", TSType: "string"}}})
		}
		init, err := PythonInit(manifest(core.LangPython, exports...), t.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(init), "\nGoPanic = _GoPanic\n") != (i == 1) {
			t.Errorf("wrapper %d: GoPanic = _GoPanic written: %v", i, i == 0)
		}
		path := filepath.Join(t.TempDir(), "init.py")
		if err := os.WriteFile(path, init, 0o644); err != nil {
			t.Fatal(err)
		}
		paths = append(paths, path)
	}
	out, err := exec.Command("python3", "-I", "-c", script, paths[0], paths[1]).CombinedOutput()
	if err != nil || strings.TrimSpace(string(out)) != "" {
		t.Fatalf("failed checks: %s (%v)", out, err)
	}
}
