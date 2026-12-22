package gate

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable/block"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/recording"
)

// A Python function that returns an instance of a class cannot be switched on unnoticed: the
// wrapper gives callers a dict, or a plain tuple for a named tuple, and a port that returns that
// plain data matches every recorded case. `bridge` keeps a function whose return hint names a
// class of its file; what no hint says shows when the original runs. rust-anything has no such
// check.

// ReturnedInstances are the functions and methods (`Class.method`) of a Python unit whose
// recorded results held an instance of a class, with the classes. `record` keeps them
// (recording.RecordedFrom); for a recording made before it did, they are the marks in cases.jsonl
// (markedInstances).
func ReturnedInstances(moduleDir string, m *core.Manifest) map[string][]string {
	if m.Language != core.LangPython {
		return nil
	}
	if from, err := recording.ReadRecordedFrom(moduleDir); err == nil && from.Instances != nil {
		return from.Instances
	}
	recorded, _ := recordedLines(moduleDir)
	returned, _ := markedInstances(recorded)
	return returned
}

// InstancesDetail says which functions returned an instance and what their callers would get.
func InstancesDetail(returned map[string][]string) string {
	var lines []string
	for _, name := range slices.Sorted(maps.Keys(returned)) {
		lines = append(lines, fmt.Sprintf("`%s` returned an instance of `%s`", name, strings.Join(returned[name], "`, `")))
	}
	return listed(lines, "\n") + "\ncallers of the port get plain data instead, such as a dict or a plain tuple, and a port that returns that matches every recorded case"
}

// InstancesFix is how those functions stay in the original.
func InstancesFix(returned map[string][]string) string {
	keep := map[string]bool{}
	for name := range returned {
		head, _, _ := strings.Cut(name, ".")
		keep["--keep "+head] = true
	}
	it := "it"
	if len(keep) > 1 {
		it = "them"
	}
	return "keep " + it + " in the original: bridge the unit again with `--force " + strings.Join(sortedKeys(keep), " ") +
		"` (port/port.go stays), then `build`, `record` and `gate` again (with `--accept-smaller-recording` if a gate passed before)"
}

// instanceResultsCheck fails when a recorded Python result held an instance. It only warns for a
// unit that is on: its callers get the plain data already, and an update of go-anything must not
// turn its gate red. nil when no result held one.
func instanceResultsCheck(moduleDir, root string, m *core.Manifest) *Check {
	returned := ReturnedInstances(moduleDir, m)
	if len(returned) == 0 {
		return nil
	}
	c := Check{Name: "instance results", Status: Fail, Detail: InstancesDetail(returned), Fix: InstancesFix(returned)}
	if instancesFromMarks(moduleDir) {
		c.Detail += "\nread from the recorded values, because `record` did not keep the classes yet: if the original returns a dict that only looks like an instance, record again"
	}
	if switchedOn(root, m) {
		c.Status = Warn
		c.Detail += "\nthe unit is on, so this does not fail the gate; to give callers the class back, " + c.Fix
		c.Fix = ""
	}
	return &c
}

// tuplesNotKnown is the note for a recording made before `record` kept the classes: a named tuple
// looks like any other tuple in it. nil when it holds none, or keeps them.
func tuplesNotKnown(moduleDir string, m *core.Manifest) []string {
	if m.Language != core.LangPython || !instancesFromMarks(moduleDir) {
		return nil
	}
	recorded, _ := recordedLines(moduleDir)
	_, tuples := markedInstances(recorded)
	if len(tuples) == 0 {
		return nil
	}
	return []string{fmt.Sprintf("not known whether a tuple that %s returned is a named tuple, which callers would get as a plain one: this recording is from before `record` told them apart, so run `%s record %s` again",
		listed(quotedKeys(tuples), ", "), core.Name, shellQuote(moduleDir))}
}

// instancesFromMarks: the recording does not say which classes the results had.
func instancesFromMarks(moduleDir string) bool {
	from, err := recording.ReadRecordedFrom(moduleDir)
	return err != nil || from.Instances == nil
}

// switchedOn is whether `enable` left its block in a file of the unit.
func switchedOn(root string, m *core.Manifest) bool {
	return slices.ContainsFunc(m.Exports, func(e core.Export) bool {
		data, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(e.File)))
		return err == nil && block.Has(string(data), m.ModuleName)
	})
}

// instanceMarks are the marks the Python recorder writes for standard library values, which the
// wrapper hands on as a dict (docs/wire.md).
var instanceMarks = map[string]string{
	"$datetime": "datetime", "$date": "date", "$time": "time", "$timedelta": "timedelta", "$decimal": "Decimal",
	"$fraction": "Fraction", "$uuid": "UUID", "$complex": "complex", "$range": "range",
}

// markedInstances reads the recorded results for the marks of an instance, and names the
// functions that returned a tuple.
func markedInstances(recorded []evidence.UnitCase) (returned map[string][]string, tuples map[string]bool) {
	returned, tuples = map[string][]string{}, map[string]bool{}
	eachReturn(recorded, func(name string, ok jsonv.Value) {
		add := func(class string) {
			if at, found := slices.BinarySearch(returned[name], class); !found {
				returned[name] = slices.Insert(returned[name], at, class)
			}
		}
		var walk func(v jsonv.Value)
		walk = func(v jsonv.Value) {
			for _, x := range v.Items() {
				walk(x)
			}
			members := v.Members()
			if v.Kind() != jsonv.Object || len(members) == 0 {
				return
			}
			first := members[0]
			switch {
			case len(members) == 1 && instanceMarks[first.Key] != "":
				add(instanceMarks[first.Key])
				return
			case len(members) == 2 && first.Key == "$object" && members[1].Key == "attrs" && first.Value.Kind() == jsonv.String,
				first.Key == "$repr" && first.Value.Kind() == jsonv.String && (len(members) == 1 || len(members) == 2 && members[1].Key == "text"):
				add(first.Value.Str())
				return
			case len(members) == 1 && first.Key == "$tuple":
				tuples[name] = true
			}
			for _, x := range members {
				walk(x.Value)
			}
		}
		walk(ok)
	})
	return returned, tuples
}

func quotedKeys(m map[string]bool) []string {
	names := sortedKeys(m)
	for i := range names {
		names[i] = "`" + names[i] + "`"
	}
	return names
}
