package analyze

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
	"github.com/boracomet/go-anything/internal/walk"
)

const (
	samplesPerRisk = 3
	// minCandidateLOC: units smaller than this are not suggested as a first port.
	minCandidateLOC = 20
	// maxReadyHighHits: a unit with more high-severity risk hits than this is `caution`, not
	// `ready`.
	maxReadyHighHits = 25
)

// compiled are the extensions of compiled or packaged files: what someone may point `analyze`
// at instead of source.
var compiled = []string{
	"apk", "aab", "ipa", "xapk", "jar", "war", "aar", "class", "dex", "exe", "dll", "so", "dylib",
	"wasm", "pyc", "msi", "appimage",
}

const compiledHint = "go-anything ports source code: it parses functions, records what they do, and " +
	"checks the Go port against the running original. A compiled app (an APK, a JAR, an .exe) has " +
	"no source to port and no way to record it function by function. Point it at the app's source " +
	"folder instead; for an app you only have as a binary, writing a new Go app from its visible " +
	"behavior is a separate project"

// Options changes what Run does.
type Options struct {
	// Lang is the source language; detected from the repository when empty.
	Lang core.Lang
	// WholeApp adds the whole-app plan: entry points and shape, every dependency, pieces in port
	// order and decisions for the user.
	WholeApp bool
	// AllowNoFiles plans a folder that holds no file of Lang without calling it the wrong
	// language: `obligations` reads an entry named in its source file that discovery cannot see.
	AllowNoFiles bool
	// Scope plans only part of the repository; the zero value plans every file.
	Scope Scope
}

// analyzers lists the registered languages that can be analyzed.
func analyzers() []lang.Analyzer {
	var out []lang.Analyzer
	for _, p := range core.Plugins() {
		if a, ok := p.(lang.Analyzer); ok {
			out = append(out, a)
		}
	}
	return out
}

// Detect picks the language of a repository by the plugins' scores: the highest wins, the first
// by name on a tie. ok is false when no plugin finds anything.
func Detect(root string) (lang.Analyzer, bool) {
	var best lang.Analyzer
	bestScore := 0
	for _, a := range analyzers() {
		if s := a.Detect(root); s > bestScore {
			best, bestScore = a, s
		}
	}
	return best, best != nil
}

// Run analyzes the repository at root and returns the plan.
func Run(root string, opts Options) (*Report, error) {
	info, err := os.Stat(root)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, fmt.Errorf("no folder %s", root)
		}
		return nil, fmt.Errorf("reading %s: %w", root, err)
	}
	if !info.IsDir() {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(root), "."))
		for _, c := range compiled {
			if c == ext {
				return nil, fmt.Errorf("%s is a compiled .%s file. %s", root, ext, compiledHint)
			}
		}
		return nil, fmt.Errorf("%s is a file; `analyze` takes the folder of a project's source code", root)
	}
	// A C++ codebase is not a C one, whatever its `.h` headers look like: say so before the C
	// adapter fails on almost every file.
	cpp, cFiles := countCPlusPlus(root)
	moreCPlusPlus := cpp > cFiles
	if moreCPlusPlus && opts.Lang == "" {
		if detected, ok := Detect(root); !ok || detected.Lang() == core.LangC {
			return nil, fmt.Errorf("this looks like a C++ codebase (%d C++ files, %d .c files): there is no C++ adapter yet. "+
				"Port it through its running app with `app record` and `app replay`; `--lang c` still analyzes its .c and .h files",
				cpp, cFiles)
		}
	}
	var an lang.Analyzer
	if opts.Lang != "" {
		p, err := core.PluginFor(opts.Lang)
		if err != nil {
			return nil, err
		}
		a, ok := p.(lang.Analyzer)
		if !ok {
			return nil, fmt.Errorf("source language %s: %w", opts.Lang.DisplayName(), core.ErrNotImplemented)
		}
		an = a
	} else if a, ok := Detect(root); ok {
		an = a
	} else if p, err := core.PluginFor(core.LangTS); err == nil {
		// Like the reference, an unrecognizable folder is analyzed as TS/JS.
		an, _ = p.(lang.Analyzer)
	}
	if an == nil {
		return nil, fmt.Errorf("no source language is registered: %w", core.ErrNotImplemented)
	}
	ws, err := an.Discover(root)
	if err != nil {
		return nil, err
	}
	var scoped *ScopeReport
	if opts.Scope.active() {
		if scoped, err = opts.Scope.apply(ws); err != nil {
			return nil, err
		}
	}
	facts := make([]*lang.FileFacts, len(ws.Files))
	var notUTF8 []string
	for i, file := range ws.Files {
		text, lossy, ok := readSource(filepath.Join(root, filepath.FromSlash(file.Path)))
		if !ok {
			continue
		}
		if lossy {
			notUTF8 = append(notUTF8, file.Path)
		}
		f := scan(an, root, file.Path, text)
		if f == nil {
			f = &lang.FileFacts{}
		}
		if lossy {
			// A file read with replacement characters is a file the scan may have misread:
			// count it as a parse error, so its unit is `caution` and says the results are
			// partial.
			f.ParseErrors++
		}
		facts[i] = f
	}
	report := build(root, an, ws, facts, opts.Lang != "")
	report.Scope = scoped
	if moreCPlusPlus && an.Lang() == core.LangC {
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"this looks like a C++ codebase (%d C++ files, %d .c files) and there is no C++ adapter yet: "+
				"only the .c and .h files are read, and the plan may be wrong. Port the running app with `app record` and `app replay`", cpp, cFiles))
	}
	if len(notUTF8) > 0 {
		what, them := "1 source file is", "it"
		if len(notUTF8) != 1 {
			what, them = fmt.Sprintf("%d source files are", len(notUTF8)), "them"
		}
		report.Warnings = append(report.Warnings, fmt.Sprintf(
			"%s not valid UTF-8 and read with replacement characters (results for their units are "+
				"partial): %s. Save %s as UTF-8 to analyze %s.",
			what, strings.Join(notUTF8, ", "), them, them))
	}
	// A language the folder does not hold (a typo, or code in a subfolder) would read like a
	// finished plan with nothing to do. Any file of the language counts, UI and tests included,
	// and the warnings (files hidden by ignore rules) say why the plan would have been empty.
	if len(ws.Files) == 0 && !opts.AllowNoFiles {
		if detected, ok := Detect(root); ok && detected.Lang() != an.Lang() {
			var reasons strings.Builder
			for _, w := range report.Warnings {
				// The mixed-folder warning only advises `--lang`: the error ends with that advice.
				if opts.Lang != "" && strings.Contains(w, "one repository is analyzed as one language") {
					continue
				}
				reasons.WriteString(". " + w)
			}
			fix := ""
			if opts.Lang != "" {
				fix = fmt.Sprintf(". Drop --lang, or pass --lang %s", detected.Lang())
			}
			return nil, fmt.Errorf("no %s source files found; the code here looks like %s%s%s",
				an.Name(), detected.Name(), reasons.String(), fix)
		}
	}
	checkBridgeable(root, an, report)
	if opts.WholeApp {
		report.WholeApp = wholeApp(root, an, ws, report)
	}
	return report, nil
}

// countCPlusPlus counts the C++ source and header files of a folder, and its `.c` files.
func countCPlusPlus(root string) (cpp, c int) {
	files, err := walk.Files(root, nil)
	if err != nil {
		return 0, 0
	}
	for _, f := range files {
		switch strings.ToLower(filepath.Ext(f)) {
		case ".cpp", ".cc", ".cxx", ".c++", ".hpp", ".hh", ".hxx", ".h++", ".mm":
			cpp++
		case ".c":
			c++
		}
	}
	return cpp, c
}

// rootScanner is a language whose reading of a file also needs the folder it is in (a TS/JS file's
// package.json says how Node loads it).
type rootScanner interface {
	ScanIn(root, path, text string) *lang.FileFacts
}

func scan(an lang.Analyzer, root, path, text string) *lang.FileFacts {
	if s, ok := an.(rootScanner); ok {
		return s.ScanIn(root, path, text)
	}
	return an.Scan(path, text)
}

// readSource reads a source file. A file that is not UTF-8 (Latin-1 Java, UTF-16 PowerShell
// saved from the ISE) is decoded rather than skipped: UTF-16 by its byte-order mark, anything
// else with replacement characters. lossy says the text may not be what the file holds.
func readSource(path string) (text string, lossy, ok bool) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", false, false
	}
	if utf8.Valid(data) {
		return string(data), false, true
	}
	decode := func(le bool) (string, bool) {
		body := data[2:]
		// A byte left over is a code unit cut off: the text is not what was written.
		if len(body)%2 != 0 {
			return "", false
		}
		units := make([]uint16, len(body)/2)
		for i := range units {
			if le {
				units[i] = uint16(body[2*i]) | uint16(body[2*i+1])<<8
			} else {
				units[i] = uint16(body[2*i])<<8 | uint16(body[2*i+1])
			}
		}
		return string(utf16.Decode(units)), true
	}
	if len(data) >= 2 {
		switch {
		case data[0] == 0xff && data[1] == 0xfe:
			if s, ok := decode(true); ok {
				return s, false, true
			}
		case data[0] == 0xfe && data[1] == 0xff:
			if s, ok := decode(false); ok {
				return s, false, true
			}
		}
	}
	var b strings.Builder
	for len(data) > 0 {
		r, size := utf8.DecodeRune(data)
		if r == utf8.RuneError && size == 1 {
			b.WriteRune(utf8.RuneError)
		} else {
			b.Write(data[:size])
		}
		data = data[size:]
	}
	return b.String(), true, true
}

// checkBridgeable counts each unit's exports that can cross a bridge, with the rules `bridge`
// applies (the plugin's Exports is the same call `bridge` makes). A unit whose exports are all
// shaped for the original's runtime (plugin objects, callbacks) cannot be ported without an
// API change: it is marked `caution` and left out of `start_here`.
func checkBridgeable(root string, an lang.Analyzer, report *Report) {
	for i := range report.Units {
		unit := &report.Units[i]
		exports, bridgeable := 0, 0
		first := ""
		// A plugin that counts differently from its Exports (TS/JS reads the `<script>` of
		// components, which `bridge` skips) says so through this optional interface.
		if c, ok := an.(interface {
			CountExports(root, unit string) (exports, bridgeable int, err error)
		}); ok {
			if e, b, err := c.CountExports(root, unit.ID); err == nil {
				exports, bridgeable = e, b
			}
		} else if ue, err := an.Exports(root, unit.ID); err == nil && ue != nil {
			exports = len(ue.Exports) + len(ue.Classes) + len(ue.Kept)
			bridgeable = len(ue.Exports) + len(ue.Classes)
			if bridgeable == 0 && len(ue.Kept) > 0 && an.Lang() == core.LangC {
				first = cBlockerNote(ue.Kept[0])
			}
		}
		unit.Exports = exports
		unit.Bridgeable = bridgeable
		// A unit that stays in the original keeps its status, but its exports are still there.
		if unit.Status == Keep || unit.Status == Blocked {
			continue
		}
		if exports > 0 && bridgeable == 0 {
			unit.Status = Caution
			note := "Every export is shaped for the original's runtime (functions, plugin objects, " +
				"iterators): porting the logic means adding a data-only function, an API change."
			if first != "" {
				note = first
			}
			unit.Notes = append([]string{note}, unit.Notes...)
		}
	}
	s := &report.Summary
	s.Ready, s.Caution, s.Blocked, s.Keep = 0, 0, 0, 0
	for _, u := range report.Units {
		switch u.Status {
		case Ready:
			s.Ready++
		case Caution:
			s.Caution++
		case Blocked:
			s.Blocked++
		case Keep:
			s.Keep++
		}
	}
	report.StartHere = startHere(report.Units)
	noteCautionStarts(report.Units, report.StartHere)
}

// cBlockerNote is the note for a C unit whose exports all stay in C when the first one crosses the C
// ABI fine and stays for what its body does (it reads the environment, prints): it names the export
// and the reason `bridge` gives, instead of the note about signatures. "" for an export that takes a
// pointer, a struct by value or a function pointer, which the signature note is about.
func cBlockerNote(k core.Kept) string {
	for _, abi := range []string{"pointer", "struct", "variadic", "separate parameters", "union", "ownership", "not a C scalar"} {
		if strings.Contains(k.Reason, abi) {
			return ""
		}
	}
	return fmt.Sprintf("Every export stays in C. The first, `%s`, %s: pass what it reads in as a parameter, "+
		"or keep it in C, rather than bridging a wrapper with plain arguments.", k.Name, k.Reason)
}

// noteCautionStarts: a `caution` unit is listed in `start_here` only when too few are ready; the
// report's table has no status column, so the unit says it itself.
func noteCautionStarts(units []UnitReport, start []string) {
	for i := range units {
		u := &units[i]
		if u.Status != Caution {
			continue
		}
		for _, id := range start {
			if id == u.ID {
				u.Notes = append(u.Notes, "Status caution: listed under start here only because "+
					"fewer than three units are ready. Read its risks before you pick it.")
				break
			}
		}
	}
}

// What an import specifier points at, for the unit that holds it.
type unitBuild struct {
	id           string
	pkg          int
	files        []int
	ui           bool
	loc          int
	loops        int
	risks        map[risks.Risk]*riskHits
	platforms    map[lang.Platform]bool
	deps         map[int]bool
	wsDeps       map[string]bool
	extDeps      map[string]bool
	unresolved   int
	decoded      []string
	parseErrors  int
	parseErrFile []int
	directTests  int
	fanIn        int
	// unfollowedRequires are the places that load a file whose path the scan does not work out.
	unfollowedRequires []string
}

type riskHits struct {
	count   int
	samples []string
}

func newUnitBuild(id string, pkg int) *unitBuild {
	return &unitBuild{
		id: id, pkg: pkg,
		risks:     map[risks.Risk]*riskHits{},
		platforms: map[lang.Platform]bool{},
		deps:      map[int]bool{},
		wsDeps:    map[string]bool{},
		extDeps:   map[string]bool{},
	}
}

func sortedKeys[K ~string | ~int](m map[K]bool) []K {
	out := make([]K, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}

func build(root string, an lang.Analyzer, ws *lang.Workspace, facts []*lang.FileFacts, requested bool) *Report {
	ix := lang.NewIndex(ws)
	// Group source and UI files into units.
	var units []*unitBuild
	unitIDs := map[string]int{}
	unitOf := make([]int, len(ws.Files))
	for i := range unitOf {
		unitOf[i] = -1
	}
	for i, file := range ws.Files {
		if file.Kind == lang.Test {
			continue
		}
		id := lang.UnitID(ws.Packages[file.Package], file.Path)
		u, ok := unitIDs[id]
		if !ok {
			units = append(units, newUnitBuild(id, file.Package))
			u = len(units) - 1
			unitIDs[id] = u
		}
		units[u].files = append(units[u].files, i)
		units[u].ui = units[u].ui || file.Kind == lang.UI
		unitOf[i] = u
	}

	// Aggregate facts and imports per unit; credit tests to what they import.
	packageTests := make([]int, len(ws.Packages))
	summary := Summary{Packages: len(ws.Packages)}
	pkgIndex := map[string]int{}
	for i, p := range ws.Packages {
		if _, dup := pkgIndex[p.Name]; !dup {
			pkgIndex[p.Name] = i
		}
	}
	for i, file := range ws.Files {
		switch file.Kind {
		case lang.Source:
			summary.SourceFiles++
		case lang.Test:
			summary.TestFiles++
		case lang.UI:
			summary.UIFiles++
		}
		f := facts[i]
		if f == nil {
			continue
		}
		if f.ParseErrors > 0 {
			summary.ParseErrors++
		}
		if file.Kind == lang.Test {
			packageTests[file.Package]++
			hitUnits := map[int]bool{}
			hitPackages := map[int]bool{}
			for _, imp := range f.Imports {
				r := an.Resolve(file.Path, imp.Specifier, ix)
				switch r.Kind {
				case lang.ToFile:
					if r.File >= 0 && r.File < len(unitOf) && unitOf[r.File] >= 0 {
						hitUnits[unitOf[r.File]] = true
					}
				case lang.ToWorkspacePackage:
					if p, ok := pkgIndex[r.Name]; ok {
						hitPackages[p] = true
					}
				}
			}
			for u := range hitUnits {
				units[u].directTests++
			}
			for p := range hitPackages {
				if p != file.Package {
					packageTests[p]++
				}
			}
			continue
		}
		u := unitOf[i]
		if u < 0 {
			continue
		}
		summary.LOC += f.LOC
		unit := units[u]
		unit.loc += f.LOC
		unit.loops += f.Loops
		unit.parseErrors += f.ParseErrors
		if f.ParseErrors > 0 {
			unit.parseErrFile = append(unit.parseErrFile, i)
		}
		for _, line := range f.UnfollowedRequires {
			unit.unfollowedRequires = append(unit.unfollowedRequires, fmt.Sprintf("%s:%d", file.Path, line))
		}
		for _, p := range f.Platforms {
			unit.platforms[p] = true
		}
		for risk, lines := range f.Risks {
			hits := unit.risks[risk]
			if hits == nil {
				hits = &riskHits{}
				unit.risks[risk] = hits
			}
			hits.count += len(lines)
			for _, line := range lines {
				sample := fmt.Sprintf("%s:%d", file.Path, line)
				// Several hits on one line count separately but share one sample, so the slots
				// go to distinct locations.
				if len(hits.samples) < samplesPerRisk && !contains(hits.samples, sample) {
					hits.samples = append(hits.samples, sample)
				}
			}
		}
		for _, d := range f.Decoded {
			unit.decoded = append(unit.decoded, fmt.Sprintf("%s: `%s` is decoded inside (%s, %s:%d): %s",
				d.Function, d.Param, d.Call, file.Path, d.Line, lang.DecodedInputAdvice))
		}
		for _, n := range f.Notes {
			unit.decoded = append(unit.decoded, fmt.Sprintf("%s (%s:%d)", n.Text, file.Path, n.Line))
		}
		for _, imp := range f.Imports {
			r := an.Resolve(file.Path, imp.Specifier, ix)
			switch r.Kind {
			case lang.ToFile:
				if r.File >= 0 && r.File < len(unitOf) {
					if v := unitOf[r.File]; v >= 0 && v != u {
						unit.deps[v] = true
					}
				}
			case lang.ToWorkspacePackage:
				if r.Name != ws.Packages[unit.pkg].Name {
					unit.wsDeps[r.Name] = true
				}
			case lang.ToExternal:
				if !imp.TypeOnly {
					unit.extDeps[r.Name] = true
				}
			case lang.Unresolved:
				if !imp.TypeOnly {
					unit.unresolved++
				}
			}
		}
	}
	for _, unit := range units {
		for v := range unit.deps {
			units[v].fanIn++
		}
	}

	edges := make([][]int, len(units))
	for i, u := range units {
		edges[i] = sortedKeys(u.deps)
	}
	waves, cycles := Waves(edges)
	// A unit needs the host runtime when it, or anything it imports, uses its APIs.
	needsHost := make([]bool, len(units))
	for i, u := range units {
		var ps []lang.Platform
		for p := range u.platforms {
			ps = append(ps, p)
		}
		needsHost[i] = an.NeedsHost(ps)
	}
	hostReach := reaches(edges, needsHost)
	// A package is host-only when its source root needs the host; build scripts beside it do
	// not count.
	hostPackages := map[int]bool{}
	for u, unit := range units {
		src := ws.Packages[unit.pkg].SrcRoot
		if hostReach[u] && (src == "" || strings.HasPrefix(unit.id, src+"/")) {
			hostPackages[unit.pkg] = true
		}
	}
	ctx := &scoreCtx{
		an: an, ws: ws, units: units, packageTests: packageTests,
		hostPackages: hostPackages, hostReach: hostReach, waves: waves, cycles: cycles,
	}
	reports := make([]UnitReport, len(units))
	for u := range units {
		reports[u] = score(u, ctx)
	}
	sort.Slice(reports, func(i, j int) bool { return reports[i].ID < reports[j].ID })
	for _, r := range reports {
		switch r.Status {
		case Ready:
			summary.Ready++
		case Caution:
			summary.Caution++
		case Blocked:
			summary.Blocked++
		case Keep:
			summary.Keep++
		}
	}
	summary.Units = len(reports)

	start := startHere(reports)
	noteCautionStarts(reports, start)
	report := &Report{
		Schema:       Schema,
		Language:     an.Lang(),
		Summary:      summary,
		Packages:     packageReports(ws, reports, packageTests, hostPackages),
		Units:        reports,
		StartHere:    start,
		Dependencies: dependencyReports(reports, an),
		langName:     an.Name(),
		registry:     an.Registry(),
	}
	if report.Units == nil {
		report.Units = []UnitReport{}
	}
	if report.StartHere == nil {
		report.StartHere = []string{}
	}
	if len(ws.Files) == 0 {
		report.Warnings = emptyWarnings(root, an, requested)
	}
	return report
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// emptyWarnings says why a plan with no source file is empty.
func emptyWarnings(root string, an lang.Analyzer, requested bool) []string {
	var warnings []string
	hidden := walk.IgnoredFiles(root, an.Extensions())
	compiledFiles := countCompiled(root)
	if hidden == 0 && compiledFiles > 0 {
		warnings = append(warnings, fmt.Sprintf("no source files were found, only %s. %s",
			count(compiledFiles, "compiled or packaged file"), compiledHint))
	}
	if hidden > 0 {
		verb := "are"
		if hidden == 1 {
			verb = "is"
		}
		warnings = append(warnings, fmt.Sprintf(
			"no source files were analyzed, but %s under %s %s excluded by ignore rules "+
				"(.gitignore or .ignore files in this repository); the plan is empty because of "+
				"them, not because there is nothing to port",
			count(hidden, an.Name()+" file"), root, verb))
	}
	// A mixed folder: files of another language are there, but this plan is for `an`, so they
	// are not sources here. Saying so beats "No unit to port was found" with no reason.
	others := otherLanguageSources(root, an)
	if len(others) > 0 {
		listed := make([]string, len(others))
		for i, o := range others {
			listed[i] = fmt.Sprintf("%s of %s", count(o.n, "file"), o.name)
		}
		warnings = append(warnings, fmt.Sprintf(
			"no %s source file was analyzed, but %s under %s: one repository is analyzed as one "+
				"language, and passing `--lang` picks another",
			an.Name(), strings.Join(listed, ", "), root))
	}
	// Source of another language that ignore rules exclude: named, not "no source of a supported
	// language" (upstream #1758).
	var ignoredOthers []string
	if len(others) == 0 {
		for _, other := range analyzers() {
			if other.Lang() == an.Lang() {
				continue
			}
			if n := walk.IgnoredFiles(root, other.Extensions()); n > 0 {
				ignoredOthers = append(ignoredOthers, fmt.Sprintf("%s of %s", count(n, "file"), other.Name()))
			}
		}
		sort.Strings(ignoredOthers)
		if len(ignoredOthers) > 0 {
			warnings = append(warnings, fmt.Sprintf(
				"no %s source file was analyzed, and %s under %s %s excluded by ignore rules "+
					"(.gitignore or .ignore files in this repository)",
				an.Name(), strings.Join(ignoredOthers, ", "), root, map[bool]string{true: "is", false: "are"}[len(ignoredOthers) == 1 && strings.HasPrefix(ignoredOthers[0], "1 file ")]))
		}
	}
	if hidden == 0 && compiledFiles == 0 && len(others) == 0 && len(ignoredOthers) == 0 && !requested {
		if _, ok := Detect(root); !ok {
			// As the reference's message writes it: TS/JS first, then the others.
			var names []string
			for _, a := range analyzers() {
				if a.Lang() == core.LangTS {
					names = append([]string{"TS/JS"}, names...)
				} else {
					names = append(names, a.Name())
				}
			}
			warnings = append(warnings, fmt.Sprintf(
				"no source files of a supported language (%s) under %s", strings.Join(names, ", "), root))
		}
	}
	return warnings
}

func countCompiled(root string) int {
	files, _ := walk.FilesWith(root, walk.Options{NoIgnoreFiles: true, IncludeHidden: true}, func(rel string, isDir bool) bool {
		return !isDir || strings.Count(rel, "/") < 4
	})
	n := 0
	for _, f := range files {
		ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(f), "."))
		for _, c := range compiled {
			if c == ext {
				n++
				break
			}
		}
	}
	return n
}

type otherCount struct {
	name string
	n    int
}

// otherLanguageSources counts the source files of *other* registered languages under root.
// Counting them lets the plan say why a mixed folder came out empty instead of saying nothing.
func otherLanguageSources(root string, an lang.Analyzer) []otherCount {
	var out []otherCount
	files, _ := walk.Files(root, nil)
	for _, other := range analyzers() {
		if other.Lang() == an.Lang() {
			continue
		}
		n := 0
		for _, f := range files {
			ext := strings.TrimPrefix(filepath.Ext(f), ".")
			if !contains(other.Extensions(), ext) {
				continue
			}
			// That language's own discovery skips its dependency tree and virtual
			// environments, so counting those files would suggest a language that then finds
			// nothing. Only components inside `root` count.
			skipped := false
			parts := strings.Split(f, "/")
			for i := range parts[:len(parts)-1] {
				if other.SkipsDir(root, strings.Join(parts[:i+1], "/")) {
					skipped = true
					break
				}
			}
			if !skipped {
				n++
			}
		}
		if n > 0 {
			out = append(out, otherCount{other.Name(), n})
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

type scoreCtx struct {
	an           lang.Analyzer
	ws           *lang.Workspace
	units        []*unitBuild
	packageTests []int
	hostPackages map[int]bool
	hostReach    []bool
	waves        []int
	cycles       [][]int
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

func score(u int, ctx *scoreCtx) UnitReport {
	unit := ctx.units[u]
	all := ctx.units
	ws := ctx.ws
	pkgTests := ctx.packageTests[unit.pkg]
	wave := ctx.waves[u]
	cycle := ctx.cycles[u]
	var notes []string
	keep := unit.ui || unit.platforms[lang.Ui] || unit.platforms[lang.Editor]
	var blocking []string
	unknown := 0
	for _, dep := range sortedKeys(unit.extDeps) {
		m, ok := ctx.an.Lookup(dep)
		if ok && m.Fit == "none" {
			blocking = append(blocking, dep)
		}
		if !ok {
			unknown++
		}
	}

	riskPoints := 0.0
	highHits := 0
	for _, r := range risks.All() {
		hits := unit.risks[r]
		if hits == nil {
			continue
		}
		riskPoints += r.Severity().Weight() * math.Log(1+float64(hits.count))
		if r.Severity() == risks.High {
			highHits += hits.count
		}
	}
	// Readiness is a logarithm of each risk's count, so a hundred string slices cost little more
	// than ten: a unit with that many high-severity hits is not "ready" however short it is.
	sizePenalty := float64(unit.loc) / 40.0
	fanInPenalty := math.Min(float64(unit.fanIn)*1.5, 15.0)
	depPenalty := float64(len(blocking))*12.0 + float64(unknown)*4.0
	testBonus := 0.0
	if unit.directTests > 0 {
		testBonus = 10.0
	} else if pkgTests > 0 {
		testBonus = 4.0
	}
	readiness := clamp(100.0-riskPoints-sizePenalty-fanInPenalty-depPenalty+testBonus, 0, 100)

	_, dynamicCode := unit.risks[risks.DynamicCode]
	_, platformSpecific := unit.risks[risks.PlatformSpecific]
	var status Status
	switch {
	case platformSpecific:
		notes = append(notes, "Depends on the target (hardware registers, memory layout, inline "+
			"assembly): keep in C, since a recording on this machine cannot vouch for the target.")
		status = Keep
	case keep:
		if unit.platforms[lang.Editor] {
			notes = append(notes, "Runs in the editor's extension host: keep in TS.")
		} else {
			notes = append(notes, "UI code: keep in the original language.")
		}
		status = Keep
	case len(blocking) > 0 || dynamicCode:
		for _, dep := range blocking {
			notes = append(notes, fmt.Sprintf("`%s` has no Go equivalent.", dep))
		}
		if dynamicCode {
			notes = append(notes, "Uses dynamic code (eval, code built at runtime or computed imports).")
		}
		status = Blocked
	case readiness < 50.0 || unit.parseErrors > 0 || highHits > maxReadyHighHits || len(unit.unfollowedRequires) > 0:
		if highHits > maxReadyHighHits && readiness >= 50.0 && unit.parseErrors == 0 {
			notes = append(notes, fmt.Sprintf("%d places use constructs of high risk (string offsets, "+
				"regex features, hash order, ...): port it with care, or in smaller pieces.", highHits))
		}
		status = Caution
	default:
		status = Ready
	}
	reasons := append([]string(nil), notes...)
	if at := unit.unfollowedRequires; len(at) > 0 {
		notes = append(notes, fmt.Sprintf("`require` builds its path when the file loads in a way analyze does not follow (`%s`): "+
			"check which file it loads by hand.", strings.Join(at, "`, `")))
	}
	if unit.parseErrors > 0 {
		notes = append(notes, fmt.Sprintf("%s: results for this unit are partial.",
			count(unit.parseErrors, "parse error")))
	}
	if unknown > 0 {
		reg := ctx.an.Registry()
		if unknown == 1 {
			notes = append(notes, fmt.Sprintf("1 %s dependency not in the module table: check it by hand.", reg))
		} else {
			notes = append(notes, fmt.Sprintf("%d %s dependencies not in the module table: check them by hand.", unknown, reg))
		}
	}
	notes = append(notes, unit.decoded...)
	if unit.unresolved > 0 {
		if unit.unresolved == 1 {
			notes = append(notes, "1 import uses aliases or virtual modules and was not followed.")
		} else {
			notes = append(notes, fmt.Sprintf("%d imports use aliases or virtual modules and were not followed.", unit.unresolved))
		}
	}
	if len(cycle) > 1 {
		var others []string
		for _, v := range cycle {
			if all[v].id != unit.id {
				others = append(others, all[v].id)
			}
		}
		notes = append(notes, fmt.Sprintf("Import cycle with %s: port them together.", strings.Join(others, ", ")))
	}
	switch {
	case !keep && len(unit.deps) > 0:
		// A unit in wave 1 because it imports a sibling: say which, or the wave order is
		// unexplained.
		var names []string
		for _, v := range sortedKeys(unit.deps) {
			names = append(names, "`"+all[v].id+"`")
		}
		notes = append(notes, fmt.Sprintf("Imports %s: port %s first, or port them together.",
			strings.Join(names, ", "), plural(len(names), "it", "them")))
	case len(unit.deps) == 0 && !keep:
		if len(unit.wsDeps) == 0 {
			if len(unit.unfollowedRequires) == 0 {
				notes = append(notes, "Leaf: imports no other unit.")
			}
		} else {
			var names []string
			for _, d := range sortedKeys(unit.wsDeps) {
				names = append(names, "`"+d+"`")
			}
			notes = append(notes, fmt.Sprintf("Imports %s from another workspace package: port %s first.",
				strings.Join(names, ", "), plural(len(names), "that package", "those packages")))
		}
	}
	if unit.directTests > 0 {
		if unit.directTests == 1 {
			notes = append(notes, "1 test file imports it directly.")
		} else {
			notes = append(notes, fmt.Sprintf("%d test files import it directly.", unit.directTests))
		}
	} else if pkgTests == 0 && !keep {
		notes = append(notes, "No tests found: write characterization tests against the original code first.")
	}

	stringOps := 0
	if h := unit.risks[risks.StringOffsets]; h != nil {
		stringOps = h.count
	}
	per100 := func(n int) float64 {
		if unit.loc == 0 {
			return 0
		}
		return math.Round(float64(n)*100.0/float64(unit.loc)*10.0) / 10.0
	}
	density := per100(unit.loops + stringOps)
	// What a port would speed up is loops. String offsets are counted in `density` for what
	// they say about the code, but they are also a penalised risk: they must not buy priority.
	computeDensity := per100(unit.loops)
	bridge := BridgeKeep
	if !keep {
		bridge = bridgeOf(ctx.an.UnitBridge(!(ctx.hostReach[u] || ctx.hostPackages[unit.pkg])))
	}
	if bridge == BridgeWasm {
		notes = append(notes, "Portable code: a WASI module (GOOS=wasip1 GOARCH=wasm) would keep it "+
			"running in browsers and Node, but wasm is planned, not available yet: bridge it as a "+
			"C shared library, which runs with what Node already has.")
	}

	files := make([]string, len(unit.files))
	for i, f := range unit.files {
		files[i] = ws.Files[f].Path
	}
	sort.Strings(files)
	var riskReports []RiskReport
	for _, r := range risks.All() {
		if h := unit.risks[r]; h != nil {
			riskReports = append(riskReports, RiskReport{Risk: r, Severity: r.Severity(), Count: h.count, Samples: h.samples})
		}
	}
	sort.SliceStable(riskReports, func(i, j int) bool {
		a, b := riskReports[i], riskReports[j]
		if a.Severity != b.Severity {
			return a.Severity > b.Severity
		}
		return a.Count > b.Count
	})
	var platforms []lang.Platform
	for _, p := range []lang.Platform{lang.Node, lang.Browser, lang.Editor, lang.Ui} { // the reference's order
		if unit.platforms[p] {
			platforms = append(platforms, p)
		}
	}
	internal := make([]string, 0, len(unit.deps))
	for _, v := range sortedKeys(unit.deps) {
		internal = append(internal, all[v].id)
	}
	var bad []string
	for _, i := range unit.parseErrFile {
		bad = append(bad, ws.Files[i].Path)
	}
	sort.Strings(bad)
	return UnitReport{
		ID:              unit.id,
		Package:         ws.Packages[unit.pkg].Name,
		Files:           files,
		LOC:             unit.loc,
		Wave:            wave,
		Readiness:       uint(math.Round(readiness)),
		Status:          status,
		Bridge:          bridge,
		Platforms:       nonNil(platforms),
		Risks:           nonNilRisks(riskReports),
		InternalDeps:    nonNil(internal),
		WorkspaceDeps:   nonNil(sortedKeys(unit.wsDeps)),
		ExternalDeps:    nonNil(sortedKeys(unit.extDeps)),
		DirectTests:     unit.directTests,
		FanIn:           unit.fanIn,
		Density:         Float(density),
		Priority:        priority(readiness, computeDensity, unit.loc, unit.directTests, pkgTests),
		ParseErrors:     unit.parseErrors,
		ParseErrorFiles: bad,
		Notes:           nonNil(notes),
		Reasons:         reasons,
	}
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}

func nonNilRisks(s []RiskReport) []RiskReport {
	if s == nil {
		return []RiskReport{}
	}
	return s
}

func clamp(x, lo, hi float64) float64 { return math.Max(lo, math.Min(hi, x)) }

func startHere(units []UnitReport) []string {
	pick := func(statuses []Status, minLOC int) []UnitReport {
		var list []UnitReport
		for _, u := range units {
			ok := false
			for _, s := range statuses {
				if u.Status == s {
					ok = true
				}
			}
			if ok && u.LOC >= minLOC && u.Bridgeable > 0 {
				list = append(list, u)
			}
		}
		sort.SliceStable(list, func(i, j int) bool {
			a, b := list[i], list[j]
			switch {
			case a.Priority != b.Priority:
				return a.Priority > b.Priority
			case a.Readiness != b.Readiness:
				return a.Readiness > b.Readiness
			case a.Wave != b.Wave:
				return a.Wave < b.Wave
			case a.Density != b.Density:
				return a.Density > b.Density
			}
			return a.ID < b.ID
		})
		return list
	}
	list := pick([]Status{Ready}, minCandidateLOC)
	if len(list) < 3 {
		list = pick([]Status{Ready, Caution}, minCandidateLOC)
	}
	if len(list) == 0 {
		// Small repos: every unit is under the size floor.
		list = pick([]Status{Ready, Caution}, 1)
	}
	if len(list) > 10 {
		list = list[:10]
	}
	out := make([]string, len(list))
	for i, u := range list {
		out[i] = u.ID
	}
	return out
}

func packageReports(ws *lang.Workspace, units []UnitReport, packageTests []int, hostPackages map[int]bool) []PackageReport {
	names := map[string]int{}
	for i, p := range ws.Packages {
		if _, dup := names[p.Name]; !dup {
			names[p.Name] = i
		}
	}
	depsOf := make([][]int, len(ws.Packages))
	for i, p := range ws.Packages {
		set := map[int]bool{}
		for _, n := range append(append([]string(nil), p.Deps...), p.DevDeps...) {
			if j, ok := names[n]; ok && j != i {
				set[j] = true
			}
		}
		depsOf[i] = sortedKeys(set)
	}
	order := topological(depsOf)
	var reports []PackageReport
	for _, i := range order {
		p := ws.Packages[i]
		runtime := "portable"
		if hostPackages[i] {
			runtime = "node"
		}
		var wsDeps []string
		for _, j := range depsOf[i] {
			wsDeps = append(wsDeps, ws.Packages[j].Name)
		}
		var ids []string
		for _, u := range units {
			if u.Package == p.Name {
				ids = append(ids, u.ID)
			}
		}
		if len(ids) == 0 {
			continue
		}
		reports = append(reports, PackageReport{
			Name: p.Name, Dir: p.Dir, Runtime: runtime, WorkspaceDeps: nonNil(wsDeps),
			TestFiles: packageTests[i], Units: ids,
		})
	}
	for i := range reports {
		reports[i].Order = i + 1
	}
	if reports == nil {
		reports = []PackageReport{}
	}
	return reports
}

func dependencyReports(units []UnitReport, an lang.Analyzer) []DependencyReport {
	used := map[string]int{}
	for _, u := range units {
		if u.Status == Keep {
			continue
		}
		for _, d := range u.ExternalDeps {
			used[d]++
		}
	}
	out := []DependencyReport{}
	for name, n := range used {
		m, ok := an.Lookup(name)
		d := DependencyReport{Name: name, UsedBy: n, Fit: depFit(m, ok)}
		if ok {
			g := m.Go
			d.Go = &g
			d.Note = m.Note
		}
		out = append(out, d)
	}
	rank := func(fit string) int {
		switch fit {
		case "none":
			return 0
		case "unknown":
			return 1
		case "partial":
			return 2
		}
		return 3
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if rank(a.Fit) != rank(b.Fit) {
			return rank(a.Fit) < rank(b.Fit)
		}
		if a.UsedBy != b.UsedBy {
			return a.UsedBy > b.UsedBy
		}
		return a.Name < b.Name
	})
	return out
}

// priority is readiness balanced with how much a port would gain.
func priority(readiness, density float64, loc, directTests, packageTests int) uint {
	compute := math.Min(density*4.0, 50.0)
	tests := 0.0
	if directTests > 0 {
		tests = 30.0
	} else if packageTests > 0 {
		tests = 15.0
	}
	// Below ~80 lines a port rarely pays for its bridge; past ~600 it is too big for a first
	// step.
	var size float64
	switch {
	case loc < 80:
		size = float64(loc) / 4.0
	case loc < 600:
		size = 20.0
	default:
		size = 10.0
	}
	value := compute + tests + size
	return uint(clamp(math.Round(readiness*0.5+value*0.5), 0, 100))
}

// reaches says, for each node, whether it or anything reachable from it is flagged.
func reaches(edges [][]int, flagged []bool) []bool {
	out := append([]bool(nil), flagged...)
	for changed := true; changed; {
		changed = false
		for v := range edges {
			if out[v] {
				continue
			}
			for _, w := range edges[v] {
				if out[w] {
					out[v] = true
					changed = true
					break
				}
			}
		}
	}
	return out
}

// Waves orders port waves from strongly connected components: a unit comes after everything it
// imports. It returns each node's wave and the members of its component.
func Waves(edges [][]int) (wave []int, members [][]int) {
	n := len(edges)
	index := make([]int, n)
	for i := range index {
		index[i] = -1
	}
	low := make([]int, n)
	onStack := make([]bool, n)
	var stack []int
	next := 0
	var components [][]int
	var visit func(v int)
	visit = func(v int) {
		index[v] = next
		low[v] = next
		next++
		stack = append(stack, v)
		onStack[v] = true
		for _, w := range edges[v] {
			switch {
			case index[w] < 0:
				visit(w)
				low[v] = min(low[v], low[w])
			case onStack[w]:
				low[v] = min(low[v], index[w])
			}
		}
		if index[v] == low[v] {
			var component []int
			for len(stack) > 0 {
				w := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				onStack[w] = false
				component = append(component, w)
				if w == v {
					break
				}
			}
			components = append(components, component)
		}
	}
	for v := 0; v < n; v++ {
		if index[v] < 0 {
			visit(v)
		}
	}
	// Tarjan emits components after everything they reach, so dependencies come first.
	wave = make([]int, n)
	members = make([][]int, n)
	for _, component := range components {
		in := map[int]bool{}
		for _, v := range component {
			in[v] = true
		}
		w := 0
		for _, v := range component {
			for _, x := range edges[v] {
				if !in[x] && wave[x]+1 > w {
					w = wave[x] + 1
				}
			}
		}
		for _, v := range component {
			wave[v] = w
			members[v] = component
		}
	}
	return wave, members
}

// topological is Kahn's algorithm; nodes in cycles are appended in index order.
func topological(depsOf [][]int) []int {
	n := len(depsOf)
	remaining := make([]int, n)
	for i, d := range depsOf {
		remaining[i] = len(d)
	}
	var order []int
	done := make([]bool, n)
	for {
		next := -1
		for i := 0; i < n; i++ {
			if !done[i] && remaining[i] == 0 {
				next = i
				break
			}
		}
		if next < 0 {
			break
		}
		done[next] = true
		order = append(order, next)
		for i, deps := range depsOf {
			for _, d := range deps {
				if d == next {
					remaining[i]--
				}
			}
		}
	}
	for i := 0; i < n; i++ {
		if !done[i] {
			order = append(order, i)
		}
	}
	return order
}

func count(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}
