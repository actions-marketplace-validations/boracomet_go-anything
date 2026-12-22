package standing

// What stops `app lift`: the standing of the repository's obligations, once the human decisions
// are counted (rust-anything's `standing/mod.rs`). The registry says what the original offers,
// the evidence says what the recorded cases exercise, and this says what is left for a person to
// decide.
//
// Four things block, with no exception for language or app shape:
//  1. an obligation with no recorded case that nobody has waived (`waive`);
//  2. a family whose state is not `complete` and that no up-to-date attestation covers
//     (`attest`): what the registry cannot see, a person signs for;
//  3. an expected file of a recorded case that holds a `...` line wildcard, or that could not be
//     opened to find out;
//  4. an entry of the fallback journal that nothing explains.
//
// Each decision is an ADR in `go/DECISIONS.md` and an entry in `go/obligations-decisions.toml`.
// The dangerous direction is a false "nothing blocks": an attestation goes stale as soon as the
// family's fingerprint changes, a waived wildcard is recognised by its content, and what cannot
// be read stays blocking.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// StandingSchema is the version of the standing format.
const StandingSchema = "go-anything/standing@1"

// shown is the number of items shown per group in the text; the JSON lists them all.
const shown = 50

// ListsThemAll is the ending LiftBlockers puts on each of its lines (after `obligations <repo> `).
// A reader that must recognise such a line looks for this text instead of copying another.
const ListsThemAll = "--check` lists them all"

// citedMax is the number of ids citedMax per blocker line of `lift`.
const citedMax = 10

// Standing is the standing of a repository's obligations.
type Standing struct {
	Schema   string    `json:"schema"`
	Language core.Lang `json:"language"`
	// Blocking is what stops `app lift`.
	Blocking Blocking `json:"blocking"`
	// Waived are the items a decision waives, with its ADR.
	Waived []WaivedItem `json:"waived"`
	// Attested are the families whose attestation is up to date.
	Attested []AttestedFamily `json:"attested"`
	// Notes say what a decision names that no longer exists, or that no longer needs a waiver.
	Notes []string `json:"notes"`
}

// Blocking is the four groups of what blocks.
type Blocking struct {
	Uncovered []Uncovered        `json:"uncovered"`
	Families  []UnattestedFamily `json:"families"`
	Wildcards []WildcardItem     `json:"wildcards"`
	// Fallbacks are what the front door handed back to the original and nothing explains.
	Fallbacks []FallbackBlock `json:"fallbacks"`
}

// Uncovered is an obligation with no recorded case.
type Uncovered struct {
	ID     string             `json:"id"`
	Family obligations.Family `json:"family"`
	// Note is why the rules bound nothing, when a rule looked.
	Note *string `json:"note,omitempty"`
	// Candidate is an `--inputs` line that would record a case.
	Candidate *string `json:"candidate,omitempty"`
}

// UnattestedFamily is a family that is not `complete` and that no up-to-date attestation covers.
type UnattestedFamily struct {
	Family      obligations.Family       `json:"family"`
	State       obligations.Completeness `json:"state"`
	Obligations int                      `json:"obligations"`
	// Unlisted are the sites the registry could not enumerate.
	Unlisted int `json:"unlisted"`
	// Reason is why the family is not complete, according to the registry.
	Reason *string `json:"reason,omitempty"`
	// Stale is the attestation that no longer matches the registry, when there is one.
	Stale *StaleAttestation `json:"stale,omitempty"`
}

// StaleAttestation is what a stale attestation said about the family.
type StaleAttestation struct {
	ADR         string                   `json:"adr"`
	State       obligations.Completeness `json:"state"`
	Obligations int                      `json:"obligations"`
	Unlisted    int                      `json:"unlisted"`
}

// WildcardItem is an expected file with a line wildcard, or that could not be opened.
type WildcardItem struct {
	ID    string `json:"id"`
	Case  string `json:"case"`
	Field string `json:"field"`
	// Unread is why the file is not opened: such an item cannot be waived.
	Unread *string `json:"unread,omitempty"`
}

// FallbackBlock is an entry of the fallback journal that neither a recorded case nor the registry
// explains.
type FallbackBlock struct {
	ID string `json:"id"`
	// Kind is `cli`, `http`, `skipped` or `truncated` (for the last two, only the size is known).
	Kind string `json:"kind"`
	// Entry is the command line or the request.
	Entry  string `json:"entry"`
	Status *int   `json:"status,omitempty"`
	// Why is why the registry does not explain it.
	Why string `json:"why"`
}

// WaivedItem is an item a decision waives.
type WaivedItem struct {
	ID     string `json:"id"`
	ADR    string `json:"adr"`
	Reason string `json:"reason"`
}

// AttestedFamily is a family whose attestation is up to date.
type AttestedFamily struct {
	Family      obligations.Family       `json:"family"`
	ADR         string                   `json:"adr"`
	State       obligations.Completeness `json:"state"`
	Obligations int                      `json:"obligations"`
	Unlisted    int                      `json:"unlisted"`
}

// BlockingCount is how many items block.
func (s *Standing) BlockingCount() int {
	b := s.Blocking
	return len(b.Uncovered) + len(b.Families) + len(b.Wildcards) + len(b.Fallbacks)
}

// Blocks says whether anything stops `app lift`.
func (s *Standing) Blocks() bool { return s.BlockingCount() > 0 }

// Check reads the repository repo and says what stops `app lift` in it. A bad decisions or
// bindings file is an error: no decision is applied on a file that cannot be read.
func Check(repo string) (*Standing, error) {
	if err := NoSource(repo); err != nil {
		return nil, err
	}
	w, err := LoadWorld(repo)
	if err != nil {
		return nil, err
	}
	return w.standing(), nil
}

// CheckAndBound is Check, with the ids a person closed by hand in the bindings file.
func CheckAndBound(repo string) (*Standing, []string, error) {
	if err := NoSource(repo); err != nil {
		return nil, nil, err
	}
	w, err := LoadWorld(repo)
	if err != nil {
		return nil, nil, err
	}
	bound := []string{}
	for _, e := range w.evidence.Entries {
		if e.State == evidence.LinkDeclared {
			bound = append(bound, e.ID)
		}
	}
	return w.standing(), bound, nil
}

func waivedItem(id string, w *WaiveDecision) WaivedItem {
	return WaivedItem{ID: id, ADR: w.ADR, Reason: w.Reason}
}

func (w *World) standing() *Standing {
	waived := w.decisions.Waived()
	s := &Standing{Schema: StandingSchema, Language: w.ledger.Language,
		Blocking: Blocking{Uncovered: []Uncovered{}, Families: []UnattestedFamily{}, Wildcards: []WildcardItem{}, Fallbacks: []FallbackBlock{}},
		Waived:   []WaivedItem{}, Attested: []AttestedFamily{}, Notes: []string{}}
	for _, e := range w.evidence.Uncovered() {
		if d, ok := waived[e.ID]; ok {
			s.Waived = append(s.Waived, waivedItem(e.ID, d))
			continue
		}
		s.Blocking.Uncovered = append(s.Blocking.Uncovered, Uncovered{ID: e.ID, Family: e.Family, Note: e.Note, Candidate: e.Candidate})
	}
	for _, f := range w.wildcards {
		item := WildcardItem{ID: f.ID, Case: f.Case, Field: f.Field, Unread: f.Unread}
		if d, ok := waived[f.ID]; ok && f.Unread == nil {
			s.Waived = append(s.Waived, waivedItem(f.ID, d))
		} else {
			s.Blocking.Wildcards = append(s.Blocking.Wildcards, item)
		}
	}
	if line := w.ledger.Scope.Line(); line != "" {
		// First, so a clear standing is never read as the whole repository's.
		s.Notes = append(s.Notes, obligations.SourceFile+" limits the registry to part of the repository. "+line)
	}
	s.Notes = append(s.Notes, w.waiverNotes(waived)...)
	for _, j := range w.fallbacks {
		f := fallbackFacts(j)
		switch j.Class.Kind {
		case Outside:
			if d, ok := waived[f.id]; ok {
				s.Waived = append(s.Waived, waivedItem(f.id, d))
			} else {
				s.Blocking.Fallbacks = append(s.Blocking.Fallbacks, FallbackBlock{ID: f.id, Kind: f.kind, Entry: f.summary, Status: f.status, Why: j.Class.Why})
			}
		case Explained:
			s.Notes = append(s.Notes, fmt.Sprintf("`%s` (%s) is explained by the registry now (%s): it no longer blocks", f.id, f.summary, j.Class.By))
		case Recorded:
			s.Notes = append(s.Notes, fmt.Sprintf("`%s` (%s) has a recorded case now: it no longer blocks", f.id, f.summary))
		}
	}
	for _, report := range w.ledger.Families {
		family := report.Family
		latest := w.decisions.Attestation(family)
		if report.Completeness == obligations.Complete {
			if latest != nil {
				s.Notes = append(s.Notes, fmt.Sprintf("%s is complete now: its attestation (%s) is no longer needed", family.Label(), latest.ADR))
			}
			continue
		}
		now := w.Snapshot(family)
		if now == nil {
			continue
		}
		if latest != nil && latest.Fingerprint == now.Fingerprint {
			s.Attested = append(s.Attested, AttestedFamily{Family: family, ADR: latest.ADR, State: latest.State, Obligations: latest.Obligations, Unlisted: latest.Unlisted})
			continue
		}
		u := UnattestedFamily{Family: family, State: now.State, Obligations: now.Obligations, Unlisted: now.Unlisted, Reason: now.Reason}
		if latest != nil {
			u.Stale = &StaleAttestation{ADR: latest.ADR, State: latest.State, Obligations: latest.Obligations, Unlisted: latest.Unlisted}
		}
		s.Blocking.Families = append(s.Blocking.Families, u)
	}
	return s
}

// waiverNotes are the waived ids that no longer waive anything: the obligation has a case, or no
// longer exists.
func (w *World) waiverNotes(waived map[string]*WaiveDecision) []string {
	blocking := w.waivable()
	known := map[string]bool{}
	for _, o := range w.ledger.Obligations {
		known[o.ID] = true
	}
	stored := map[string]bool{}
	for _, j := range w.fallbacks {
		stored[fallbackFacts(j).id] = true
	}
	var notes []string
	for _, id := range sortedKeys(waived) {
		d := waived[id]
		if blocking[id] {
			continue
		}
		switch {
		case stored[id]:
			notes = append(notes, fmt.Sprintf("`%s` is waived (%s) but a recorded case or the registry explains it now: the waiver holds nothing", id, d.ADR))
		case strings.HasPrefix(id, "fallback:"):
			notes = append(notes, fmt.Sprintf("`%s` is waived (%s) but is no longer in %s: the waiver holds nothing", id, d.ADR, FallbacksFile))
		case known[id]:
			notes = append(notes, fmt.Sprintf("`%s` is waived (%s) but has a recorded case now: the waiver holds nothing", id, d.ADR))
		default:
			notes = append(notes, fmt.Sprintf("`%s` is waived (%s) but is no longer in the ledger or the recorded cases: the waiver holds nothing", id, d.ADR))
		}
	}
	return notes
}

func isUnreadableKind(kind string) bool { return kind == "skipped" || kind == "truncated" }

func pluralN(n int, noun string) string {
	switch {
	case n == 1:
		return "1 " + noun
	case noun == "family":
		return fmt.Sprintf("%d families", n)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

// byFamily is `export 3, flag 1`: the count per family, in the registry's order.
func byFamily(families []obligations.Family) string {
	counts := map[obligations.Family]int{}
	for _, f := range families {
		counts[f]++
	}
	var keys []obligations.Family
	for f := range counts {
		keys = append(keys, f)
	}
	sort.Slice(keys, func(i, j int) bool { return familyRank(keys[i]) < familyRank(keys[j]) })
	parts := make([]string, len(keys))
	for i, f := range keys {
		parts[i] = fmt.Sprintf("%s %d", f.Label(), counts[f])
	}
	return strings.Join(parts, ", ")
}

func familyRank(f obligations.Family) int {
	for i, x := range obligations.Families {
		if x == f {
			return i
		}
	}
	return len(obligations.Families)
}

func (b Blocking) ids(f func(i int) string, n int) []string {
	out := make([]string, 0, citedMax)
	for i := 0; i < n && i < citedMax; i++ {
		out = append(out, f(i))
	}
	return out
}

func more(total, shownN int) string {
	if total > shownN {
		return fmt.Sprintf(" and %d more", total-shownN)
	}
	return ""
}

// LiftBlockers are the sentences `app lift` adds to its blockers: one per group, with the command
// that unblocks. repo is the repository as the person names it, to copy the commands.
func LiftBlockers(s *Standing, repo string) []string {
	var out []string
	b := s.Blocking
	look := fmt.Sprintf("`%s obligations %s %s", core.Name, repo, ListsThemAll)
	if len(b.Uncovered) > 0 {
		fams := make([]obligations.Family, len(b.Uncovered))
		for i, u := range b.Uncovered {
			fams[i] = u.Family
		}
		ids := b.ids(func(i int) string { return b.Uncovered[i].ID }, len(b.Uncovered))
		out = append(out, fmt.Sprintf("%s no recorded case exercises: %s (%s%s): record a case for each, name the case that does in %s, or `%s obligations waive <id>... --reason \"<why>\" --repo %s` (an id or a pattern such as 'flag:*'); %s",
			pluralN(len(b.Uncovered), "obligation"), byFamily(fams), strings.Join(ids, ", "), more(len(b.Uncovered), citedMax),
			evidence.BindingsFile, core.Name, repo, look))
	}
	if len(b.Families) > 0 {
		names := make([]string, len(b.Families))
		stale := 0
		for i, f := range b.Families {
			names[i] = f.Family.Label()
			if f.Stale != nil {
				stale++
			}
		}
		why := ""
		if stale > 0 {
			why = fmt.Sprintf(", %d with an attestation that no longer matches", stale)
		}
		out = append(out, fmt.Sprintf("%s the ledger cannot prove complete and nobody attested%s: `%s obligations attest %s --reason \"<why>\" --repo %s`; %s",
			pluralN(len(b.Families), "family"), why, core.Name, strings.Join(names, " "), repo, look))
	}
	if len(b.Wildcards) > 0 {
		ids := b.ids(func(i int) string { return b.Wildcards[i].ID }, len(b.Wildcards))
		unread := 0
		for _, w := range b.Wildcards {
			if w.Unread != nil {
				unread++
			}
		}
		tail := ""
		if unread > 0 {
			tail = fmt.Sprintf(" (%d of them could not be opened: fix the file, they cannot be waived)", unread)
		}
		out = append(out, fmt.Sprintf("%s in the recorded expected output hold a `...` line that matches any number of lines, or could not be read: %s%s%s; `%s obligations waive <id> --reason \"<why>\" --repo %s`; %s",
			pluralN(len(b.Wildcards), "file"), strings.Join(ids, ", "), more(len(b.Wildcards), citedMax), tail, core.Name, repo, look))
	}
	if len(b.Fallbacks) > 0 {
		ids := b.ids(func(i int) string { return b.Fallbacks[i].ID }, len(b.Fallbacks))
		unreadable := ""
		for _, f := range b.Fallbacks {
			if isUnreadableKind(f.Kind) {
				unreadable = "; a `skipped` or `truncated` one cannot be recorded, only its size is known: run again with a fresh journal, or waive it"
				break
			}
		}
		out = append(out, fmt.Sprintf("%s the front door handed back to the original that no recorded case or registry entry explains: %s%s; `%s obligations fallbacks <journal> --repo %s --inputs <file>` then `%s app record --inputs <file>`, or `%s obligations waive <id> --reason \"<why>\" --repo %s`; %s%s",
			pluralN(len(b.Fallbacks), "fallback"), strings.Join(ids, ", "), more(len(b.Fallbacks), citedMax), core.Name, repo, core.Name, core.Name, repo, look, unreadable))
	}
	return out
}

func moreLine(b *strings.Builder, total int) {
	if total > shown {
		fmt.Fprintf(b, "  ... and %d more (see --json)\n", total-shown)
	}
}

// Text is the standing for a human: per group the count per family and the first items, the
// command that unblocks, then what is waived and attested.
func Text(s *Standing) string {
	var out strings.Builder
	b := s.Blocking
	if s.Blocks() {
		fmt.Fprintf(&out, "Standing of the original's obligations (%s): %d block `app lift`.\n\n", s.Language.DisplayName(), s.BlockingCount())
	} else {
		fmt.Fprintf(&out, "Standing of the original's obligations (%s): nothing blocks `app lift`.\n\n", s.Language.DisplayName())
	}
	if len(b.Uncovered) > 0 {
		fams := make([]obligations.Family, len(b.Uncovered))
		for i, u := range b.Uncovered {
			fams[i] = u.Family
		}
		fmt.Fprintf(&out, "Obligations with no recorded case: %d (%s)\n", len(b.Uncovered), byFamily(fams))
		for i, u := range b.Uncovered {
			if i == shown {
				break
			}
			if u.Note != nil {
				fmt.Fprintf(&out, "  %s  %s\n", u.ID, *u.Note)
			} else {
				fmt.Fprintf(&out, "  %s\n", u.ID)
			}
			if u.Candidate != nil {
				fmt.Fprintf(&out, "      to record it: %s\n", *u.Candidate)
			}
		}
		moreLine(&out, len(b.Uncovered))
		fmt.Fprintf(&out, "  Record a case for each, name the case that exercises it in %s\n  (`[[bind]]` with `obligation`, `cases` and `reason`), or decide it is not worth one\n  (an id or a pattern such as 'flag:*'):\n    %s obligations waive <id>... --reason \"<why>\"\n\n", evidence.BindingsFile, core.Name)
	}
	if len(b.Families) > 0 {
		fmt.Fprintf(&out, "Families nobody has attested: %d\n", len(b.Families))
		for _, f := range b.Families {
			line := fmt.Sprintf("  %-10s  %-10s  %d listed, %d not listed", f.Family.Label(), f.State.Label(), f.Obligations, f.Unlisted)
			if f.Stale != nil {
				line += fmt.Sprintf("; attested under %s when it had %d listed and %d not listed (%s), so the attestation no longer holds",
					f.Stale.ADR, f.Stale.Obligations, f.Stale.Unlisted, f.Stale.State.Label())
			}
			fmt.Fprintln(&out, line)
			if f.Reason != nil {
				fmt.Fprintf(&out, "  %-10s  %s\n", "", *f.Reason)
			}
		}
		names := make([]string, len(b.Families))
		for i, f := range b.Families {
			names[i] = f.Family.Label()
		}
		fmt.Fprintf(&out, "  A person signs what the ledger cannot see:\n    %s obligations attest %s --reason \"<why>\"\n\n", core.Name, strings.Join(names, " "))
	}
	if len(b.Wildcards) > 0 {
		fmt.Fprintf(&out, "Expected files with a `...` line (any number of lines) or that could not be opened: %d\n", len(b.Wildcards))
		for i, w := range b.Wildcards {
			if i == shown {
				break
			}
			if w.Unread != nil {
				fmt.Fprintf(&out, "  %s  not read: %s\n", w.ID, *w.Unread)
			} else {
				fmt.Fprintf(&out, "  %s  (%s, %s)\n", w.ID, w.Case, w.Field)
			}
		}
		moreLine(&out, len(b.Wildcards))
		fmt.Fprintf(&out, "  A `...` line makes the file accept any output between its neighbours:\n    %s obligations waive <id>... --reason \"<why>\"\n  A file that could not be opened is fixed, not waived.\n\n", core.Name)
	}
	if len(b.Fallbacks) > 0 {
		fmt.Fprintf(&out, "Fallbacks to the original that nothing explains: %d\n", len(b.Fallbacks))
		for i, f := range b.Fallbacks {
			if i == shown {
				break
			}
			status := ""
			if f.Status != nil {
				status = fmt.Sprintf(" -> %d", *f.Status)
			}
			fmt.Fprintf(&out, "  %s  %s%s\n", f.ID, f.Entry, status)
			fmt.Fprintf(&out, "      %s\n", f.Why)
		}
		moreLine(&out, len(b.Fallbacks))
		fmt.Fprintf(&out, "  Record each as a case, then record it:\n    %s obligations fallbacks <journal>... --inputs <file>\n    %s app record --inputs <file>\n  or decide it is not worth one:\n    %s obligations waive <id>... --reason \"<why>\"\n\n", core.Name, core.Name, core.Name)
		for _, f := range b.Fallbacks {
			if isUnreadableKind(f.Kind) {
				out.WriteString("  A `skipped` or `truncated` one has only a size to go by, so it cannot be recorded:\n    run again with a fresh journal, or waive it\n\n")
				break
			}
		}
	}
	if len(s.Waived) > 0 {
		fmt.Fprintf(&out, "Waived: %d\n", len(s.Waived))
		for i, w := range s.Waived {
			if i == shown {
				break
			}
			fmt.Fprintf(&out, "  %s  %s  %s\n", w.ID, w.ADR, w.Reason)
		}
		moreLine(&out, len(s.Waived))
	}
	if len(s.Attested) > 0 {
		fmt.Fprintf(&out, "Attested: %d\n", len(s.Attested))
		for _, a := range s.Attested {
			fmt.Fprintf(&out, "  %-10s  %s  %d listed, %d not listed (%s)\n", a.Family.Label(), a.ADR, a.Obligations, a.Unlisted, a.State.Label())
		}
	}
	if len(s.Notes) > 0 {
		out.WriteString("\nNotes:\n")
		for i, n := range s.Notes {
			if i == shown {
				break
			}
			fmt.Fprintf(&out, "  %s\n", n)
		}
		moreLine(&out, len(s.Notes))
	}
	return out.String()
}
