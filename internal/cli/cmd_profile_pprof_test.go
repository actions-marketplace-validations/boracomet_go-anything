package cli

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func testPprofBytes() []byte {
	varintField := func(f, v uint64) []byte {
		var b []byte
		b = binary.AppendUvarint(b, (f<<3)|0)
		return binary.AppendUvarint(b, v)
	}
	bytesField := func(f uint64, p []byte) []byte {
		var b []byte
		b = binary.AppendUvarint(b, (f<<3)|2)
		b = binary.AppendUvarint(b, uint64(len(p)))
		return append(b, p...)
	}
	var out []byte
	// sample_type: cpu (1) / nanoseconds (2)
	out = append(out, bytesField(1, append(varintField(1, 1), varintField(2, 2)...))...)
	// sample: loc 1, value 3_000_000
	var s []byte
	s = append(s, varintField(1, 1)...)
	s = append(s, varintField(2, 3_000_000)...)
	out = append(out, bytesField(2, s)...)
	// location 1 -> line(func 1, line 4)
	ln := append(varintField(1, 1), varintField(2, 4)...)
	loc := append(varintField(1, 1), bytesField(4, ln)...)
	out = append(out, bytesField(4, loc)...)
	// function 1: name=3 ("step"), filename=4 ("/app/calc.py"), start=3
	fn := append(varintField(1, 1), varintField(2, 3)...)
	fn = append(fn, varintField(4, 4)...)
	fn = append(fn, varintField(5, 3)...)
	out = append(out, bytesField(5, fn)...)
	for _, str := range []string{"", "cpu", "nanoseconds", "step", "/app/calc.py"} {
		out = append(out, bytesField(6, []byte(str))...)
	}
	out = append(out, varintField(10, 9_000_000)...)
	return out
}

func TestProfilePprofCLI(t *testing.T) {
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "calc.py"), []byte("def run(x):\n    return step(x)\ndef step(x):\n    return x + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	fixture := testPprofBytes()
	pbPath := filepath.Join(t.TempDir(), "cpu.pb")
	if err := os.WriteFile(pbPath, fixture, 0o644); err != nil {
		t.Fatal(err)
	}

	// File import with --json and --strip-prefix.
	out, err := measureRun(t, "profile", root, "--pprof", pbPath, "--lang", "python", "--strip-prefix", "/app", "--json")
	if err != nil {
		t.Fatalf("profile --pprof failed: %v\n%s", err, out)
	}
	var doc map[string]any
	if err := json.Unmarshal([]byte(out), &doc); err != nil {
		t.Fatalf("invalid JSON: %v\n%s", err, out)
	}
	pinfo, ok := doc["pprof"].(map[string]any)
	if !ok || pinfo["sample_type"] != "cpu/nanoseconds" {
		t.Fatalf("unexpected pprof metadata: %+v", doc["pprof"])
	}

	// Stdin import with --pprof -.
	cmd := NewRoot()
	var stdout, stderr bytes.Buffer
	cmd.SetOut(&stdout)
	cmd.SetErr(&stderr)
	cmd.SetIn(bytes.NewReader(fixture))
	cmd.SetArgs([]string{"profile", root, "--pprof", "-", "--lang", "python", "--strip-prefix", "/app"})
	if err := cmd.Execute(); err != nil {
		t.Fatalf("profile --pprof - failed: %v\n%s", err, stderr.String())
	}
	if !strings.Contains(stdout.String(), "pprof (sampled CPU time)") || !strings.Contains(stdout.String(), "`step`") {
		t.Fatalf("unexpected markdown output:\n%s", stdout.String())
	}

	// Conflicting flags are refused.
	if _, err := measureRun(t, "profile", root, "--pprof", pbPath, "--", "python3", "calc.py"); err == nil {
		t.Fatal("expected conflict between --pprof and workload command")
	}
	if _, err := measureRun(t, "profile", root, "--strip-prefix", "/app", "--", "python3", "calc.py"); err == nil {
		t.Fatal("expected --strip-prefix without --pprof to fail")
	}
}
