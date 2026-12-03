package standing

// Line wildcards: an expected file of a recorded case that holds a `...` line, which `replay`
// reads as "any number of lines". Such a file does not say what the original writes; a port that
// writes nothing more passes. The person who put it there must know, and say so in an ADR
// (rust-anything's `standing/wildcard.rs`).
//
// The expected files examined are the ones `replay` compares with its line matcher:
//   - a CLI case: `stdout`, `stderr` and `effects`, and every file of `<name>.out/`, except a
//     float file; when the `.toml` key exists it is the one that counts and the neighbouring file
//     is not read, as in `replay`;
//   - an HTTP case: `<name>.body` and `<name>.effects` (headers are compared line by line, with
//     no wildcard).
//
// A file marked `binary`, or whose lines are compared in any order (`unordered` in the
// configuration), or that is not UTF-8, is compared without a wildcard.
//
// A CLI case that `app record` wrote (an entry in `go-anything.cases.json`) reads its wildcards
// only in the fields the recording made wild (`wild`): elsewhere a `...` line is text the original
// printed, compared as written, and it does not block. A case with no entry (written by hand, or
// from an older recording) reads them everywhere. An HTTP case always reads them.
//
// The reference calls the helpers `replay` uses (`app::CLI_TEXT_FIELDS`, `app::wild_in`,
// `app::has_line_wildcard`...). internal/app keeps its counterparts unexported (textFields,
// wildIn, hasLineWildcard, fileField in internal/app/replay.go, config.go and text.go), and this
// package may not change it: they are restated below, each next to the name of the one it
// mirrors. A change there must be made here too.
//
// Whatever is opened goes through the repository's file guard (evidence.Open), and nothing other
// than what `replay` reads is opened. A file that is not opened (a link that leaves the
// repository, a named pipe) may hold a wildcard: that is a blocker in its own right, never a
// silence, and it cannot be waived, since nothing says what would be waived. What `replay` ignores
// (a `<name>.out` that is a plain file, or a link to a file) does not block.

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	toml "github.com/pelletier/go-toml/v2"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// maxDepth is the maximum depth of a `<name>.out` folder; beyond it, the folder is refused.
const maxDepth = 32

// cliTextFields are the expected texts of a CLI case compared with the line wildcard: app's
// `textFields` (rust-anything's `app::CLI_TEXT_FIELDS`).
var cliTextFields = []string{"stdout", "stderr", app.EffectsExt}

// httpTextFields are the expected texts of an HTTP case, and whether the case's `binary` flag
// applies to each (rust-anything's `http::HTTP_TEXT_FIELDS`): the effects are always text.
var httpTextFields = []struct {
	field         string
	binaryApplies bool
}{{"body", true}, {app.EffectsExt, false}}

// lineWildcard is app's `lineWildcard`: the expected line that stands for any number of lines.
const lineWildcard = "..."

// hasLineWildcard is app's `hasLineWildcard`.
func hasLineWildcard(text string) bool {
	if text == "" {
		return false
	}
	for _, l := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if l == lineWildcard {
			return true
		}
	}
	return false
}

// readsLineWildcards: the comparison reads `...` lines as wildcards, given what the recording
// says of the file (rust-anything's `app::reads_line_wildcards`).
func readsLineWildcards(binary, unordered bool) bool { return !binary && !unordered }

// wildIn is app's `wildIn`: a case `app record` wrote reads wildcards only where it made them.
func wildIn(entry *app.CaseEntry, field string) bool {
	if entry == nil {
		return true
	}
	return contains(entry.Wild, field)
}

// fileField is app's `fileField`: the name of a written file's field.
func fileField(path string) string { return "file " + filepath.ToSlash(path) }

// Found is a blocker: an expected file with a wildcard, or a file that could not be opened.
type Found struct {
	// ID is `wildcard:<case>#<field>@<content hash>`, or `wildcard:unread:<path>`.
	ID string
	// Case is `cli:<name>` or `http:<name>`; the path of a file that could not be tied to a case.
	Case  string
	Field string
	// Unread is why the file is not opened, when that is the case.
	Unread *string
}

func foundWildcard(c, field string, data []byte) Found {
	return Found{ID: "wildcard:" + c + "#" + field + "@" + evidence.FNV16(string(data)), Case: c, Field: field}
}

func foundUnread(c, field, path, why string) Found {
	return Found{ID: "wildcard:unread:" + path, Case: c, Field: field, Unread: &why}
}

// rules are what a reading of the cases needs to know about the recording's configuration: the
// answers `replay` gives to "is this order free?" and "is this file a float file?". A
// configuration that is missing or does not build exempts nothing: it only removes files from the
// examination.
type rules struct {
	config *app.Config
	// recorded is what `app record` kept of each CLI case: the fields where `replay` reads its
	// wildcards. A case with no entry reads them everywhere.
	recorded map[string]app.CaseEntry
}

func newRules(root string, sources *evidence.Sources) *rules {
	r := &rules{recorded: recordedEntries(root)}
	if sources.Config != nil {
		if _, err := app.NewNormalizers(sources.Config); err == nil {
			r.config = sources.Config
		}
	}
	return r
}

func (r *rules) wildIn(name, field string) bool {
	if e, ok := r.recorded[name]; ok {
		return wildIn(&e, field)
	}
	return wildIn(nil, field)
}

func (r *rules) unordered(name, field string) bool {
	return r.config != nil && contains(r.config.Unordered[name], field)
}

func (r *rules) isFloatFile(rel string) bool {
	if r.config == nil {
		return false
	}
	_, ok := r.config.FloatFiles[rel]
	return ok
}

// scanWildcards lists the expected files of the cases of sources that have a line wildcard, or
// that were not opened, sorted by id.
func scanWildcards(root string, sources *evidence.Sources) []Found {
	r := newRules(root, sources)
	var found []Found
	for _, c := range sources.CLI {
		scanCLI(root, r, c.Name, &found)
	}
	for _, req := range sources.HTTP {
		scanHTTP(root, r, req.Name, &found)
	}
	// A case `.toml` or a case folder that was not opened: its expected files are the ones
	// `replay` would read.
	for _, refused := range sources.Refused {
		path, why, ok := strings.Cut(refused, ": ")
		if !ok {
			path, why = refused, "not opened"
		}
		if path == evidence.CasesDir || strings.HasPrefix(path, evidence.CasesDir+"/") {
			found = append(found, foundUnread(path, "case", path, why))
		}
	}
	sort.SliceStable(found, func(i, j int) bool { return found[i].ID < found[j].ID })
	out := found[:0]
	for i, f := range found {
		if i > 0 && sameFound(f, found[i-1]) {
			continue
		}
		out = append(out, f)
	}
	return out
}

func sameFound(a, b Found) bool {
	if a.ID != b.ID || a.Case != b.Case || a.Field != b.Field || (a.Unread == nil) != (b.Unread == nil) {
		return false
	}
	return a.Unread == nil || *a.Unread == *b.Unread
}

// caseDoc opens and parses a case `.toml`; ok is false when there is nothing more to read (the
// fault, if any, is already in found).
func caseDoc(root, c, rel string, found *[]Found) (map[string]any, bool) {
	opened := evidence.Open(root, rel)
	switch {
	case opened.IsRefused():
		*found = append(*found, foundUnread(c, "case", rel, opened.Refused))
		return nil, false
	case !opened.IsText():
		// The case vanished between two reads: it will not replay either.
		return nil, false
	}
	var doc map[string]any
	if err := toml.Unmarshal([]byte(opened.Text), &doc); err != nil {
		*found = append(*found, foundUnread(c, "case", rel, "does not parse: "+err.Error()))
		return nil, false
	}
	return doc, true
}

func scanCLI(root string, r *rules, name string, found *[]Found) {
	c := "cli:" + name
	doc, ok := caseDoc(root, c, evidence.CasesDir+"/"+name+".toml", found)
	if !ok {
		return
	}
	binary, _ := doc["binary"].(bool)
	for _, field := range cliTextFields {
		if !readsLineWildcards(binary, r.unordered(name, field)) || !r.wildIn(name, field) {
			continue
		}
		// The `.toml` key first, otherwise the file `<name>.<field>`, as `replay` reads it.
		if text, inline := doc[field].(string); inline {
			examine(c, field, []byte(text), found)
		} else {
			examineFile(root, c, field, evidence.CasesDir+"/"+name+"."+field, found)
		}
	}
	scanOut(root, r, name, c, found)
}

func scanHTTP(root string, r *rules, name string, found *[]Found) {
	c := "http:" + name
	dir := evidence.CasesDir + "/" + evidence.HTTPDir
	doc, ok := caseDoc(root, c, dir+"/"+name+".toml", found)
	if !ok {
		return
	}
	response, _ := doc["response"].(map[string]any)
	responseBinary, _ := response["binary"].(bool)
	for _, f := range httpTextFields {
		// The effects of an HTTP case are compared as text, even in a case marked binary.
		binary := f.binaryApplies && responseBinary
		if readsLineWildcards(binary, r.unordered(name, f.field)) {
			examineFile(root, c, f.field, dir+"/"+name+"."+f.field, found)
		}
	}
}

// recordedEntries are the entries of `go-anything.cases.json`, read under the repository's file
// guard. A file that is missing, refused or unreadable gives no entry: every case then reads its
// wildcards everywhere, which removes nothing from the examination (and `replay` stops by itself
// on a file it cannot read).
func recordedEntries(root string) map[string]app.CaseEntry {
	opened := evidence.Open(root, evidence.CasesDir+"/"+app.MetaFile)
	if !opened.IsText() {
		return nil
	}
	var meta app.CaseMeta
	if err := json.Unmarshal([]byte(opened.Text), &meta); err != nil {
		return nil
	}
	return meta.Cases
}

// scanOut examines the files of `<name>.out/`: `replay` compares them as text (never `binary`),
// except those the configuration declares as float files. It does not follow a link inside this
// folder, and it reads `<name>.out` only if it is a folder (a link to a folder counts): a plain
// file, a link to a file or a broken link is not read by `replay`, so it does not block. A link
// that leaves the repository stays refused, whatever its target: nothing says what would be
// waived.
func scanOut(root string, r *rules, name, c string, found *[]Found) {
	dir := evidence.CasesDir + "/" + name + ".out"
	full := filepath.Join(root, filepath.FromSlash(dir))
	if _, err := os.Lstat(full); err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			*found = append(*found, foundUnread(c, "out", dir, "could not be examined: "+err.Error()))
		}
		return
	}
	if !evidence.StaysInside(root, dir) {
		*found = append(*found, foundUnread(c, "out", dir, "a link that leaves the repository"))
		return
	}
	if st, err := os.Stat(full); err != nil || !st.IsDir() {
		return
	}
	var files []string
	walkOut(root, dir, 0, &files, func(path, why string) {
		*found = append(*found, foundUnread(c, "out", path, why))
	})
	for _, rel := range files {
		inside := strings.TrimPrefix(rel, dir+"/")
		// The field name is the one `replay` gives the file.
		field := fileField(inside)
		if r.isFloatFile(inside) || !readsLineWildcards(false, r.unordered(name, field)) || !r.wildIn(name, field) {
			continue
		}
		examineFile(root, c, "out/"+inside, rel, found)
	}
}

// walkOut lists the plain files under dir, in a fixed order. A folder that does not resolve
// under the root, or that is too deep, is refused; a link in the folder is not followed, as in
// `replay`.
func walkOut(root, dir string, depth int, files *[]string, refuse func(path, why string)) {
	if depth > maxDepth {
		refuse(dir, "too deep to be a folder of written files")
		return
	}
	entries, err := evidence.List(root, dir)
	if err != nil {
		refuse(dir, err.Error())
		return
	}
	for _, entry := range entries {
		rel := dir + "/" + entry
		st, err := os.Lstat(filepath.Join(root, filepath.FromSlash(rel)))
		switch {
		case err != nil:
		case st.IsDir():
			walkOut(root, rel, depth+1, files, refuse)
		case st.Mode().IsRegular():
			*files = append(*files, rel)
		}
	}
}

func examineFile(root, c, field, rel string, found *[]Found) {
	opened := evidence.OpenBytes(root, rel)
	switch {
	case opened.IsRefused():
		*found = append(*found, foundUnread(c, field, rel, opened.Refused))
	case opened.IsBytes():
		examine(c, field, opened.Bytes, found)
	}
}

// examine: a line wildcard in UTF-8 is an item; what is not UTF-8 is compared by bytes.
func examine(c, field string, data []byte, found *[]Found) {
	if utf8.Valid(data) && hasLineWildcard(string(data)) {
		*found = append(*found, foundWildcard(c, field, data))
	}
}
