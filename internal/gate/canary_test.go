package gate

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/mismatch"
)

func noneListed(int, core.Case) bool { return false }

func plantLines(t *testing.T, lines []string, tolerance float64, listed func(int, core.Case) bool) *planted {
	t.Helper()
	p, err := plantAnswers([]byte(strings.Join(lines, "\n")), mismatch.Options{FloatTolerance: tolerance}, listed)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func TestCanarySwapsAnAnswerForAnotherOfTheSameFunctionInPlace(t *testing.T) {
	lines := []string{
		`{"fn": "grade", "args": [95], "ok": "excellent", "post": true}`,
		`{"fn": "grade", "args": [10], "ok": "failing", "post": true}`,
		`{"fn": "other", "args": [10], "ok": "elsewhere", "post": true}`,
	}
	p := plantLines(t, lines, 0, noneListed)
	want := []string{
		strings.Replace(lines[0], "excellent", "failing", 1),
		strings.Replace(lines[1], "failing", "excellent", 1),
		strings.Replace(lines[2], "elsewhere", "elsewhere~", 1),
	}
	if !reflect.DeepEqual(p.lines, want) {
		t.Errorf("lines\n%s\nwant\n%s", strings.Join(p.lines, "\n"), strings.Join(want, "\n"))
	}
	if len(p.changed) != 3 || p.functions != 2 || p.uncovered != 0 {
		t.Errorf("changed %v functions %d uncovered %d", p.changed, p.functions, p.uncovered)
	}
	if got := p.cases[0].OK.Str(); got != "failing" {
		t.Errorf("the parsed case still expects %q", got)
	}
}

func TestCanaryChangesOnlyPlainAnswersAndCountsTheOthers(t *testing.T) {
	lines := []string{
		`{"fn":"list","args":[1],"ok":[1,2]}`,
		`{"fn":"none","args":[1],"ok":null}`,
		`{"fn":"big","args":[1],"ok":{"$int":"9223372036854775808"}}`,
		`{"fn":"throws","args":[1],"error":"no"}`,
		`{"class":"Box","ctor":[],"calls":[],"results":[{"ok":true}]}`,
	}
	p := plantLines(t, lines, 0, noneListed)
	if !reflect.DeepEqual(p.lines, lines) || len(p.changed) != 0 || p.functions != 0 || p.uncovered != 5 {
		t.Errorf("changed %v functions %d uncovered %d\n%s", p.changed, p.functions, p.uncovered, strings.Join(p.lines, "\n"))
	}
}

func TestACanaryAnswerIsFurtherAwayThanTheTolerance(t *testing.T) {
	at := func(tolerance float64) mismatch.Options { return mismatch.Options{FloatTolerance: tolerance} }
	if differs("1.0", "1.0000001", at(1e-6)) || !differs("1.0", "1.0000001", at(0)) {
		t.Error("the tolerance is not what tells two answers apart")
	}
	for _, tolerance := range []float64{0, 1e-9, 0.9, 0.999} {
		for _, token := range []string{"0", "7", "-3", "0.3", "1.5", "1e300", "-0.0", "true", `"a"`} {
			other, ok := another(token, []string{token}, 0, at(tolerance))
			if !ok || !differs(token, other, at(tolerance)) {
				t.Errorf("%s at %v became %q (%v)", token, tolerance, other, ok)
			}
		}
	}
	p := plantLines(t, []string{`{"fn":"f","args":[1],"ok":10.0}`, `{"fn":"f","args":[2],"ok":10.5}`}, 0.5, noneListed)
	if len(p.changed) != 2 || !strings.Contains(p.lines[0], `"ok":0.5`) {
		t.Errorf("changed %v: %s", p.changed, p.lines[0])
	}
}

func TestNumbersADoubleCannotTellApartAreNoCanary(t *testing.T) {
	for _, pair := range [][2]string{{"9007199254740993", "9007199254740992"}, {"0", "-0.0"}} {
		if differs(pair[0], pair[1], mismatch.Options{}) {
			t.Errorf("%s and %s count as different answers", pair[0], pair[1])
		}
	}
}

func TestACallRecordedTwiceChangesOnceAndAListedOneDoesNot(t *testing.T) {
	lines := []string{`{"fn":"f","args":[1],"ok":1}`, `{"fn":"f","args":[1],"ok":1}`, `{"fn":"f","args":[2],"ok":2}`}
	p := plantLines(t, lines, 0, func(at int, c core.Case) bool { return at == 2 })
	if !reflect.DeepEqual(p.changed, []int{0}) || p.lines[1] != lines[1] || p.lines[2] != lines[2] {
		t.Errorf("changed %v: %s", p.changed, strings.Join(p.lines, "\n"))
	}
}

func TestAnAcceptedDifferenceIsNoCanary(t *testing.T) {
	var known []jsonv.Value
	for _, line := range []string{
		`{"fn":"f","args":[1],"actual":{"ok":2},"reason":"r"}`,
		`{"fn":"big","when":"int-beyond-int64","reason":"r"}`,
	} {
		v, err := jsonv.Parse([]byte(line))
		if err != nil {
			t.Fatal(err)
		}
		known = append(known, v)
	}
	answered := func(fn, arg, ok string) core.Case {
		c, err := core.ParseCase([]byte(fmt.Sprintf(`{"fn":%q,"args":[%s],"ok":%s}`, fn, arg, ok)))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	call := func(fn, arg string) core.Case { return answered(fn, arg, "1") }
	wide := `{"$int":"9223372036854775808"}`
	for _, c := range []core.Case{call("f", "1.0"), call("big", wide), answered("big", "2", wide)} {
		if !listedDiff(known, c) {
			t.Errorf("%s%v is listed", c.Fn, c.Args)
		}
	}
	// The entry excuses no other call of its function, so those are canaries still.
	for _, c := range []core.Case{call("f", "2"), call("h", "1"), call("big", "1"), call("f", wide)} {
		if listedDiff(known, c) {
			t.Errorf("%s%v is not listed", c.Fn, c.Args)
		}
	}
}

func TestTheCanarySampleIsBoundedPerFunctionAndInTotal(t *testing.T) {
	for _, c := range []struct{ functions, calls, changed, covered, uncovered int }{
		{1, 50, 8, 1, 0}, {1, 3, 3, 1, 0}, {50, 20, 200, 50, 0}, {250, 2, 200, 200, 50},
	} {
		var lines []string
		for f := range c.functions {
			for n := range c.calls {
				lines = append(lines, fmt.Sprintf(`{"fn":"f%d","args":[%d],"ok":%d}`, f, n, n))
			}
		}
		p := plantLines(t, lines, 0, noneListed)
		if len(p.changed) != c.changed || p.functions != c.covered || p.uncovered != c.uncovered {
			t.Errorf("%d functions of %d calls: changed %d, functions %d, uncovered %d; want %+v", c.functions, c.calls, len(p.changed), p.functions, p.uncovered, c)
		}
	}
}

func TestTheCanarySampleReachesAcrossTheRecording(t *testing.T) {
	var lines []string
	for n := range 80 {
		lines = append(lines, fmt.Sprintf(`{"fn":"f","args":[%d],"ok":%d}`, n, n))
	}
	p := plantLines(t, lines, 0, noneListed)
	if want := []int{0, 10, 20, 30, 40, 50, 60, 70}; !reflect.DeepEqual(p.changed, want) {
		t.Errorf("changed %v, want %v", p.changed, want)
	}
}

// recordingOf reads the module's recording as it is on disk.
func recordingOf(t *testing.T, mod string) string {
	t.Helper()
	return readFile(t, filepath.Join(mod, core.CasesFile))
}

func TestCanaryPassesAPortThatComputesItsResults(t *testing.T) {
	_, mod := newPort(t)
	before := recordingOf(t, mod)
	h := &fakeHarness{}
	var during string
	h.against = func(dir string, cases []core.Case) (*core.DiffReport, error) {
		during = recordingOf(t, dir)
		return allDifferent(cases), nil
	}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	c := checkOf(t, out, canaryName)
	if c.Status != Pass || !strings.Contains(c.Detail, "every one was reported as different") {
		t.Errorf("%v: %s", c.Status, c.Detail)
	}
	if during == before {
		t.Error("the port could read the right answers from the recording while the canary ran")
	}
	if recordingOf(t, mod) != before {
		t.Error("the recording was not put back")
	}
	wantPassed(t, out, "recording")
}

// A port that looks its answers up in cases.jsonl matches the changed answers too.
func TestCanaryRefusesAPortThatReadsTheRecordedAnswers(t *testing.T) {
	_, mod := newPort(t)
	before := recordingOf(t, mod)
	h := &fakeHarness{against: func(dir string, cases []core.Case) (*core.DiffReport, error) {
		recorded, err := core.ReadCases(dir)
		if err != nil {
			return nil, err
		}
		answers := map[string]string{}
		for _, c := range recorded {
			if c.OK != nil {
				answers[callKeyOf(c)] = c.OK.String()
			}
		}
		rep := &core.DiffReport{Total: len(cases)}
		for i, c := range cases {
			if c.OK != nil && answers[callKeyOf(c)] == c.OK.String() {
				rep.Matched++
			} else {
				rep.Mismatches = append(rep.Mismatches, core.Mismatch{Index: i, Fn: c.Fn, Where: "return"})
			}
		}
		return rep, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, canaryName, "came back as matching", "the port returns what the replay expects")
	if recordingOf(t, mod) != before {
		t.Error("the recording was not put back")
	}
}

// One answer in the sample that matches is judged again on the whole recording: a port that keeps
// state answers a few calls alone differently.
func TestCanaryJudgesAMatchOnTheWholeRecording(t *testing.T) {
	_, mod := newPort(t)
	total := len(strings.Split(strings.TrimSpace(recordingOf(t, mod)), "\n"))
	var sizes []int
	h := &fakeHarness{against: func(dir string, cases []core.Case) (*core.DiffReport, error) {
		sizes = append(sizes, len(cases))
		rep := allDifferent(cases)
		if len(sizes) == 1 {
			rep.Matched, rep.Mismatches = 1, rep.Mismatches[1:]
		}
		return rep, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantPassed(t, out, canaryName)
	if len(sizes) != 2 || sizes[1] != total {
		t.Errorf("replayed %v cases, want a sample and then all %d", sizes, total)
	}
}

func TestCanaryIsNoPassWhenNothingWasCompared(t *testing.T) {
	for name, against := range map[string]func(string, []core.Case) (*core.DiffReport, error){
		"error":  func(string, []core.Case) (*core.DiffReport, error) { return nil, errors.New("the driver ended early") },
		"nobody": func(string, []core.Case) (*core.DiffReport, error) { return &core.DiffReport{}, nil },
	} {
		t.Run(name, func(t *testing.T) {
			_, mod := newPort(t)
			before := recordingOf(t, mod)
			out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{against: against}))
			wantRefused(t, out, canaryName, "could not be replayed")
			if recordingOf(t, mod) != before {
				t.Error("the recording was not put back")
			}
		})
	}
}

// onlyCore is a harness that can do what core.Harness says and no more.
type onlyCore struct{ core.Harness }

func TestCanaryIsNoPassWithoutAHarnessThatComparesChangedAnswers(t *testing.T) {
	_, mod := newPort(t)
	out := runGate(t, mod, gateOpts(), withHarness(onlyCore{&fakeHarness{}}))
	wantRefused(t, out, canaryName, "harness is missing")
}

func TestCanaryDoesNotRunWhenACaseDiffers(t *testing.T) {
	h := &fakeHarness{diff: func(dir string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 2, Matched: 1, Mismatches: []core.Mismatch{{Fn: "slugify", Where: "return"}}}, nil
	}}
	_, mod := newPort(t)
	out := runGate(t, mod, gateOpts(), withHarness(h))
	if c, ok := out.Find(canaryName); ok {
		t.Errorf("the canary ran after a mismatch: %s", c.Detail)
	}
}

// A gate that is cancelled in the middle of the replay leaves the recording as it was.
func TestCanaryPutsTheRecordingBackWhenTheGateIsCancelled(t *testing.T) {
	_, mod := newPort(t)
	before := recordingOf(t, mod)
	ctx, cancel := context.WithCancel(context.Background())
	h := &fakeHarness{against: func(dir string, cases []core.Case) (*core.DiffReport, error) {
		cancel()
		return nil, ctx.Err()
	}}
	out, err := Run(ctx, mod, gateOpts(), withHarness(h))
	if err == nil && out.Passed {
		t.Error("a cancelled gate passed")
	}
	if recordingOf(t, mod) != before {
		t.Error("the recording was not put back")
	}
}
