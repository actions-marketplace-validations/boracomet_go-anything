package gate

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/askagain"
	"github.com/boracomet/go-anything/internal/core"
)

// askingHarness is a harness that asks the original again, as internal/harness's does, and keeps
// the recording that stood on disk each time.
type askingHarness struct {
	*fakeHarness
	now  askagain.Now
	err  error
	seen []string
	t    *testing.T
}

func (h *askingHarness) AskAgain(ctx context.Context, moduleDir string, o askagain.Options) (*askagain.Outcome, error) {
	h.seen = append(h.seen, recordingOf(h.t, moduleDir))
	if o.Limit != askagain.Limit || o.Port {
		h.t.Errorf("asked with %+v", o)
	}
	return &askagain.Outcome{Original: h.now}, h.err
}

// The checks keep their order, and the original is asked with the recording as it is: never with
// the canary's changed answers.
func TestTheOriginalIsAskedOnceAndNotWhileTheCanaryRuns(t *testing.T) {
	_, mod := newPort(t)
	before := recordingOf(t, mod)
	h := &askingHarness{fakeHarness: &fakeHarness{}, t: t, now: askagain.Now{Recorded: 9, Asked: 9}}
	askedDuring := -1
	h.against = func(dir string, cases []core.Case) (*core.DiffReport, error) {
		askedDuring = len(h.seen)
		return allDifferent(cases), nil
	}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	if askedDuring != 0 || len(h.seen) != 1 || h.seen[0] != before {
		t.Errorf("asked %d times, %d of them before the canary, with the recording as it was: %v", len(h.seen), askedDuring, len(h.seen) == 1 && h.seen[0] == before)
	}
	var order []string
	for _, c := range out.Checks {
		switch c.Name {
		case "behavior", canaryName, "accepted diffs", "held-out":
			order = append(order, c.Name)
		}
	}
	if got := strings.Join(order, ","); got != "behavior,canary,held-out" && got != "behavior,canary,accepted diffs,held-out" {
		t.Errorf("the checks ran as %s", got)
	}
	if c := checkOf(t, out, "held-out"); !c.Passed() || !strings.Contains(c.Detail, "the original gives the recorded answer to all 9 recorded inputs") {
		t.Errorf("%v: %s", c.Status, c.Detail)
	}
}

func TestAChangedOriginalIsNamedAndNotThePort(t *testing.T) {
	changed := askagain.Now{Recorded: 9, Asked: 9, Changed: 2}
	different := func(string) (*core.DiffReport, error) {
		return &core.DiffReport{Total: 2, Matched: 1, Mismatches: []core.Mismatch{{Fn: "slugify", Where: "return"}}}, nil
	}
	t.Run("the port matches", func(t *testing.T) {
		_, mod := newPort(t)
		out := runGate(t, mod, gateOpts(), withHarness(&askingHarness{fakeHarness: &fakeHarness{}, t: t, now: changed}))
		wantRefused(t, out, "held-out", "the original changed since it was recorded: 2 answers of the 9 recorded are different now", "no difference was found in the port")
		if fix := checkOf(t, out, "held-out").Fix; !strings.Contains(fix, "go-anything drift ") || strings.Contains(fix, "make the port") {
			t.Errorf("fix: %s", fix)
		}
		if out.Original == nil || out.Original.Changed != 2 {
			t.Errorf("original %+v", out.Original)
		}
	})
	t.Run("a recorded case differs", func(t *testing.T) {
		_, mod := newPort(t)
		out := runGate(t, mod, gateOpts(), withHarness(&askingHarness{fakeHarness: &fakeHarness{diff: different}, t: t, now: changed}))
		wantRefused(t, out, "behavior", "the original changed since it was recorded", "recorded cases differ")
	})
	t.Run("the original varies", func(t *testing.T) {
		_, mod := newPort(t)
		out := runGate(t, mod, gateOpts(), withHarness(&askingHarness{fakeHarness: &fakeHarness{}, t: t, now: askagain.Now{Recorded: 9, Asked: 9, Unstable: 1}}))
		wantRefused(t, out, "held-out", "the original is unstable: it answers 1 recorded input differently")
	})
	t.Run("it could not be asked", func(t *testing.T) {
		_, mod := newPort(t)
		out := runGate(t, mod, gateOpts(), withHarness(&askingHarness{fakeHarness: &fakeHarness{}, t: t, err: errors.New("python3 ended")}))
		wantPassed(t, out, "held-out")
		if notes := strings.Join(out.Notes, "\n"); !strings.Contains(notes, "so whether it changed is not known: python3 ended") || out.Original != nil {
			t.Errorf("original %+v, notes:\n%s", out.Original, notes)
		}
	})
}

// A port the canary caught is not switched on, though every recorded case and every new input
// matches.
func TestAFailedCanaryStopsASwitch(t *testing.T) {
	_, mod := newPort(t)
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	h := &fakeHarness{against: func(_ string, cases []core.Case) (*core.DiffReport, error) {
		return &core.DiffReport{Total: len(cases), Matched: len(cases)}, nil
	}}
	out := runGate(t, mod, gateOpts(), withHarness(h))
	wantRefused(t, out, canaryName, "came back as matching")
	wantPassed(t, out, "behavior")
	wantPassed(t, out, "held-out")
	problem, note := LastGateVerdict(mod, m, out.Version, true)
	if !strings.HasPrefix(problem, "the last `gate` of this port failed on canary\n  ") || !strings.Contains(problem, "came back as matching") || note != "" {
		t.Errorf("problem %q, note %q", problem, note)
	}
}
