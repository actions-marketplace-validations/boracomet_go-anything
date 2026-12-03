package standing

// `obligations fallbacks`: what the generated front door handed back to the original while it
// was in use. The recorded cases say what the person thought to try; the journal says what the
// application really received, and what the Go could not do alone.
//
// The dangerous direction is a false "covered": an entry is declared recorded or explained only
// if the rule that links the cases says so, with equal arguments, path and content, and when in
// doubt it is outside. Outside, it blocks `app lift` until a person has either recorded it
// (`app record --inputs`) or waived it (`waive`).
//
// The journal is read like the decisions: strictly, all faults at once with `file:line`, and
// nothing is applied if there is one.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

const (
	// FallbacksFile is where `--write` stores the entries outside the registry, from the
	// repository root.
	FallbacksFile = core.GoDir + "/obligations-fallbacks.jsonl"
	// FallbacksSchema is the version of the report format.
	FallbacksSchema = "go-anything/fallbacks@1"
	// maxJournal: a journal bigger than this is not read: the front door never writes that much.
	maxJournal int64 = 16 * 1024 * 1024
	// fallbacksShown is the number of items shown per group in the text; the JSON lists them all.
	fallbacksShown = 50
	// WrittenWarning is what the person must know about what the command just wrote.
	WrittenWarning = "these files hold command lines and query strings as typed: review them before committing"
)

// FallbacksOptions is what the command reads and writes.
type FallbacksOptions struct {
	Repo     string
	Journals []string
	// Write stores the entries outside the registry in go/obligations-fallbacks.jsonl.
	Write bool
	// Inputs, when not "", is the file the `app record --inputs` lines are written to, for the
	// outside entries and the candidates.
	Inputs string
}

// FallbackItem is an entry of the journal, as the report shows it.
type FallbackItem struct {
	ID string `json:"id"`
	// Entry is the command line or the request.
	Entry  string  `json:"entry"`
	Status *uint16 `json:"status,omitempty"`
	Lossy  bool    `json:"lossy,omitempty"`
	// Note says why the registry does not read it (outside), or what reads it (candidate).
	Note string `json:"note"`
	// Covers are the obligations without a case that a case of this entry would move to matched.
	Covers []string `json:"covers,omitempty"`
	// Waived is the ADR that waives it, when it is waived.
	Waived *string `json:"waived,omitempty"`
}

// ByHand is a written line whose stdin or body is missing: the journal keeps only its length.
type ByHand struct {
	ID   string `json:"id"`
	Todo string `json:"todo"`
}

// NotWritten is an entry that could not be written to the `--inputs` file.
type NotWritten struct {
	ID  string `json:"id"`
	Why string `json:"why"`
}

// InputsOut is what `--inputs` did.
type InputsOut struct {
	// Path is the file created; absent when there was nothing to put in it and no file was
	// created.
	Path       *string      `json:"path,omitempty"`
	Written    int          `json:"written"`
	ByHand     []ByHand     `json:"by_hand"`
	NotWritten []NotWritten `json:"not_written"`
}

// StoredOut is what `--write` did.
type StoredOut struct {
	Path  string `json:"path"`
	Total int    `json:"total"`
	Added int    `json:"added"`
}

// FallbacksReport is the report of `obligations fallbacks`.
type FallbacksReport struct {
	Schema string `json:"schema"`
	// Kind is `cli` or `http`.
	Kind     string `json:"kind"`
	Journals int    `json:"journals"`
	// Lines are the entry lines read, duplicates included; Distinct the distinct entries.
	Lines    int `json:"lines"`
	Distinct int `json:"distinct"`
	// Skipped are the lines too long to be written: only their size is known.
	Skipped  int      `json:"skipped"`
	Warnings []string `json:"warnings"`
	// Refused by the original: counted, they do not block.
	Refused  int `json:"refused"`
	Recorded int `json:"recorded"`
	// Explained by the registry and moving no obligation to matched.
	Explained  int            `json:"explained"`
	Candidates []FallbackItem `json:"candidates"`
	Outside    []FallbackItem `json:"outside"`
	Inputs     *InputsOut     `json:"inputs,omitempty"`
	Stored     *StoredOut     `json:"stored,omitempty"`
}

// bullets are the faults, one per line.
func bullets(faults []string) string {
	lines := make([]string, len(faults))
	for i, f := range faults {
		lines[i] = "  - " + f
	}
	return strings.Join(lines, "\n")
}

// appKind is the kind of the application in the repository root, read from the front door's
// state under the repository's file guard. Without a front door there is nothing to journal.
func appKind(root string) (AppKind, error) {
	rel := AppDir + "/" + StateFile
	opened := evidence.Open(root, rel)
	switch {
	case opened.IsRefused():
		return 0, fmt.Errorf("%s is not opened: %s", rel, opened.Refused)
	case !opened.IsText():
		return 0, fmt.Errorf("%s does not exist: run `go-anything app front-door` first", rel)
	}
	var state doorState
	if err := json.Unmarshal([]byte(opened.Text), &state); err != nil {
		return 0, fmt.Errorf("parsing %s: %v", rel, err)
	}
	for _, missing := range []struct {
		name string
		gone bool
	}{{"schema", state.Schema == nil}, {"name", state.Name == nil}, {"commands", state.Commands == nil}} {
		if missing.gone {
			return 0, fmt.Errorf("parsing %s: missing field `%s`", rel, missing.name)
		}
	}
	return state.Kind, nil
}

// storedFallbacks are the entries stored by `--write`, one per identity. Absent gives no entry;
// a file that does not open or that is wrong is an error that lists its faults: what cannot be
// read does not count as "nothing to block".
func storedFallbacks(root string) ([]Entry, error) {
	opened := evidence.Open(root, FallbacksFile)
	switch {
	case opened.IsRefused():
		return nil, fmt.Errorf("%s is not opened: %s", FallbacksFile, opened.Refused)
	case !opened.IsText():
		return nil, nil
	}
	kind, err := appKind(root)
	if err != nil {
		return nil, fmt.Errorf("%s is there, and its lines are read as the kind of the application: %w", FallbacksFile, err)
	}
	return storedFromText(opened.Text, kind, (*Entry).ID)
}

// storedFromText reads the text of the stored file as storedFallbacks reads it; idOf gives each
// entry's id.
func storedFromText(text string, kind AppKind, idOf func(*Entry) string) ([]Entry, error) {
	read := readStoredText(text, FallbacksFile, kind)
	found := make([]Entry, len(read.entries))
	for i, e := range read.entries {
		found[i] = e.entry
	}
	merged := mergeEntries(found)
	// Two identities stored under one id: it is no longer known which one a waiver covers.
	faults := append(read.faults, fbCollisions(merged, idOf)...)
	if len(faults) > 0 {
		return nil, fmt.Errorf("invalid %s:\n%s", FallbacksFile, bullets(faults))
	}
	return merged, nil
}

// readJournalFile is the journal path as text, and whether it reached the size where the front
// door stops writing. A path that is not a regular file (a pipe that would never answer) is not
// opened.
func readJournalFile(path string) (string, bool, error) {
	meta, err := os.Stat(path)
	if err != nil {
		return "", false, fmt.Errorf("%s: %v", path, ioReason(err))
	}
	if !meta.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s: not a regular file", path)
	}
	if meta.Size() > maxJournal {
		return "", false, fmt.Errorf("%s: %d bytes, more than the %d MiB that are read", path, meta.Size(), maxJournal>>20)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", false, fmt.Errorf("%s: %v", path, ioReason(err))
	}
	defer f.Close()
	// The path may have changed in between: what was opened is what is judged.
	meta, err = f.Stat()
	if err != nil {
		return "", false, fmt.Errorf("%s: %v", path, ioReason(err))
	}
	if !meta.Mode().IsRegular() {
		return "", false, fmt.Errorf("%s: not a regular file", path)
	}
	data, err := io.ReadAll(io.LimitReader(f, maxJournal+1))
	if err != nil {
		return "", false, fmt.Errorf("%s: %v", path, ioReason(err))
	}
	if int64(len(data)) > maxJournal {
		return "", false, fmt.Errorf("%s: more than the %d MiB that are read", path, maxJournal>>20)
	}
	if !utf8.Valid(data) {
		return "", false, fmt.Errorf("%s: not UTF-8 text", path)
	}
	return string(data), meta.Size() >= journalMaxFile, nil
}

// ioReason is the reason of a file error without the path, which the message already names.
func ioReason(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func fallbackItem(j *JudgedFallback, waived *string) FallbackItem {
	var note string
	var covers []string
	switch j.Class.Kind {
	case Explained:
		note, covers = j.Class.By, append([]string(nil), j.Class.Gains...)
	case Outside:
		note = j.Class.Why
	case Recorded:
		note = "a recorded case has it"
	case Refused:
		note = "the original refused it"
	}
	return FallbackItem{
		ID:     j.ID,
		Entry:  j.Entry.Summary(),
		Status: j.Entry.Status,
		Lossy:  j.Entry.Identity.Kind == IdentityCLI && j.Entry.Identity.Lossy,
		Note:   note,
		Covers: covers,
		Waived: waived,
	}
}

// RunFallbacks reads the journals, classifies each distinct entry, and stores what is asked.
// Nothing is written before everything has been read without a fault.
func RunFallbacks(opts FallbacksOptions) (*FallbacksReport, error) {
	if len(opts.Journals) == 0 {
		return nil, errors.New("nothing to read: name at least one journal")
	}
	if opts.Write {
		turn, err := lock(opts.Repo)
		if err != nil {
			return nil, err
		}
		defer turn.Close()
	}
	world, err := LoadWorld(opts.Repo)
	if err != nil {
		return nil, err
	}
	root := world.root
	stored := world.fallbacks
	kind, err := appKind(root)
	if err != nil {
		return nil, err
	}
	if kind == AppLibrary {
		return nil, errors.New("a library has no front door to journal: there is nothing to read")
	}
	var faults, warnings []string
	var found []Entry
	lines, skipped := 0, 0
	for _, path := range opts.Journals {
		label := path
		text, reached, err := readJournalFile(path)
		if err != nil {
			faults = append(faults, err.Error())
			continue
		}
		if reached {
			warnings = append(warnings, fmt.Sprintf("%s reached %d MiB: later fallbacks were not written, so this is not all of them", label, journalMaxFile>>20))
		}
		read := readJournalText(text, label, kind)
		faults = append(faults, read.faults...)
		skipped += read.skipped
		for _, e := range read.entries {
			if !e.entry.IsUnreadable() {
				lines++
			}
			found = append(found, e.entry)
		}
		// A full journal does not say everything: what is missing does not count as "nothing",
		// it blocks like an entry, and only a waiver or a fresh journal covers it.
		if reached {
			found = append(found, Entry{Identity: Identity{
				Kind:  IdentityTruncated,
				Bytes: uint64(len(text)),
				FNV:   journalFNV([]byte(text)),
			}})
		}
	}
	distinct := mergeEntries(found)
	if len(faults) > 0 {
		return nil, fmt.Errorf("invalid journal, nothing was applied:\n%s", bullets(faults))
	}
	if skipped > 0 {
		warnings = append(warnings, fmt.Sprintf("%d fallback(s) were too long to be written: nothing is known about them but their size; each blocks until it is waived or the journal is made again", skipped))
	}
	judged := judgeFallbacks(world.fallbackLens(), world.uncovered(), distinct, true)

	decided := world.decisions.Waived()
	report := &FallbacksReport{
		Schema:     FallbacksSchema,
		Kind:       "http",
		Journals:   len(opts.Journals),
		Lines:      lines,
		Distinct:   len(judged),
		Skipped:    skipped,
		Warnings:   append([]string{}, warnings...),
		Candidates: []FallbackItem{},
		Outside:    []FallbackItem{},
	}
	if kind == AppCLI {
		report.Kind = "cli"
	}
	for i := range judged {
		j := &judged[i]
		switch {
		case j.Class.Kind == Refused:
			report.Refused++
		case j.Class.Kind == Recorded:
			report.Recorded++
		case j.Class.Kind == Explained && len(j.Class.Gains) == 0:
			report.Explained++
		case j.Class.Kind == Explained:
			report.Candidates = append(report.Candidates, fallbackItem(j, nil))
		default:
			var waived *string
			if w, ok := decided[j.ID]; ok {
				adr := w.ADR
				waived = &adr
			}
			report.Outside = append(report.Outside, fallbackItem(j, waived))
		}
	}
	sort.Slice(report.Candidates, func(a, b int) bool { return report.Candidates[a].ID < report.Candidates[b].ID })
	sort.Slice(report.Outside, func(a, b int) bool { return report.Outside[a].ID < report.Outside[b].ID })

	// The lines for `app record --inputs`: the outside entries and the candidates, not the others.
	var wanted []*JudgedFallback
	for i := range judged {
		j := &judged[i]
		if j.Blocks() || (j.Class.Kind == Explained && len(j.Class.Gains) > 0) {
			wanted = append(wanted, j)
		}
	}
	sort.SliceStable(wanted, func(a, b int) bool { return wanted[a].ID < wanted[b].ID })
	var inputsText string
	var inputs *InputsOut
	if opts.Inputs != "" {
		inputsText, inputs = inputsFor(wanted)
	}
	var plan *storePlan
	if opts.Write {
		if plan, err = storeFallbacks(stored, judged, kind); err != nil {
			return nil, err
		}
	}

	// Everything is ready and read back: write. The `--inputs` file is created first: if it
	// cannot be (the target exists, the folder is missing), nothing is stored either.
	wrote := false
	if inputs != nil {
		if inputs.Written > 0 {
			if err := createNewFile(opts.Inputs, inputsText); err != nil {
				return nil, err
			}
			path := opts.Inputs
			inputs.Path = &path
			wrote = true
		}
		report.Inputs = inputs
	}
	if plan != nil {
		if plan.added > 0 {
			if err := evidence.WriteInRepo(root, FallbacksFile, plan.text); err != nil {
				return nil, err
			}
			wrote = true
		}
		report.Stored = &StoredOut{Path: FallbacksFile, Total: plan.total, Added: plan.added}
	}
	if wrote {
		report.Warnings = append(report.Warnings, WrittenWarning)
	}
	return report, nil
}

// inputsFor are the `--inputs` lines for wanted, and what could not be written. Nothing that
// `app record` does not read: a name, the arguments or the method and the path.
func inputsFor(wanted []*JudgedFallback) (string, *InputsOut) {
	var text strings.Builder
	out := &InputsOut{ByHand: []ByHand{}, NotWritten: []NotWritten{}}
	for _, j := range wanted {
		id := &j.Entry.Identity
		switch {
		case id.Kind == IdentityCLI && id.Lossy:
			out.NotWritten = append(out.NotWritten, NotWritten{ID: j.ID, Why: "an argument is not UTF-8, and an inputs line holds text"})
		case id.Kind == IdentityCLI:
			text.WriteString(`{"name":`)
			fbQuote(&text, j.CaseName())
			text.WriteString(`,"args":`)
			fbQuotes(&text, id.Args)
			text.WriteString("}\n")
			out.Written++
			if id.Stdin != nil && id.Stdin.Bytes > 0 {
				out.ByHand = append(out.ByHand, ByHand{ID: j.ID, Todo: fmt.Sprintf("add its stdin (%d bytes) by hand", id.Stdin.Bytes)})
			}
		case id.Kind == IdentityHTTP:
			text.WriteString(`{"name":`)
			fbQuote(&text, j.CaseName())
			text.WriteString(`,"method":`)
			fbQuote(&text, id.Method)
			text.WriteString(`,"path":`)
			fbQuote(&text, id.Path)
			text.WriteString("}\n")
			out.Written++
			if id.Body != nil && id.Body.Bytes > 0 {
				out.ByHand = append(out.ByHand, ByHand{ID: j.ID, Todo: fmt.Sprintf("add its body (%d bytes) by hand", id.Body.Bytes)})
			}
		default:
			out.NotWritten = append(out.NotWritten, NotWritten{ID: j.ID, Why: "nothing is known of it but its size, so no line can be written: run again with a fresh journal, or waive it"})
		}
	}
	return text.String(), out
}

// checkNewTarget checks the name and the folder of the `--inputs` file: a missing folder is not
// created for the person. That the target does not exist is judged in one place only, O_EXCL in
// createNewFile, which never follows a link nor replaces a file. Nothing is written here.
func checkNewTarget(path string) error {
	base := filepath.Base(path)
	if path == "" || base == "." || base == ".." || base == string(filepath.Separator) {
		return fmt.Errorf("%s names no file", path)
	}
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if !isDir(dir) {
			return fmt.Errorf("the folder %s does not exist: create it first, nothing is created for you", dir)
		}
	}
	return nil
}

func isDir(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.IsDir()
}

// createNewFile creates path with text; it must not exist: O_EXCL on the target itself, so
// never through a link nor over a file.
func createNewFile(path, text string) error {
	if err := checkNewTarget(path); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return fmt.Errorf("%s already exists: remove it or name another file", path)
		}
		return fmt.Errorf("creating %s: %v", path, ioReason(err))
	}
	_, err = f.WriteString(text)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		// A half-written file is not left behind.
		_ = os.Remove(path)
		return fmt.Errorf("writing %s: %v", path, ioReason(err))
	}
	return nil
}

// storePlan is what `--write` would write.
type storePlan struct {
	text         string
	total, added int
}

// storeFallbacks: the entries already stored plus those of the journal that are outside, sorted,
// one per identity. The composed text is read back by the reader that will judge it before it is
// written.
func storeFallbacks(stored, judged []JudgedFallback, kind AppKind) (*storePlan, error) {
	known := map[string]bool{}
	var all []Entry
	for _, j := range stored {
		known[j.ID] = true
		all = append(all, j.Entry)
	}
	added := 0
	for _, j := range judged {
		if j.Blocks() {
			if !known[j.ID] {
				added++
			}
			all = append(all, j.Entry)
		}
	}
	merged := mergeEntries(all)
	text, err := composeStored(merged, kind, (*Entry).ID)
	if err != nil {
		return nil, err
	}
	return &storePlan{text: text, total: len(merged), added: added}, nil
}

// composeStored is the text of the stored file for merged, read back by the reader that will
// judge it. Two entries stored under one id (idOf) are not written.
func composeStored(merged []Entry, kind AppKind, idOf func(*Entry) string) (string, error) {
	if clashes := fbCollisions(merged, idOf); len(clashes) > 0 {
		return "", fmt.Errorf("the composed %s holds ids that two entries share: %s; nothing was written", FallbacksFile, strings.Join(clashes, "; "))
	}
	var text strings.Builder
	for i := range merged {
		text.WriteString(merged[i].StoredLine())
		text.WriteByte('\n')
	}
	back := readStoredText(text.String(), FallbacksFile, kind)
	if len(back.faults) > 0 || len(back.entries) != len(merged) {
		return "", fmt.Errorf("the composed %s would not be read back as written: %s; nothing was written", FallbacksFile, strings.Join(back.faults, "; "))
	}
	return text.String(), nil
}

// FallbacksText is the report for a human.
func FallbacksText(r *FallbacksReport) string {
	var out strings.Builder
	p := func(format string, args ...any) { fmt.Fprintf(&out, format+"\n", args...) }
	p("Fallbacks of the %s front door, from %d journal(s): %d line(s), %d distinct.", strings.ToUpper(r.Kind), r.Journals, r.Lines, r.Distinct)
	p("  refused by the original (counted, they do not block): %d", r.Refused)
	p("  already recorded: %d", r.Recorded)
	p("  explained by the registry, covering no new obligation: %d", r.Explained)
	p("  explained and covering an obligation: %d", len(r.Candidates))
	p("  outside the registry: %d", len(r.Outside))
	for _, w := range r.Warnings {
		p("  warning: %s", w)
	}
	more := func(total int) {
		if total > fallbacksShown {
			p("  ... and %d more (see --json)", total-fallbacksShown)
		}
	}
	if len(r.Candidates) > 0 {
		p("\nExplained, and a recorded case would cover an obligation: %d", len(r.Candidates))
		for i, c := range r.Candidates {
			if i == fallbacksShown {
				break
			}
			p("  %s  %s", c.ID, c.Entry)
			p("      covers: %s", strings.Join(c.Covers, ", "))
		}
		more(len(r.Candidates))
	}
	if len(r.Outside) > 0 {
		p("\nOutside the registry (served by the original or unreadable, recorded nowhere, explained by nothing): %d", len(r.Outside))
		for i, o := range r.Outside {
			if i == fallbacksShown {
				break
			}
			status, waived := "", ""
			if o.Status != nil {
				status = fmt.Sprintf(" -> %d", *o.Status)
			}
			if o.Waived != nil {
				waived = fmt.Sprintf(" (waived, %s)", *o.Waived)
			}
			p("  %s  %s%s%s", o.ID, o.Entry, status, waived)
			p("      %s", o.Note)
		}
		more(len(r.Outside))
	}
	if i := r.Inputs; i != nil {
		if i.Path != nil && i.Written > 0 {
			p("\nWrote %d line(s) to %s: record them with `go-anything app record --inputs %s`.", i.Written, *i.Path, *i.Path)
		} else {
			p("\nNo inputs to write: no file was created.")
		}
		for _, b := range i.ByHand {
			p("  %s  %s", b.ID, b.Todo)
		}
		for _, n := range i.NotWritten {
			p("  %s  not written: %s", n.ID, n.Why)
		}
	}
	if s := r.Stored; s != nil {
		if s.Added == 0 {
			p("\nNothing new to store: %s holds %d entries already.", s.Path, s.Total)
		} else {
			p("\nStored %d new entries in %s (%d in all): `app lift` stops on each until it is recorded or waived.", s.Added, s.Path, s.Total)
		}
	} else if len(r.Outside) > 0 {
		p("\n`--write` stores the entries outside the registry in %s, where `app lift` stops on them.", FallbacksFile)
	}
	return out.String()
}
