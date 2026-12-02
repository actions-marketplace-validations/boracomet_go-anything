package obligations_test

import (
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

// The seam the detectors plug into: a stand-in detector declares what the test tells it, and the
// registry turns that into obligations, sites and states. Port of the parts of
// tests/obligations_core_packages.rs, obligations_fail_closed.rs and obligations_surface.rs that
// are about the registry and not about one detector.

var surfaceFams = []obligations.Family{obligations.Command, obligations.Flag, obligations.Route, obligations.Env}

// byFile makes a detector that answers per file path.
func byFile(answers map[string]obligations.Surface) func(*obligations.File) obligations.Surface {
	return func(f *obligations.File) obligations.Surface { return answers[f.Path] }
}

func tsFake(answers map[string]obligations.Surface) *fake {
	return &fake{name: "ts-fake", lang: core.LangTS, families: surfaceFams, detect: byFile(answers)}
}

func TestADetectorsFindingsBecomeObligationsWhoseIDsNameTheFileAndNoPackage(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, tsFake(map[string]obligations.Surface{
		"src/a.ts": {Found: []obligations.Found{
			{Family: obligations.Command, Name: "build", Line: 3},
			{Family: obligations.Flag, Name: "--out", Line: 4, Scope: "build", Detail: "-o"},
			{Family: obligations.Flag, Name: "--verbose", Line: 5},
			{Family: obligations.Route, Name: "GET /users/:id", Line: 6, Detail: "handler"},
			{Family: obligations.Env, Name: "HOME", Line: 7},
			{Family: obligations.Env, Name: "HOME", Line: 8},
			{Family: obligations.Command, Name: "dup", Line: 9},
			{Family: obligations.Command, Name: "dup", Line: 12},
			{Family: obligations.Command, Name: "same-line", Line: 14},
			{Family: obligations.Command, Name: "same-line", Line: 14},
		}},
		"src/b.ts": {Found: []obligations.Found{
			{Family: obligations.Command, Name: "build", Line: 1},
			{Family: obligations.Env, Name: "HOME", Line: 2},
		}},
	}))
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n", "src/b.ts": "export const b = 1\n"}), core.LangTS)
	want := map[obligations.Family][]string{
		obligations.Command: {"command:src/a.ts#build", "command:src/a.ts#dup", "command:src/a.ts#dup~2", "command:src/a.ts#same-line", "command:src/b.ts#build"},
		obligations.Flag:    {"flag:src/a.ts#--verbose", "flag:src/a.ts#build/--out"},
		obligations.Route:   {"route:src/a.ts#GET /users/:id"},
		obligations.Env:     {"env:HOME"},
	}
	for f, w := range want {
		if got := ids(l, f); strings.Join(got, "|") != strings.Join(w, "|") {
			t.Errorf("%s:\n got %v\nwant %v", f, got, w)
		}
	}
	for _, o := range l.Of(obligations.Env) {
		if o.Site != "src/a.ts:7" {
			t.Errorf("the first read of a variable is its site: %s", o.Site)
		}
	}
	for _, o := range l.Of(obligations.Flag) {
		if o.Name == "--out" && (o.Detail == nil || *o.Detail != "-o") {
			t.Errorf("detail: %v", o.Detail)
		}
	}
	for _, f := range surfaceFams {
		r := family(l, f)
		if r.Completeness != obligations.Enumerated || r.Reason == nil || !strings.Contains(*r.Reason, "another way of declaring one would not be seen") {
			t.Errorf("%s: %+v", f, r)
		}
		if len(r.Detectors) != 1 || r.Detectors[0] != "ts-fake" {
			t.Errorf("%s detectors: %v", f, r.Detectors)
		}
	}
}

func TestADetectorIsGivenEveryReadFileOfItsLanguageAndNoOtherAndTheRecognisedLibrariesAreListed(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	var mu sync.Mutex
	seen := map[string]int{}
	d := &fake{name: "ts-fake", lang: core.LangTS, families: []obligations.Family{obligations.Command}, detect: func(f *obligations.File) obligations.Surface {
		mu.Lock()
		seen[f.Path]++
		mu.Unlock()
		if f.Lang != core.LangTS || len(f.Source) == 0 {
			t.Errorf("file: %+v", f)
		}
		if tree, err := f.Tree(); err != nil || tree == nil {
			t.Errorf("tree: %v", err)
		}
		return obligations.Surface{Recognised: []obligations.Recognised{{Family: obligations.Command, Name: "commander"}}}
	}}
	withDetector(t, d)
	other := &fake{name: "py-fake", lang: core.LangPython, families: surfaceFams, detect: func(f *obligations.File) obligations.Surface {
		t.Errorf("a detector of Python was given %s", f.Path)
		return obligations.Surface{}
	}}
	withDetector(t, other)
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n", "src/b.ts": "import './c.config'\nexport const b = 1\n", "src/c.config.ts": "export default {}\n"}), core.LangTS)
	for _, p := range []string{"src/a.ts", "src/b.ts", "src/c.config.ts"} {
		if seen[p] != 1 {
			t.Errorf("%s was given %d times", p, seen[p])
		}
	}
	if r := family(l, obligations.Command); r.Completeness != obligations.NoneFound || r.Reason == nil || *r.Reason != "commander declares no command" || strings.Join(r.Detectors, ",") != "ts-fake,commander" {
		t.Errorf("command: %+v", r)
	}
	// The families this detector does not cover stay unknown.
	if r := family(l, obligations.Flag); r.Completeness != obligations.Unknown {
		t.Errorf("flag: %+v", r)
	}
}

func TestNothingFoundIsNoneFoundOnlyWithoutTheEntryPointEndToEnd(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, tsFake(nil))
	plain := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n"}), core.LangTS)
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag, obligations.Route} {
		r := family(plain, f)
		if r.Completeness != obligations.NoneFound || r.Reason == nil || !strings.Contains(*r.Reason, "entry point in the manifests or the code (shape library)") {
			t.Errorf("%s: %+v", f, r)
		}
	}
	if r := family(plain, obligations.Env); r.Completeness != obligations.NoneFound {
		t.Errorf("env: %+v", r)
	}
	bin := build(t, repo(t, map[string]string{"package.json": `{"name": "app", "bin": {"app": "src/cli.js"}}`, "src/a.ts": "export const a = 1\n"}), core.LangTS)
	if bin.Shape != "cli" {
		t.Errorf("shape %s", bin.Shape)
	}
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		r := family(bin, f)
		if r.Completeness != obligations.Unknown || r.Reason == nil || !strings.Contains(*r.Reason, "the app has a CLI entry point but no argument parser was recognised") {
			t.Errorf("%s with a bin: %+v", f, r)
		}
	}
	// A bin that is a script of the repository is a command line: the Python counterpart.
	withoutDetectors(t, core.LangPython)
	withDetector(t, &fake{name: "py-fake", lang: core.LangPython, families: surfaceFams, detect: byFile(nil)})
	py := build(t, repo(t, map[string]string{"pyproject.toml": "[project]\nname = \"app\"\n[project.scripts]\napp = \"app.cli:main\"\n", "app/__init__.py": "", "app/cli.py": "def main():\n    pass\n"}), core.LangPython)
	if r := family(py, obligations.Command); py.Shape != "cli" || r.Completeness != obligations.Unknown {
		t.Errorf("python cli: %s %+v", py.Shape, r)
	}
}

func TestARecognisedParserProvesNothingWhileAnotherFileHasACommandSite(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, tsFake(map[string]obligations.Surface{
		"src/a.ts": {Recognised: []obligations.Recognised{{Family: obligations.Command, Name: "commander"}}},
		"src/b.ts": {Unresolved: []obligations.UnresolvedInFile{{Family: obligations.Command, Line: 7, Reason: "argv is read by hand"}}},
	}))
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n", "src/b.ts": "export const b = 1\n"}), core.LangTS)
	r := family(l, obligations.Command)
	if r.Completeness != obligations.Unknown || r.Reason == nil || *r.Reason != "1 site could not be enumerated (first at src/b.ts:7)" {
		t.Errorf("command: %+v", r)
	}
	if r := family(l, obligations.Flag); r.Completeness != obligations.NoneFound {
		t.Errorf("a site of the commands is not a site of the flags: %+v", r)
	}
	if got := sitesOf(l, obligations.Command); len(got) != 1 || got[0] != "src/b.ts:7 argv is read by hand" {
		t.Errorf("sites: %v", got)
	}
}

func TestAParseFailureInOneFileDoesNotHideWhatADetectorFoundElsewhere(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, tsFake(map[string]obligations.Surface{"src/ok.ts": {Found: []obligations.Found{{Family: obligations.Command, Name: "go", Line: 1}}}}))
	l := build(t, tsRepo(t, map[string]string{"src/ok.ts": "export const a = 1\n", "src/bad.ts": "export function ( {\n"}), core.LangTS)
	if got := ids(l, obligations.Command); len(got) != 1 {
		t.Errorf("commands: %v", got)
	}
	r := family(l, obligations.Command)
	if r.Completeness != obligations.Partial || r.Count != 1 {
		t.Errorf("a command found and a file that does not parse: %+v", r)
	}
}

func TestAnUnenumeratedSiteOfADetectorWinsOverItsFindings(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, tsFake(map[string]obligations.Surface{"src/a.ts": {
		Found:      []obligations.Found{{Family: obligations.Route, Name: "GET /", Line: 2}},
		Unresolved: []obligations.UnresolvedInFile{{Family: obligations.Route, Line: 9, Reason: "path computed"}, {Family: obligations.Route, Line: 3, Reason: "path matched by hand"}},
	}}))
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n"}), core.LangTS)
	r := family(l, obligations.Route)
	if r.Completeness != obligations.Partial || r.Reason == nil || *r.Reason != "2 sites could not be enumerated (first at src/a.ts:3)" {
		t.Errorf("route: %+v", r)
	}
	// Sites come out in line order.
	if got := sitesOf(l, obligations.Route); len(got) != 2 || !strings.HasPrefix(got[0], "src/a.ts:3 ") || !strings.HasPrefix(got[1], "src/a.ts:9 ") {
		t.Errorf("sites: %v", got)
	}
}

// ---- unknown packages ----------------------------------------------------------------------------

func uses(pkgs ...string) func(*obligations.File) obligations.Surface {
	return func(f *obligations.File) obligations.Surface {
		var s obligations.Surface
		for i, p := range pkgs {
			s.UnknownPackages = append(s.UnknownPackages, obligations.UnknownPackage{Package: p, Line: i + 2})
		}
		return s
	}
}

func TestAnUnknownPackageIsASiteOnTheFourSurfaceFamiliesAndNotOnTheOthers(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, &fake{name: "ts-fake", lang: core.LangTS, families: surfaceFams, detect: uses("mystery")})
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "import m from 'mystery'\nexport const a = 1\n"}), core.LangTS)
	reason := "package mystery is not one go-anything knows: it may declare commands, flags or routes, or read the environment"
	for _, f := range surfaceFams {
		if got := sitesOf(l, f); len(got) != 1 || got[0] != "src/a.ts:2 "+reason {
			t.Errorf("%s: %v", f, got)
		}
		// It beats the proof that no entry point exists.
		if family(l, f).Completeness != obligations.Unknown {
			t.Errorf("%s: %+v", f, family(l, f))
		}
	}
	for _, f := range []obligations.Family{obligations.Export, obligations.ErrorPath} {
		if got := sitesOf(l, f); len(got) != 0 {
			t.Errorf("%s: %v", f, got)
		}
	}
}

func TestOnePackageInThreeFilesIsOneSitePerFamilyAtTheFirstImport(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, &fake{name: "ts-fake", lang: core.LangTS, families: surfaceFams, detect: uses("mystery")})
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n", "src/b.ts": "export const b = 1\n", "src/c.ts": "export const c = 1\n"}), core.LangTS)
	for _, f := range surfaceFams {
		got := sitesOf(l, f)
		if len(got) != 1 || !strings.HasPrefix(got[0], "src/a.ts:2 package mystery") || !strings.HasSuffix(got[0], "(imported by 3 files)") {
			t.Errorf("%s: %v", f, got)
		}
	}
}

func TestPackagesOfTheRepositoryAreNotSites(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, &fake{name: "ts-fake", lang: core.LangTS, families: surfaceFams, detect: func(f *obligations.File) obligations.Surface {
		if f.Path == "packages/web/src/w.ts" {
			return obligations.Surface{UnknownPackages: []obligations.UnknownPackage{{Package: "@org/core", Line: 1}, {Package: "outsider", Line: 2}}}
		}
		return obligations.Surface{}
	}})
	l := build(t, repo(t, map[string]string{
		"package.json":               `{"name": "root", "workspaces": ["packages/*"]}`,
		"packages/core/package.json": `{"name": "@org/core"}`,
		"packages/core/src/c.ts":     "export const c = 1\n",
		"packages/web/package.json":  `{"name": "@org/web", "dependencies": {"@org/core": "*"}}`,
		"packages/web/src/w.ts":      "import { c } from '@org/core'\nexport const w = c\n",
	}), core.LangTS)
	got := sitesOf(l, obligations.Env)
	if len(got) != 1 || !strings.Contains(got[0], "package outsider is not one go-anything knows") {
		t.Errorf("sites: %v", got)
	}
}

func TestAPackageTheClosureAlreadyReportsIsNotReportedTwice(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, &fake{name: "ts-fake", lang: core.LangTS, families: surfaceFams, detect: uses("mystery-lib")})
	l := build(t, repo(t, map[string]string{
		"package.json": `{"name": "app", "dependencies": {"lodash": "1"}}`,
		"src/a.ts":     "import m from 'mystery-lib'\nexport const a = 1\n",
	}), core.LangTS)
	got := sitesOf(l, obligations.Env)
	if len(got) != 1 || !strings.Contains(got[0], `import "mystery-lib" is not followed`) {
		t.Errorf("the closure's site covers the package: %v", got)
	}
}

func TestTwoRunsGiveTheSameLedgerWithADetectorThatFindsEverything(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	withDetector(t, tsFake(map[string]obligations.Surface{
		"src/a.ts": {Found: []obligations.Found{{Family: obligations.Command, Name: "x", Line: 1}, {Family: obligations.Env, Name: "E", Line: 2}}, Unresolved: []obligations.UnresolvedInFile{{Family: obligations.Flag, Line: 4, Reason: "r"}}},
		"src/b.ts": {Found: []obligations.Found{{Family: obligations.Route, Name: "GET /", Line: 1}}},
	}))
	root := tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n", "src/b.ts": "export const b = 1\n"})
	a, b := build(t, root, core.LangTS), build(t, root, core.LangTS)
	ja, _ := a.JSON()
	jb, _ := b.JSON()
	if string(ja) != string(jb) {
		t.Error("two runs differ")
	}
}

func TestRegisteringTwoDetectorsUnderOneNameIsAMistake(t *testing.T) {
	d := &fake{name: "ts-twice", lang: core.LangTS, families: surfaceFams, detect: byFile(nil)}
	withDetector(t, d)
	defer func() {
		if r := recover(); r == nil || !strings.Contains(r.(string), `detector "ts-twice" registered twice`) {
			t.Errorf("recovered %v", r)
		}
	}()
	obligations.RegisterDetector(&fake{name: "ts-twice", lang: core.LangTS, families: surfaceFams, detect: byFile(nil)})
}

func TestTheDetectorsOfALanguageComeInNameOrder(t *testing.T) {
	withoutDetectors(t, core.LangTS)
	for _, n := range []string{"ts-c", "ts-a", "ts-b"} {
		withDetector(t, &fake{name: n, lang: core.LangTS, families: []obligations.Family{obligations.Env}, detect: byFile(nil)})
	}
	var names []string
	for _, d := range obligations.DetectorsFor(core.LangTS) {
		names = append(names, d.Name())
	}
	if strings.Join(names, ",") != "ts-a,ts-b,ts-c" {
		t.Errorf("%v", names)
	}
	l := build(t, tsRepo(t, map[string]string{"src/a.ts": "export const a = 1\n"}), core.LangTS)
	if got := family(l, obligations.Env).Detectors; strings.Join(got, ",") != "ts-a,ts-b,ts-c" {
		t.Errorf("env detectors: %v", got)
	}
}
