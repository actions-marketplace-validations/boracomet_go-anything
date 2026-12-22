// Package askagain is what `drift` and `gate` say about an original that no longer gives the
// recorded answers (rust-anything's `ask_again.rs` and the original's half of `fuzz.rs`):
// every recorded input asked again, the answers that differ now, and an original that varies from
// one run to the next. The harness asks (harness.AskAgain); internal/drift is `app drift`, the
// same question for the recorded cases of a whole CLI or server.
package askagain

import (
	"fmt"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/pin"
)

const (
	// Limit is how long the original has in `gate` to answer every recorded input again. Past it,
	// Sample of them are asked.
	Limit = 20 * time.Second
	// Sample is how many recorded inputs are asked of an original too slow to ask them all.
	Sample = 50
	// Shown is how many cases the text and the MCP tool show unless all are asked for.
	Shown = 20
)

// Options are what the original is asked again under.
type Options struct {
	// NodeArgs are extra arguments for node (`--node-arg`), for a TS/JS original.
	NodeArgs []string
	// Limit is the time to answer every recorded input; past it a sample is asked. 0 is no limit.
	Limit time.Duration
	// Seed chooses the sample.
	Seed uint64
	// Port asks the built port the same inputs, to say which of the two answers it gives.
	Port bool
}

// Now is what asking again found, as `gate --json` prints it (`original`).
type Now struct {
	// Recorded counts the recorded inputs of the functions this module ports.
	Recorded int `json:"recorded"`
	// Asked is how many of them were asked again.
	Asked int `json:"asked"`
	// Changed counts the answers that differ from the recorded one, the same on two runs.
	Changed int `json:"changed"`
	// Unstable counts the answers that differ from the recorded one and from one run to the next.
	Unstable int `json:"unstable"`
	// DependsOnOrder: an input was answered differently after other calls, and as recorded in
	// recorded order.
	DependsOnOrder bool `json:"depends_on_order,omitempty"`
}

// The verdicts of a Case, and which answer the port gives.
const (
	Changed  = "changed"
	Unstable = "unstable"

	PortOld     = "old"
	PortNew     = "new"
	PortNeither = "neither"
	PortBoth    = "both"
)

// Case is a recorded input the original answers differently now.
type Case struct {
	// CaseNumber is its line in cases.jsonl, from 1.
	CaseNumber int         `json:"case_number"`
	Fn         string      `json:"fn"`
	Args       jsonv.Value `json:"args"`
	// Verdict is Changed, or Unstable when two runs now gave two answers.
	Verdict string      `json:"verdict"`
	Was     jsonv.Value `json:"was"`
	// Now is null when the original gave no answer (too slow, it ended, or it lacks the function).
	Now jsonv.Value `json:"now"`
	// Then is the answer of the second run, for an unstable case.
	Then *jsonv.Value `json:"then,omitempty"`
	// Port is which answer the built port gives: PortOld, PortNew, PortNeither, or PortBoth when
	// the settings of the comparison accept either. Empty when it was not asked.
	Port string `json:"port,omitempty"`
}

// Outcome is what `drift` prints.
type Outcome struct {
	Schema string `json:"schema"`
	// Drifted: an answer the original gave twice now is not the recorded one.
	Drifted bool `json:"drifted"`
	// Recorded counts every recorded case, those of functions this module does not port too.
	Recorded int `json:"recorded"`
	Asked    int `json:"asked"`
	Changed  int `json:"changed"`
	Unstable int `json:"unstable"`
	// Cases are the changed ones, then the unstable ones, each in recorded order.
	Cases []Case `json:"cases"`
	// CasesLeftOut counts the cases a caller did not get because it did not ask for all of them.
	CasesLeftOut int `json:"cases_left_out,omitempty"`
	// PortNotChecked says why the port was not asked, when an answer changed and it was not.
	PortNotChecked string `json:"port_not_checked,omitempty"`
	// RecordingProblems is why the recording cannot be trusted as it is, as `diff` says it.
	RecordingProblems []string `json:"recording_problems"`
	Notes             []string `json:"notes"`

	// Original is what `gate` keeps of the run.
	Original Now `json:"-"`
}

// Clean is whether the original gives every recorded answer.
func (o *Outcome) Clean() bool { return o.Changed+o.Unstable == 0 }

// First keeps the first n cases and counts the rest.
func (o *Outcome) First(n int) {
	if len(o.Cases) > n {
		o.CasesLeftOut = len(o.Cases) - n
		o.Cases = o.Cases[:n]
	}
}

func count(n int, noun string) string {
	if n != 1 {
		noun += "s"
	}
	return fmt.Sprintf("%d %s", n, noun)
}

func isAre(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// ChangedLine is the change alone, "" when no answer changed.
func (n Now) ChangedLine() string {
	if n.Changed == 0 {
		return ""
	}
	return fmt.Sprintf("the original changed since it was recorded: %s of the %d recorded %s different now", count(n.Changed, "answer"), n.Recorded, isAre(n.Changed))
}

// Problem says what is wrong with the original's answers, and that it is not the port's doing: ""
// when nothing is.
func (n Now) Problem() string {
	var reasons []string
	if line := n.ChangedLine(); line != "" {
		reasons = append(reasons, line)
	}
	if n.Unstable > 0 {
		reasons = append(reasons, fmt.Sprintf("the original is unstable: it answers %s differently from one run to the next", count(n.Unstable, "recorded input")))
	}
	if len(reasons) == 0 {
		return ""
	}
	return strings.Join(reasons, "; ") + ". This is about the original and its recording, not the port"
}

// Line says how much was asked when nothing was found: "" when something was, or when the
// recording holds nothing to ask.
func (n Now) Line() string {
	line := ""
	switch {
	case n.Recorded == 0:
	case n.Asked < n.Recorded:
		line = fmt.Sprintf("asked again %d of %d recorded inputs, because the original was too slow to ask them all in %d seconds (`%s drift` asks them all)", n.Asked, n.Recorded, int(Limit.Seconds()), core.Name)
	case n.Changed+n.Unstable == 0:
		line = "asked again, the original gives the recorded answer to all " + count(n.Recorded, "recorded input")
	}
	if n.DependsOnOrder {
		line += "; a recorded input was answered differently after other calls and as recorded in recorded order, so the original's answers depend on the calls before them"
	}
	return line
}

// Fix is what to do about Problem.
func (n Now) Fix(moduleDir string, m *core.Manifest) string {
	if n.Changed > 0 {
		return fmt.Sprintf("run `%s drift %s` to see each input with its old and new answer. Its own source, a package, the runtime version, the time zone, a file it reads or the %s version that recorded it can be the cause. To follow the original, %s and then `%s diff %s`; to keep the old answers, put back what changed",
			core.Name, moduleDir, core.Name, recordAgain(moduleDir, ""), core.Name, moduleDir)
	}
	if pinWouldSettle(moduleDir, m) {
		return "find what makes the original vary (the clock, random numbers, a file). To fix the clock and the random numbers, " + recordAgain(moduleDir, "--pin-clock ")
	}
	return "find what makes the original vary and make it answer the same for the same input, or keep that function in the original. Pinning the clock does not reach what it reads"
}

// pinWouldSettle is whether `record --pin-clock` is still to be tried on this unit.
func pinWouldSettle(moduleDir string, m *core.Manifest) bool {
	pinned, err := pin.Load(moduleDir)
	return err == nil && pinned == nil && pin.Supported(m) == nil
}

// recordAgain is how to record the unit again without losing cases: `record` replaces the
// recording, and what `--inputs` or `fuzz --keep` added is in no other file it reads.
func recordAgain(moduleDir, flag string) string {
	return fmt.Sprintf("run `%s record %s%s` with the flags and the `--inputs` file it was recorded with (cases that `fuzz --keep` added are lost unless that file holds them)", core.Name, flag, moduleDir)
}

// shown is answer in words, only the parts that differ from other.
func shown(answer, other jsonv.Value) string {
	if answer.Kind() != jsonv.Object {
		return "no answer (too slow, it ended, or it lacks the function)"
	}
	differs := func(key string) bool {
		a, hasA := answer.Get(key)
		b, hasB := other.Get(key)
		return hasA != hasB || a.String() != b.String()
	}
	_, otherTyped := other.Get("error_type")
	var said []string
	for _, p := range answer.Members() {
		if !differs(p.Key) || p.Key == "error_type" && differs("error") && !otherTyped {
			continue
		}
		v := p.Value.String()
		switch p.Key {
		case "ok", "results":
			said = append(said, v)
		case "error":
			said = append(said, "throws "+v)
		case "error_type":
			said = append(said, "throws a "+v)
		case "args_after", "kwargs_after":
			said = append(said, "arguments after the call "+v)
		default:
			said = append(said, p.Key+" "+v)
		}
	}
	if len(said) == 0 {
		if v, ok := answer.Get("ok"); ok {
			return v.String()
		}
		return answer.String()
	}
	return strings.Join(said, ", ")
}

// Text is `drift`'s report for a person.
func Text(o *Outcome, moduleDir string, m *core.Manifest) string {
	var b strings.Builder
	switch {
	case o.Changed > 0:
		fmt.Fprintf(&b, "The original changed: %d of %s %s different now.\n", o.Changed, count(o.Asked, "recorded answer"), isAre(o.Changed))
		if o.Unstable > 0 {
			fmt.Fprintf(&b, "It is also unstable on %s: two runs now gave two answers.\n", count(o.Unstable, "input"))
		}
	case o.Unstable > 0:
		fmt.Fprintf(&b, "The original is unstable: it answers %d of %s differently from one run to the next. No other recorded answer changed.\n", o.Unstable, count(o.Asked, "recorded input"))
	default:
		fmt.Fprintf(&b, "No recorded answer changed: the original was asked %s again.\n", count(o.Asked, "recorded input"))
	}
	for _, c := range o.Cases {
		var args []string
		for _, a := range c.Args.Items() {
			args = append(args, a.String())
		}
		call := strings.Join(args, ", ")
		if c.Args.Kind() != jsonv.Array {
			call = c.Args.String()
		}
		unstable := ""
		if c.Verdict == Unstable {
			unstable = ", unstable"
		}
		fmt.Fprintf(&b, "\n%s(%s)  (case %d%s)\n  was   %s\n  now   %s\n", c.Fn, call, c.CaseNumber, unstable, shown(c.Was, c.Now), shown(c.Now, c.Was))
		if c.Then != nil {
			fmt.Fprintf(&b, "  then  %s\n", shown(*c.Then, c.Now))
		}
		switch c.Port {
		case PortOld:
			b.WriteString("  port  still gives the old answer\n")
		case PortNew:
			b.WriteString("  port  already gives the new answer\n")
		case PortBoth:
			b.WriteString("  port  either answer is accepted by the comparison settings\n")
		case PortNeither:
			b.WriteString("  port  gives neither\n")
		}
	}
	if o.CasesLeftOut > 0 {
		fmt.Fprintf(&b, "\n%d more: `--all` prints them.\n", o.CasesLeftOut)
	}
	b.WriteByte('\n')
	if o.PortNotChecked != "" {
		fmt.Fprintf(&b, "The port was not asked: %s\n", o.PortNotChecked)
	}
	if o.Asked < o.Recorded {
		fmt.Fprintf(&b, "Not asked: %s of functions this module does not port.\n", count(o.Recorded-o.Asked, "recorded case"))
	}
	for _, p := range o.RecordingProblems {
		fmt.Fprintf(&b, "Recording: %s\n", p)
	}
	for _, n := range o.Notes {
		fmt.Fprintf(&b, "Note: %s\n", n)
	}
	b.WriteString("Only the recorded inputs were asked, so a change that none of them reaches is not shown. The recording is as it was.\n")
	switch {
	case o.Changed > 0:
		fmt.Fprintf(&b, "To follow the original, %s and then `%s diff %s`. To keep the old answers, put back what changed (the source, a package, the runtime, a file it reads, the %s version).\n",
			recordAgain(moduleDir, ""), core.Name, moduleDir, core.Name)
	case o.Unstable > 0 && pinWouldSettle(moduleDir, m):
		fmt.Fprintf(&b, "If it reads the clock or random numbers, %s.\n", recordAgain(moduleDir, "--pin-clock "))
	}
	return b.String()
}
