package harness

import (
	"fmt"
	"strings"

	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/mismatch"
)

// KnownFailuresUpdate is what `diff` does to known-failures.txt besides reading it.
type KnownFailuresUpdate int

const (
	// KnownFailuresRead only reports the list.
	KnownFailuresRead KnownFailuresUpdate = iota
	// KnownFailuresWrite lists every case failing now, replacing the list.
	KnownFailuresWrite
	// KnownFailuresPrune deletes the entries that no longer fail.
	KnownFailuresPrune
)

// failingItems are the cases that differ, as the list keys them: the function and the hash
// `diff --redact` prints for the arguments. A missing function is not a case that fails.
func failingItems(d *Outcome) []knownfail.Item {
	items := make([]knownfail.Item, len(d.Mismatches))
	for i, m := range d.Mismatches {
		items[i] = knownfail.Item{Fn: m.Fn, Preview: preview(m.Fn, m.Args)}
		if _, missing := m.Actual.Get("missing"); !missing {
			items[i].Case = mismatch.Hash(m.Args)
		}
	}
	return items
}

func preview(fn string, args jsonv.Value) string {
	var parts []string
	for _, a := range args.Items() {
		parts = append(parts, a.String())
	}
	return fn + "(" + strings.Join(parts, ", ") + ")"
}

// ApplyKnownFailures reads known-failures.txt in moduleDir (writing or pruning it first, as
// update says) and puts how the failing cases of d stand against it in d.KnownFailures. It
// changes no count: d.Failed stays the cases that differ, because a listed case is not a match
// and `diff` never turns a failure into a pass. d must hold every mismatch.
func ApplyKnownFailures(moduleDir string, d *Outcome, update KnownFailuresUpdate) error {
	entries, err := knownfail.Read(moduleDir)
	if err != nil {
		return err
	}
	// Only a complete replay shows that a listed case was fixed, or that a failing one is all
	// there is to list.
	complete := len(d.Missing) == 0 && len(d.Problems) == 0 && d.Failed == len(d.Mismatches) && d.Passed+d.Failed == d.Total
	items := failingItems(d)
	view := &KnownFailuresView{}
	if update != KnownFailuresRead && !complete {
		return fmt.Errorf("cannot update %s from this diff: %s", knownfail.File, incomplete(d))
	}
	switch update {
	case KnownFailuresWrite:
		n, err := knownfail.Write(moduleDir, items)
		if err != nil {
			return err
		}
		view.Said = fmt.Sprintf("wrote %s to %s", plural(n, "failing case"), knownfail.File)
		if n == 0 {
			view.Said = "no case fails: " + knownfail.File + " removed"
		}
		if entries, err = knownfail.Read(moduleDir); err != nil {
			return err
		}
	case KnownFailuresPrune:
		res := knownfail.Classify(entries, items, true)
		n, err := knownfail.Prune(moduleDir, res.Fixed)
		if err != nil {
			return err
		}
		view.Said = fmt.Sprintf("deleted %s that no longer fail from %s", plural(n, "entry"), knownfail.File)
		if entries, err = knownfail.Read(moduleDir); err != nil {
			return err
		}
	}
	if len(entries) == 0 && update == KnownFailuresRead {
		return nil
	}
	res := knownfail.Classify(entries, items, complete)
	view.Listed, view.KnownFailing, view.Failing, view.Fixed = len(entries), res.KnownFailing, len(items)-res.KnownFailing, res.Fixed
	d.KnownFailures = view
	return nil
}

func incomplete(d *Outcome) string {
	switch {
	case len(d.Missing) > 0:
		return "the port lacks " + strings.Join(d.Missing, ", ")
	case len(d.Problems) > 0:
		return "the recording cannot be trusted (" + d.Problems[0] + ")"
	}
	return "not every case was replayed"
}

func plural(n int, noun string) string {
	if n == 1 {
		return "1 " + noun
	}
	if strings.HasSuffix(noun, "y") {
		return fmt.Sprintf("%d %sies", n, strings.TrimSuffix(noun, "y"))
	}
	return fmt.Sprintf("%d %ss", n, noun)
}
