package fuzz

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/jsonv"
)

// Text is what `fuzz` prints without --json.
func (o *Outcome) Text() string {
	var b strings.Builder
	if o.Journal != nil {
		o.journalText(&b)
		return o.finishText(&b)
	}
	fmt.Fprintf(&b, "Seed %d (replay with --seed %d)\n", o.Seed, o.Seed)
	rounds := countOf(o.Rounds, "round")
	if o.Cases == 0 {
		// "0/0 fresh cases match" reads as a pass, and nothing was tested.
		fmt.Fprintf(&b, "No fresh cases (%s): every case it generated is already in the recording. Try a larger --cases or another --seed.\n", rounds)
	} else {
		fmt.Fprintf(&b, "%d/%d fresh cases match (%s)\n", o.Passed, o.Cases, rounds)
		if o.Explored > 0 {
			fmt.Fprintf(&b, "%d of them explore each class's states with values from the seed\n", o.Explored)
		}
	}
	return o.finishText(&b)
}

// finishText is the part of the text the seeded and the journal runs share.
func (o *Outcome) finishText(b *strings.Builder) string {
	if o.Dropped > 0 {
		fmt.Fprintf(b, "%s not compared: the original timed out on it, ended the run, or its result could not be encoded\n", countOf(o.Dropped, "input"))
	}
	if len(o.Missing) > 0 {
		fmt.Fprintf(b, "Missing exports: %s\n", strings.Join(o.Missing, ", "))
	}
	if o.Smaller != nil {
		fmt.Fprintf(b, "%s (%s)\n", shown(o.Smaller.Mismatch), o.Smaller.text)
	}
	for _, m := range o.Mismatches {
		b.WriteString(shown(m) + "\n")
	}
	if o.Failed > len(o.Mismatches) {
		fmt.Fprintf(b, "- ... and %d more\n", o.Failed-len(o.Mismatches))
	}
	if o.Kept > 0 {
		noun := "cases"
		if o.Kept == 1 {
			noun = "case"
		}
		fmt.Fprintf(b, "Kept %d %s in %s: the next diff and gate check them\n", o.Kept, noun, o.Recording)
	}
	if o.PersonalData != nil {
		fmt.Fprintf(b, "Warning: %s.\n", o.PersonalData.Warning)
	}
	return b.String()
}

// shown is a mismatch as a line of the list.
func shown(m jsonv.Value) string {
	fn, _ := m.Get("fn")
	args, _ := m.Get("args")
	expected, _ := m.Get("expected")
	actual, _ := m.Get("actual")
	var given []string
	for _, a := range args.Items() {
		given = append(given, a.String())
	}
	return fmt.Sprintf("- %s(%s): expected %s, got %s", fn.Str(), strings.Join(given, ", "), expected, actual)
}
