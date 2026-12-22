package gate

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/pelletier/go-toml/v2"
	"golang.org/x/mod/modfile"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/jsonv"
	"github.com/boracomet/go-anything/internal/knownfail"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/evidence"
)

// trustRow is one thing counted by its content: a recorded case, a known difference, a test, an
// escape hatch. Rows are compared as multisets, so order never matters.
type trustRow struct {
	Name string // what the list says
	Call string // recorded cases: the hash of the call without its answer
	ID   string // the hash of the whole thing
}

// snapshot is everything a gate judges a port by, read from a folder: the working tree, or the
// files of a commit written to a scratch folder. Both go through the same reader, so a difference
// between two snapshots is a difference between the two versions.
type snapshot struct {
	manifest       *core.Manifest
	root           string // the original's folder, from the top of the repository
	legacy, lifted bool

	cases, knownDiffs, knownFailures, decisions []trustRow

	tests, asserts, skipped int
	code                    []trustRow // tests, assertions and marks, by content
	marks                   map[string]int
	runs                    testRuns

	recordedFrom map[string]any
	original     map[string]string // nil: recorded-from.json names no file of the original

	deps     map[string]string // go.mod and go.work, a line per setting
	indirect map[string]string // go.mod's `// indirect` requirements
	sums     map[string]string // go.sum
	vendor   map[string]string
	files    map[string]string // files that change how the port is built or compared
	appCases map[string]string // hand-written port of an app: go/app-cases
}

const (
	rowTests      = "tests"
	rowAssertions = "assertions"
	rowSkips      = "skipped tests"
	lintIgnore    = "//lint:"
)

// trustMarks are the comments that tell a check to look away.
var trustMarks = []string{"// " + RecordedLiteralMarker, "// " + InfallibleMarker, "// " + SpawnsMarker, "// " + SafetyMarker, lintIgnore + "ignore"}

func hashText(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}

// fileID is a text file by its content; line ends do not count, since git may write either.
func fileID(data []byte) string {
	return hashText(string(bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))))
}

func hashJSON(v any) string {
	data, _ := json.Marshal(v)
	return hashText(string(data))
}

// readOptional reads a file that need not be there: absent is (nil, false, nil).
func readOptional(path string) ([]byte, bool, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	return bytes.TrimPrefix(data, []byte("\uFEFF")), true, nil
}

// under joins a folder of the repository and a name; the top is "".
func under(folder, name string) string {
	if folder == "" || folder == "." {
		return name
	}
	return folder + "/" + name
}

// foldersAbove are the folders above rel up to the top of the repository, the nearest first.
func foldersAbove(rel string) []string {
	var out []string
	for rel != "" && rel != "." {
		if rel = path.Dir(rel); rel == "." {
			rel = ""
		}
		out = append(out, rel)
	}
	return out
}

// readSnapshot reads the port at module (a path from top). owner is the original's folder, which
// holds the decisions; hand says the module is a port written by hand (`gate --build`), which has
// go/app-cases instead of a recording of its own.
func readSnapshot(top, module, owner string, hand bool) (*snapshot, error) {
	dir := filepath.Join(top, filepath.FromSlash(module))
	s := &snapshot{marks: map[string]int{}, deps: map[string]string{}, indirect: map[string]string{},
		sums: map[string]string{}, vendor: map[string]string{}, files: map[string]string{}, appCases: map[string]string{}}

	if _, ok, err := readOptional(filepath.Join(dir, core.ManifestFile)); err != nil {
		return nil, err
	} else if ok {
		m, err := core.ReadManifest(dir)
		if err != nil {
			return nil, err
		}
		s.manifest = m
		s.root = path.Clean(filepath.ToSlash(m.Root))
		if !filepath.IsAbs(filepath.FromSlash(m.Root)) {
			s.root = path.Join(module, filepath.ToSlash(m.Root))
		}
		s.legacy = legacyMarked(dir)
	}
	s.lifted = liftedInto(dir) != ""

	var err error
	if s.cases, err = caseRows(dir); err != nil {
		return nil, err
	}
	known, err := knownDiffs(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range known {
		fn, _ := e.Get("fn")
		s.knownDiffs = append(s.knownDiffs, trustRow{Name: orUnknown(fn.Str()), ID: hashText(e.String())})
	}
	listed, err := knownfail.Read(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range listed {
		s.knownFailures = append(s.knownFailures, trustRow{Name: e.Fn, ID: e.ID()})
	}

	s.readCode(dir, hand)
	if err := s.readRecordedFrom(dir); err != nil {
		return nil, err
	}
	for _, file := range []string{DecisionsFile, evidence.BindingsFile} {
		rows, err := decisionRows(filepath.Join(top, filepath.FromSlash(owner)), file)
		if err != nil {
			return nil, err
		}
		s.decisions = append(s.decisions, rows...)
	}
	if err := s.readBuild(top, module, dir); err != nil {
		return nil, err
	}
	if hand {
		if err := s.readAppCases(top, module); err != nil {
			return nil, err
		}
	}
	return s, nil
}

func orUnknown(name string) string {
	if name == "" {
		return "?"
	}
	return name
}

// caseRows are the recorded cases. Where a case came from is not part of it, and neither is the
// order of a line's members.
func caseRows(dir string) ([]trustRow, error) {
	data, ok, err := readOptional(filepath.Join(dir, core.CasesFile))
	if err != nil || !ok {
		return nil, err
	}
	var rows []trustRow
	for i, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		v, err := jsonv.Parse([]byte(line))
		if err != nil || v.Kind() != jsonv.Object {
			return nil, fmt.Errorf("%s line %d is not a recorded case", core.CasesFile, i+1)
		}
		members := map[string]string{}
		for _, m := range v.Members() {
			if m.Key != "from" {
				members[m.Key] = m.Value.String()
			}
		}
		var call []string
		for _, key := range []string{"fn", "args", "kwargs", "class", "ctor", "calls"} {
			call = append(call, members[key])
		}
		name, _ := v.Get("fn")
		if name.Str() == "" {
			name, _ = v.Get("class")
		}
		rows = append(rows, trustRow{Name: orUnknown(name.Str()), Call: hashJSON(call), ID: hashJSON(members)})
	}
	return rows, nil
}

// readCode counts what the port's Go files say about their own checks: tests, assertions, skips,
// the tests a plain `go test` may leave out, and the marks that make a check look away.
func (s *snapshot) readCode(dir string, hand bool) {
	var generated map[string][]byte
	if s.manifest != nil {
		generated, _ = generatedFiles(s.manifest)
	}
	files := loadGoFiles(dir, generated)
	if hand {
		files = handWritten(dir, files)
	}
	s.tests, s.asserts, s.skipped = countTests(files)
	s.runs = readTestRuns(dir, files)
	add := func(name, text string) {
		s.code = append(s.code, trustRow{Name: name, ID: hashText(oneLine(text))})
	}
	for _, f := range files {
		if f.AST == nil {
			continue
		}
		text := func(n ast.Node) string {
			return string(f.Src[f.Fset.Position(n.Pos()).Offset:min(f.Fset.Position(n.End()).Offset, len(f.Src))])
		}
		if f.Test {
			for _, d := range f.AST.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok && isTestFunc(fd) {
					add(rowTests, text(fd))
				}
			}
			eachTestCall(f, func(kind string, call *ast.CallExpr) {
				switch kind {
				case "assert":
					add(rowAssertions, text(call))
				case "skip":
					add(rowSkips, text(call))
				}
			})
		}
		if f.Generated {
			continue
		}
		mark := func(name string, line int) {
			s.marks[name]++
			add(name, strings.Join(f.lines[line-1:min(line+1, len(f.lines))], " "))
		}
		for _, marker := range []string{RecordedLiteralMarker, InfallibleMarker, SpawnsMarker, SafetyMarker} {
			if f.Test && marker != SafetyMarker {
				continue // these excuse the port's code, not its tests
			}
			lines, _ := f.markerLines(marker)
			for _, l := range lines {
				mark("// "+marker, l)
			}
		}
		for l, texts := range f.comments {
			for _, t := range texts {
				if strings.HasPrefix(t, lintIgnore+"ignore") || strings.HasPrefix(t, lintIgnore+"file-ignore") {
					mark(lintIgnore+"ignore", l)
				}
			}
		}
	}
}

func (s *snapshot) readRecordedFrom(dir string) error {
	data, ok, err := readOptional(filepath.Join(dir, core.RecordedFromFile))
	if err != nil || !ok {
		return err
	}
	if err := json.Unmarshal(data, &s.recordedFrom); err != nil {
		return fmt.Errorf("reading %s: %w", core.RecordedFromFile, err)
	}
	if files, ok := s.recordedFrom["file_sha256"].(map[string]any); ok {
		s.original = map[string]string{}
		for file, digest := range files {
			s.original[file] = fmt.Sprint(digest)
		}
	}
	return nil
}

// decisionRows are the entries of a decisions or bindings file, by what they decide. Who wrote
// one, when and why is not what it allows.
func decisionRows(root, rel string) ([]trustRow, error) {
	data, ok, err := readOptional(filepath.Join(root, filepath.FromSlash(rel)))
	if err != nil || !ok {
		return nil, err
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, fmt.Errorf("reading %s: %w", rel, err)
	}
	var rows []trustRow
	for table, value := range doc {
		entries, ok := value.([]any)
		if !ok {
			entries = []any{value}
		}
		for _, entry := range entries {
			what := ""
			if fields, ok := entry.(map[string]any); ok {
				for _, note := range []string{"adr", "date", "reason"} {
					delete(fields, note)
				}
				for _, key := range []string{"unit", "family", "obligation", "pattern"} {
					if text, ok := fields[key].(string); ok && what == "" {
						what = text
					}
				}
				if items, ok := fields["items"].([]any); ok && what == "" {
					var names []string
					for _, item := range items {
						names = append(names, fmt.Sprint(item))
					}
					what = strings.Join(names, ", ")
				}
			}
			rows = append(rows, trustRow{Name: strings.TrimSpace(fmt.Sprintf("%s: [[%s]] %s", rel, table, what)), ID: hashJSON(entry)})
		}
	}
	return rows, nil
}

// buildFiles change what a check says without being Go: staticcheck reads its settings from the
// module's folder and every folder above it.
var buildFiles = []string{"staticcheck.conf"}

// readBuild reads what the port is built and compared with besides its own code: go.mod, go.sum,
// a vendor folder, a go.work that reaches the module, staticcheck's settings and the pinned clock.
func (s *snapshot) readBuild(top, module, dir string) error {
	required := map[string]bool{}
	if data, ok, err := readOptional(filepath.Join(dir, "go.mod")); err != nil {
		return err
	} else if ok {
		mod, err := modfile.Parse("go.mod", data, nil)
		if err != nil {
			return err
		}
		for _, r := range mod.Require {
			required[r.Mod.Path] = true
		}
		s.addGoMod(mod)
	}
	if data, ok, err := readOptional(filepath.Join(dir, "go.sum")); err != nil {
		return err
	} else if ok {
		for _, line := range strings.Split(string(data), "\n") {
			if words := strings.Fields(line); len(words) == 3 {
				s.sums[words[0]+" "+words[1]] = words[2]
			}
		}
	}
	if err := eachFile(filepath.Join(dir, "vendor"), func(rel string, data []byte) {
		s.vendor[rel] = fileID(data)
	}); err != nil {
		return err
	}
	for _, folder := range append([]string{module}, foldersAbove(module)...) {
		label := func(name string) string {
			if folder == module {
				return "<module>/" + name
			}
			return under(folder, name)
		}
		names := buildFiles
		if folder == module {
			names = append([]string{core.PinnedFile}, names...)
		}
		at := filepath.Join(top, filepath.FromSlash(folder))
		for _, name := range names {
			if data, ok, err := readOptional(filepath.Join(at, name)); err != nil {
				return err
			} else if ok {
				s.files[label(name)] = fileID(data)
			}
		}
		if err := s.addGoWork(at, label("go.work"), required); err != nil {
			return err
		}
	}
	return nil
}

func (s *snapshot) addGoMod(mod *modfile.File) {
	put := func(kind, name, value string) {
		key := "go.mod: [" + kind + "]"
		if name != "" {
			key += " " + name
		}
		s.deps[key] = value
	}
	if mod.Go != nil {
		put("go", "", mod.Go.Version)
	}
	if mod.Toolchain != nil {
		put("toolchain", "", mod.Toolchain.Name)
	}
	for _, r := range mod.Require {
		if r.Indirect {
			s.indirect[r.Mod.Path] = r.Mod.Version
		} else {
			put("require", r.Mod.Path, r.Mod.Version)
		}
	}
	for _, r := range mod.Replace {
		put("replace", strings.TrimSpace(r.Old.Path+" "+r.Old.Version), strings.TrimSpace(r.New.Path+" "+r.New.Version))
	}
	for _, x := range mod.Exclude {
		put("exclude", x.Mod.Path+" "+x.Mod.Version, "")
	}
	for _, g := range mod.Godebug {
		put("godebug", g.Key, g.Value)
	}
	for _, t := range mod.Tool {
		put("tool", t.Path, "")
	}
	for _, i := range mod.Ignore {
		put("ignore", i.Path, "")
	}
}

// addGoWork reads a workspace file that reaches the module. Which modules it lists is the
// repository's business, except one that stands in for a module the port requires: that is a
// replace by another name.
func (s *snapshot) addGoWork(dir, label string, required map[string]bool) error {
	data, ok, err := readOptional(filepath.Join(dir, "go.work"))
	if err != nil || !ok {
		return err
	}
	work, err := modfile.ParseWork(label, data, nil)
	if err != nil {
		return err
	}
	put := func(kind, name, value string) {
		s.deps[strings.TrimSpace("/"+strings.TrimPrefix(label, "/")+": ["+kind+"] "+name)] = value
	}
	for _, r := range work.Replace {
		put("replace", strings.TrimSpace(r.Old.Path+" "+r.Old.Version), strings.TrimSpace(r.New.Path+" "+r.New.Version))
	}
	for _, g := range work.Godebug {
		put("godebug", g.Key, g.Value)
	}
	if work.Toolchain != nil {
		put("toolchain", "", work.Toolchain.Name)
	}
	for _, u := range work.Use {
		used, _, err := readOptional(filepath.Join(dir, filepath.FromSlash(u.Path), "go.mod"))
		if err != nil {
			return err
		}
		if name := modfile.ModulePath(used); required[name] {
			put("use", u.Path, name)
		}
	}
	return nil
}

// readAppCases reads the recorded runs a hand-written port is replayed against. The report of the
// last replay is not one of them.
func (s *snapshot) readAppCases(top, module string) error {
	folder := path.Base(app.CasesDir)
	err := eachFile(filepath.Join(top, filepath.FromSlash(module), folder), func(rel string, data []byte) {
		if rel != app.ReportFile {
			s.appCases[rel] = fileID(data)
		}
	})
	if err != nil {
		return err
	}
	name := path.Base(obligations.SourceFile)
	if data, ok, err := readOptional(filepath.Join(top, filepath.FromSlash(module), name)); err != nil {
		return err
	} else if ok {
		s.files["<module>/"+name] = fileID(data)
	}
	return nil
}

// eachFile reads every file under dir, by its path from dir. No folder is no file.
func eachFile(dir string, visit func(rel string, data []byte)) error {
	return filepath.WalkDir(dir, func(at string, d fs.DirEntry, err error) error {
		if err != nil {
			if at == dir && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		data, ok, err := readOptional(at)
		if err != nil || !ok {
			return nil // a link that leads nowhere, or to a folder
		}
		rel, err := filepath.Rel(dir, at)
		if err != nil {
			return err
		}
		visit(filepath.ToSlash(rel), data)
		return nil
	})
}

// addedRows are the rows of now that before does not have, counted: a row twice in now and once in
// before is added once.
func addedRows(before, now []trustRow) []trustRow {
	left := map[[2]string]int{}
	for _, r := range before {
		left[[2]string{r.Name, r.ID}]++
	}
	var out []trustRow
	for _, r := range now {
		if key := [2]string{r.Name, r.ID}; left[key] > 0 {
			left[key]--
		} else {
			out = append(out, r)
		}
	}
	return out
}

// idsByName groups rows by name, the names and the ids of each in order.
func idsByName(rows []trustRow) (names []string, ids map[string][]string) {
	ids = map[string][]string{}
	for _, r := range rows {
		if ids[r.Name] == nil {
			names = append(names, r.Name)
		}
		ids[r.Name] = append(ids[r.Name], r.ID)
	}
	sort.Strings(names)
	for _, n := range names {
		sort.Strings(ids[n])
	}
	return names, ids
}

// workspaceModules are the folders a go.work lists; none when it cannot be read, which the
// snapshot reports.
func workspaceModules(data []byte) []string {
	work, err := modfile.ParseWork("go.work", data, nil)
	if err != nil {
		return nil
	}
	var out []string
	for _, u := range work.Use {
		out = append(out, u.Path)
	}
	return out
}
