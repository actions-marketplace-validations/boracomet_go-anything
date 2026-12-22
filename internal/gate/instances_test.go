package gate

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/recording"
)

const pairPy = "from collections import namedtuple\n\nfrom shapes import Point\n\nPair = namedtuple('Pair', 'a')\n\n" +
	"def make(x: bool):\n    return Point(x)\n\ndef pair(x: bool) -> Pair:\n    return Pair(x)\n"

var pairExports = []core.Export{{Name: "make", File: "a.py", Line: 7}, {Name: "pair", File: "a.py", Line: 10}}

const (
	makeCase = `{"fn":"make","args":[true],"ok":{"$object":"Point","attrs":{"x":true}}}`
	pairCase = `{"fn":"pair","args":[true],"ok":{"$tuple":[true]}}`
)

func keepInstances(t *testing.T, moduleDir string, instances map[string][]string) {
	t.Helper()
	if err := recording.SaveRecordedFromRaw(moduleDir, &recording.RecordedFrom{Unit: "a.py", Instances: instances}); err != nil {
		t.Fatal(err)
	}
}

func TestAReturnedInstanceFailsAndOnlyWarnsForAUnitThatIsOn(t *testing.T) {
	_, moduleDir, m := notCompared(t, "a.py", pairPy, pairExports, nil, makeCase, pairCase)
	keepInstances(t, moduleDir, map[string][]string{"make": {"Point"}, "pair": {"Pair"}})
	c := checksOf(moduleDir, m)["instance results"]
	wantStatus(t, c, Fail, "`make` returned an instance of `Point`", "`pair` returned an instance of `Pair`")
	if !strings.Contains(c.Fix, "`--force --keep make --keep pair`") {
		t.Errorf("fix: %s", c.Fix)
	}

	original := filepath.Join(moduleDir, "..", "..", "a.py")
	on := "# >>> go-anything: unit-go is on. `go-anything disable go/unit-go` removes this block.\nx = 1\n# <<< go-anything: unit-go\n"
	if err := os.WriteFile(original, []byte(block.Insert(pairPy, on, block.Python)), 0o644); err != nil {
		t.Fatal(err)
	}
	c = checksOf(moduleDir, m)["instance results"]
	wantStatus(t, c, Warn, "`pair` returned an instance of `Pair`", "the unit is on", "--keep pair")

	// Another unit's block in the same file does not count.
	other := strings.ReplaceAll(on, "unit-go", "other-go")
	if err := os.WriteFile(original, []byte(block.Insert(pairPy, other, block.Python)), 0o644); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, checksOf(moduleDir, m)["instance results"], Fail)
}

func TestAMethodThatReturnsAnInstanceKeepsItsClass(t *testing.T) {
	_, moduleDir, m := notCompared(t, "a.py", pairPy, pairExports, nil, makeCase)
	keepInstances(t, moduleDir, map[string][]string{"Box.get": {"Pair", "Point"}, "Box.me": {"Box"}})
	c := checksOf(moduleDir, m)["instance results"]
	wantStatus(t, c, Fail, "`Box.get` returned an instance of `Pair`, `Point`")
	if !strings.Contains(c.Fix, "`--force --keep Box`") {
		t.Errorf("fix: %s", c.Fix)
	}
}

// What `record` saw counts, not what the recorded value looks like.
func TestDataThatLooksLikeAnInstanceIsNoneWhenRecordLooked(t *testing.T) {
	_, moduleDir, m := notCompared(t, "a.py", pairPy, pairExports, nil, makeCase, pairCase)
	keepInstances(t, moduleDir, map[string][]string{})
	if c, ok := checksOf(moduleDir, m)["instance results"]; ok {
		t.Errorf("%+v", c)
	}
	if notes := tuplesNotKnown(moduleDir, m); notes != nil {
		t.Errorf("%q", notes)
	}
}

// A recording made before `record` kept the classes shows the marks, and cannot tell a named
// tuple from another one.
func TestAnOlderRecordingIsReadByItsMarks(t *testing.T) {
	for value, class := range map[string]string{
		`{"$object":"Point","attrs":{}}`:                "Point",
		`[1,{"a":{"$object":"Point","attrs":{}}}]`:      "Point",
		`{"$tuple":[{"$decimal":"1.5"}]}`:               "Decimal",
		`{"$datetime":"2026-01-01T00:00:00"}`:           "datetime",
		`{"$repr":"Slots"}`:                             "Slots",
		`{"$repr":"Slots","text":"<Slots>"}`:            "Slots",
		`{"$dict":[[1,{"$uuid":"0"}]]}`:                 "UUID",
		`{"$object":"Point"}`:                           "",
		`{"$object":{"attrs":1},"attrs":{}}`:            "",
		`{"$date":"2026-01-01","n":1}`:                  "",
		`{"a":1,"b":{"$set":[1]},"c":{"$float":"1.0"}}`: "",
	} {
		_, moduleDir, m := notCompared(t, "a.py", pairPy, pairExports, nil, `{"fn":"make","args":[true],"ok":`+value+`}`)
		c, ok := checksOf(moduleDir, m)["instance results"]
		if ok != (class != "") {
			t.Errorf("%s: %+v", value, c)
		} else if ok {
			wantStatus(t, c, Fail, "`make` returned an instance of `"+class+"`", "record again")
		}
	}
	_, moduleDir, m := notCompared(t, "a.py", pairPy, pairExports, nil, makeCase, pairCase)
	notes := tuplesNotKnown(moduleDir, m)
	if len(notes) != 1 || !strings.Contains(notes[0], "`pair`") || strings.Contains(notes[0], "`make`") || !strings.Contains(notes[0], "record") {
		t.Errorf("%q", notes)
	}
	// A scenario's method, without the constructor's result.
	_, moduleDir, m = notCompared(t, "a.py", pairPy, pairExports, nil, `{"class":"Box","ctor":[],"calls":[{"method":"get","args":[]}],"results":[{"ok":true},{"ok":{"$object":"Pair","attrs":{}}}]}`)
	wantStatus(t, checksOf(moduleDir, m)["instance results"], Fail, "`Box.get` returned an instance of `Pair`")
}

func TestOnlyAPythonRecordingIsReadForInstances(t *testing.T) {
	checks, moduleDir, m := notCompared(t, "levy.ts", levyTS, levyExports, nil, `{"fn":"levy","args":[1],"ok":{"$object":"Point","attrs":{}}}`, `{"fn":"note","args":["a"],"ok":{"$tuple":[1]}}`)
	if c, ok := checks["instance results"]; ok {
		t.Errorf("%+v", c)
	}
	if notes := tuplesNotKnown(moduleDir, m); notes != nil {
		t.Errorf("%q", notes)
	}
}
