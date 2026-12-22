package harness

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/recording"
)

func fileText(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// What callers of the port get as plain data is named with its class, and a value the wrapper
// gives back as it was is not. The recorded values stay as they were.
func TestRecordNamesTheClassesOfReturnedInstances(t *testing.T) {
	returns := []struct{ name, value, classes string }{
		{"no_hint", "Point(1)", "Point"},
		{"imported", "Size(1)", "Size"},
		{"named_tuple", "Pair(1)", "Pair"},
		{"split_url", "urlsplit('http://a.b/c')", "SplitResult"},
		{"counter", "Counter('aab')", "Counter"},
		{"text_class", "Markup('a')", "Markup"},
		{"slots", "Slots()", "Slots"},
		{"money", "Decimal('1.5')", "Decimal"},
		{"day", "datetime.date(2026, 1, 2)", "date"},
		{"span", "range(3)", "range"},
		{"level", "Level.HIGH", "Level"},
		{"nested", "{'rows': [(Pair(1), {Size(2)})], 'at': Point(1)}", "Pair,Point,Size"},
		{"in_a_key", "{Pair(1): 2}", "Pair"},
		{"cycle", "loop()", "Pair"},
		{"plain", "{'a': [1, 2.5, 'x', None, True, b'x'], 'b': (1, {2})}", ""},
		{"path", "pathlib.Path('a')", ""},
		// Data that looks like a mark of the recording is a dict before and after.
		{"looks_like_a_date", "{'$date': '2026-01-02'}", ""},
		{"looks_like_an_object", "{'$object': 'Point', 'attrs': {'x': 1}}", ""},
	}
	src := `import datetime
import enum
import pathlib
from collections import Counter, namedtuple
from decimal import Decimal
from urllib.parse import urlsplit

from shapes import Size

Pair = namedtuple("Pair", "a")


class Point:
    def __init__(self, x):
        self.x = x


class Slots:
    __slots__ = ()


class Markup(str):
    pass


class Level(enum.IntEnum):
    HIGH = 2


def loop():
    out = [Pair(1)]
    out.append(out)
    return out


class Box:
    def __init__(self):
        self._n = 1

    def pair(self):
        return Pair(self._n)

    def me(self):
        return self

    def number(self):
        return self._n
`
	want := map[string][]string{"Box.pair": {"Pair"}, "Box.me": {"Box"}}
	var names []string
	for _, r := range returns {
		src += "\n\ndef " + r.name + "(n):\n    return " + r.value + "\n"
		names = append(names, r.name)
		if r.classes != "" {
			want[r.name] = strings.Split(r.classes, ",")
		}
	}
	dir, m := pyModule(t, src, names...)
	if err := os.WriteFile(filepath.Join(dir, "..", "..", "shapes.py"), []byte("class Size:\n    def __init__(self, w):\n        self.w = w\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.Classes = []core.Class{{Name: "Box", File: "m.py", Methods: []core.Export{{Name: "pair"}, {Name: "me"}, {Name: "number"}}}}
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	out, err := Record(context.Background(), dir, RecordOptions{Cases: 3})
	if err != nil {
		t.Fatal(err)
	}
	from, err := recording.ReadRecordedFrom(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !maps.EqualFunc(from.Instances, want, slices.Equal) || !maps.EqualFunc(out.Instances, want, slices.Equal) {
		t.Errorf("kept %v\nprinted %v\nwant %v", from.Instances, out.Instances, want)
	}
	cases := fileText(t, filepath.Join(dir, core.CasesFile))
	if !strings.Contains(cases, `"ok":{"$tuple":[1]}`) || strings.Contains(cases, "instances") {
		t.Errorf("the recorded cases changed:\n%s", cases)
	}
}

// A unit that returned no instance says so, and a recording that never looked is another thing.
func TestARecordingWithoutInstancesKeepsAnEmptyList(t *testing.T) {
	dir, m := pyModule(t, "def f(n):\n    return n\n", "f")
	if err := m.Write(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := Record(context.Background(), dir, RecordOptions{Cases: 2}); err != nil {
		t.Fatal(err)
	}
	if text := fileText(t, filepath.Join(dir, core.RecordedFromFile)); !strings.Contains(text, `"instances": {}`) {
		t.Errorf("%s", text)
	}
	from, err := recording.ReadRecordedFrom(dir)
	if err != nil || from.Instances == nil || len(from.Instances) != 0 {
		t.Errorf("%v, %v", from, err)
	}
}

func TestInstancesOfSeveralCallsAreJoined(t *testing.T) {
	into := map[string][]string{}
	line := func(text string) jsonv.Value {
		v, err := jsonv.Parse([]byte(text))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	f, box := recording.Input{Fn: "f"}, recording.Input{Class: "Box"}
	addInstances(into, f, line(`{"ok":1,"instances":["B"]}`))
	addInstances(into, f, line(`{"ok":1,"instances":["A","B"]}`))
	addInstances(into, f, line(`{"ok":1}`))
	addInstances(into, box, line(`{"results":[],"instances":{"get":["C"]}}`))
	if want := map[string][]string{"f": {"A", "B"}, "Box.get": {"C"}}; !maps.EqualFunc(into, want, slices.Equal) {
		t.Errorf("%v", into)
	}
}
