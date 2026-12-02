package pin

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/pin/pinned"
)

func mulberry32(seed uint32, n int) []uint32 {
	state := seed
	out := make([]uint32, n)
	for i := range out {
		state += 0x6D2B79F5
		t := (state ^ (state >> 15)) * (state | 1)
		t ^= t + (t^(t>>7))*(t|61)
		out[i] = t ^ (t >> 14)
	}
	return out
}

func need(t *testing.T, tool string) {
	t.Helper()
	if _, err := exec.LookPath(tool); err != nil {
		t.Skipf("%s is not installed", tool)
	}
}

// pin.rs `the_js_generator_is_mulberry32_and_restarts_per_case`.
func TestTheJSGeneratorIsMulberry32AndRestartsPerCase(t *testing.T) {
	need(t, "node")
	script := JS + `
pinCase(0)
const a = [Math.random(), Math.random(), Math.random()]
pinCase(1)
const b = Math.random()
console.log(JSON.stringify({ a: a.map(x => x * 4294967296), b: b * 4294967296,
  now: Date.now(), date: new Date().getTime(), iso: new Date(0).toISOString(),
  s: typeof Date(), inst: new Date() instanceof Date, case: process.env.GO_ANYTHING_CASE }))`
	cmd := exec.Command("node", "--input-type=module", "-e", script)
	cmd.Env = append(os.Environ(), EnvNowMs+"=1700000000000", EnvSeed+"=7")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v", err)
	}
	var v struct {
		A    []float64
		B    float64
		Now  int64
		Date int64
		ISO  string
		S    string
		Inst bool
		Case string
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	want := mulberry32(7, 3)
	for i, x := range v.A {
		if uint32(x) != want[i] {
			t.Errorf("draw %d: %v, want %d", i, x, want[i])
		}
	}
	if uint32(v.B) != want[0] {
		t.Error("the generator did not restart at the next case")
	}
	if v.Now != 1_700_000_000_000 || v.Date != 1_700_000_000_000 || v.ISO != "1970-01-01T00:00:00.000Z" || v.S != "string" || !v.Inst || v.Case != "1" {
		t.Errorf("%+v", v)
	}
}

// The Python driver's pinned `random` and the port's helper draw the same numbers: random(),
// getrandbits() over 32 bits, and randint() through randbelow. The helper runs in this test's
// process with the same variables the drivers set.
func TestThePythonGeneratorAndThePortsHelperAgree(t *testing.T) {
	need(t, "python3")
	script := "import json, os\n" + Python + `
pin_clock()
import random, time, datetime
PIN_CASE(0)
a = [random.random(), random.getrandbits(40), random.randint(1, 6), random.randrange(1000), random.choice("abcdefg"), random.getrandbits(100) & 0xFFFFFFFFFFFFFFFF, random.random()]
PIN_CASE(1)
b = random.random()
random.seed(99)
c = random.random()
print(json.dumps({"a": a, "b": b, "c": c, "t": time.time(), "ns": time.time_ns(),
    "now": datetime.datetime.now().isoformat(), "utc": datetime.datetime.utcnow().isoformat(),
    "today": datetime.date.today().isoformat(), "inst": isinstance(datetime.datetime.now(), datetime.datetime),
    "case": os.environ["GO_ANYTHING_CASE"]}))
`
	cmd := exec.Command("python3", "-c", script)
	cmd.Env = append(os.Environ(), EnvNowMs+"=1700000000123", EnvSeed+"=7", "TZ=UTC")
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("%v", err)
	}
	var v struct {
		A     []json.RawMessage
		B, C  float64
		T     float64
		NS    int64
		Now   string
		UTC   string
		Today string
		Inst  bool
		Case  string
	}
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	t.Setenv(EnvNowMs, "1700000000123")
	t.Setenv(EnvSeed, "7")
	t.Setenv(EnvCase, "0")
	want := []string{
		jsonOf(pinned.Random()),
		jsonOf(pinned.Getrandbits(40)),
		jsonOf(1 + pinned.Randbelow(6)),
		jsonOf(pinned.Randbelow(1000)),
		jsonOf(string("abcdefg"[pinned.Randbelow(7)])),
		jsonOf(pinned.Getrandbits(100)),
		jsonOf(pinned.Random()),
	}
	for i, raw := range v.A {
		if string(raw) != want[i] {
			t.Errorf("draw %d: python %s, port %s", i, raw, want[i])
		}
	}
	t.Setenv(EnvCase, "1")
	b := pinned.Random()
	if v.B != b || v.C != pinned.Random() {
		t.Errorf("case 1: python %v then %v (random.seed does nothing), port %v", v.B, v.C, b)
	}
	if v.T != pinned.NowSecs() || v.NS != 1_700_000_000_123_000_000 || v.Now != "2023-11-14T22:13:20.123000" || v.UTC != v.Now || v.Today != "2023-11-14" || !v.Inst || v.Case != "1" {
		t.Errorf("%+v", v)
	}
	if pinned.NowMs() != 1700000000123 {
		t.Errorf("NowMs %v", pinned.NowMs())
	}
}

func jsonOf(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

func module(t *testing.T, lang core.Lang) string {
	t.Helper()
	dir := t.TempDir()
	m := &core.Manifest{Root: "..", Unit: "u", Language: lang, ModuleName: "u-go"}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module u_go\n\ngo 1.25.0\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestSetWritesPinnedJSONAndTheHelperOnceAndKeepsTheValues(t *testing.T) {
	dir := module(t, core.LangPython)
	helper, err := Set(dir, true)
	if err != nil || helper != filepath.Join(dir, "pinned", "pinned.go") {
		t.Fatalf("%q %v", helper, err)
	}
	p, err := Load(dir)
	if err != nil || p == nil || *p != Default() {
		t.Fatalf("%+v %v", p, err)
	}
	// Values chosen by hand are kept; the helper is written once.
	os.WriteFile(filepath.Join(dir, File), []byte(`{"now_ms": 5, "seed": 9}`), 0o644)
	if helper, err := Set(dir, true); err != nil || helper != "" {
		t.Fatalf("%q %v", helper, err)
	}
	if p, _ := Load(dir); *p != (Pin{NowMs: 5, Seed: 9}) {
		t.Errorf("%+v", p)
	}
	if got := ImportPath(dir); got != "u_go/pinned" {
		t.Errorf("import path %q", got)
	}
	if _, err := Set(dir, false); err != nil {
		t.Fatal(err)
	}
	if p, _ := Load(dir); p != nil {
		t.Error("--no-pin-clock left pinned.json")
	}
	if _, err := os.Stat(filepath.Join(dir, HelperPath)); err != nil {
		t.Error("--no-pin-clock removed the helper the port may import")
	}
	os.WriteFile(filepath.Join(dir, File), []byte(`{"now_ms": "x"}`), 0o644)
	if _, err := Load(dir); err == nil || !strings.Contains(err.Error(), "now_ms") {
		t.Errorf("a bad pinned.json: %v", err)
	}
}

func TestAnotherLanguageIsRefused(t *testing.T) {
	dir := module(t, core.Lang("ruby"))
	if _, err := Set(dir, true); err == nil || !strings.Contains(err.Error(), "TS/JS and Python") {
		t.Errorf("%v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, File)); err == nil {
		t.Error("pinned.json written for a language the drivers do not pin")
	}
}

func TestASnapshotPutsBackWhatSetChanged(t *testing.T) {
	dir := module(t, core.LangTS)
	s, err := Save(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Set(dir, true); err != nil {
		t.Fatal(err)
	}
	if err := s.PutBack(); err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{File, HelperPath, "pinned"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err == nil {
			t.Errorf("%s stayed", rel)
		}
	}
	os.WriteFile(filepath.Join(dir, File), []byte(`{"now_ms": 5, "seed": 9}`), 0o644)
	s, _ = Save(dir)
	Set(dir, false)
	s.PutBack()
	if p, _ := Load(dir); p == nil || p.Seed != 9 {
		t.Errorf("pinned.json not put back: %+v", p)
	}
}

func TestEnvironClearsWhatIsNotPinnedAndSetsWhatIs(t *testing.T) {
	base := []string{"A=1", EnvNowMs + "=3", EnvSeed + "=4", EnvCase + "=5", "TZ=Europe/Istanbul"}
	if got := strings.Join(Environ(base, nil), " "); got != "A=1 TZ=Europe/Istanbul" {
		t.Errorf("not pinned: %s", got)
	}
	got := strings.Join(Environ(base, &Pin{NowMs: 7, Seed: 8}), " ")
	if got != "A=1 "+EnvNowMs+"=7 "+EnvSeed+"=8 TZ=UTC" {
		t.Errorf("pinned: %s", got)
	}
}
