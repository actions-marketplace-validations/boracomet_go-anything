package standing

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestAStarMatchesAnyRunOfCharactersAndNothingElseDoes(t *testing.T) {
	for _, c := range []struct {
		pattern, text string
		want          bool
	}{
		{"export:*", "export:a.ts#f", true},
		{"*", "anything", true},
		{"export:a.ts#f", "export:a.ts#f", true},
		{"export:a.ts#f", "export:a.ts#fg", false},
		{"*#f", "export:a.ts#f", true},
		{"*#f", "export:a.ts#fg", false},
		{"flag:*/--x*", "flag:a.ts#run/--xy", true},
		{"flag:*/--x*", "flag:a.ts#run/--y", false},
		{"a*b*c", "aXbYc", true},
		{"a*b*c", "aXcYb", false},
		// The pieces do not overlap: `ab*ba` needs four characters.
		{"ab*ba", "aba", false},
		{"ab*ba", "abba", true},
	} {
		if got := glob(c.pattern, c.text); got != c.want {
			t.Errorf("glob(%q, %q) = %v", c.pattern, c.text, got)
		}
	}
}

// blockedNames gives, for `.toml`, a single name, already taken by a folder; the ADR keeps its
// usual names.
func blockedNames(name string) []string {
	if strings.HasSuffix(name, ".toml") {
		return []string{".blocked.tmp"}
	}
	return defaultNames(name)
}

func TestAFailedWriteOfTheDecisionsSaysWhichADRWasLeftWithoutItsDecision(t *testing.T) {
	root := t.TempDir()
	// A folder at the only name allowed for the decisions temporary: the ADR is written, not the
	// `.toml`.
	if err := os.MkdirAll(filepath.Join(root, "go", ".blocked.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := commitWith(root, "ADR-005", "# Decisions\n", "", blockedNames)
	if err == nil || !strings.Contains(err.Error(), "ADR-005 was written to go/DECISIONS.md without its decision") {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(root, ADRFile)); string(got) != "# Decisions\n" {
		t.Fatalf("%q", got)
	}
	if _, err := os.Stat(filepath.Join(root, DecisionsFile)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatal("the decisions file was written")
	}
}

func TestTheTemporaryNamesDifferAndCannotBeToldFromTheProcessAlone(t *testing.T) {
	names := defaultNames("a.toml")
	if len(names) != tempTries {
		t.Fatal(len(names))
	}
	distinct := map[string]bool{}
	for _, n := range names {
		distinct[n] = true
	}
	if len(distinct) != len(names) {
		t.Fatal(names)
	}
	byPid := ".a.toml." + strconv.Itoa(os.Getpid()) + ".tmp"
	if slices.Contains(names, byPid) {
		t.Fatal(names)
	}
}

func TestATemporaryThatAlreadyExistsIsSkippedAndNeverWrittenThrough(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "go")
	if err := os.MkdirAll(filepath.Join(dir, ".b.tmp"), 0o755); err != nil {
		t.Fatal(err)
	}
	// A plain file and a folder at the drawn name: the next one is used, nothing is written there.
	if err := os.WriteFile(filepath.Join(dir, ".a.tmp"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	path, f, err := createTemp(dir, []string{".a.tmp", ".b.tmp", ".c.tmp"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("new")
	f.Close()
	if path != filepath.Join(dir, ".c.tmp") {
		t.Fatal(path)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ".a.tmp")); string(got) != "mine" {
		t.Fatal(string(got))
	}
	// All taken: an error, not an overwrite.
	if _, _, err := createTemp(dir, []string{".a.tmp", ".b.tmp"}); !errors.Is(err, fs.ErrExist) {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, ".a.tmp")); string(got) != "mine" {
		t.Fatal(string(got))
	}
}

func TestALinkPlantedAtTheDrawnNameIsNotWrittenThrough(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("symbolic links")
	}
	root, outside := t.TempDir(), t.TempDir()
	dir := filepath.Join(root, "go")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(outside, "victim.txt")
	if err := os.WriteFile(victim, []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A link to a file outside, a broken link: neither receives the text.
	if err := os.Symlink(victim, filepath.Join(dir, ".a.tmp")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(outside, "missing.txt"), filepath.Join(dir, ".b.tmp")); err != nil {
		t.Fatal(err)
	}
	path, f, err := createTemp(dir, []string{".a.tmp", ".b.tmp", ".c.tmp"})
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString("new")
	f.Close()
	if path != filepath.Join(dir, ".c.tmp") {
		t.Fatal(path)
	}
	if got, _ := os.ReadFile(victim); string(got) != "keep" {
		t.Fatal(string(got))
	}
	if _, err := os.Lstat(filepath.Join(outside, "missing.txt")); err == nil {
		t.Fatal("the broken link was written through")
	}
	if st, err := os.Lstat(filepath.Join(dir, ".a.tmp")); err != nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("the link was replaced")
	}

	// And the whole write, with a single name allowed: it fails rather than follow the link.
	onlyA := func(string) []string { return []string{".a.tmp"} }
	err = writeFile(root, "go/t.toml", "x = 1\n", onlyA)
	if err == nil || !strings.Contains(err.Error(), "could not write") {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(victim); string(got) != "keep" {
		t.Fatal(string(got))
	}
	if _, err := os.Lstat(filepath.Join(root, "go", "t.toml")); err == nil {
		t.Fatal("the target was written")
	}
}

func TestARenameThatFailsRemovesTheTemporary(t *testing.T) {
	root := t.TempDir()
	// The target is a non-empty folder: the rename fails, the temporary does not stay.
	if err := os.MkdirAll(filepath.Join(root, "go", "t.toml", "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	err := writeFile(root, "go/t.toml", "x = 1\n", defaultNames)
	if err == nil || !strings.Contains(err.Error(), "could not write") {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(root, "go"))
	var left []string
	for _, e := range entries {
		left = append(left, e.Name())
	}
	if !slices.Equal(left, []string{"t.toml"}) {
		t.Fatal(left)
	}
}

func TestCountsHaveTheRightPlural(t *testing.T) {
	for got, want := range map[string]string{
		countOf(1, "obligation"): "1 obligation",
		countOf(3, "obligation"): "3 obligations",
		countOf(1, "family"):     "1 family",
		countOf(2, "family"):     "2 families",
	} {
		if got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

func TestTheNewEntriesAreAppendedToTheTextAsItIs(t *testing.T) {
	// go-toml does not keep a hand-edited file, so the entries go after its text: a comment and
	// the layout a person wrote stay as they are.
	root := t.TempDir()
	hand := "# kept by hand\n[[waive]]\nadr = \"ADR-001\"\ndate = \"2026-11-26\"\nreason = \"r\"\nitems = [\"export:a#f\"]"
	if err := os.MkdirAll(filepath.Join(root, "go"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, DecisionsFile), []byte(hand), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, err := withEntries(root, []string{"[[attest]]\nadr = \"ADR-002\"\n", "[[attest]]\nadr = \"ADR-002\"\n"})
	if err != nil {
		t.Fatal(err)
	}
	want := hand + "\n\n[[attest]]\nadr = \"ADR-002\"\n\n[[attest]]\nadr = \"ADR-002\"\n"
	if doc != want {
		t.Fatalf("%q", doc)
	}
	// An inline array cannot take a `[[waive]]` table after it: refused before anything is
	// written.
	if err := os.WriteFile(filepath.Join(root, DecisionsFile), []byte("waive = []\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := withEntries(root, []string{"[[waive]]\nadr = \"x\"\n"}); err == nil || !strings.Contains(err.Error(), "nothing was written") {
		t.Fatal(err)
	}
}
