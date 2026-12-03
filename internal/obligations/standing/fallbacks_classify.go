package standing

// What each journal entry becomes: refused by the original, already recorded, explained by the
// registry, or outside the registry. Refusal comes first: an entry is "recorded" or "explained"
// only if the rule that links the cases (the Lens) says so, and when in doubt (a rule that
// refuses, an unread site, an `unknown` registry) it is outside.

import (
	"fmt"
	"sort"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// JudgedFallback is a journal entry and what was concluded about it: the Judged of class.go
// with the entry it judges.
type JudgedFallback struct {
	Judged
	Entry Entry
}

// CaseName is the name of the case that `--inputs` gives it.
func (j *JudgedFallback) CaseName() string { return "fallback-" + j.Entry.Digest() }

// fallbackProbe is a command line or a request the registry explains, under the name of its
// case, to compute what a case of it would gain.
type fallbackProbe struct {
	name   string
	http   bool
	args   []string // CLI
	method string   // HTTP
	target string   // HTTP: the path and the query
}

// fallbackLens is what the judge asks of the rules that bind a case (evidence's Lens).
type fallbackLens interface {
	cliRecorded(args []string, stdin *Measure) bool
	httpRecorded(method, target string, body *Measure) bool
	// cliExplained is "" when the registry explains the command line, else why not.
	cliExplained(args []string) string
	// httpExplained is the route that explains the request, or why none does.
	httpExplained(method, target string) (route string, why string)
	// gains maps a probe's name to the uncovered obligations a case of it would move to matched.
	gains(uncovered map[string]bool, probes []fallbackProbe) map[string][]string
}

// judgeFallbacks judges each entry. journal says where they come from: those of a journal that
// the original refused are counted without blocking; those of the stored file (journal false)
// do not go through this refusal, because a hand may have written any status there and nothing
// is waived in the person's place. uncovered are the obligations without a case, to compute what
// a case would gain.
func judgeFallbacks(lens fallbackLens, uncovered map[string]bool, entries []Entry, journal bool) []JudgedFallback {
	out := make([]JudgedFallback, len(entries))
	for i := range entries {
		out[i] = JudgedFallback{
			Judged: Judged{ID: entries[i].ID(), Class: fallbackClassOf(lens, &entries[i], journal)},
			Entry:  entries[i],
		}
	}
	var probes []fallbackProbe
	for i := range out {
		j := &out[i]
		if j.Class.Kind != Explained {
			continue
		}
		id := &j.Entry.Identity
		switch id.Kind {
		case IdentityCLI:
			probes = append(probes, fallbackProbe{name: j.CaseName(), args: append([]string(nil), id.Args...)})
		case IdentityHTTP:
			probes = append(probes, fallbackProbe{name: j.CaseName(), http: true, method: id.Method, target: id.Path})
		}
		// Skipped and truncated are never explained: nothing to probe.
	}
	if len(uncovered) == 0 || len(probes) == 0 {
		return out
	}
	gained := lens.gains(uncovered, probes)
	for i := range out {
		j := &out[i]
		if j.Class.Kind != Explained {
			continue
		}
		if found, ok := gained[j.CaseName()]; ok {
			list := append([]string(nil), found...)
			sort.Strings(list)
			uniq := list[:0]
			for k, s := range list {
				if k == 0 || s != list[k-1] {
					uniq = append(uniq, s)
				}
			}
			j.Class.Gains = uniq
		}
	}
	return out
}

func fallbackClassOf(lens fallbackLens, e *Entry, journal bool) Class {
	id := &e.Identity
	// What is known only by its size is neither refused by the original (what it answered is
	// unknown), nor recorded, nor explained: outside, and only a waiver covers it.
	switch id.Kind {
	case IdentitySkipped:
		return Class{Kind: Outside, Why: fmt.Sprintf("a fallback of %d bytes was too long to be journaled: nothing is known of it but its size; run again with a fresh journal, or waive it", id.Bytes)}
	case IdentityTruncated:
		return Class{Kind: Outside, Why: fmt.Sprintf("the journal reached its bound after %d bytes: later fallbacks were not written; run again with a fresh journal, or waive it", id.Bytes)}
	}
	if journal && !e.Served() {
		return Class{Kind: Refused}
	}
	switch {
	case id.Kind == IdentityCLI && id.Lossy:
		return Class{Kind: Outside, Why: "an argument is not UTF-8: the line shown is not the line that ran, so no case can be matched to it or recorded from it"}
	case id.Kind == IdentityCLI:
		if lens.cliRecorded(id.Args, id.Stdin) {
			return Class{Kind: Recorded}
		}
		if why := lens.cliExplained(id.Args); why != "" {
			return Class{Kind: Outside, Why: why}
		}
		return Class{Kind: Explained, By: "a command line the registry reads"}
	default:
		if lens.httpRecorded(id.Method, id.Path, id.Body) {
			return Class{Kind: Recorded}
		}
		route, why := lens.httpExplained(id.Method, id.Path)
		if why != "" {
			return Class{Kind: Outside, Why: why}
		}
		return Class{Kind: Explained, By: "route " + route}
	}
}

// lensJudge is the fallbackLens of evidence's Lens and the registry it binds.
type lensJudge struct {
	lens   *evidence.Lens
	ledger *obligations.Ledger
}

func (l lensJudge) cliRecorded(args []string, stdin *Measure) bool {
	return l.lens.CLIRecorded(args, stdin)
}

func (l lensJudge) httpRecorded(method, target string, body *Measure) bool {
	return l.lens.HTTPRecorded(method, target, body)
}

func (l lensJudge) cliExplained(args []string) string { return l.lens.CLIExplained(args) }

func (l lensJudge) httpExplained(method, target string) (string, string) {
	return l.lens.HTTPExplained(method, target)
}

func (l lensJudge) gains(uncovered map[string]bool, probes []fallbackProbe) map[string][]string {
	var clis []evidence.CLIProbe
	var https []evidence.HTTPProbe
	for _, p := range probes {
		if p.http {
			https = append(https, evidence.HTTPProbe{Name: p.name, Method: p.method, Target: p.target})
		} else {
			clis = append(clis, evidence.CLIProbe{Name: p.name, Args: p.args})
		}
	}
	return l.lens.Gains(l.ledger, uncovered, clis, https)
}

// fallbackLens is the judge of the World's fallbacks.
func (w *World) fallbackLens() fallbackLens { return lensJudge{w.lens, w.ledger} }
