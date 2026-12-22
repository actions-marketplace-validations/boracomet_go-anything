package gate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// `gate --base <ref>`: rust-anything's `guard.rs`. Everything a gate judges a port by is in the
// repository, so a branch can weaken its own judge: record fewer cases, delete a test, raise a
// tolerance, replace a dependency. The baseline in `.go-anything/` is not committed, so a fresh
// clone (CI, a reviewer) has nothing to compare with. With a base the gate reads the same files
// out of that commit, and fails on each change that makes it easier to pass or that changes what
// it compares with. It does not say a change is wrong: whoever reads the list can accept exactly
// that list, by its digest (`--accept-trust-changes`).

// TrustName is the check's name.
const TrustName = "trust changes"

const digestLead = "SHA-256 of this list: "

var digestText = regexp.MustCompile(`^[0-9a-f]{64}$`)

// ParseTrustDigest reads what `--accept-trust-changes` is given: the whole digest, so that no
// prefix and no "yes" accepts a list.
func ParseTrustDigest(text string) (string, error) {
	digest := strings.ToLower(strings.TrimSpace(text))
	if !digestText.MatchString(digest) {
		return "", errors.New("--accept-trust-changes expects the 64 hex digits `gate --base` prints under its list")
	}
	return digest, nil
}

// trustChange is one line of the list. Content is a hash of what exactly changed, so two
// different changes that read the same are two different lists.
type trustChange struct{ Text, Content string }

func (c trustChange) line() string { return c.Text + " [" + c.Content[:12] + "]" }

// trustList collects changes.
type trustList []trustChange

// add appends a line. Names come from the branch under review, so a character that could start a
// line of its own or reorder the text is written out.
func (l *trustList) add(content any, format string, args ...any) {
	var shown strings.Builder
	for _, r := range fmt.Sprintf(format, args...) {
		if unicode.IsControl(r) || r >= 0x2028 && r <= 0x202E || r >= 0x2066 && r <= 0x2069 {
			fmt.Fprintf(&shown, "\\u{%x}", r)
		} else {
			shown.WriteRune(r)
		}
	}
	*l = append(*l, trustChange{Text: shown.String(), Content: hashJSON(content)})
}

func (l trustList) digest(module string) string {
	lines := [][2]string{}
	for _, c := range l {
		lines = append(lines, [2]string{c.Text, c.Content})
	}
	return hashJSON([]any{core.Name + "/trust-changes@1", module, lines})
}

func (l trustList) lines() []string {
	var out []string
	for _, c := range l {
		out = append(out, c.line())
	}
	return out
}

// some is "`a`, `b` and 3 more".
func some(names []string) string {
	const shown = 5
	list := strings.Join(names[:min(len(names), shown)], ", ")
	if len(names) > shown {
		list += fmt.Sprintf(" and %d more", len(names)-shown)
	}
	return list
}

func quoted(names []string) []string {
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = "`" + n + "`"
	}
	return out
}

// moved says what happened to a setting; short values are shown.
func moved(was string, had bool, is string, has bool) string {
	switch {
	case !had && is != "" && len(is) < 80:
		return "is new, " + is
	case !had:
		return "is new"
	case !has:
		return "is gone"
	case was != "" && is != "" && len(was) < 80 && len(is) < 80:
		return "changed, " + was + " -> " + is
	}
	return "changed"
}

// changesSince is the list of what makes now easier to pass than before.
func changesSince(before, now *snapshot) trustList {
	var out trustList
	manifestChanges(before, now, &out)
	caseChanges(before, now, &out)
	for _, list := range []struct {
		file    string
		was, is []trustRow
	}{{core.KnownDiffsFile, before.knownDiffs, now.knownDiffs}, {knownfail.File, before.knownFailures, now.knownFailures}} {
		names, ids := idsByName(addedRows(list.was, list.is))
		for _, name := range names {
			out.add(ids[name], "%s: %d new %s for `%s`", list.file, len(ids[name]), plural(len(ids[name]), "entry", "entries"), name)
		}
	}
	recordedFromChanges(before, now, &out)
	testChanges(before, now, &out)
	names, ids := idsByName(addedRows(before.decisions, now.decisions))
	for _, name := range names {
		out.add(ids[name], "%s is new or changed", name)
	}
	return out
}

func manifestChanges(before, now *snapshot, out *trustList) {
	old, cur := before.manifest, now.manifest
	if cur == nil {
		if old != nil {
			out.add(nil, "%s is gone", core.ManifestFile)
		}
		return
	}
	if old != nil {
		for _, f := range []struct{ name, was, is string }{
			{"root", before.root, now.root}, {"unit", old.Unit, cur.Unit},
			{"language", string(old.Language), string(cur.Language)}, {"bridge kind", string(old.Kind), string(cur.Kind)},
		} {
			if f.was != f.is {
				out.add([]string{f.was, f.is}, "%s: the %s changed, %s -> %s", core.ManifestFile, f.name, f.was, f.is)
			}
		}
		was, is := surface(old), surface(cur)
		for _, what := range sortedNames(was) {
			switch {
			case is[what] == nil:
				out.add(was[what], "%s: %s is no longer checked", core.ManifestFile, what)
			case !slices.Equal(is[what], was[what]):
				out.add([][]string{was[what], is[what]}, "%s: the signature of %s changed", core.ManifestFile, what)
			}
		}
		for _, k := range cur.Kept {
			if !slices.ContainsFunc(old.Kept, func(o core.Kept) bool { return o.Name == k.Name }) {
				out.add(k.Reason, "%s: `%s` now stays in the original", core.ManifestFile, k.Name)
			}
		}
	} else {
		old = &core.Manifest{}
	}
	if cur.FloatTolerance > old.FloatTolerance {
		was := "none"
		if old.FloatTolerance != 0 {
			was = fmt.Sprint(old.FloatTolerance)
		}
		out.add([]float64{old.FloatTolerance, cur.FloatTolerance}, "%s: the float tolerance is larger, %s -> %v", core.ManifestFile, was, cur.FloatTolerance)
	}
	for _, s := range []struct {
		on   bool
		what string
	}{
		{cur.IgnoreKeyOrder && !old.IgnoreKeyOrder, "key order is now ignored"},
		{old.Messages && !cur.Messages, "error messages are no longer compared"},
		{now.legacy && !before.legacy, "the recording is now marked `legacy_recording`, which skips its fingerprint checks"},
	} {
		if s.on {
			out.add(nil, "%s: %s", core.ManifestFile, s.what)
		}
	}
}

func sortedNames[V any](m map[string]V) []string {
	names := make([]string, 0, len(m))
	for name := range m {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// surface is what of the original is checked, by name: functions, classes and batches, with their
// signatures. Where they are in the file is left out, and so is what `refresh` notes about the
// port's own types.
func surface(m *core.Manifest) map[string][]string {
	out := map[string][]string{}
	put := func(kind, name string, v any) {
		data, _ := json.Marshal(v)
		var fields any
		_ = json.Unmarshal(data, &fields)
		data, _ = json.Marshal(withoutPlaces(fields))
		key := kind + " `" + name + "`"
		out[key] = append(out[key], string(data))
	}
	for _, e := range m.Exports {
		put("function", e.Name, e)
	}
	for _, c := range m.Classes {
		put("class", c.Name, c)
	}
	for _, b := range m.Batches {
		put("batch", b.Function+":"+b.Param, b)
	}
	return out
}

func withoutPlaces(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for _, key := range []string{"line", "typed", "index", "index_ranks"} {
			delete(x, key)
		}
		for key, value := range x {
			x[key] = withoutPlaces(value)
		}
	case []any:
		for i, value := range x {
			x[i] = withoutPlaces(value)
		}
	}
	return v
}

// caseChanges names the function and how many of its calls; never a case itself, which may hold
// what was recorded from real use.
func caseChanges(before, now *snapshot, out *trustList) {
	answers := map[string][]string{}
	for _, r := range addedRows(before.cases, now.cases) {
		answers[r.Call] = append(answers[r.Call], r.ID)
	}
	var gone, changed []trustRow
	for _, r := range addedRows(now.cases, before.cases) {
		if left := answers[r.Call]; len(left) > 0 {
			answers[r.Call] = left[:len(left)-1]
			changed = append(changed, trustRow{Name: r.Name, ID: r.ID + " " + left[len(left)-1]})
		} else {
			gone = append(gone, r)
		}
	}
	names, ids := idsByName(changed)
	for _, name := range names {
		out.add(ids[name], "%s: the recorded answer of %s of `%s` changed", core.CasesFile, count(len(ids[name]), "call"), name)
	}
	names, ids = idsByName(gone)
	for _, name := range names {
		out.add(ids[name], "%s: %s of `%s` no longer recorded", core.CasesFile, count(len(ids[name]), "call"), name)
	}

	// The recorded runs of a hand-written port: `<case>.toml` says what is run, and the files
	// beside it what it must do.
	if len(before.appCases) == 0 {
		return
	}
	folder := path.Base(app.CasesDir)
	caseOf := func(file string) string {
		top, _, _ := strings.Cut(file, "/")
		for i := len(top) - 1; i > 0; i-- {
			if top[i] == '.' && before.appCases[top[:i]+".toml"] != "" {
				return top[:i]
			}
		}
		return ""
	}
	lost, differ, others := []string{}, map[string][][3]string{}, [][3]string{}
	files := map[string]string{}
	for _, m := range []map[string]string{before.appCases, now.appCases} {
		for file := range m {
			files[file] = ""
		}
	}
	for _, file := range sortedNames(files) {
		was, is := before.appCases[file], now.appCases[file]
		name := caseOf(file)
		switch {
		case was == is, was == "" && name == "", file == app.MetaFile && is != "":
			// Unchanged, a new case, or the index of the cases, which any new case changes.
		case name != "" && now.appCases[name+".toml"] == "":
			if file == name+".toml" {
				lost = append(lost, name)
			}
		case name != "":
			differ[name] = append(differ[name], [3]string{file, was, is})
		default:
			others = append(others, [3]string{file, was, is})
		}
	}
	if len(lost) > 0 {
		out.add(lost, "%s: %s no longer recorded: %s", folder, count(len(lost), "case"), some(quoted(lost)))
	}
	if names := sortedNames(differ); len(names) > 0 {
		out.add(differ, "%s: what %s %s or runs changed: %s", folder, count(len(names), "case"), plural(len(names), "expects", "expect"), some(quoted(names)))
	}
	var rest []string
	for _, f := range others {
		if f[0] == app.ConfigFile {
			out.add(f, "%s/%s, which says how the original runs and how output is compared, %s", folder, f[0], moved("", true, "", f[2] != ""))
		} else {
			rest = append(rest, f[0])
		}
	}
	if len(rest) > 0 {
		out.add(others, "%s: %s changed or gone: %s", folder, count(len(rest), "other file"), some(rest))
	}
}

func recordedFromChanges(before, now *snapshot, out *trustList) {
	was, is := before.recordedFrom, now.recordedFrom
	if was == nil || is == nil {
		return
	}
	if left, _ := was["dropped"].(float64); left > 0 {
		if n, ok := is["dropped"].(float64); !ok || n < left {
			shown := "none"
			if ok {
				shown = fmt.Sprint(n)
			}
			out.add([]any{was["dropped"], is["dropped"]}, "%s: `dropped` is lower, %v -> %s", core.RecordedFromFile, left, shown)
		}
	}
	if allowed, ok := was["loosened"].(map[string]any); ok {
		current, _ := is["loosened"].(map[string]any)
		var gone, looser []string
		for _, field := range sortedNames(allowed) {
			value, ok := current[field]
			if !ok {
				gone = append(gone, field)
				continue
			}
			// A setting the manifest changed too is named there.
			switch field {
			case "float_tolerance":
				w, _ := allowed[field].(float64)
				if n, _ := value.(float64); n > w && tolerance(before) == tolerance(now) {
					looser = append(looser, field)
				}
			case "messages":
				if allowed[field] == true && value != true && now.manifest != nil && now.manifest.Messages {
					looser = append(looser, field)
				}
			case "ignore_key_order":
				if allowed[field] != true && value == true && (now.manifest == nil || !now.manifest.IgnoreKeyOrder) {
					looser = append(looser, field)
				}
			}
		}
		for _, f := range []struct {
			fields []string
			what   string
		}{{gone, "no longer holds"}, {looser, "allows more:"}} {
			if len(f.fields) > 0 {
				out.add([]any{was["loosened"], is["loosened"]}, "%s: `loosened` %s %s", core.RecordedFromFile, f.what, strings.Join(quoted(f.fields), ", "))
			}
		}
	}
	if before.original != nil && now.original == nil {
		out.add(before.original, "%s no longer names the files of the original", core.RecordedFromFile)
	}
}

func tolerance(s *snapshot) float64 {
	if s.manifest == nil {
		return 0
	}
	return s.manifest.FloatTolerance
}

func testChanges(before, now *snapshot, out *trustList) {
	if now.lifted && !before.lifted {
		out.add(nil, "%s/%s: the module is now marked lifted, so `build`, `api` and `behavior` do not run", appDir, core.ManifestFile)
	}
	differ := func(name string) [2][]string {
		_, added := idsByName(addedRows(before.code, now.code))
		_, gone := idsByName(addedRows(now.code, before.code))
		return [2][]string{gone[name], added[name]}
	}
	for _, c := range []struct {
		what    string
		was, is int
		worse   bool
	}{
		{rowTests, before.tests, now.tests, now.tests < before.tests},
		{rowAssertions, before.asserts, now.asserts, now.asserts < before.asserts},
		{rowSkips, before.skipped, now.skipped, now.skipped > before.skipped},
	} {
		if c.worse {
			out.add([]any{c.was, c.is, differ(c.what)}, "%s: %d -> %d", c.what, c.was, c.is)
		}
	}
	for _, h := range now.runs.hiddenSince(before.runs) {
		names := ""
		if len(h.names) > 0 {
			names = " (" + some(quoted(h.names)) + ")"
		}
		out.add([]any{h.was, h.is, h.names, differ(h.what)}, "%s a plain `go test` may leave out: %d -> %d%s", h.what, h.was, h.is, names)
	}
	for _, folder := range sortedNames(now.runs.mains) {
		was, had := before.runs.mains[folder]
		if is := now.runs.mains[folder]; was != is {
			out.add([]string{was, is}, "`TestMain` in %s/ %s: it decides which tests of that package run", folder, moved("", had, "", true))
		}
	}
	for _, mark := range trustMarks {
		if was, is := before.marks[mark], now.marks[mark]; is > was {
			out.add([]any{was, is, differ(mark)}, "`%s` marks in the code: %d -> %d", mark, was, is)
		}
	}
}

// surroundings is what the port is built and compared with. It is only listed against a base that
// has the module: everything around a new module is new.
func surroundings(before, now *snapshot, out *trustList) {
	if before.original != nil && now.original != nil {
		var differ []string
		for _, file := range bothNames(before.original, now.original) {
			if before.original[file] != now.original[file] {
				differ = append(differ, file)
			}
		}
		if len(differ) > 0 {
			out.add([]any{before.original, now.original}, "the original changed: %s", some(differ))
		}
	}
	settings := func(was, is map[string]string, shown bool, skip func(key string, gone bool) bool) {
		for _, key := range bothNames(was, is) {
			w, had := was[key]
			i, has := is[key]
			if had == has && w == i || skip != nil && skip(key, !has) {
				continue
			}
			content := []any{w, had, i, has}
			if !shown {
				w, i = "", ""
			}
			out.add(content, "%s %s", key, moved(w, had, i, has))
		}
	}
	// A dependency that is gone is one thing less to trust.
	settings(before.deps, now.deps, true, func(key string, gone bool) bool {
		return gone && (strings.Contains(key, ": [require] ") || strings.Contains(key, ": [tool] ") || strings.Contains(key, ": [use] "))
	})
	var indirect []string
	moves := map[string][2]string{}
	for _, name := range sortedNames(now.indirect) {
		if was := before.indirect[name]; was != now.indirect[name] {
			indirect = append(indirect, name)
			moves[name] = [2]string{was, now.indirect[name]}
		}
	}
	if len(indirect) > 0 {
		out.add(moves, "go.mod: %s new or changed: %s", count(len(indirect), "indirect requirement"), some(indirect))
	}
	for _, key := range sortedNames(now.sums) {
		if was, ok := before.sums[key]; ok && was != now.sums[key] {
			out.add([]string{was, now.sums[key]}, "go.sum: the checksum of %s changed", key)
		}
	}
	var vendored []string
	for _, file := range bothNames(before.vendor, now.vendor) {
		if before.vendor[file] != now.vendor[file] {
			vendored = append(vendored, file)
		}
	}
	if len(vendored) > 0 {
		out.add([]any{before.vendor, now.vendor}, "vendor/: %s new, changed or gone: %s", count(len(vendored), "file"), some(vendored))
	}
	settings(before.files, now.files, false, nil)
}

func bothNames(a, b map[string]string) []string {
	all := map[string]bool{}
	for name := range a {
		all[name] = true
	}
	for name := range b {
		all[name] = true
	}
	return sortedNames(all)
}

// trustComparison is a module against a commit. There is "" when the commit has no such module.
type trustComparison struct {
	commit, here, there string
	found               bool
	changes             trustList
	hint                string
}

// compareWithBase compares the module on disk, uncommitted changes included, with base.
func compareWithBase(moduleDir, base string, hand bool) (*trustComparison, error) {
	if err := checkBase(base); err != nil {
		return nil, err
	}
	dir, err := filepath.EvalSymlinks(moduleDir)
	if err != nil {
		return nil, err
	}
	repo, err := repositoryOf(dir)
	if err != nil {
		return nil, err
	}
	commit, err := resolveBase(repo, base)
	if err != nil {
		return nil, err
	}
	rel, err := filepath.Rel(repo, dir)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, errors.New("the module is outside its repository")
	}
	c := &trustComparison{commit: commit, here: fromTop(rel)}

	owner, root, unit := "", "", ""
	if hand {
		owner = fromTop(path.Dir(c.here))
	} else {
		m, err := core.ReadManifest(dir)
		if err != nil {
			return nil, err
		}
		if root, err = m.OriginalRoot(dir); err != nil {
			return nil, err
		}
		if real, err := filepath.EvalSymlinks(root); err == nil {
			root = real
		}
		unit = m.Unit
		if owner, err = ownerIn(repo, root); err != nil {
			return nil, err
		}
	}
	now, err := readSnapshot(repo, c.here, owner, hand)
	if err != nil {
		return nil, err
	}
	now.lifted = now.lifted || liftedInto(moduleDir) != ""
	if c.there, c.found, err = placeAt(repo, commit, moduleDir, c.here, now.manifest); err != nil {
		return nil, err
	}
	if c.hint, err = baseHint(repo, base, commit); err != nil {
		return nil, err
	}
	folder := c.here
	var files []string
	if c.found {
		folder = c.there
		if files, err = gitTree(repo, commit, folder); err != nil {
			return nil, err
		}
	}
	scratch, err := os.MkdirTemp("", core.Name+"-base-*")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	if err := copyBase(repo, commit, scratch, files, folder, owner, hand); err != nil {
		return nil, err
	}
	before, err := readSnapshot(scratch, folder, owner, hand)
	if err != nil {
		return nil, fmt.Errorf("the module as it was in %s: %s", base, strings.ReplaceAll(err.Error(), scratch+string(filepath.Separator), ""))
	}
	c.changes = changesSince(before, now)
	if c.found {
		surroundings(before, now, &c.changes)
		if !hand && (before.original == nil || now.original == nil) {
			if err := originalChanges(repo, commit, root, owner, unit, &c.changes); err != nil {
				return nil, err
			}
		}
	}
	return c, nil
}

// fromTop writes a relative path as the snapshots do: with /, and "" for the top itself.
func fromTop(rel string) string {
	if rel = filepath.ToSlash(rel); rel == "." {
		return ""
	}
	return rel
}

// ownerIn is the original's folder from the top of the repository. An original in another
// repository has its decisions there, and one commit cannot speak for two repositories.
func ownerIn(repo, root string) (string, error) {
	rel, err := filepath.Rel(repo, root)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return fromTop(rel), nil
	}
	for _, file := range []string{DecisionsFile, evidence.BindingsFile} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(file))); err == nil {
			return "", fmt.Errorf("%s is in the original's repository, %s, and --base reads one repository", file, root)
		}
	}
	return "", nil
}

// placeAt finds the module in the commit: where it was asked for (a folder may have become a link
// since), where it is, or, for a module that moved, the one that is gone from there now and had the
// same unit or name.
func placeAt(repo, commit, moduleDir, here string, m *core.Manifest) (string, bool, error) {
	mark := "go.mod"
	if m != nil {
		mark = core.ManifestFile
	}
	places := []string{here}
	if asked, ok := askedPath(repo, moduleDir); ok && asked != here {
		places = []string{asked, here}
	}
	for _, place := range places {
		// The tree and not only the path: a link in the commit leads to another module.
		files, err := gitTree(repo, commit, place)
		if err != nil {
			return "", false, err
		}
		if slices.Contains(files, under(place, mark)) {
			return place, true, nil
		}
		if place == here {
			found, err := gitBlobs(repo, commit, []string{under(place, mark)})
			if err != nil {
				return "", false, err
			}
			if len(found) > 0 {
				return place, true, nil
			}
		}
	}
	if m == nil {
		return "", false, nil
	}
	all, err := gitTree(repo, commit, "")
	if err != nil {
		return "", false, err
	}
	var gone []string
	for _, p := range all {
		if path.Base(p) != core.ManifestFile {
			continue
		}
		at := filepath.Join(repo, filepath.FromSlash(p))
		if real, err := filepath.EvalSymlinks(at); err != nil || real != at {
			gone = append(gone, p)
		}
	}
	blobs, err := gitBlobs(repo, commit, gone)
	if err != nil {
		return "", false, err
	}
	for _, p := range gone {
		var old struct {
			Unit       string `json:"unit"`
			ModuleName string `json:"module_name"`
		}
		_ = json.Unmarshal(blobs[p].Data, &old)
		linked, err := filepath.EvalSymlinks(filepath.Join(repo, filepath.FromSlash(path.Dir(p))))
		if err == nil && linked == filepath.Join(repo, filepath.FromSlash(here)) ||
			old.Unit != "" && old.Unit == m.Unit || old.ModuleName != "" && old.ModuleName == m.ModuleName {
			return fromTop(path.Dir(p)), true, nil
		}
	}
	return "", false, nil
}

// askedPath is the module's folder as it was typed, from the top of the repository.
func askedPath(repo, moduleDir string) (string, bool) {
	asked, err := filepath.Abs(moduleDir)
	if err != nil {
		return "", false
	}
	for above := asked; ; above = filepath.Dir(above) {
		if real, err := filepath.EvalSymlinks(above); err == nil && real == repo {
			rel, err := filepath.Rel(above, asked)
			return fromTop(rel), err == nil
		}
		if above == filepath.Dir(above) {
			return "", false
		}
	}
}

// copyBase writes the files of the commit a snapshot reads into scratch.
func copyBase(repo, commit, scratch string, files []string, module, owner string, hand bool) error {
	want := map[string]bool{}
	inFolder := func(p, folder string) bool { return strings.HasPrefix(p, under(module, folder)+"/") }
	cases := path.Base(app.CasesDir)
	for _, p := range files {
		if inFolder(p, "vendor") || hand && inFolder(p, cases) {
			want[p] = true
			continue
		}
		skipped := false
		for _, part := range strings.Split(path.Dir(p), "/") {
			skipped = skipped || skippedDirs[part]
		}
		if !skipped && (strings.HasSuffix(p, ".go") || path.Base(p) == "go.mod") {
			want[p] = true
		}
	}
	for _, name := range []string{core.ManifestFile, core.CasesFile, core.KnownDiffsFile, knownfail.File,
		core.RecordedFromFile, core.PinnedFile, "go.mod", "go.sum", path.Base(obligations.SourceFile)} {
		want[under(module, name)] = true
	}
	// The app that may have lifted the module, beside it (liftedInto).
	if above := foldersAbove(module); len(above) >= 2 {
		want[under(above[1], appDir+"/"+core.ManifestFile)] = true
	}
	for _, file := range []string{DecisionsFile, evidence.BindingsFile} {
		want[under(owner, file)] = true
	}
	var workspaces []string
	for _, folder := range append([]string{module}, foldersAbove(module)...) {
		for _, name := range buildFiles {
			want[under(folder, name)] = true
		}
		workspaces = append(workspaces, under(folder, "go.work"))
	}
	found, err := gitBlobs(repo, commit, workspaces)
	if err != nil {
		return err
	}
	for _, p := range workspaces {
		if !found[p].File {
			continue
		}
		want[p] = true
		for _, used := range workspaceModules(found[p].Data) {
			if mod := path.Join(path.Dir(p), used, "go.mod"); !strings.HasPrefix(mod, "../") {
				want[mod] = true
			}
		}
	}
	paths := sortedNames(want)
	if found, err = gitBlobs(repo, commit, paths); err != nil {
		return err
	}
	for _, p := range paths {
		if _, ok := found[p]; !ok && slices.Contains(files, p) {
			return fmt.Errorf("git could not read %s from the commit (a partial or damaged clone)", p)
		}
	}
	if err := os.MkdirAll(filepath.Join(scratch, filepath.FromSlash(module)), 0o755); err != nil {
		return err
	}
	for _, p := range paths {
		blob := found[p]
		if !blob.File {
			continue
		}
		if !filepath.IsLocal(filepath.FromSlash(p)) {
			return fmt.Errorf("the commit holds a file outside the repository: %s", p)
		}
		to := filepath.Join(scratch, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(to, blob.Data, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// originalChanges compares the unit's own files where a recording does not name their digests: the
// commit's with those on disk.
func originalChanges(repo, commit, root, owner, unit string, out *trustList) error {
	rel, err := filepath.Rel(repo, filepath.Join(root, filepath.FromSlash(unit)))
	if err != nil || !filepath.IsLocal(rel) {
		return nil
	}
	at, ports := filepath.ToSlash(rel), under(owner, core.GoDir)+"/"
	list := []string{"ls-tree", "-r", "-z", "--name-only", "--full-tree", commit}
	if at != "." {
		list = append(list, "--", at)
	}
	listed, err := gitRead(repo, list...)
	if err != nil {
		return err
	}
	// `ls-files` reads the index and does not write it.
	present, err := gitRead(repo, "ls-files", "-z", "--cached", "--others", "--exclude-standard", "--", ":(top,literal)"+at)
	if err != nil {
		return err
	}
	files := map[string]bool{}
	for _, p := range append(splitNul(listed), splitNul(present)...) {
		if !strings.HasPrefix(p, ports) {
			files[p] = true
		}
	}
	names := sortedNames(files)
	before, err := gitBlobs(repo, commit, names)
	if err != nil {
		return err
	}
	var differ []string
	moves := map[string][2]string{}
	for _, p := range names {
		was, is := "", ""
		if blob := before[p]; blob.File {
			was = fileID(blob.Data)
		}
		data, err := os.ReadFile(filepath.Join(repo, filepath.FromSlash(p)))
		if err == nil {
			is = fileID(data)
		} else if !errors.Is(err, fs.ErrNotExist) {
			continue // a folder: a submodule or a link to one
		}
		if was != is {
			differ = append(differ, p)
			moves[p] = [2]string{was, is}
		}
	}
	if len(differ) > 0 {
		out.add(moves, "the original changed: %s", some(differ))
	}
	return nil
}

// trustCheck is the check, and what stands in for the baseline when the comparison found nothing
// or its list was accepted: the known differences and known failures the module has now, which
// the base has too or someone has read. Without it every entry would count as new on a fresh clone.
func trustCheck(moduleDir string, hand bool, opts Options, notes *[]string) (Check, *Baseline) {
	found, err := compareWithBase(moduleDir, opts.Base, hand)
	if err != nil {
		return Check{Name: TrustName, Status: Fail, Detail: fmt.Sprintf("could not compare with %s: %v", opts.Base, err),
			Fix: "give --base a commit this clone has, or gate without it"}, nil
	}
	short := found.commit[:min(12, len(found.commit))]
	list := found.changes.lines()
	digest := found.changes.digest(found.here)
	accepted := slices.Contains(opts.AcceptTrustChanges, digest)
	hint := ""
	if found.hint != "" {
		hint = "; " + found.hint
	}
	if !found.found {
		note := fmt.Sprintf("new module: %s (%s) has none at %s, so nothing was compared", opts.Base, short, found.here)
		if len(list) > 0 {
			note += ". It starts with: " + strings.Join(list, "; ") + ". " + digestLead + digest
		}
		*notes = append(*notes, note)
		c := warn(TrustName, fmt.Sprintf("not compared: %s (%s) has no module here%s", opts.Base, short, hint))
		if accepted {
			return c, reviewed(moduleDir)
		}
		return c, nil
	}
	from := fmt.Sprintf("%s (%s)", opts.Base, short)
	if found.there != found.here {
		from += ", where the module was " + found.there
	}
	if len(list) == 0 {
		return pass(TrustName, "found no weaker check or changed reference since "+from+hint), reviewed(moduleDir)
	}
	total := count(len(list), "change")
	if accepted {
		*notes = append(*notes, fmt.Sprintf("%s to what the gate checks since %s, accepted with --accept-trust-changes %s: %s", total, from, digest, strings.Join(list, "; ")))
		return pass(TrustName, fmt.Sprintf("%s since %s, accepted by the digest of the list%s", total, from, hint)), reviewed(moduleDir)
	}
	return Check{Name: TrustName, Status: Fail,
		Detail: fmt.Sprintf("%s since %s to what the gate checks or compares with%s\n- %s\n%s%s", total, from, hint, strings.Join(list, "\n- "), digestLead, digest),
		Fix:    fmt.Sprintf("undo each change listed, then run gate again; whoever answers for the port can keep them after reading each line: --accept-trust-changes %s (it stops counting when the list changes)", digest)}, nil
}

// reviewed is the baseline a comparison with a base stands for: the lists as they are now.
func reviewed(moduleDir string) *Baseline {
	entries, err := knownDiffs(moduleDir)
	if err != nil {
		return nil
	}
	n := len(entries)
	b := &Baseline{KnownDiffs: &n, KnownDiffEntries: knownDiffFingerprints(entries), KnownDiffsAccepted: &n, KnownFailures: []string{}}
	listed, err := knownfail.Read(moduleDir)
	if err != nil {
		return nil
	}
	for _, e := range listed {
		b.KnownFailures = append(b.KnownFailures, e.ID())
	}
	return b
}
