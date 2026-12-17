package profile

import (
	"bytes"
	"compress/gzip"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

func encodeVarintField(field uint64, val uint64) []byte {
	var out []byte
	out = binary.AppendUvarint(out, (field<<3)|0)
	out = binary.AppendUvarint(out, val)
	return out
}

func encodeBytesField(field uint64, payload []byte) []byte {
	var out []byte
	out = binary.AppendUvarint(out, (field<<3)|2)
	out = binary.AppendUvarint(out, uint64(len(payload)))
	out = append(out, payload...)
	return out
}

func encodePprof(p *pprofProfile) []byte {
	var out []byte
	for _, vt := range p.types {
		var sub []byte
		if vt.kind != 0 {
			sub = append(sub, encodeVarintField(1, uint64(vt.kind))...)
		}
		if vt.unit != 0 {
			sub = append(sub, encodeVarintField(2, uint64(vt.unit))...)
		}
		out = append(out, encodeBytesField(1, sub)...)
	}
	for _, s := range p.samples {
		var sub []byte
		if len(s.locations) > 0 {
			var packed []byte
			for _, id := range s.locations {
				packed = binary.AppendUvarint(packed, id)
			}
			sub = append(sub, encodeBytesField(1, packed)...)
		}
		if len(s.values) > 0 {
			var packed []byte
			for _, v := range s.values {
				packed = binary.AppendUvarint(packed, uint64(v))
			}
			sub = append(sub, encodeBytesField(2, packed)...)
		}
		out = append(out, encodeBytesField(2, sub)...)
	}
	for _, loc := range p.locations {
		var sub []byte
		if loc.id != 0 {
			sub = append(sub, encodeVarintField(1, loc.id)...)
		}
		for _, ln := range loc.lines {
			var lsub []byte
			if ln.function != 0 {
				lsub = append(lsub, encodeVarintField(1, ln.function)...)
			}
			if ln.line != 0 {
				lsub = append(lsub, encodeVarintField(2, uint64(ln.line))...)
			}
			sub = append(sub, encodeBytesField(4, lsub)...)
		}
		out = append(out, encodeBytesField(4, sub)...)
	}
	for _, fn := range p.functions {
		var sub []byte
		if fn.id != 0 {
			sub = append(sub, encodeVarintField(1, fn.id)...)
		}
		if fn.name != 0 {
			sub = append(sub, encodeVarintField(2, uint64(fn.name))...)
		}
		if fn.filename != 0 {
			sub = append(sub, encodeVarintField(4, uint64(fn.filename))...)
		}
		if fn.start != 0 {
			sub = append(sub, encodeVarintField(5, uint64(fn.start))...)
		}
		out = append(out, encodeBytesField(5, sub)...)
	}
	for _, s := range p.strings {
		out = append(out, encodeBytesField(6, []byte(s))...)
	}
	if p.durationNanos != 0 {
		out = append(out, encodeVarintField(10, uint64(p.durationNanos))...)
	}
	return out
}

func pprofFixture() *pprofProfile {
	return &pprofProfile{
		types: []pprofValueType{
			{kind: 1, unit: 2},
			{kind: 3, unit: 4},
		},
		strings: []string{
			"",
			"samples",
			"count",
			"cpu",
			"nanoseconds",
			"run",
			"step",
			"/app/calc.py",
		},
		functions: []pprofFunction{
			{id: 1, name: 5, filename: 7, start: 1},
			{id: 2, name: 6, filename: 7, start: 3},
		},
		locations: []pprofLocation{
			{
				id: 1,
				lines: []pprofLine{
					{function: 2, line: 4},
					{function: 1, line: 2},
				},
			},
			{id: 2, lines: nil},
		},
		samples: []pprofSample{
			{locations: []uint64{1}, values: []int64{200, 3_000_000}},
			{locations: []uint64{2, 1}, values: []int64{400, 1_000_000}},
			{locations: []uint64{2}, values: []int64{10, 1_000_000}},
		},
		durationNanos: 9_000_000,
	}
}

// PprofFixtureBytes returns a minimal valid serialized pprof CPU profile for tests.
func PprofFixtureBytes() []byte {
	return encodePprof(pprofFixture())
}

func canonTempDir(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	c, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func analyzePprofFixture(t *testing.T, p *pprofProfile, prefix string) (*Report, error) {
	t.Helper()
	root := canonTempDir(t)
	if err := os.WriteFile(filepath.Join(root, "calc.py"), []byte("def run(x):\n    return step(x)\ndef step(x):\n    return x + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return importPprofProfile(root, p, core.LangPython, prefix)
}

func gzipBytes(t *testing.T, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	if _, err := gz.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPprofGzipAndRawAgreeOnTimesAndInlinedCallers(t *testing.T) {
	raw := encodePprof(pprofFixture())
	compressed := gzipBytes(t, raw)

	root := canonTempDir(t)
	if err := os.WriteFile(filepath.Join(root, "calc.py"), []byte("def run(x):\n    return step(x)\ndef step(x):\n    return x + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	pa, err := readPprof(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	pb, err := readPprof(bytes.NewReader(compressed))
	if err != nil {
		t.Fatal(err)
	}
	a, err := importPprofProfile(root, pa, core.LangPython, "/app")
	if err != nil {
		t.Fatal(err)
	}
	b, err := importPprofProfile(root, pb, core.LangPython, "/app")
	if err != nil {
		t.Fatal(err)
	}
	ja, _ := a.JSON()
	jb, _ := b.JSON()
	if string(ja) != string(jb) {
		t.Fatalf("raw and gzip JSON differ:\n%s\nvs\n%s", ja, jb)
	}
	if float64(a.TotalMs) != 5 || float64(a.RepoPct) != 60 {
		t.Fatalf("total=%v repo_pct=%v, want 5, 60", a.TotalMs, a.RepoPct)
	}
	if a.Pprof == nil || a.Pprof.DurationMs == nil || float64(*a.Pprof.DurationMs) != 9 {
		t.Fatalf("pprof duration_ms = %+v, want 9", a.Pprof)
	}
	step := a.Hot[0]
	if step.Name != "step" || step.Line != 3 || float64(step.TotalMs) != 4 || float64(step.SelfMs) != 3 {
		t.Fatalf("step = %+v", step)
	}
	if len(step.Callers) == 0 || step.Callers[0].Name != "run" {
		t.Fatalf("step callers = %+v", step.Callers)
	}
	if strings.Contains(a.Markdown(), "cProfile") {
		t.Fatalf("pprof markdown should not mention cProfile:\n%s", a.Markdown())
	}
	if _, err := readPprof(bytes.NewReader(compressed[:len(compressed)-1])); err == nil {
		t.Fatal("truncated gzip must fail")
	}
}

func TestPprofWarningsAndWallDuration(t *testing.T) {
	cases := []struct {
		duration int64
		missing  bool
		short    bool
	}{
		{0, true, false},
		{9_000_000, false, true},
		{1_000_000_000, false, false},
	}
	for _, tc := range cases {
		p := pprofFixture()
		p.durationNanos = tc.duration
		r, err := analyzePprofFixture(t, p, "/app")
		if err != nil {
			t.Fatal(err)
		}
		rawJSON, err := r.JSON()
		if err != nil {
			t.Fatal(err)
		}
		var doc map[string]any
		if err := json.Unmarshal(rawJSON, &doc); err != nil {
			t.Fatal(err)
		}
		pinfo := doc["pprof"].(map[string]any)
		if (pinfo["duration_ms"] == nil) != tc.missing {
			t.Fatalf("duration=%d: duration_ms=%v, want nil=%v", tc.duration, pinfo["duration_ms"], tc.missing)
		}
		warnBytes, _ := json.Marshal(pinfo["warnings"])
		text := r.Markdown()
		for _, out := range []string{string(warnBytes), text} {
			if !strings.Contains(out, "Wait time and call counts are unavailable") {
				t.Errorf("missing CPU warning in %s", out)
			}
			if strings.Contains(out, "no wall duration") != tc.missing {
				t.Errorf("duration=%d: no wall duration mismatch in %s", tc.duration, out)
			}
			if strings.Contains(out, "wall duration is short") != tc.short {
				t.Errorf("duration=%d: short wall duration mismatch in %s", tc.duration, out)
			}
		}
		if strings.Contains(text, "Recorded wall duration") == tc.missing {
			t.Errorf("duration=%d: Recorded wall duration mismatch", tc.duration)
		}
	}
}

func TestPprofUnixColonsAndForeignLocations(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-specific path semantics")
	}
	root := canonTempDir(t)
	file := "src/a:b.py"
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, file), []byte("def step(x): return x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	p := pprofFixture()
	p.strings[7] = file
	r, err := importPprofProfile(root, p, core.LangPython, "")
	if err != nil {
		t.Fatal(err)
	}
	if r.Hot[0].File != file || float64(r.RepoPct) != 60 {
		t.Fatalf("got file=%q repo_pct=%v", r.Hot[0].File, r.RepoPct)
	}
	for _, u := range []string{
		"file:///app/src/a%3Ab.py",
		"FILE:///app/src/a%3Ab.py",
		"File:///app/src/a%3Ab.py",
		"fIlE:///app/src/a%3Ab.py",
		"file://localhost/app/src/a%3Ab.py",
	} {
		got, ok := pprofLocal(root, u, "/app", core.LangPython)
		if !ok || got != file {
			t.Errorf("pprofLocal(%q) = (%q, %v), want (%q, true)", u, got, ok, file)
		}
	}
	for _, other := range []string{
		"https://host/a.py",
		"C:/a.py",
		"file://host/a.py",
		"FILE://host/a.py",
		"File://host/a.py",
		"fIlE://host/a.py",
	} {
		if got, ok := pprofLocal(root, other, "", core.LangPython); ok {
			t.Errorf("pprofLocal(%q) should fail, got %q", other, got)
		}
	}
	for _, other := range []string{"https://host/a.py", "C:/a.py"} {
		full := filepath.Join(root, other)
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if got, ok := pprofLocal(root, other, "", core.LangPython); ok {
			t.Errorf("pprofLocal(%q) should reject foreign path even if present on disk, got %q", other, got)
		}
	}
}

func TestPprofUnixBackslashesAreNotSeparators(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("unix-specific path semantics")
	}
	root := canonTempDir(t)
	if err := os.MkdirAll(filepath.Join(root, "src"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "src/calc.py"), []byte("def wrong(): pass\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	literal := `src\calc.py`
	if got, ok := pprofLocal(root, `/app/src\calc.py`, "/app", core.LangPython); ok {
		t.Fatalf("unexpected match before literal file exists: %q", got)
	}
	if err := os.WriteFile(filepath.Join(root, literal), []byte("def step(x): return x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(root, literal), filepath.Join(root, "alias.py")); err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{`/app/src\calc.py`, "file:///app/src%5Ccalc.py", "/app/alias.py"} {
		got, ok := pprofLocal(root, path, "/app", core.LangPython)
		if !ok || got != literal {
			t.Errorf("pprofLocal(%q) = (%q, %v), want (%q, true)", path, got, ok, literal)
		}
	}
	if got, ok := pprofLocal(root, `C:\app\src\calc.py`, `C:\app`, core.LangPython); !ok || got != "src/calc.py" {
		t.Errorf("windows drive path = (%q, %v), want (src/calc.py, true)", got, ok)
	}
	if got, ok := pprofLocal(root, `/my\app/src\calc.py`, `/my\app`, core.LangPython); !ok || got != literal {
		t.Errorf("backslash prefix = (%q, %v), want (%q, true)", got, ok, literal)
	}
	if got, ok := pprofLocal(root, `/my\app/src\calc.py`, `/my/app`, core.LangPython); ok {
		t.Errorf("mismatched prefix should fail, got %q", got)
	}
}

func TestPprofWindowsPathsAndMergePCsWithoutStartLine(t *testing.T) {
	p := pprofFixture()
	p.strings[7] = `C:\app\calc.py`
	p.functions[1].start = 0
	p.locations = append(p.locations, pprofLocation{
		id:    3,
		lines: []pprofLine{{function: 2, line: 9}},
	})
	p.samples = append(p.samples, pprofSample{
		locations: []uint64{3},
		values:    []int64{1, 2_000_000},
	})
	r, err := analyzePprofFixture(t, p, `C:\app`)
	if err != nil {
		t.Fatal(err)
	}
	var rows []Hot
	for _, h := range r.Hot {
		if h.Name == "step" {
			rows = append(rows, h)
		}
	}
	if len(rows) != 1 || rows[0].Line != 4 || float64(rows[0].TotalMs) != 6 {
		t.Fatalf("rows = %+v, want 1 row at line 4 with 6 ms", rows)
	}
}

func TestPprofRepeatedRecursiveStacksChargeRetainedCallerOnce(t *testing.T) {
	p := pprofFixture()
	p.strings[5] = strings.Repeat("f", 16_384)
	p.samples = make([]pprofSample, 5_000)
	for i := range p.samples {
		p.samples[i] = pprofSample{
			locations: []uint64{1, 1},
			values:    []int64{1, 1_000_000},
		}
	}
	decoded, err := readPprof(bytes.NewReader(encodePprof(p)))
	if err != nil {
		t.Fatal(err)
	}
	r, err := analyzePprofFixture(t, decoded, "/app")
	if err != nil {
		t.Fatal(err)
	}
	var step *Hot
	for i := range r.Hot {
		if r.Hot[i].Name == "step" {
			step = &r.Hot[i]
			break
		}
	}
	if step == nil {
		t.Fatal("step missing")
	}
	if float64(r.TotalMs) != 5_000 || float64(step.TotalMs) != 5_000 || float64(step.SelfMs) != 5_000 {
		t.Fatalf("times = (%v, %v, %v)", r.TotalMs, step.TotalMs, step.SelfMs)
	}
	if len(step.Callers) != 1 || float64(step.Callers[0].Ms) != 5_000 || len(step.Callers[0].Name) != 16_384 {
		t.Fatalf("callers = %+v", step.Callers)
	}
}

func TestPprofRejectUnsafeFieldsAndUnknownLang(t *testing.T) {
	for _, bad := range []string{"bad|cell", "bad`span", "bad\x1b[31m", "bad\nline"} {
		p := pprofFixture()
		p.strings[6] = bad
		_, err := analyzePprofFixture(t, p, "/app")
		if err == nil || !strings.Contains(err.Error(), "symbol") {
			t.Errorf("bad=%q: err=%v, want symbol error", bad, err)
		}
	}
	emptyDir := t.TempDir()
	_, err := ImportPprof(emptyDir, "missing.pb", "", "", nil)
	if err == nil || !strings.Contains(err.Error(), "Specify --lang") {
		t.Fatalf("unknown lang err = %v", err)
	}
}

func TestPprofResolveLocalFileURLsAndCanonicalTarget(t *testing.T) {
	p := pprofFixture()
	p.strings[7] = "file:///app/calc%2Epy"
	r, err := analyzePprofFixture(t, p, "/app")
	if err != nil {
		t.Fatal(err)
	}
	if float64(r.RepoPct) != 60 {
		t.Fatalf("repo_pct = %v, want 60", r.RepoPct)
	}
	if runtime.GOOS != "windows" {
		root := canonTempDir(t)
		if err := os.WriteFile(filepath.Join(root, "calc.py"), nil, 0o644); err != nil {
			t.Fatal(err)
		}
		other := canonTempDir(t)
		alias := filepath.Join(other, "alias")
		if err := os.Symlink(root, alias); err != nil {
			t.Fatal(err)
		}
		if got, ok := pprofLocal(root, "file://"+alias+"/calc.py", "", core.LangPython); !ok || got != "calc.py" {
			t.Fatalf("symlink alias = (%q, %v), want (calc.py, true)", got, ok)
		}
		outside := filepath.Join(other, "outside.py")
		if err := os.WriteFile(outside, nil, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(root, "escape.py")); err != nil {
			t.Fatal(err)
		}
		if got, ok := pprofLocal(root, "escape.py", "", core.LangPython); ok {
			t.Fatalf("symlink escape must be rejected, got %q", got)
		}
	}
}

func TestPprofPreflightBoundsNestedAndSplitFields(t *testing.T) {
	packedLocs := bytes.Repeat([]byte{0xac, 2}, pprofMaxStack-1)
	row := encodeBytesField(1, packedLocs)
	row = append(row, 0x08, 1, 0x10, 1) // unpacked location_id=1, unpacked value=1
	row = append(row, encodeBytesField(2, []byte{42})...)
	p, err := readPprof(bytes.NewReader(encodeBytesField(2, row)))
	if err != nil {
		t.Fatal(err)
	}
	if len(p.samples) != 1 || len(p.samples[0].locations) != pprofMaxStack || len(p.samples[0].values) != 2 || p.samples[0].values[0] != 1 || p.samples[0].values[1] != 42 {
		t.Fatalf("sample = %+v", p.samples)
	}
	// One more location_id pushes stack over pprofMaxStack.
	overRow := append(append([]byte(nil), row...), encodeBytesField(1, []byte{1})...)
	if err := preflightPprof(encodeBytesField(2, overRow)); err == nil {
		t.Fatal("expected stack overflow error")
	}
	if err := preflightPprof(encodeBytesField(2, encodeBytesField(2, make([]byte, pprofMaxRows+1)))); err == nil {
		t.Fatal("expected too many sample values error")
	}
	lines := bytes.Repeat([]byte{0x22, 0}, pprofMaxStack)
	locMsg := encodeBytesField(4, lines)
	if err := preflightPprof(bytes.Repeat(locMsg, pprofMaxRows/pprofMaxStack+1)); err == nil {
		t.Fatal("expected too many lines error")
	}
	if err := preflightPprof(encodeBytesField(2, encodeBytesField(1, []byte{0x80}))); err == nil {
		t.Fatal("expected truncated varint error")
	}
	if err := preflightPprof([]byte{0x12, 0x7f}); err == nil {
		t.Fatal("expected truncated field error")
	}
	// Combined inlined stack exceeds pprofMaxStack.
	pf := pprofFixture()
	locs := make([]uint64, pprofMaxStack/2+1)
	for i := range locs {
		locs[i] = 1
	}
	pf.samples[1].locations = locs
	if _, err := analyzePprofFixture(t, pf, "/app"); err == nil || !strings.Contains(err.Error(), "stack exceeds") {
		t.Fatalf("combined inlined stack err = %v", err)
	}
}

func TestPprofOmitLibrariesAndRejectExcessRowsAndBytes(t *testing.T) {
	root := canonTempDir(t)
	if err := os.MkdirAll(filepath.Join(root, "vendor"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "vendor/local.py"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if got, ok := pprofLocal(root, "vendor/local.py", "", core.LangPython); ok {
		t.Fatalf("vendor path must be omitted, got %q", got)
	}
	huge := make([]byte, pprofLimit+1)
	if _, err := readPprof(bytes.NewReader(huge)); err == nil || !strings.Contains(err.Error(), "16 MiB") {
		t.Fatalf("huge input err = %v", err)
	}
	rows := bytes.Repeat([]byte{0x12, 0}, pprofMaxRows+1)
	if _, err := readPprof(bytes.NewReader(rows)); err == nil || !strings.Contains(err.Error(), "too many") {
		t.Fatalf("excess rows err = %v", err)
	}
}

func TestPprofRejectUnmatchedAmbiguousAndInconsistentProfiles(t *testing.T) {
	if _, err := analyzePprofFixture(t, pprofFixture(), "/apps"); err == nil {
		t.Fatal("prefix /apps must not match /app/calc.py")
	}
	p := pprofFixture()
	p.strings[7] = "/app/../calc.py"
	if _, err := analyzePprofFixture(t, p, "/app"); err == nil {
		t.Fatal("parent dir traversal must be rejected")
	}
	p = pprofFixture()
	p.strings[3] = "alloc_space"
	if _, err := analyzePprofFixture(t, p, "/app"); err == nil {
		t.Fatal("non-cpu profile must be rejected")
	}
	p = pprofFixture()
	p.types[0] = pprofValueType{kind: 3, unit: 4}
	if _, err := analyzePprofFixture(t, p, "/app"); err == nil {
		t.Fatal("ambiguous cpu columns must be rejected")
	}
	p = pprofFixture()
	p.samples[0].values = p.samples[0].values[:1]
	if _, err := analyzePprofFixture(t, p, "/app"); err == nil {
		t.Fatal("mismatched sample values count must be rejected")
	}
	p = pprofFixture()
	p.samples[0].locations = append(p.samples[0].locations, 13)
	if _, err := analyzePprofFixture(t, p, "/app"); err == nil {
		t.Fatal("unknown location id must be rejected")
	}
	p = pprofFixture()
	p.samples[0].values[1] = -1
	if _, err := analyzePprofFixture(t, p, "/app"); err == nil {
		t.Fatal("negative sample must be rejected")
	}
}

func TestPprofImportFromStdin(t *testing.T) {
	root := canonTempDir(t)
	if err := os.WriteFile(filepath.Join(root, "calc.py"), []byte("def run(x):\n    return step(x)\ndef step(x):\n    return x + 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	r, err := ImportPprof(root, "-", core.LangPython, "/app", bytes.NewReader(gzipBytes(t, PprofFixtureBytes())))
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Hot) == 0 || r.Hot[0].Name != "step" {
		t.Fatalf("stdin import hot = %+v", r.Hot)
	}
}
