package gate

import (
	"path/filepath"
	"strings"
	"testing"
)

// #2072/#1907 era: Python records a whole float as {"$float": "1234567.0"}, which the `literals`
// check counts as a recorded number (a port that writes `1234567.0` is looking it up), and a
// number the original writes in another base or with separators is the same value as the port's.
func TestLiteralsCountAWholeFloatMarkerAndReadTheOriginalsOtherSpellings(t *testing.T) {
	repo, mod := newPort(t)
	writeFile(t, filepath.Join(mod, "cases.jsonl"), strings.Join([]string{
		`{"fn":"f","args":[1],"ok":{"$float":"1234567.0"}}`,
		`{"fn":"f","args":[2],"ok":{"$float":"7654321.0"}}`,
		`{"fn":"f","args":[3],"ok":{"$float":"2468013.0"}}`,
	}, "\n")+"\n")
	writeFile(t, filepath.Join(mod, "port", "extra.go"), "package port\n\nvar a = 1234567.0\nvar b = 7654321.0\nvar c = 2468013.0\n")
	c := literalsCheck(loadFiles(t, mod), fixtureCases(t, mod), originalText(t, repo))
	if c.Status != Fail || !strings.Contains(c.Detail, "3 recorded values are written into the port") {
		t.Errorf("float markers are recorded numbers: %+v", c)
	}
	// The original spells the same values in hexadecimal, binary and with separators.
	original := "A = 0x12D687\nB = 0b11101001100101110110001\nC = 2_468_013.0\n"
	c = literalsCheck(loadFiles(t, mod), fixtureCases(t, mod), original)
	if c.Status != Pass || strings.Contains(c.Detail, "written into the port that the original never spells out") {
		t.Errorf("the original spells them out: %+v", c)
	}
	ints, floats := numbersSpelled("x = 0XFF + 0o17 + 1_000 + 0x1.8p3 + 2.5e3\n")
	for _, want := range []string{"255", "15", "1000"} {
		if !ints[want] {
			t.Errorf("%s missing from %v", want, ints)
		}
	}
	if ints["1"] || ints["8"] || ints["3"] || len(floats) == 0 {
		t.Errorf("a hexadecimal float's digits are not integers: %v %v", ints, floats)
	}
}
