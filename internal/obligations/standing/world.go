package standing

// The World: everything that must be read to judge a repository, read once (rust-anything's
// `standing/mod.rs` `World` and `Snapshot`). `waive`, `attest` and the standing read it.

import (
	"fmt"
	"sort"
	"strings"

	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/walk"
)

// World is everything that must be read to judge a repository, read once.
type World struct {
	root      string
	ledger    *obligations.Ledger
	evidence  *evidence.Evidence
	wildcards []Found
	decisions *Decisions
	// lens holds the rules that bind a case, to judge an entry of the fallback journal.
	lens *evidence.Lens
	// fallbacks are the entries stored in `go/obligations-fallbacks.jsonl`, judged today.
	fallbacks []JudgedFallback
}

// LoadWorld reads the repository repo: the decisions first (a bad file is an error before any
// computation), then the registry with the detected language, the evidence and the cases. The
// language is never forced: `lift` does not force it either.
func LoadWorld(repo string) (*World, error) {
	root, err := walk.ResolveRoot(repo)
	if err != nil {
		return nil, err
	}
	decisions, err := ReadDecisions(root)
	if err != nil {
		return nil, err
	}
	ledger, err := obligations.Build(root, obligations.Options{})
	if err != nil {
		return nil, err
	}
	ev, err := evidence.Compute(root, ledger)
	if err != nil {
		return nil, err
	}
	sources, err := evidence.ReadSources(root)
	if err != nil {
		return nil, err
	}
	wildcards := scanWildcards(root, sources)
	// The stored file is read strictly: a fault is an error, never "nothing blocks".
	stored, err := storedFallbacks(root)
	if err != nil {
		return nil, err
	}
	lens, err := evidence.LoadLens(root, ledger)
	if err != nil {
		return nil, err
	}
	fallbacks := judgeFallbacks(lensJudge{lens, ledger}, nil, stored, false)
	return &World{
		root:      root,
		ledger:    ledger,
		evidence:  ev,
		wildcards: wildcards,
		decisions: decisions,
		lens:      lens,
		fallbacks: fallbacks,
	}, nil
}

// Root is the resolved repository.
func (w *World) Root() string { return w.root }

// Ledger is the registry that was read.
func (w *World) Ledger() *obligations.Ledger { return w.ledger }

// Evidence is what the recorded cases exercise.
func (w *World) Evidence() *evidence.Evidence { return w.evidence }

// Wildcards are the expected files with a `...` line, or that could not be opened.
func (w *World) Wildcards() []Found { return w.wildcards }

// Decisions are the decisions of the file.
func (w *World) Decisions() *Decisions { return w.decisions }

// Lens holds the rules that bind a case.
func (w *World) Lens() *evidence.Lens { return w.lens }

// Fallbacks are the judged entries of the fallback journal.
func (w *World) Fallbacks() []JudgedFallback { return w.fallbacks }

// uncovered are the ids of the obligations without a case.
func (w *World) uncovered() map[string]bool {
	out := map[string]bool{}
	for _, e := range w.evidence.Uncovered() {
		out[e.ID] = true
	}
	return out
}

// Snapshot is the state of a family at the moment it is looked at.
type Snapshot struct {
	Family      obligations.Family
	State       obligations.Completeness
	Obligations int
	Unlisted    int
	Reason      *string
	// Fingerprint hashes the state, the sorted obligation ids and the unenumerated sites without
	// their line number: shifting the lines of the source does not change it.
	Fingerprint string
}

// Snapshot is what the family is today, to attest it or to judge the attestation; nil when the
// ledger has no such family.
func (w *World) Snapshot(family obligations.Family) *Snapshot {
	var report *obligations.FamilyReport
	for i := range w.ledger.Families {
		if w.ledger.Families[i].Family == family {
			report = &w.ledger.Families[i]
			break
		}
	}
	if report == nil {
		return nil
	}
	// The id and its `detail` (alias of a flag, handler of a route...): changing an alias changes
	// what the person read, so the fingerprint. No detector puts a line number there, and the
	// family's `reason` cites the first site (`first at f:12`), which would move with the lines:
	// it stays out of the fingerprint.
	type idDetail struct{ id, detail string }
	var ids []idDetail
	for _, o := range w.ledger.Obligations {
		if o.Family != family {
			continue
		}
		detail := ""
		if o.Detail != nil {
			detail = strings.NewReplacer("\n", " ", "\r", " ", "\t", " ").Replace(*o.Detail)
		}
		ids = append(ids, idDetail{o.ID, detail})
	}
	sort.Slice(ids, func(i, j int) bool {
		if ids[i].id != ids[j].id {
			return ids[i].id < ids[j].id
		}
		return ids[i].detail < ids[j].detail
	})
	// A site without its line number: the file and the reason, with their multiplicity.
	var sites []string
	for _, u := range w.ledger.Unresolved {
		if u.Family != family {
			continue
		}
		file := u.Site
		if at := strings.LastIndex(u.Site, ":"); at >= 0 {
			file = u.Site[:at]
		}
		sites = append(sites, file+"\t"+u.Reason)
	}
	sort.Strings(sites)
	var text strings.Builder
	fmt.Fprintf(&text, "state=%s\n", report.Completeness.Label())
	for _, d := range ids {
		fmt.Fprintf(&text, "id=%s\tdetail=%s\n", d.id, d.detail)
	}
	for _, s := range sites {
		fmt.Fprintf(&text, "site=%s\n", s)
	}
	return &Snapshot{
		Family:      family,
		State:       report.Completeness,
		Obligations: len(ids),
		Unlisted:    len(sites),
		Reason:      report.Reason,
		Fingerprint: evidence.FNV16(text.String()),
	}
}

// waivable is what would block with no waiver at all, by kind: the obligations with no case, the
// wildcards that were read and the fallbacks nothing explains. A file that was not opened is not
// part of it: it cannot be waived.
func (w *World) waivable() map[string]bool {
	out := w.uncovered()
	for _, f := range w.wildcards {
		if f.Unread == nil {
			out[f.ID] = true
		}
	}
	for _, j := range w.fallbacks {
		if j.Blocks() {
			out[j.ID] = true
		}
	}
	return out
}

// Waivable is waivable, sorted.
func (w *World) Waivable() []string { return sortedKeys(w.waivable()) }
