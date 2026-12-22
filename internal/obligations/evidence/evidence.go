package evidence

// The evidence: for each obligation of the registry, the recorded cases that exercise it.
//
// Everything is read from files, nothing is run. The dangerous direction is a false "covered":
// when in doubt, the obligation stays `uncovered`, with a note that says why and a candidate
// case to record.
//
// Three states. `matched`: an automatic rule read the link in the files (its name is in
// `rule`). `declared`: a person bound cases in go/obligations-bindings.toml. `uncovered`:
// neither.
//
// The automatic rules: `cli-command`, `cli-flag`, `cli-env`, `http-route`, `http-port`,
// `unit-fn`, `unit-class`, `unit-method` and `error-message`. A case that prints help or the
// version exercises nothing. Only the files a rule uses are opened, and only if they stay under
// the root once their links are resolved; what is refused is listed.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/walk"
)

// EvidenceSchema is the version of the evidence format.
const EvidenceSchema = "go-anything/evidence@1"

// EvidenceFile is where --write puts the evidence, from the repository root.
const EvidenceFile = core.GoDir + "/OBLIGATIONS.evidence.json"

// BindingsFile is the file of declared bindings, from the repository root.
const BindingsFile = core.GoDir + "/obligations-bindings.toml"

// shownCases is the maximum number of cases cited per obligation; CaseCount gives the total.
const shownCases = 5

// shownUnresolved is how many obligations without a case the text lists (the registry's own
// limit).
const shownUnresolved = 50

// Link is the state of an obligation.
type Link string

// The states.
const (
	// LinkMatched: an automatic rule bound cases.
	LinkMatched Link = "matched"
	// LinkDeclared: a person bound cases.
	LinkDeclared Link = "declared"
	// LinkUncovered: no case bound.
	LinkUncovered Link = "uncovered"
)

// Entry is what the evidence says of one obligation.
type Entry struct {
	ID     string             `json:"id"`
	Family obligations.Family `json:"family"`
	State  Link               `json:"state"`
	// Rule is the rule that bound the cases, or `binding`.
	Rule *string `json:"rule,omitempty"`
	// Cases are at most five references, sorted: `cli:<name>`, `http:<name>`,
	// `unit:<module>:<line>`.
	Cases     []string `json:"cases"`
	CaseCount int      `json:"case_count"`
	// Note is why the obligation has no case, when a rule looked.
	Note *string `json:"note,omitempty"`
	// Candidate is an `--inputs` line that would record a case for the obligation.
	Candidate *string `json:"candidate,omitempty"`
}

// FamilyTotals counts the states of one family.
type FamilyTotals struct {
	Family    obligations.Family `json:"family"`
	Total     int                `json:"total"`
	Matched   int                `json:"matched"`
	Declared  int                `json:"declared"`
	Uncovered int                `json:"uncovered"`
}

// UnitSource is a port module that was read.
type UnitSource struct {
	Folder string `json:"folder"`
	Unit   string `json:"unit"`
	Cases  int    `json:"cases"`
}

// EvidenceSources is what was read to build the evidence.
type EvidenceSources struct {
	CLICases  int          `json:"cli_cases"`
	HTTPCases int          `json:"http_cases"`
	Units     []UnitSource `json:"units"`
	// Refused is what was not opened (`path: reason`).
	Refused []string `json:"refused,omitempty"`
}

// Evidence is the evidence of a repository.
type Evidence struct {
	Schema   string          `json:"schema"`
	Sources  EvidenceSources `json:"sources"`
	Families []FamilyTotals  `json:"families"`
	Entries  []Entry         `json:"entries"`
}

// Verdict is what a rule concludes about an obligation.
type Verdict struct {
	Rule      string // "" when no rule bound
	Cases     set
	Note      *string
	Candidate *string
}

// Matched: a rule bound these cases; there is at least one.
func Matched(rule string, cases set) Verdict { return Verdict{Rule: rule, Cases: cases} }

// Uncovered: no rule bound, with the reason and a candidate case.
func Uncovered(note string, candidate *string) Verdict {
	return Verdict{Cases: set{}, Note: &note, Candidate: candidate}
}

func (v Verdict) isMatched() bool { return v.Rule != "" && len(v.Cases) > 0 }

// FileOf is the file of an obligation: what comes before the last `:` of its site.
func FileOf(o obligations.Obligation) string {
	if i := strings.LastIndexByte(o.Site, ':'); i >= 0 {
		return o.Site[:i]
	}
	return o.Site
}

// Cite is the first three cases of a set, for a note.
func Cite(cases set) string {
	all := cases.sorted()
	shown := all
	if len(shown) > 3 {
		shown = shown[:3]
	}
	list := strings.Join(shown, ", ")
	if more := len(all) - len(shown); more > 0 {
		return fmt.Sprintf("%s (and %d more)", list, more)
	}
	return list
}

// resolve is the root once its links are resolved.
func resolve(root, what string) (string, error) {
	real, err := walk.ResolveRoot(root)
	if err != nil {
		return "", fmt.Errorf("%s %s: %w", what, root, err)
	}
	return real, nil
}

// Compute is the evidence for the obligations of `ledger` in the repository `root`
// (rust-anything's `evidence::evidence`). A missing cases folder gives zero cases, not an error;
// a faulty bindings file is an error.
func Compute(root string, ledger *obligations.Ledger) (*Evidence, error) {
	root, err := resolve(root, "finding the cases of")
	if err != nil {
		return nil, err
	}
	sources, err := ReadSources(root)
	if err != nil {
		return nil, err
	}
	ids := map[string]bool{}
	for _, o := range ledger.Obligations {
		ids[o.ID] = true
	}
	declared, err := readBindings(root, ids, sources.References(), sources.Skipped())
	if err != nil {
		return nil, err
	}
	units := newUnitIndex(sources.Units, ledger)
	units.root = root
	cli := newCLIIndex(ledger, sources.CLI)
	http := newRoutesIndex(ledger, sources.HTTP, sources.Config)

	entries := make([]Entry, 0, len(ledger.Obligations))
	for _, o := range ledger.Obligations {
		var v Verdict
		switch o.Family {
		case obligations.Export:
			v = units.export(o)
		case obligations.ErrorPath:
			v = units.error(o)
		case obligations.Command:
			v = cli.command(o)
		case obligations.Flag:
			v = cli.flag(o)
		case obligations.Route:
			v = http.route(o)
		case obligations.Env:
			v = env(cli, http, o)
		default:
			v = Uncovered("a family the evidence does not read", nil)
		}
		entries = append(entries, entry(o, v, declared[o.ID]))
	}
	families := make([]FamilyTotals, 0, len(obligations.Families))
	for _, f := range obligations.Families {
		families = append(families, totals(f, entries))
	}
	units2 := make([]UnitSource, 0, len(sources.Units))
	for _, u := range sources.Units {
		units2 = append(units2, UnitSource{Folder: u.Folder, Unit: u.Manifest.Unit, Cases: len(u.Cases)})
	}
	return &Evidence{
		Schema: EvidenceSchema,
		Sources: EvidenceSources{
			CLICases:  len(sources.CLI),
			HTTPCases: len(sources.HTTP),
			Units:     units2,
			Refused:   nilIfEmpty(sources.Refused),
		},
		Families: families,
		Entries:  entries,
	}, nil
}

// env: an environment variable is read in the CLI cases; `PORT` also in the server's.
func env(cli *cliIndex, http *routesIndex, o obligations.Obligation) Verdict {
	fromCLI := cli.env(o)
	if o.Name != "PORT" {
		return fromCLI
	}
	fromHTTP := http.portVerdict(o)
	switch {
	case fromCLI.isMatched() && fromHTTP.isMatched():
		cases := set{}
		for c := range fromCLI.Cases {
			cases[c] = true
		}
		for c := range fromHTTP.Cases {
			cases[c] = true
		}
		return Verdict{Rule: fromCLI.Rule, Cases: cases}
	case fromCLI.isMatched():
		return fromCLI
	case fromHTTP.isMatched():
		return fromHTTP
	}
	return Uncovered(deref(fromCLI.Note)+"; "+deref(fromHTTP.Note), fromCLI.Candidate)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func entry(o obligations.Obligation, v Verdict, declared set) Entry {
	var state Link
	var rule, note, candidate *string
	cases := set{}
	switch {
	case v.isMatched():
		for c := range v.Cases {
			cases[c] = true
		}
		for c := range declared {
			cases[c] = true
		}
		state, rule = LinkMatched, strPtr(v.Rule)
	case declared != nil:
		for c := range declared {
			cases[c] = true
		}
		state, rule = LinkDeclared, strPtr("binding")
	default:
		state, note, candidate = LinkUncovered, v.Note, v.Candidate
	}
	all := cases.sorted()
	shown := all
	if len(shown) > shownCases {
		shown = shown[:shownCases]
	}
	return Entry{
		ID: o.ID, Family: o.Family, State: state, Rule: rule,
		Cases: shown, CaseCount: len(all), Note: note, Candidate: candidate,
	}
}

func totals(family obligations.Family, entries []Entry) FamilyTotals {
	t := FamilyTotals{Family: family}
	for _, e := range entries {
		if e.Family != family {
			continue
		}
		switch e.State {
		case LinkMatched:
			t.Matched++
		case LinkDeclared:
			t.Declared++
		case LinkUncovered:
			t.Uncovered++
		}
	}
	t.Total = t.Matched + t.Declared + t.Uncovered
	return t
}

// JSON is the evidence as --json and --write print it: indented, markup not escaped, one final
// newline.
func (e *Evidence) JSON() ([]byte, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(e); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// WriteEvidence writes the evidence to go/OBLIGATIONS.evidence.json of the repository `root`
// and returns the path written.
func WriteEvidence(root string, e *Evidence) (string, error) {
	root, err := resolve(root, "finding")
	if err != nil {
		return "", err
	}
	data, err := e.JSON()
	if err != nil {
		return "", err
	}
	if err := WriteInRepo(root, EvidenceFile, string(data)); err != nil {
		return "", err
	}
	return filepath.Join(root, filepath.FromSlash(EvidenceFile)), nil
}

// Uncovered is the obligations without a case, in the registry's order.
func (e *Evidence) Uncovered() []Entry {
	var out []Entry
	for _, x := range e.Entries {
		if x.State == LinkUncovered {
			out = append(out, x)
		}
	}
	return out
}

// Text is the report for a human: one line per family, then the obligations without a case
// with their note and their candidate case.
func Text(e *Evidence) string {
	var b strings.Builder
	s := e.Sources
	plural := "s"
	if len(s.Units) == 1 {
		plural = ""
	}
	fmt.Fprintf(&b, "Recorded cases for the obligations (%d CLI, %d HTTP, %d unit module%s)\n\n", s.CLICases, s.HTTPCases, len(s.Units), plural)
	for _, f := range e.Families {
		if f.Total == 0 {
			continue
		}
		fmt.Fprintf(&b, "%-10s  %d matched / %d declared / %d uncovered of %d\n", f.Family.Label(), f.Matched, f.Declared, f.Uncovered, f.Total)
	}
	if len(s.Refused) > 0 {
		b.WriteString("\nNot read (left out of the cases above):\n")
		for _, r := range s.Refused {
			fmt.Fprintf(&b, "  %s\n", r)
		}
	}
	uncovered := e.Uncovered()
	if len(uncovered) > 0 {
		b.WriteString("\nWithout a recorded case:\n")
		for i, x := range uncovered {
			if i == shownUnresolved {
				break
			}
			fmt.Fprintf(&b, "  %s\n", x.ID)
			if x.Note != nil {
				fmt.Fprintf(&b, "    %s\n", *x.Note)
			}
			if x.Candidate != nil {
				fmt.Fprintf(&b, "    candidate: %s\n", *x.Candidate)
			}
		}
		if more := len(uncovered) - shownUnresolved; more > 0 {
			fmt.Fprintf(&b, "  ... and %d more (see --json)\n", more)
		}
	}
	fmt.Fprintf(&b, "\n%d of %d obligations have no recorded case\n", len(uncovered), len(e.Entries))
	return b.String()
}

// AfterRecord is the block `app record` prints after a recording: how many obligations have no
// case, the first ones, and where to find the candidates. One note line when the registry or the
// bindings cannot be read: the recording is still a success.
func AfterRecord(repo string) string {
	const first = 10
	ledger, err := obligations.Build(repo, obligations.Options{})
	var ev *Evidence
	if err == nil {
		ev, err = Compute(repo, ledger)
	}
	if err != nil {
		why, _, _ := strings.Cut(err.Error(), "\n")
		return fmt.Sprintf("Obligations without a recorded case: not checked (%s)\n", why)
	}
	uncovered := ev.Uncovered()
	var b strings.Builder
	fmt.Fprintf(&b, "Obligations without a recorded case: %d of %d\n", len(uncovered), len(ev.Entries))
	if len(uncovered) == 0 {
		return b.String()
	}
	for i, x := range uncovered {
		if i == first {
			break
		}
		fmt.Fprintf(&b, "  %s\n", x.ID)
	}
	if len(uncovered) > first {
		fmt.Fprintf(&b, "  ... and %d more\n", len(uncovered)-first)
	}
	fmt.Fprintf(&b, "run `%s obligations --evidence` for candidates\n", core.Name)
	return b.String()
}

func nilIfEmpty(s []string) []string {
	if len(s) == 0 {
		return nil
	}
	return s
}
