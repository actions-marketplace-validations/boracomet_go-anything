package coverage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/recording"
)

// The cases of these tests are the ones of rust-anything's `coverage/tests.rs`.

func manifest() *core.Manifest {
	return &core.Manifest{Schema: core.ManifestSchema, Root: ".", Unit: "example", Language: core.LangTS,
		Exports: []core.Export{{Name: "score", Params: []core.Param{{Name: "ratio"}, {Name: "scale"}}}}}
}

func audit(t *testing.T, m *core.Manifest, rows string, intervals ...string) *Report {
	t.Helper()
	var cases []core.Case
	for _, line := range strings.Split(strings.TrimSpace(rows), "\n") {
		c, err := core.ParseCase([]byte(line))
		if err != nil {
			t.Fatalf("%s: %v", line, err)
		}
		cases = append(cases, c)
	}
	var selected []Interval
	for _, s := range intervals {
		i, err := ParseInterval(s)
		if err != nil {
			t.Fatal(err)
		}
		selected = append(selected, i)
	}
	r, err := scan(m, cases, selected, nil)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func has(r *Report, code string) bool {
	for _, f := range r.Findings {
		if f.Code == code {
			return true
		}
	}
	return false
}

func TestInputsShapesAndIntervals(t *testing.T) {
	r := audit(t, manifest(), `{"fn":"score","args":[0.25,1],"ok":2}
{"fn":"score","args":[0.25,1],"ok":1}
{"fn":"score","args":[0.25,2],"ok":{"$num":"-0"}}
{"fn":"score","args":[0.5,2],"ok":{"$num":"Infinity"}}
{"fn":"score","args":[0.75,2],"error":"PRIVATE"}
{"fn":"score","args":[{"$num":"-0"}],"ok":1}
{"fn":"score","args":[1],"ok":2}
{"fn":"score","args":[2],"ok":2}
{"fn":"score","args":[-1],"ok":0}
{"fn":"score","args":[{"$num":"NaN"}],"ok":2}
{"fn":"score","args":["PRIVATE"],"error":"PRIVATE"}
{"fn":"score","args":[{"$PRIVATE":0}],"ok":"PRIVATE"}
{"fn":"score","args":[],"ok":0}
{"fn":"PRIVATE","args":[],"ok":0}`, "score:0:0:1")
	f := r.Functions[0]
	if r.Cases != 14 || r.Unrecognized != 1 || !has(r, "unrecognized_cases") || f.Cases != 13 || f.Threw != 2 || f.DistinctInputs != 12 {
		t.Errorf("cases %d, unrecognized %d, function %+v", r.Cases, r.Unrecognized, f)
	}
	if f.Parameters[0].Shapes["negative_zero"] != 1 || f.Parameters[1].Omitted != 8 {
		t.Errorf("parameters %+v %+v", f.Parameters[0], f.Parameters[1])
	}
	want := Range{Argument: 0, Lower: 0, Upper: 1, Omitted: 1, NonNumeric: 2, NonFinite: 1, Below: 1, AtLower: 1, Interior: 5, AtUpper: 1, Above: 1,
		Quarters: [4]int{0, 3, 1, 1}, DistinctInteriorValues: 3, DistinctInteriorInputs: 4, FiniteReturnsInside: 3, ThrewInside: 1,
		InteriorWithOthers: 5, FiniteReturnsWithOthers: 3}
	if *f.Intervals[0] != want {
		t.Errorf("interval\n got %+v\nwant %+v", *f.Intervals[0], want)
	}
	if !has(r, "thin_interior") || has(r, "missing_boundary") {
		t.Errorf("findings %+v", r.Findings)
	}
	data, _ := json.Marshal(r)
	if strings.Contains(string(data), "PRIVATE") || strings.Contains(Text(r), "PRIVATE") {
		t.Error("the report holds a recorded value")
	}
}

func TestJointRangesAndTies(t *testing.T) {
	rows := `{"fn":"score","args":[0.2,0],"ok":1}
{"fn":"score","args":[0.4,0.8],"ok":1}
{"fn":"score","args":[0.3,0.6],"ok":1}
{"fn":"score","args":[0.6,0.3],"ok":1}
{"fn":"score","args":[0.7,1],"ok":1}
{"fn":"score","args":[0.4,-1],"ok":1}` + strings.Repeat("\n"+`{"fn":"score","args":[0.5,2],"ok":1}`, 5)
	r := audit(t, manifest(), rows, "score:1:0:1", "score:0:0:1")
	f := r.Functions[0]
	if f.Intervals[0].Interior != 11 || f.Intervals[0].InteriorWithOthers != 5 || f.Intervals[1].InteriorWithOthers != 3 || *f.Pairs[0] != (Pair{0, 1, 3, 0, 2}) {
		t.Errorf("intervals %+v %+v, pair %+v", *f.Intervals[0], *f.Intervals[1], *f.Pairs[0])
	}
	if !has(r, "thin_joint") || !has(r, "missing_equality") {
		t.Errorf("findings %+v", r.Findings)
	}
	r = audit(t, manifest(), rows+"\n"+`{"fn":"score","args":[0.5,0.5],"ok":1}`, "score:1:0:1", "score:0:0:1")
	if has(r, "thin_joint") || has(r, "missing_equality") || r.Functions[0].Pairs[0].Equal != 1 {
		t.Errorf("after a tie: %+v", r.Findings)
	}
}

func TestKeywordArgumentsMissingExportsAndClasses(t *testing.T) {
	m := manifest()
	m.Exports[0].Params[1].KeywordOnly = true
	m.Exports = append(m.Exports, core.Export{Name: "absent"})
	m.Classes = []core.Class{{Name: "Box", Methods: []core.Export{{Name: "read"}, {Name: "write"}}}}
	r := audit(t, m, `{"fn":"score","args":[1],"kwargs":{"scale":0.5},"ok":1}
{"fn":"score","args":[1],"kwargs":{"scale":1.0},"ok":1}
{"class":"Box","ctor":[],"calls":[{"method":"write","args":[]}],"results":[{"error":"x"}]}
{"class":"Box","ctor":[],"calls":[{"method":"read","args":[]}],"results":[{"ok":true},{"ok":0}]}`, "score:1:0:1")
	f, c := r.Functions[0], r.Classes[0]
	if f.DistinctInputs != 2 || f.Parameters[1].Distinct != 2 || f.Intervals[0].Interior != 1 || c.ConstructorErrors != 1 || c.Methods["read"] != 1 || c.Methods["write"] != 0 {
		t.Errorf("function %+v, class %+v", f, c)
	}
	if !has(r, "missing_export") || !has(r, "missing_method") {
		t.Errorf("findings %+v", r.Findings)
	}
}

func TestErrorsCrashesAndRepeats(t *testing.T) {
	crash := `{"fn":"score","args":[0,0],"error":"crash: signal 11"}`
	r := audit(t, manifest(), crash, "score:0:0:1")
	for _, code := range []string{"no_interior", "missing_boundary", "thin_inputs", "errors_only"} {
		if !has(r, code) {
			t.Errorf("no %s in %+v", code, r.Findings)
		}
	}
	m := manifest()
	m.Language = core.LangC
	if r = audit(t, m, crash); r.Functions[0].NotRerun != 1 || !has(r, "no_replayable_cases") {
		t.Errorf("a crash in C: %+v", r.Findings)
	}
	r = audit(t, manifest(), strings.Repeat(`{"fn":"score","args":[[1],3],"ok":1}`+"\n", 5)+`{"fn":"score","args":[[2],3],"ok":1}`)
	if !has(r, "constant_argument") || !has(r, "uniform_shape") || has(r, "thin_inputs") {
		t.Errorf("findings %+v", r.Findings)
	}
	m = manifest()
	m.Exports = []core.Export{{Name: "ping"}}
	if r = audit(t, m, strings.Repeat(`{"fn":"ping","args":[],"ok":1}`+"\n", 20)); len(r.Findings) != 0 {
		t.Errorf("a function without parameters: %+v", r.Findings)
	}
}

func TestIntervalsAreChecked(t *testing.T) {
	for _, s := range []string{"", "score:0:1", ":0:0:1", "score:-1:0:1", "score:0:1:1", "score:0:0:NaN", "score:0:0:Inf"} {
		if _, err := ParseInterval(s); err == nil {
			t.Errorf("%q was taken", s)
		}
	}
	if i, err := ParseInterval("A::b:1:-2.5:1e3"); err != nil || i != (Interval{"A::b", 1, -2.5, 1000}) {
		t.Errorf("%+v, %v", i, err)
	}
	for _, i := range [][]Interval{{{"absent", 0, 0, 1}}, {{"score", 2, 0, 1}}, {{"score", 0, 0, 1}, {"score", 0, 0, 2}}} {
		if _, err := scan(manifest(), nil, i, nil); err == nil {
			t.Errorf("%v was taken", i)
		}
	}
}

func TestDistinctCountsStopAtTheLimit(t *testing.T) {
	c := &counter{seen: map[[32]byte]bool{}, limit: 2}
	n := 0
	for _, v := range []string{"a", "a", "b", "b"} {
		c.add("m", v, &n)
	}
	if n != 2 || c.capped {
		t.Fatalf("n %d, capped %v", n, c.capped)
	}
	if c.add("m", "c", &n); n != 2 || !c.capped {
		t.Errorf("n %d, capped %v", n, c.capped)
	}
}

func TestPythonMarkersAreNumbersOnlyInPython(t *testing.T) {
	row := `{"fn":"score","args":[{"$float":"2.0"},{"$int":"18014398509481984"}],"ok":1}
{"fn":"score","args":[{"$float":"2.5"},{"$int":"18014398509481985"}],"ok":1}`
	m := manifest()
	if r := audit(t, m, row); r.Functions[0].Parameters[0].Shapes["marker"] != 2 {
		t.Errorf("ts: %+v", r.Functions[0].Parameters[0])
	}
	m.Language = core.LangPython
	r := audit(t, m, row)
	for _, p := range r.Functions[0].Parameters {
		if p.Shapes["positive_integer"] != 1 || p.Shapes["marker"] != 1 {
			t.Errorf("python: %+v", p)
		}
	}
}

// From a module on disk: the constant no case hits is named, and is gone once a case does.
func TestAuditNamesUntestedBoundaries(t *testing.T) {
	root := t.TempDir()
	mod := filepath.Join(root, "go", "fee-go")
	if err := os.MkdirAll(mod, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(root, "fee.ts"), "export function fee(cents: number) {\n  return cents >= 7350 ? 0 : 500\n}\n")
	m := &core.Manifest{Root: "../..", Unit: "fee.ts", Language: core.LangTS, Exports: []core.Export{{Name: "fee", File: "fee.ts", Line: 1, Params: []core.Param{{Name: "cents", TSType: "number"}}}}}
	if err := m.Write(mod); err != nil {
		t.Fatal(err)
	}
	cases := `{"fn":"fee","args":[7351],"ok":0}` + "\n" + `{"fn":"fee","args":[1],"ok":500}` + "\n"
	write(filepath.Join(mod, core.CasesFile), cases)
	r, err := Audit(context.Background(), mod, nil)
	if err != nil {
		t.Fatal(err)
	}
	if r.Boundaries != 1 || len(r.Untested) != 1 || r.Untested[0].Value != "7350" || r.Untested[0].Line != 2 || !has(r, "untested_boundary") {
		t.Errorf("%+v", r)
	}
	if text := Text(r); !strings.Contains(text, "warning fee args[0] [untested_boundary] The original compares cents with 7350 (fee.ts:2)") {
		t.Error(text)
	}
	write(filepath.Join(mod, core.CasesFile), cases+`{"fn":"fee","args":[7350],"ok":0}`+"\n")
	if r, err = Audit(context.Background(), mod, nil); err != nil || len(r.Untested) != 0 || has(r, "untested_boundary") {
		t.Errorf("%+v, %v", r, err)
	}
	if _, err := recording.ReadRecordedFrom(mod); err == nil {
		t.Error("the audit wrote recorded-from.json")
	}
}
