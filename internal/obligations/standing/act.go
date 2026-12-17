package standing

// The two acts of a person: waiving obligations (`waive`) and attesting families (`attest`). Each
// writes the decision to `go/DECISIONS.md` first, then the entry of
// `go/obligations-decisions.toml` that cites it: an entry without an ADR would be refused on
// reading. A refusal writes nothing; what is written is written under the repository's file guard,
// one command at a time (`go/.go-anything/obligations.lock`). rust-anything's `standing/act.rs`.
//
// rust-anything completes the decisions file with toml_edit, which keeps the rest of the file as
// it is. go-toml does not keep a hand-edited file's comments and layout, so the new entries are
// appended to the text as it is, and the result is read back with go-toml before anything is
// written.

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
	"github.com/boracomet/go-anything/internal/walk"
)

// LockFile serialises the commands that write decisions.
const LockFile = core.GoDir + "/.go-anything/obligations.lock"

// lockWait is the pause between two tries at the lock.
const lockWait = 50 * time.Millisecond

// lock takes the repository's decisions lock, waiting for it; the caller closes the file to
// release it. rust-anything stops waiting when an MCP call is cancelled; nothing cancels a call
// here yet, so the wait lasts until the other command is done.
func lock(repo string) (*os.File, error) {
	root, err := walk.ResolveRoot(repo)
	if err != nil {
		return nil, err
	}
	if err := evidence.CheckTarget(root, LockFile); err != nil {
		return nil, err
	}
	path := filepath.Join(root, filepath.FromSlash(LockFile))
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("could not create %s: %v", dir, err)
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE, 0o644)
	if err != nil {
		return nil, fmt.Errorf("could not open %s: %v", LockFile, err)
	}
	for {
		busy, err := tryLock(file)
		switch {
		case err != nil:
			_ = file.Close()
			return nil, fmt.Errorf("could not lock %s: %v", LockFile, err)
		case !busy:
			return file, nil
		}
		time.Sleep(lockWait)
	}
}

// cited is how many ids the context of an ADR cites before pointing to the decisions file.
const cited = 10

// WaiveOutcome is what a `waive` wrote.
type WaiveOutcome struct {
	ADR string
	// Items are the concrete ids waived, patterns expanded.
	Items []string
	// Pattern is what was typed, when it was a pattern.
	Pattern *string
}

// AttestOutcome is what an `attest` wrote.
type AttestOutcome struct {
	ADR      string
	Families []obligations.Family
}

// Waive waives obligations. An argument equal to an id the repository knows (an obligation, a
// wildcard that was read, an id already waived) is that id, never a pattern, even with a `*` in
// it (a route `/files/*`). Only an unknown argument that contains `*` is a pattern, expanded now
// into concrete ids (so an obligation added later blocks). Only what blocks is waived; any other
// argument is refused and nothing is written.
func Waive(repo string, items []string, reason string) (*WaiveOutcome, error) {
	if fault := reasonFault(reason); fault != "" {
		return nil, errors.New(fault)
	}
	if len(items) == 0 {
		return nil, errors.New("nothing to waive: name at least one obligation")
	}
	if err := NoSource(repo); err != nil {
		return nil, err
	}
	turn, err := lock(repo)
	if err != nil {
		return nil, err
	}
	defer turn.Close()
	world, err := LoadWorld(repo)
	if err != nil {
		return nil, err
	}
	decided := world.decisions.Waived()
	blocking := map[string]bool{}
	for id := range world.waivable() {
		if _, ok := decided[id]; !ok {
			blocking[id] = true
		}
	}
	blockingSorted := sortedKeys(blocking)
	chosen := map[string]bool{}
	var patterns, refusals []string
	for _, arg := range items {
		switch {
		case blocking[arg]:
			// An id that blocks is itself, even with a `*` in it (a route `/files/*`): never a
			// pattern.
			chosen[arg] = true
		case !world.isKnown(arg) && strings.Contains(arg, "*"):
			var hits []string
			for _, id := range blockingSorted {
				if glob(arg, id) {
					hits = append(hits, id)
				}
			}
			if len(hits) == 0 {
				refusals = append(refusals, fmt.Sprintf("nothing to waive: the pattern `%s` matches no obligation that blocks", arg))
			} else {
				patterns = append(patterns, arg)
				for _, h := range hits {
					chosen[h] = true
				}
			}
		default:
			refusals = append(refusals, world.refusal(arg))
		}
	}
	if len(refusals) > 0 {
		return nil, errors.New(strings.Join(refusals, "\n"))
	}
	ids := sortedKeys(chosen)
	var pattern *string
	if len(patterns) > 0 {
		p := strings.Join(patterns, ", ")
		pattern = &p
	}

	existing, err := existingADR(world.root)
	if err != nil {
		return nil, err
	}
	id := nextID(existing)
	date := today()
	shown := ids
	if len(shown) > cited {
		shown = shown[:cited]
	}
	quoted := make([]string, len(shown))
	for i, s := range shown {
		quoted[i] = "`" + s + "`"
	}
	more := ""
	if len(ids) > cited {
		more = fmt.Sprintf(" and %d more, listed in %s", len(ids)-cited, DecisionsFile)
	}
	allFallbacks := true
	for _, i := range ids {
		allFallbacks = allFallbacks && strings.HasPrefix(i, "fallback:")
	}
	var context string
	if allFallbacks {
		them := "them"
		if len(ids) == 1 {
			them = "it"
		}
		context = fmt.Sprintf("the front door handed %s back to the original, and no recorded case or registry entry explains %s: %s%s",
			countOf(len(ids), "fallback"), them, strings.Join(quoted, ", "), more)
	} else {
		context = fmt.Sprintf("no recorded case exercises %s: %s%s", countOf(len(ids), "obligation"), strings.Join(quoted, ", "), more)
	}
	rec := record{
		title:        "Waive " + countOf(len(ids), "obligation"),
		context:      context,
		decision:     "waived, because " + strings.TrimSpace(reason),
		consequences: "`app lift` no longer stops on them, and nothing proves the lifted program reproduces them; delete the entry from the decisions file to make them block again",
	}
	sec := withSection(existing, id, date, rec)
	if err := verifyADR(existing, sec, id, []string{ids[0]}); err != nil {
		return nil, err
	}

	var entry strings.Builder
	entry.WriteString("[[waive]]\n")
	tomlPair(&entry, "adr", app.TOMLString(id))
	tomlPair(&entry, "date", app.TOMLString(date))
	tomlPair(&entry, "reason", app.TOMLString(strings.TrimSpace(reason)))
	if pattern != nil {
		tomlPair(&entry, "pattern", app.TOMLString(*pattern))
	}
	tomlPair(&entry, "items", tomlStrings(ids))
	doc, err := withEntries(world.root, []string{entry.String()})
	if err != nil {
		return nil, err
	}
	if err := commit(world.root, id, sec, doc); err != nil {
		return nil, err
	}
	return &WaiveOutcome{ADR: id, Items: ids, Pattern: pattern}, nil
}

// Attest attests families: the person signs for what the registry cannot see. The attestation
// keeps the family's fingerprint; it goes stale when the registry changes. A complete family, a
// family already attested identically and an empty reason are refused without writing anything.
func Attest(repo string, families []obligations.Family, reason string) (*AttestOutcome, error) {
	if fault := reasonFault(reason); fault != "" {
		return nil, errors.New(fault)
	}
	if len(families) == 0 {
		return nil, errors.New("nothing to attest: name at least one family")
	}
	if err := NoSource(repo); err != nil {
		return nil, err
	}
	turn, err := lock(repo)
	if err != nil {
		return nil, err
	}
	defer turn.Close()
	world, err := LoadWorld(repo)
	if err != nil {
		return nil, err
	}
	seen := map[obligations.Family]bool{}
	var snapshots []*Snapshot
	var refusals []string
	for _, family := range families {
		if seen[family] {
			continue
		}
		seen[family] = true
		snap := world.Snapshot(family)
		if snap == nil {
			refusals = append(refusals, fmt.Sprintf("nothing to attest: the ledger has no %s family", family.Label()))
			continue
		}
		if snap.State == obligations.Complete {
			refusals = append(refusals, fmt.Sprintf("nothing to attest: %s is complete", family.Label()))
		} else if a := world.decisions.Attestation(family); a != nil && a.Fingerprint == snap.Fingerprint {
			refusals = append(refusals, fmt.Sprintf("nothing to attest: %s is already attested (%s) and the ledger has not changed since", family.Label(), a.ADR))
		} else {
			snapshots = append(snapshots, snap)
		}
	}
	if len(refusals) > 0 {
		return nil, errors.New(strings.Join(refusals, "\n"))
	}

	existing, err := existingADR(world.root)
	if err != nil {
		return nil, err
	}
	id := nextID(existing)
	date := today()
	labels := make([]string, len(snapshots))
	parts := make([]string, len(snapshots))
	for i, s := range snapshots {
		labels[i] = s.Family.Label()
		parts[i] = fmt.Sprintf("`%s`: %s, %d listed, %d not listed", s.Family.Label(), s.State.Label(), s.Obligations, s.Unlisted)
	}
	rec := record{
		title:        fmt.Sprintf("Attest %s: %s", countOf(len(labels), "family"), strings.Join(labels, ", ")),
		context:      fmt.Sprintf("the ledger cannot prove these families complete (%s)", strings.Join(parts, "; ")),
		decision:     "attested by a person, because " + strings.TrimSpace(reason),
		consequences: "`app lift` accepts the family as it is listed today; the attestation stops holding as soon as the ledger of the family changes, and a new one is then needed",
	}
	sec := withSection(existing, id, date, rec)
	if err := verifyADR(existing, sec, id, labels); err != nil {
		return nil, err
	}

	entries := make([]string, len(snapshots))
	for i, s := range snapshots {
		var entry strings.Builder
		entry.WriteString("[[attest]]\n")
		tomlPair(&entry, "adr", app.TOMLString(id))
		tomlPair(&entry, "date", app.TOMLString(date))
		tomlPair(&entry, "family", app.TOMLString(s.Family.Label()))
		tomlPair(&entry, "reason", app.TOMLString(strings.TrimSpace(reason)))
		tomlPair(&entry, "state", app.TOMLString(s.State.Label()))
		tomlPair(&entry, "obligations", fmt.Sprint(s.Obligations))
		tomlPair(&entry, "unlisted", fmt.Sprint(s.Unlisted))
		tomlPair(&entry, "fingerprint", app.TOMLString(s.Fingerprint))
		entries[i] = entry.String()
	}
	doc, err := withEntries(world.root, entries)
	if err != nil {
		return nil, err
	}
	if err := commit(world.root, id, sec, doc); err != nil {
		return nil, err
	}
	out := &AttestOutcome{ADR: id}
	for _, s := range snapshots {
		out.Families = append(out.Families, s.Family)
	}
	return out, nil
}

// existingADR is the journal text, nil when there is none.
func existingADR(root string) (*string, error) {
	text, ok, err := readADR(root)
	if err != nil || !ok {
		return nil, err
	}
	return &text, nil
}

// isKnown: is arg the exact id of something the repository knows (an obligation of the registry,
// a wildcard that was read, an id already waived)? Then it is never a pattern, whether it blocks
// or not: a `*` in an id (a route `/files/*`) is part of it.
func (w *World) isKnown(arg string) bool {
	if _, ok := w.decisions.Waived()[arg]; ok {
		return true
	}
	for _, f := range w.wildcards {
		if f.ID == arg {
			return true
		}
	}
	for _, o := range w.ledger.Obligations {
		if o.ID == arg {
			return true
		}
	}
	if w.uncovered()[arg] {
		return true
	}
	for _, j := range w.fallbacks {
		if j.ID == arg {
			return true
		}
	}
	return false
}

// refusal is why arg cannot be waived, in the sense the person understands it.
func (w *World) refusal(arg string) string {
	if _, ok := w.decisions.Waived()[arg]; ok {
		return fmt.Sprintf("nothing to waive: `%s` is already waived", arg)
	}
	for _, f := range w.wildcards {
		if f.ID != arg {
			continue
		}
		if f.Unread != nil {
			return fmt.Sprintf("nothing to waive: `%s` could not be opened (%s); fix the file instead", arg, *f.Unread)
		}
		return fmt.Sprintf("nothing to waive: `%s` is not blocking", arg)
	}
	for _, j := range w.fallbacks {
		if j.ID != arg {
			continue
		}
		switch j.Class.Kind {
		case Recorded:
			return fmt.Sprintf("nothing to waive: `%s` has a recorded case, so it does not block", arg)
		case Explained:
			return fmt.Sprintf("nothing to waive: `%s` is explained by the registry (%s), so it does not block", arg, j.Class.By)
		case Refused:
			return fmt.Sprintf("nothing to waive: `%s` was refused by the original", arg)
		default:
			return fmt.Sprintf("nothing to waive: `%s` is not blocking", arg)
		}
	}
	for _, o := range w.ledger.Obligations {
		if o.ID == arg {
			return fmt.Sprintf("nothing to waive: `%s` has a recorded case", arg)
		}
	}
	return fmt.Sprintf("nothing to waive: `%s` is not in the ledger", arg)
}

// glob matches a pattern with `*` (any run of characters) against a whole id.
func glob(pattern, text string) bool {
	parts := strings.Split(pattern, "*")
	tail, ok := strings.CutPrefix(text, parts[0])
	if !ok {
		return false
	}
	rest := parts[1:]
	if len(rest) == 0 {
		// No `*`: equality.
		return tail == ""
	}
	middle, last := rest[:len(rest)-1], rest[len(rest)-1]
	for _, part := range middle {
		at := strings.Index(tail, part)
		if at < 0 {
			return false
		}
		tail = tail[at+len(part):]
	}
	return strings.HasSuffix(tail, last)
}

func countOf(n int, noun string) string {
	switch {
	case n == 1:
		return "1 " + noun
	case noun == "family":
		return fmt.Sprintf("%d families", n)
	}
	return fmt.Sprintf("%d %ss", n, noun)
}

func tomlPair(b *strings.Builder, key, value string) {
	b.WriteString(key)
	b.WriteString(" = ")
	b.WriteString(value)
	b.WriteByte('\n')
}

func tomlStrings(items []string) string {
	quoted := make([]string, len(items))
	for i, s := range items {
		quoted[i] = app.TOMLString(s)
	}
	return "[" + strings.Join(quoted, ", ") + "]"
}

// withEntries is the decisions file with the entries appended to its text, each after a blank
// line: a missing file starts empty. It has already been read and validated by LoadWorld; the
// result is read back, so that what is written is a file the next reading accepts as TOML.
func withEntries(root string, entries []string) (string, error) {
	opened := evidence.Open(root, DecisionsFile)
	if opened.IsRefused() {
		return "", fmt.Errorf("%s is not opened: %s", DecisionsFile, opened.Refused)
	}
	text := opened.Text
	for _, e := range entries {
		if text != "" {
			if !strings.HasSuffix(text, "\n") {
				text += "\n"
			}
			if !strings.HasSuffix(text, "\n\n") {
				text += "\n"
			}
		}
		text += e
	}
	var doc map[string]any
	if err := toml.Unmarshal([]byte(text), &doc); err != nil {
		return "", fmt.Errorf("invalid %s once completed (%v): nothing was written", DecisionsFile, err)
	}
	return text, nil
}

// commit writes the journal then the decisions, after checking that both targets can be written.
func commit(root, id, adrText, doc string) error {
	return commitWith(root, id, adrText, doc, defaultNames)
}

// tempNamesFunc gives the temporary file names to try when writing name.
type tempNamesFunc func(name string) []string

// commitWith is commit with the given temporary names (a test imposes some to make a write fail).
func commitWith(root, id, adrText, doc string, names tempNamesFunc) error {
	if err := evidence.CheckTarget(root, ADRFile); err != nil {
		return err
	}
	if err := evidence.CheckTarget(root, DecisionsFile); err != nil {
		return err
	}
	if err := writeFile(root, ADRFile, adrText, names); err != nil {
		return err
	}
	if err := writeFile(root, DecisionsFile, doc, names); err != nil {
		return fmt.Errorf("%v\n%s was written to %s without its decision: remove that section, or run the command again (it takes the next number)", err, id, ADRFile)
	}
	return nil
}

// tempTries is how many temporary file names are tried before giving up.
const tempTries = 16

var tempCounter atomic.Uint64

// defaultNames are temporary file names that nobody can guess in advance: the process, the time
// in nanoseconds and a counter.
func defaultNames(name string) []string {
	out := make([]string, tempTries)
	for i := range out {
		n := tempCounter.Add(1) - 1
		out[i] = fmt.Sprintf(".%s.%d.%x.%d.tmp", name, os.Getpid(), time.Now().UnixNano(), n)
	}
	return out
}

// createTemp creates the first of these files that does not exist yet. O_EXCL does not follow a
// link and fails if anything already has the name (a link, even a broken one, a folder): a link
// planted in advance is never written through. A failure other than "already exists" stops there.
func createTemp(dir string, candidates []string) (string, *os.File, error) {
	for _, c := range candidates {
		path := filepath.Join(dir, c)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if err == nil {
			return path, f, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", nil, err
		}
	}
	return "", nil, fmt.Errorf("every temporary name was taken: %w", fs.ErrExist)
}

// writeFile writes text to rel entirely or not at all: a fresh temporary file in the same folder,
// then a rename over the target. A link in place is replaced by a plain file, never followed: the
// write does not go where the link points, and a reader never sees a half-written file. The
// temporary is removed if the write or the rename fails.
func writeFile(root, rel, text string, names tempNamesFunc) error {
	target := filepath.Join(root, filepath.FromSlash(rel))
	dir := filepath.Dir(target)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("could not create %s: %v", dir, err)
	}
	temp, file, err := createTemp(dir, names(filepath.Base(target)))
	if err != nil {
		return fmt.Errorf("could not write %s: %v", rel, err)
	}
	_, err = file.WriteString(text)
	if err == nil {
		err = file.Sync()
	}
	if cerr := file.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("could not write %s: %v", rel, err)
	}
	// The permissions of a plain file already there pass to the new one; a link gives none.
	if st, err := os.Lstat(target); err == nil && st.Mode().IsRegular() {
		_ = os.Chmod(temp, st.Mode().Perm())
	}
	if err := os.Rename(temp, target); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("could not write %s: %v", rel, err)
	}
	return nil
}
