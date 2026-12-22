package worthit

import (
	"cmp"
	"errors"
	"fmt"
	"math"
	"slices"
	"strings"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/profile"
)

// DefaultTarget is the whole-run speed-up that would be worth a port when none is given.
const DefaultTarget = 1.3

const (
	// mostlyWaits is the share of a run spent on child processes from which a port cannot help.
	mostlyWaits = 50.0
	// smallCall is the time of a call below which `profile` advises against a bridge per call.
	smallCall = 20_000 // ns
)

// CheckTarget says why a target is not one.
func CheckTarget(target float64) error {
	if math.IsNaN(target) || target <= 1 || target > 100 {
		return errors.New("the target is a speedup above 1 and at most 100, for example 1.5")
	}
	return nil
}

// Verdict is the answer.
type Verdict string

const (
	KeepTheOriginal   Verdict = "keep-the-original"
	WorthACloserLook  Verdict = "worth-a-closer-look"
	OnlyALargerPort   Verdict = "only-a-larger-port"
	NotEnoughEvidence Verdict = "not-enough-evidence"
)

// Label is the verdict as the page prints it.
func (v Verdict) Label() string {
	switch v {
	case KeepTheOriginal:
		return "Keep the original"
	case WorthACloserLook:
		return "Worth a closer look"
	case OnlyALargerPort:
		return "Only a larger port could pay off"
	}
	return "Not enough evidence"
}

// Class says how far the measurement supports a port.
type Class string

const (
	Recommended  Class = "recommended"
	Experimental Class = "experimental"
	NotMeasured  Class = "not-measured"
	Unsuitable   Class = "unsuitable"
)

// Candidate is a hot function that `go` could port.
type Candidate struct {
	Name string `json:"name"`
	File string `json:"file"`
	Line int    `json:"line"`
	// Share is the percent of the run spent in it, with the calls it makes.
	Share profile.Float `json:"share"`
	// Ceiling is how much faster the whole run could get if it took no time at all.
	Ceiling profile.Float `json:"ceiling"`
	Class   Class         `json:"class"`
	Why     string        `json:"why"`

	small  bool    // a call takes less than crossing the bridge is worth
	reason string  // why the class, when Why says more
	p      float64 // the part of the run a port can shorten, 0 to 1
}

// function is a hot function as judge takes it.
type function struct {
	name, file string
	line       int
	share      float64
	childPct   *float64
	nsPerCall  *float64
	status     analyze.Status // "" when its code was not analyzed
}

// measured is what the profile says about a run.
type measured struct {
	totalMs, ownPct, childPct float64
	functions                 []function
}

type judged struct {
	verdict    Verdict
	why        string
	class      Class
	classWhy   string
	ownCeiling *float64
	candidates []Candidate
}

func (m *measured) shortRun() string {
	return fmt.Sprintf("The run took %.0f ms, too short to say where the time goes.", m.totalMs)
}

func (m *measured) waits() string {
	return fmt.Sprintf("%.0f%% of the run waits on child processes. A port does not shorten a wait.", m.childPct)
}

func (m *measured) candidate(f function, ceiling, own, target float64) Candidate {
	c := Candidate{Name: f.name, File: f.file, Line: f.line, Share: profile.Float(f.share), Ceiling: profile.Float(ceiling), p: part(f.share, f.childPct)}
	alone := fmt.Sprintf("%.0f%% of the run: alone at most %.2fx", f.share, ceiling)
	switch {
	case m.totalMs < profile.MinRunMs:
		c.Class, c.Why = NotMeasured, m.shortRun()
	case m.childPct >= mostlyWaits:
		c.Class, c.Why = Unsuitable, m.waits()
	case f.status == analyze.Blocked || f.status == analyze.Keep:
		c.Class, c.Why = Unsuitable, fmt.Sprintf("%.0f%% of the run, but its code cannot be ported.", f.share)
	case ceiling < target && own >= target:
		c.Class, c.Why = Experimental, fmt.Sprintf("%s, below the %.2fx target. Only together with other functions could it get there.", alone, target)
	case ceiling < target:
		c.Class, c.Why = Unsuitable, fmt.Sprintf("%s, and all of the project's own code at most %.2fx, below the %.2fx target.", alone, own, target)
	default:
		reached := fmt.Sprintf("%.0f%% of the run: at most %.2fx for the whole run", f.share, ceiling)
		var doubts []string
		if m.totalMs < profile.ShortRunMs {
			doubts = append(doubts, fmt.Sprintf("the run took %.0f ms, and shares of a run under %.0f ms are not stable", m.totalMs, profile.ShortRunMs))
		}
		switch f.status {
		case analyze.Ready:
		case analyze.Caution:
			doubts = append(doubts, "`analyze` marks its code caution")
		default:
			doubts = append(doubts, "its code was not analyzed")
		}
		if c.small = f.nsPerCall != nil && *f.nsPerCall < smallCall; c.small {
			doubts = append(doubts, fmt.Sprintf("a call takes %.1f µs, so crossing the bridge on every call can cost more than the port saves: its caller, or a batch of calls, is the port to try", *f.nsPerCall/1000))
		}
		if len(doubts) == 0 {
			c.Class, c.reason = Recommended, "`analyze` marks its code ready"
			c.Why = reached + ", and a real port lands below that. `analyze` marks its code ready."
		} else {
			c.Class, c.reason = Experimental, strings.Join(doubts, ", and ")
			c.Why = fmt.Sprintf("%s, but %s.", reached, c.reason)
		}
	}
	return c
}

// judge answers from the shares alone. notPortable, when not empty, says that nothing in the
// project can be ported.
func judge(m measured, target float64, notPortable string) judged {
	out := judged{ownCeiling: profile.Ceiling(m.ownPct, nil), candidates: []Candidate{}}
	own := 1.0
	if out.ownCeiling != nil {
		own = *out.ownCeiling
	}
	for _, f := range m.functions {
		if c := profile.Ceiling(f.share, f.childPct); c != nil {
			out.candidates = append(out.candidates, m.candidate(f, *c, own, target))
		}
	}
	slices.SortStableFunc(out.candidates, func(a, b Candidate) int {
		return cmp.Or(cmp.Compare(b.Ceiling, a.Ceiling), cmp.Compare(b.Share, a.Share),
			cmp.Compare(a.File, b.File), cmp.Compare(a.Line, b.Line), cmp.Compare(a.Name, b.Name))
	})
	var best *Candidate
	upper := own
	if len(out.candidates) > 0 {
		best = &out.candidates[0]
		upper = max(own, float64(best.Ceiling))
	}
	switch {
	case m.totalMs < profile.MinRunMs:
		out.verdict, out.why = NotEnoughEvidence, m.shortRun()
	case m.childPct >= mostlyWaits:
		out.verdict, out.why = KeepTheOriginal, m.waits()
	case upper < target:
		out.verdict = KeepTheOriginal
		out.why = fmt.Sprintf("This project's own code is %.0f%% of the run. Even if all of it took no time at all, the whole run would get at most %.2fx faster, below the %.2fx target.", m.ownPct, upper, target)
		if m.childPct >= 20 {
			out.why += fmt.Sprintf(" %.0f%% of the run waits on child processes.", m.childPct)
		}
	case best != nil && float64(best.Ceiling) >= target:
		out.verdict = WorthACloserLook
		out.why = fmt.Sprintf("Porting %s (%s:%d) alone could make the whole run up to %.2fx faster, at or above the %.2fx target. That is a ceiling, without the cost of crossing the bridge: a real port lands below it.",
			best.Name, best.File, best.Line, float64(best.Ceiling), target)
	default:
		out.verdict = OnlyALargerPort
		none := fmt.Sprintf("No single portable function reaches the %.2fx target", target)
		if best == nil {
			none = "`go` can port none of the hot functions as they are"
		}
		out.why = fmt.Sprintf("%s, but the project's own code (%.0f%% of the run) could reach up to %.2fx if several functions moved together.", none, m.ownPct, own)
	}
	out.class, out.classWhy = out.classify(notPortable, target, best)
	return out
}

func (j *judged) classify(notPortable string, target float64, best *Candidate) (Class, string) {
	if notPortable != "" {
		return Unsuitable, notPortable
	}
	switch j.verdict {
	case NotEnoughEvidence:
		return NotMeasured, j.why
	case KeepTheOriginal:
		return Unsuitable, j.why
	case OnlyALargerPort:
		return Experimental, j.why
	}
	named := func(c *Candidate) string { return fmt.Sprintf("%s (%s:%d) is %s", c.Name, c.File, c.Line, c.Why) }
	for _, class := range []Class{Recommended, Experimental} {
		for i := range j.candidates {
			if c := &j.candidates[i]; c.Class == class && float64(c.Ceiling) >= target {
				return class, named(c)
			}
		}
	}
	return Unsuitable, named(best)
}

// part is the part of a run a port can shorten: a function's share without its waits.
func part(share float64, childPct *float64) float64 {
	p := share / 100
	if childPct != nil {
		p *= 1 - *childPct/100
	}
	return min(max(p, 0), 0.99)
}
