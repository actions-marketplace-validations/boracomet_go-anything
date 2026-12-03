package app

import (
	"github.com/boracomet/go-anything/internal/mismatch"
)

// What the server package (internal/apphttp) reuses of the CLI recording: the same normalizers,
// noise, traps, names, snapshots and stale-case handling, so a server's cases are recorded and
// compared exactly as a CLI's are.

// Token is one word of a shell line, or an operator.
type Token struct {
	Text string
	Op   bool
}

// ShellTokens splits a line as a POSIX shell does; false on command substitution.
func ShellTokens(line string) ([]Token, bool) {
	toks, ok := shellTokens(line)
	if !ok {
		return nil, false
	}
	out := make([]Token, len(toks))
	for i, t := range toks {
		out[i] = Token{t.text, t.op}
	}
	return out, true
}

// ScanExamples hands parse every shell line of the repository's docs and `.sh` files.
func ScanExamples(repo string, parse func(line, docDir string)) { scanExamples(repo, parse) }

// TempDir is a new folder of this process, named so a report can strip it.
func TempDir(tag string) (string, error) { return tempDir(tag) }

// ResolveWord makes a command word that names a file of the repository absolute.
func ResolveWord(repo, word string) string { return resolveWord(repo, word) }

// CopyTree copies a file or folder, leaving links out.
func CopyTree(from, to string) error { return copyTree(from, to) }

// SettleText is two runs' text as recorded: the same, in another order, or merged with
// wildcards; bytes that are not UTF-8 are kept from the first run and binary is true.
func SettleText(n *Normalizers, a, b []byte) ([]byte, NoiseKind, bool) { return settleText(n, a, b) }

// MergeLine is two runs' versions of one line, what differs as `[..]`.
func MergeLine(a, b string) string { return mergeLine(a, b) }

// HasWildcardText reports text `app record` would read as a wildcard.
func HasWildcardText(text string) bool { return hasWildcardText(text) }

// LineMatches is trycmd's line match: `[..]` is any text within the line.
func LineMatches(expected, actual string) bool { return lineMatches(expected, actual) }

// LeakedValues are the secret-named environment variables whose value is in one of texts.
func LeakedValues(texts [][]byte) []string { return leakedValues(texts, nil) }

// Apply replaces every normalizer match with `[..]`.
func (n *Normalizers) Apply(text string) string { return n.apply(text) }

// IsUnordered reports an output of a case whose line order the original's runs disagreed on.
func (n *Normalizers) IsUnordered(caseName, field string) bool { return n.isUnordered(caseName, field) }

// Compare compares a recorded output with an actual one, reading `[..]` and `...` as
// wildcards; "" when they match, else the diff.
func Compare(n *Normalizers, expected, actual []byte, binary, unordered bool) string {
	return compareWith(n, expected, actual, binary, unordered, true)
}

// Locate is where Compare found two outputs to part.
func Locate(n *Normalizers, expected, actual []byte, binary, unordered bool) mismatch.At {
	return locateWith(n, expected, actual, binary, unordered, true)
}

// NewProblem is a way a case differs, located at; its channel is the field when it has none.
func NewProblem(field, detail string, at mismatch.At) Problem { return problem(field, detail, at) }

// Interleave takes one item from each group in turn.
func Interleave[T any](groups [][]T) []T { return interleave(groups) }

// SpreadTraps takes traps round-robin across bases, reserved ones first, deduplicated, capped.
func SpreadTraps[T any](perBase [][]T, reserved []T, existing map[string]bool, key func(T) string, limit int) ([]T, int) {
	return spreadTraps(perBase, reserved, existing, key, limit)
}

// Slug is a generated case name's part from text; GivenSlug a name given in `--inputs`.
func Slug(text string) string      { return slug(text) }
func GivenSlug(text string) string { return givenSlug(text) }

// ReserveName takes base, or base-N for the first free N from suffix.
func ReserveName(taken map[string]bool, base string, suffix int) string {
	return reserveName(taken, base, suffix)
}

// TOMLString is a TOML basic string; TOMLKey a key, bare when it can be.
func TOMLString(s string) string { return tomlString(s) }
func TOMLKey(k string) string    { return tomlKey(k) }

// Snapshot is a `--fresh` snapshot taken beside its destination, put in place only on Commit.
type Snapshot struct{ s *pendingSnapshot }

// TakeSnapshot copies the fresh paths of repo into dest + ".pending".
func TakeSnapshot(repo string, fresh []string, dest string) (*Snapshot, error) {
	s, err := takeSnapshot(repo, fresh, dest)
	if err != nil {
		return nil, err
	}
	return &Snapshot{s}, nil
}

// Path is the pending snapshot, "" when there are no fresh paths.
func (s *Snapshot) Path() string { return s.s.path() }

// Commit puts the snapshot in place of the last one.
func (s *Snapshot) Commit() error { return s.s.commit() }

// Discard removes a snapshot that was not committed.
func (s *Snapshot) Discard() { s.s.discard() }

// UpdateRecordedCases removes the cases the last recording of this kind wrote and this one did
// not (unless this one lost cases), names the hand-written ones, and keeps the saved list; the
// error text it returns is why the recording cannot stand, "" when it can.
func UpdateRecordedCases(config, previous *Config, out *RecordOutcome) (string, error) {
	return updateRecordedCases(config, previous, out)
}
