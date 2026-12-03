package harness_test

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/c"
)

// C end to end (rust-anything's tests/c_pointers.rs and c_structs.rs, the parts this port
// carries): bridge testdata/fixtures/c/src/buf.c with the real plugin, record with the real cc
// and python3, port it, build the C library, and expect diff to match every case; then plant
// wrong ports, including one that forgets to write an `out` argument, and expect each refused
// where it goes wrong.

func cFixture(t *testing.T) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "c")
	dst := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

func TestCEndToEnd(t *testing.T) {
	need(t, "cc", "python3", "go")
	repo := cFixture(t)
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/buf.c", Lang: core.LangC})
	if err != nil {
		t.Fatal(err)
	}
	var names, kept []string
	for _, e := range out.Manifest.Exports {
		names = append(names, e.Name)
	}
	for _, k := range out.Manifest.Kept {
		kept = append(kept, k.Name+": "+k.Reason)
	}
	if strings.Join(names, ",") != "sum_update,hex_encode,casecmp,split" {
		t.Fatalf("exports %v", names)
	}
	if len(kept) != 1 || !strings.Contains(kept[0], "find_byte: returns a pointer (`char*`): who frees it must be designed") {
		t.Errorf("kept %v", kept)
	}
	dir := out.ModuleDir
	port, _ := os.ReadFile(filepath.Join(dir, core.PortFile))
	for _, want := range []string{"func HexEncode(out *[]byte, in []byte) (int64, error)", "func Split(hi *int64, lo *int64, v int64, mode int64) (int64, error)"} {
		if !strings.Contains(string(port), want) {
			t.Errorf("port.go has no %q:\n%s", want, port)
		}
	}
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 60}); err != nil {
		t.Fatalf("record: %v", err)
	}
	cases, err := os.ReadFile(filepath.Join(dir, core.CasesFile))
	if err != nil || !strings.Contains(string(cases), `"fn":"split"`) || !strings.Contains(string(cases), `"args_after":[`) {
		t.Fatalf("the recording holds no out argument written back: %v", err)
	}
	correct := readFixtureC(t, "ports/buf.go.tmpl")
	writePort(t, dir, strings.ReplaceAll(correct, "{{NUL}}", " = 0"))
	mustBuild(t, dir)
	if _, err := os.Stat(filepath.Join(dir, "build", "buf.h")); err != nil {
		t.Errorf("no header beside the C library: %v", err)
	}
	expectAllMatch(t, diff(t, dir))
	// refresh reads a Go pointer to a scalar that the manifest says the original changes in place
	// (a C out argument) as that change, not as an optional value: the C module refreshes and
	// its manifest stays as bridge wrote it. rust-anything's refresh of a C unit regenerates the
	// bindings from the manifest too (src/bridge.rs:1723).
	before, _ := os.ReadFile(filepath.Join(dir, core.ManifestFile))
	if _, err := bridge.Refresh(dir); err != nil {
		t.Errorf("refresh of a C module with out arguments: %v", err)
	}
	if after, _ := os.ReadFile(filepath.Join(dir, core.ManifestFile)); string(after) != string(before) {
		t.Errorf("refresh changed the manifest of a C module:\n%s\nwas\n%s", after, before)
	}

	plantC := func(name, src, fn, channel, kind string) {
		t.Run(name, func(t *testing.T) { plant(t, dir, src, fn, channel, kind) })
	}
	good := strings.ReplaceAll(correct, "{{NUL}}", " = 0")
	// Forgets to write the out argument lo.
	plantC("an out argument not written", strings.Replace(good, "\t*lo = int64(x & 0xffff)\n", "", 1), "split", "arguments after the call", "value")
	// Shifts as unsigned where C shifts an int arithmetically: wrong for negative values.
	plantC("a logical shift for an int", strings.Replace(good, "*hi = int64(x >> 16)", "*hi = int64(uint32(x) >> 16)", 1), "split", "arguments after the call", "value")
	// Writes '0' where the original ends the buffer with a NUL.
	plantC("a buffer written wrong", strings.ReplaceAll(correct, "{{NUL}}", " = '0'"), "hex_encode", "arguments after the call", "value")
	// Drops the high bit of each char: bytes from 0x80 compare wrong.
	plantC("high bits of a char dropped", strings.Replace(good, "return int8(s[i])", "return int8(int16(s[i]) & 0x7f)", 1), "casecmp", "return", "value")
}

func readFixtureC(t *testing.T, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "c", name))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
