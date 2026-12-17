package gate

import (
	"fmt"
	"strings"
	"time"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/knownfail"
)

// KnownFailures is what gate counted from known-failures.txt. It exists only when the gate was
// given `--accept-known-failures` and the list names cases: without the flag the list is not
// read into the verdict, and any mismatch fails.
type KnownFailures struct {
	// Listed is the entries of the list.
	Listed int `json:"listed"`
	// KnownFailing is the listed cases that fail now. They are not matches: while there are any
	// the gate does not pass cleanly.
	KnownFailing int `json:"known_failing"`
	// Failing is the failing cases that are not listed; any fails the gate.
	Failing int `json:"failing"`
	// Fixed are the listed cases that no longer fail: each line has to be deleted.
	Fixed []knownfail.Fixed `json:"fixed,omitempty"`

	ids []string
}

// knownFailuresName is the check's name.
const knownFailuresName = "known failures"

// applyKnownFailures splits the failing cases of rep by known-failures.txt when the caller
// accepted it (`--accept-known-failures N`). It returns the report behavior is judged on (the
// unlisted failures only, listed ones out of the total), what was counted, and a check that
// fails for a listed case that now passes or for entries nobody accepted. Without the flag it
// changes nothing and only says that the list was left out.
func applyKnownFailures(moduleDir string, rep *core.DiffReport, base *Baseline, opts Options, notes *[]string) (*core.DiffReport, *KnownFailures, *Check) {
	accepted := opts.AcceptKnownFailures
	entries, err := knownfail.Read(moduleDir)
	if err != nil {
		if accepted == nil {
			*notes = append(*notes, knownfail.File+" is ignored (without --accept-known-failures it never counts) and cannot be read: "+err.Error())
			return rep, nil, nil
		}
		c := fail(knownFailuresName, err.Error())
		c.Fix = "fix the line named above, or delete " + knownfail.File
		return rep, nil, &c
	}
	if len(entries) == 0 {
		if accepted != nil {
			*notes = append(*notes, "--accept-known-failures was given but "+knownfail.File+" lists no case: every mismatch fails")
		}
		return rep, nil, nil
	}
	if accepted == nil {
		*notes = append(*notes, fmt.Sprintf("%s lists %s and none counts: without --accept-known-failures any mismatch fails the gate", knownfail.File, count(len(entries), "case")))
		return rep, nil, nil
	}
	items := make([]knownfail.Item, len(rep.Mismatches))
	complete := rep.Matched+rep.Known+len(rep.Mismatches) == rep.Total
	for i, m := range rep.Mismatches {
		items[i] = knownfail.Item{Fn: m.Fn, Case: m.Case}
		complete = complete && m.Case != ""
	}
	res := knownfail.Classify(entries, items, complete)
	if !complete {
		*notes = append(*notes, "the replay was incomplete or a function is missing, so a listed case that passes could not be confirmed as fixed")
	}
	kf := &KnownFailures{Listed: len(entries), KnownFailing: res.KnownFailing, Fixed: res.Fixed}
	judged := *rep
	judged.Mismatches = nil
	for i, m := range rep.Mismatches {
		if !res.Known[i] {
			judged.Mismatches = append(judged.Mismatches, m)
		}
	}
	judged.Total = rep.Total - res.KnownFailing
	kf.Failing = len(judged.Mismatches)
	for _, e := range entries {
		kf.ids = append(kf.ids, e.ID())
	}

	var problems []string
	for _, f := range res.Fixed {
		problems = append(problems, f.Message())
	}
	var before []string
	if base != nil {
		before = base.KnownFailures
	}
	added := len(entries)
	if before != nil {
		seen := map[string]bool{}
		for _, id := range before {
			seen[id] = true
		}
		added = 0
		for _, id := range kf.ids {
			if !seen[id] {
				added++
			}
		}
	}
	said := *accepted
	switch {
	case added > said || (before == nil && said != added):
		if before != nil {
			problems = append(problems, fmt.Sprintf("%s added to %s since the last passing gate: a case that fails now and passed before is a regression, not a known failure. Fix the port; if the cases are meant to fail for now, run gate with --accept-known-failures %d",
				count(added, "entry"), knownfail.File, added))
		} else {
			problems = append(problems, fmt.Sprintf("%s in %s cannot be compared with an earlier gate (there is no saved baseline of the list): every listed failure needs review. Fix the port, or if they are intended run gate with --accept-known-failures %d",
				count(added, "entry"), knownfail.File, added))
		}
	case added > 0:
		*notes = append(*notes, fmt.Sprintf("%s added to %s: accepted with --accept-known-failures", count(added, "entry"), knownfail.File))
	}
	c := Check{Name: knownFailuresName, Status: Fail, Detail: strings.Join(problems, "\n")}
	if len(problems) == 0 {
		c = pass(knownFailuresName, fmt.Sprintf("%d of %s fail as listed in %s; the list is the work left, and the gate does not pass cleanly until it is empty",
			res.KnownFailing, count(rep.Total, "case"), knownfail.File))
	} else if len(res.Fixed) > 0 {
		c.Fix = fmt.Sprintf("delete those lines, or run `%s diff %s --prune-known-failures`", core.Name, moduleDir)
	}
	return &judged, kf, &c
}

// heldOutKnownFailuresCheck stands in for the held-out check while listed cases still fail:
// fresh inputs would only find them again. It is a skip with its reason, and a failure when a
// seed asks for a replay that cannot happen.
func heldOutKnownFailuresCheck(kf *KnownFailures, opts Options) Check {
	listed := count(kf.KnownFailing, "listed case")
	if opts.HeldOutSeed != nil {
		return Check{Name: "held-out", Status: Fail,
			Detail: fmt.Sprintf("not run: %s in %s still fail; --held-out-seed %d cannot be replayed until the list is empty", listed, knownfail.File, *opts.HeldOutSeed),
			Fix:    "resolve the listed failures in " + knownfail.File + " before replaying held-out inputs"}
	}
	return pass("held-out", fmt.Sprintf("skipped: %s in %s still fail, and held-out inputs would only find them again; it runs once the list is empty", listed, knownfail.File))
}

// recordProgress appends this gate's counts to the history `gate --history` prints. rep is the
// whole report, listed cases included. It is a convenience, never part of the verdict.
func recordProgress(moduleDir string, rep *core.DiffReport, kf *KnownFailures, out *Outcome) error {
	r := knownfail.Run{At: audit.UTC(time.Now()), Commit: audit.Commit(audit.RepoOf(moduleDir)), Total: rep.Total, Result: out.Result, Failing: len(rep.Mismatches)}
	if kf != nil {
		r.KnownFailing, r.Failing = kf.KnownFailing, kf.Failing
	}
	r.Passing = max(r.Total-r.KnownFailing-r.Failing, 0)
	return knownfail.Append(moduleDir, r)
}
