package bridge_test

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/lang/python"
	_ "github.com/boracomet/go-anything/internal/lang/ts"
)

// End to end, with the real python3 and node: a unit bridged with --batch, recorded, ported,
// built and diffed; then its batch classes, called from the original's runtime, must answer what
// calling the function once per item answers (results, errors and rank order), faster than
// calling it per item; arguments of other shapes must still cross, through the JSON wire, with
// the same answers; and a port's own index, once refresh records it, must replace the default.

func needTools(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: runs the original and builds the port")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	src := filepath.Join("..", "..", "testdata", "fixtures", "port", name)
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

func template(t *testing.T, name, lib string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "port", name))
	if err != nil {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "{{LIB}}", lib)
}

// loop records, builds and diffs the module and requires every case to match.
func loop(t *testing.T, dir string, record bool) {
	t.Helper()
	h, err := core.TheHarness()
	if err != nil {
		t.Fatal(err)
	}
	if record {
		r, ok := h.(interface{ Record(string, int) error })
		if !ok {
			t.Fatal("the harness does not record")
		}
		if err := r.Record(dir, 60); err != nil {
			t.Fatalf("record: %v", err)
		}
	}
	if err := h.Build(context.Background(), dir); err != nil {
		t.Fatalf("build: %v", err)
	}
	rep, err := h.Diff(context.Background(), dir, core.DiffOptions{})
	if err != nil {
		t.Fatalf("diff: %v", err)
	}
	if !rep.OK() || rep.Total == 0 {
		t.Fatalf("diff: %+v", rep)
	}
}

func runScript(t *testing.T, dir, tool, name, script string, args ...string) map[string]any {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(script), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(tool, append([]string{path}, args...)...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", tool, name, err, out)
	}
	lines := strings.Split(strings.TrimSpace(string(out)), "\n")
	var result map[string]any
	if err := json.Unmarshal([]byte(lines[len(lines)-1]), &result); err != nil {
		t.Fatalf("%s: %v\n%s", name, err, out)
	}
	return result
}

// checkTimes asserts the direction only: a batch is faster than calling the port per item.
func checkTimes(t *testing.T, r map[string]any) {
	t.Helper()
	batch, _ := r["batch_ms"].(float64)
	each, _ := r["each_ms"].(float64)
	if batch <= 0 || each <= 0 || batch >= each {
		t.Errorf("a batch over %v items took %.2f ms, calling the port per item %.2f ms: the batch must be faster", r["items"], batch, each)
	}
	t.Logf("%v items: original per item %.2f ms, port per item %.2f ms, batch %.2f ms", r["items"], r["original_ms"], each, batch)
}

var batches = map[core.Lang][]string{
	core.LangPython: {"score:text", "slug:text", "long_enough:text", "pages:total"},
	core.LangTS:     {"score:text", "slug:text", "longEnough:text", "pages:total"},
}

func TestBatchesPythonEndToEnd(t *testing.T) {
	needTools(t, "python3", "go")
	repo := fixture(t, "batch/python")
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/match/fuzzy.py", Lang: core.LangPython, Batch: batches[core.LangPython]})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	port := template(t, "batch.python.port.go.tmpl", "fuzzy_go")
	if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port), 0o644); err != nil {
		t.Fatal(err)
	}
	// `record` tries an integer outside int64 in each int parameter; this port takes int64.
	known := `{"fn": "long_enough", "when": "int-beyond-int64", "reason": "a length"}` + "\n" +
		`{"fn": "pages", "when": "int-beyond-int64", "reason": "a page count"}` + "\n"
	if err := os.WriteFile(filepath.Join(dir, core.KnownDiffsFile), []byte(known), 0o644); err != nil {
		t.Fatal(err)
	}
	loop(t, dir, true)
	r := runScript(t, repo, "python3", "batch.py", pyBatchScript, filepath.Join(dir, "python"), "src")
	checkTimes(t, r)
	if r["through_json"].(float64) != 0 {
		t.Errorf("%v of the recorded calls went through the JSON wire, not the binary one", r["through_json"])
	}

	// The port's own index, recorded by refresh, replaces the default one.
	index := strings.ReplaceAll(template(t, "batch.index.go.tmpl", "fuzzy_go"), "{{EMPTY}}", "")
	if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port+index), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.Refresh(dir); err != nil {
		t.Fatal(err)
	}
	gen, _ := os.ReadFile(filepath.Join(dir, "batch", "batch.go"))
	if !strings.Contains(string(gen), "port.NewScoreIndex") {
		t.Fatal("refresh did not switch the batch to the port's index")
	}
	loop(t, dir, false)
	runScript(t, repo, "python3", "batch.py", pyBatchScript, filepath.Join(dir, "python"), "src")
}

func TestBatchesTSEndToEnd(t *testing.T) {
	needTools(t, "node", "npm", "go")
	repo := fixture(t, "batch/ts")
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "src/fuzzy.ts", Lang: core.LangTS, Batch: batches[core.LangTS]})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	port := template(t, "batch.ts.port.go.tmpl", "fuzzy_go")
	if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port), 0o644); err != nil {
		t.Fatal(err)
	}
	loop(t, dir, true)
	r := runScript(t, repo, "node", "batch.mjs", jsBatchScript, filepath.Join(dir, "index.cjs"), filepath.Join(repo, "src", "fuzzy.ts"))
	checkTimes(t, r)

	index := strings.ReplaceAll(template(t, "batch.index.go.tmpl", "fuzzy_go"), "{{EMPTY}}", "")
	if err := os.WriteFile(filepath.Join(dir, core.PortFile), []byte(port+index), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := bridge.Refresh(dir); err != nil {
		t.Fatal(err)
	}
	loop(t, dir, false)
	runScript(t, repo, "node", "batch.mjs", jsBatchScript, filepath.Join(dir, "index.cjs"), filepath.Join(repo, "src", "fuzzy.ts"))
}

const pyBatchScript = `
import gc, json, math, os, sys, time
sys.path.insert(0, sys.argv[1]); sys.path.insert(0, sys.argv[2])
import fuzzy_go as g
from match import fuzzy as o

keys = ["src/components/Widget%d/index%d.tsx" % (i, i % 13) for i in range(20000)] + ["", "ünï", "😀x", "a b-c"]
b = g.ScoreBatch(keys)
for q in ["", "W", "Wi1", "idx", "😀", "zz", "ï"]:
    want = [o.score(k, q) for k in keys]
    assert b.run(q) == want, q
    assert b.run(q) == [g.score(k, q) for k in keys], q
    order = sorted([i for i, k in enumerate(keys) if want[i] >= 0.3], key=lambda i: -want[i])
    assert b.rank(q, 0.3) == order, q
    assert b.rank(q, 0.0) == sorted(range(len(keys)), key=lambda i: -want[i]), q
assert g.SlugBatch(keys).run("_") == [o.slug(k, "_") for k in keys]
assert g.LongEnoughBatch(keys).run(30) == [o.long_enough(k, 30) for k in keys]
totals = list(range(-60, 3000)) + [2 ** 62, -(2 ** 63)]
p = g.PagesBatch(totals)
assert p.run(7) == [o.pages(t, 7) for t in totals]
assert p.rank(7, 100) == sorted([i for i, t in enumerate(totals) if o.pages(t, 7) >= 100], key=lambda i: -o.pages(totals[i], 7))

def raised(f):
    try:
        f()
    except Exception as e:  # noqa: BLE001
        return type(e).__name__, str(e)
    return None

# An item that fails fails the batch as the per-item call fails.
assert raised(lambda: p.run(0)) == raised(lambda: o.pages(1, 0)) == ("ValueError", "per_page must be positive")
# Other arguments of another type are refused as the per-item call refuses them (JSON wire).
assert raised(lambda: b.run(5)) == raised(lambda: g.score("a", 5)) == ("TypeError", "argument 'query': expected a string, got number")
assert raised(lambda: b.rank("a", "x"))[0] == "TypeError"
assert raised(lambda: p.run(2 ** 70))[0] == raised(lambda: g.pages(1, 2 ** 70))[0] == "TypeError"
assert raised(lambda: g.ScoreBatch(["a", 3])) == ("TypeError", "ScoreBatch: items must be a list of str")
assert raised(lambda: g.ScoreBatch("abc"))[0] == "TypeError"
assert raised(lambda: g.ScoreBatch(["\ud800"])) == ("TypeError", "argument 'text': the string holds a lone surrogate, which a Go string cannot hold")
assert raised(lambda: g.PagesBatch([True]))[0] == "TypeError"
assert g.ScoreBatch([]).run("x") == [] and g.ScoreBatch([]).rank("x", 0) == []

# A parameter named like a local of the wrapper reaches either wire as the caller's value.
assert g.pair("x", "y") == "x/y"
assert raised(lambda: g.pair("x", 5)) == ("TypeError", "argument 'r': expected a string, got number")

# Values of every shape still cross, with the answer the JSON wire gives.
class Thing:
    def __init__(self):
        self.a = 1
        self.b = [1.5, None]
values = [None, True, False, 0, -1, 2 ** 53, 2 ** 53 + 1, -(2 ** 80), 1.0, -0.0, 1e16, 1e-7, 0.1, math.nan, math.inf, -math.inf,
          "", "héllo", "\ud800", "a\u2028b", "\ufeffbom", [], [1, [2, [3]]], (1, "a"), {"k": 1, "j": [None]}, {1: "a"}, {"$num": "NaN"},
          {"$undefined": True}, {"a": {"$tuple": [1]}}, {"x", "y"}, b"\x00\xff", bytearray(b"ab"), Thing(), {"": {"": ""}},
          ["😀", "\udc00"], [[[[[[[[[]]]]]]]]], {"__proto__": 1}]
for v in values:
    a = g.echo(v)
    j = g._call("echo", (v,), ())
    assert repr(a) == repr(j) and type(a) is type(j), (v, a, j)

# Every recorded call crossed the binary wire.
through_json = [0]
real_call = g._call
def counting(*args):
    through_json[0] += 1
    return real_call(*args)
g._call = counting
cases = os.path.join(sys.argv[1], "..", "cases.jsonl")
plain = lambda v: g._dec(v)
for line in open(cases):
    c = json.loads(line)
    if c["fn"] == "echo" or any(isinstance(a, dict) for a in c["args"]):
        continue
    try:
        getattr(g, c["fn"])(*[plain(a) for a in c["args"]])
    except Exception:  # noqa: BLE001
        pass
g._call = real_call

live = g._batches_live()
del b, p
gc.collect()
assert g._batches_live() < live, "a dropped batch is released"

b = g.ScoreBatch(keys)
t = time.perf_counter(); [o.score(k, "idx") for k in keys]; orig = time.perf_counter() - t
t = time.perf_counter(); [g.score(k, "idx") for k in keys]; each = time.perf_counter() - t
t = time.perf_counter(); b.run("idx"); batch = time.perf_counter() - t
print(json.dumps({"items": len(keys), "original_ms": orig * 1e3, "each_ms": each * 1e3, "batch_ms": batch * 1e3, "through_json": through_json[0]}))
`

const jsBatchScript = `
import { createRequire } from 'node:module'
const require = createRequire(import.meta.url)
const g = require(process.argv[2])
const o = await import(process.argv[3])
const assert = (c, m) => { if (!c) throw new Error('assertion failed: ' + m) }
const same = (a, b) => a.length === b.length && Array.from(a).every((x, i) => Object.is(x, b[i]))
const keys = Array.from({ length: 20000 }, (_, i) => 'src/components/Widget' + i + '/index' + (i % 13) + '.tsx').concat(['', 'ünï', '😀x', 'a b-c'])
const b = new g.ScoreBatch(keys)
for (const q of ['', 'W', 'Wi1', 'idx', '😀', 'zz', 'ï']) {
  const want = keys.map(k => o.score(k, q))
  const got = b.run(q)
  assert(got instanceof Float64Array && same(got, want), 'run ' + q)
  assert(same(got, keys.map(k => g.score(k, q))), 'per call ' + q)
  const order = keys.map((_, i) => i).filter(i => want[i] >= 0.3).sort((x, y) => want[y] - want[x])
  const ranked = b.rank(q, 0.3)
  assert(ranked instanceof Uint32Array && same(ranked, order), 'rank ' + q)
}
assert(same(new g.SlugBatch(keys).run('_'), keys.map(k => o.slug(k, '_'))), 'slug')
const long = new g.LongEnoughBatch(keys).run(30)
assert(long instanceof Uint8Array && same(Array.from(long, x => x === 1), keys.map(k => o.longEnough(k, 30))), 'longEnough')
const totals = Array.from({ length: 3000 }, (_, i) => i - 60.5).concat([NaN, Infinity, -0, 1e300])
const p = new g.PagesBatch(totals)
assert(same(p.run(7), totals.map(t => o.pages(t, 7))), 'pages')
const raised = f => { try { f() } catch (e) { return e.name + ': ' + e.message } return 'nothing' }
assert(raised(() => p.run(0)) === raised(() => o.pages(1, 0)), 'an item that fails')
assert(raised(() => p.run(NaN)) === 'RangeError: perPage must be positive', 'NaN per page')
assert(raised(() => b.run(5)) === raised(() => g.score('a', 5)) && raised(() => b.run(5)) === "TypeError: argument 'query': expected a string, got number", raised(() => b.run(5)))
assert(raised(() => b.rank('a', 'x')).startsWith('TypeError'), 'min of another type')
assert(raised(() => new g.ScoreBatch(['a', 3])) === 'TypeError: ScoreBatch: items must be an array of strings', 'items')
assert(raised(() => new g.ScoreBatch(['\ud800'])) === "TypeError: argument 'text': the string holds a lone surrogate, which a Go string cannot hold", 'lone surrogate')
assert(raised(() => new g.PagesBatch(['1'])).startsWith('TypeError'), 'number items')
assert(new g.ScoreBatch([]).run('x').length === 0, 'no items')

// A parameter named like a global of the wrapper reaches either wire as the caller's value.
assert(g.pair('x', 'y') === 'x/y', 'pair')
assert(raised(() => g.pair('x', 5)) === "TypeError: argument 'busy': expected a string, got number", raised(() => g.pair('x', 5)))

// Values of every shape still cross, with the answer the JSON wire gives.
const show = v => v === undefined ? 'undefined' : typeof v === 'number' ? (Object.is(v, -0) ? '-0' : String(v)) : typeof v === 'bigint' ? v + 'n'
  : v instanceof Map ? 'Map' + show([...v]) : v instanceof Set ? 'Set' + show([...v]) : v instanceof Date ? 'Date' + v.getTime()
  : ArrayBuffer.isView(v) ? v.constructor.name + show([...v]) : Array.isArray(v) ? '[' + v.map(show).join(',') + ']'
  : v !== null && typeof v === 'object' ? '{' + Object.keys(v).map(k => JSON.stringify(k) + ':' + show(v[k])).join(',') + '}' : JSON.stringify(v)
const sparse = [1, , 3]
const withProto = JSON.parse('{"__proto__": {"x": 1}}')
class Thing { constructor () { this.a = 1 } }
const values = [null, undefined, true, false, 0, -0, 1, -1, 2 ** 31, -(2 ** 31) - 1, 2 ** 53, 0.1, 1e21, 1e-7, NaN, Infinity, -Infinity,
  '', 'héllo', '\ud800', 'a\u2028b', '\ufeffbom', [], [1, [2, [3]]], sparse, [undefined], { k: 1, j: [null] }, { $num: 'NaN' },
  { $undefined: true }, withProto, Object.create(null), new Map([[1, 'a']]), new Set(['x']), 10n, new Date(0), new Uint8Array([0, 255]),
  new Float64Array([1.5]), new Thing(), { f: () => 1 }, [() => 1], { '': { '': '' } }, { toJSON: 5 }]
for (const v of values) {
  const a = g.echo(v)
  let j
  try { j = g.__goAnythingJSON('echo', [v]) } catch (e) { j = e }
  assert(show(a) === show(j), 'echo ' + show(v) + ': ' + show(a) + ' vs ' + show(j))
}
const live = g.__goAnythingBatches()
assert(live > 0, 'batches are held')

const time = f => { const t = process.hrtime.bigint(); f(); return Number(process.hrtime.bigint() - t) / 1e6 }
time(() => keys.map(k => g.score(k, 'idx')))
const orig = time(() => keys.map(k => o.score(k, 'idx')))
const each = time(() => keys.map(k => g.score(k, 'idx')))
const batch = time(() => b.run('idx'))
console.log(JSON.stringify({ items: keys.length, original_ms: orig, each_ms: each, batch_ms: batch }))
`
