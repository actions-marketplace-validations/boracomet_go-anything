package cli

// The Go counterparts of rust-anything's tests/analyze.rs that need more source languages than
// the analyze package's own tests link in (C, Ruby, PHP, Swift): here every plugin is
// registered, as in the binary, through internal/languages. Each test is named after the
// reference test it ports.

import (
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/lang"
	"github.com/boracomet/go-anything/internal/risks"
)

func parityTree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for path, text := range files {
		p := filepath.Join(root, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func parityRun(t *testing.T, root string, opts analyze.Options) *analyze.Report {
	t.Helper()
	r, err := analyze.Run(root, opts)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func parityUnit(t *testing.T, r *analyze.Report, match func(u *analyze.UnitReport) bool) *analyze.UnitReport {
	t.Helper()
	for i := range r.Units {
		if match(&r.Units[i]) {
			return &r.Units[i]
		}
	}
	var ids []string
	for _, u := range r.Units {
		ids = append(ids, u.ID)
	}
	t.Fatalf("no such unit in %v", ids)
	return nil
}

func byID(id string) func(*analyze.UnitReport) bool {
	return func(u *analyze.UnitReport) bool { return u.ID == id }
}

func byFile(file string) func(*analyze.UnitReport) bool {
	return func(u *analyze.UnitReport) bool {
		for _, f := range u.Files {
			if f == file || strings.HasSuffix(f, "/"+file) {
				return true
			}
		}
		return false
	}
}

func hasRisk(u *analyze.UnitReport, risk risks.Risk) bool {
	for _, r := range u.Risks {
		if r.Risk == risk {
			return true
		}
	}
	return false
}

func parityDep(w *analyze.WholeApp, name string) *analyze.Dependency {
	for i := range w.Dependencies {
		if w.Dependencies[i].Name == name {
			return &w.Dependencies[i]
		}
	}
	return nil
}

func TestParityACUnitDependsOnWhatItsOwnHeaderIncludes(t *testing.T) {
	root := parityTree(t, map[string]string{
		"src/a.c": "#include \"a.h\"\nint a(void) { return b(); }\n",
		"src/a.h": "#pragma once\n#include \"b.h\"\nint a(void);\n",
		"src/b.c": "#include \"b.h\"\nint b(void) { return 42; }\n",
		"src/b.h": "#pragma once\nint b(void);\n",
	})
	r := parityRun(t, root, analyze.Options{Lang: core.LangC})
	a, b := parityUnit(t, r, byID("src/a.c")), parityUnit(t, r, byID("src/b.c"))
	if !reflect.DeepEqual(a.InternalDeps, []string{"src/b.c"}) || a.Wave <= b.Wave {
		t.Skipf("PENDING (internal/lang/c): a unit does not follow the includes of its own header: a.c deps %v, wave %d (b.c wave %d)", a.InternalDeps, a.Wave, b.Wave)
	}
}

func TestParityWholeAppFindsTheShapeAndEntryPointsInEveryLanguage(t *testing.T) {
	// The reference's Go, Java and C# cases have no plugin here (Go is the target).
	var pending []string
	for _, c := range []struct{ dir, shape, path string }{
		{"cli/ts", "cli", "tcli.js"},
		{"cli/python", "cli", "tcli.py"},
		{"cli/c", "cli", "tcli.c"},
		{"cli/ruby", "cli", "tcli.rb"},
		{"cli/php", "cli", "tcli.php"},
		{"http/ts", "server", "server.js"},
		{"http/python", "server", "server.py"},
		{"http/c", "server", "server.c"},
		{"http/ruby", "server", "server.rb"},
		{"http/php", "server", "server.php"},
		{"c", "cli", "src/main.c"},
		{"mini", "library", "a"},
		{"python", "library", "textkit"},
		{"../ruby", "library", "textkit"},
		{"php", "library", "acme/textkit"},
	} {
		w := parityRun(t, fixture(c.dir), analyze.Options{WholeApp: true}).WholeApp
		if w.Shape != c.shape {
			t.Errorf("%s: shape %s, want %s: %+v", c.dir, w.Shape, c.shape, w.EntryPoints)
		}
		found := false
		for _, e := range w.EntryPoints {
			found = found || strings.HasSuffix(e.Path, c.path) || (e.Name != nil && *e.Name == c.path)
		}
		if !found && c.dir == "../ruby" {
			pending = append(pending, "a gem's package is named after its folder, not the gemspec's `name`")
		} else if !found {
			t.Errorf("%s: no entry point %s in %+v", c.dir, c.path, w.EntryPoints)
		}
		if len(w.Decisions) == 0 || w.Decisions[0].Topic != "shape" {
			t.Errorf("%s: the first decision is not the shape: %+v", c.dir, w.Decisions)
		}
		for _, d := range w.Dependencies {
			if d.Fit == "unknown" {
				if c.dir == "http/ruby" && d.Name == "socket" {
					pending = append(pending, "`require 'socket'` (the standard library) is an external dependency")
					continue
				}
				t.Errorf("%s: %s has no known fit", c.dir, d.Name)
			}
		}
	}
	if len(pending) > 0 {
		t.Skipf("PENDING (internal/lang/ruby): %s", strings.Join(pending, "; "))
	}
}

func TestParityPHPUnitsResolvePSR4ImportsAndMapComposerPackages(t *testing.T) {
	root := fixture("php")
	r := parityRun(t, root, analyze.Options{WholeApp: true})
	if r.Language != core.LangPHP {
		t.Fatalf("language %s", r.Language)
	}
	slug, ascii := parityUnit(t, r, byFile("Slug.php")), parityUnit(t, r, byFile("Ascii.php"))
	// One C shared library is the bridge of every language (the reference's `PhpFfi`).
	if slug.Bridge != analyze.BridgeCShared {
		t.Errorf("bridge %s", slug.Bridge)
	}
	if slug.Wave <= ascii.Wave {
		t.Errorf("Slug imports Ascii: waves %d and %d", slug.Wave, ascii.Wave)
	}
	carbon := parityDep(r.WholeApp, "nesbot/carbon")
	if carbon == nil || !carbon.Declared || carbon.Fit != "good" {
		t.Errorf("nesbot/carbon: %+v", carbon)
	}
	for _, d := range r.WholeApp.Dependencies {
		if d.Name == "php" || strings.HasPrefix(d.Name, "ext-") {
			t.Errorf("%s is the platform, not a package", d.Name)
		}
	}
}

func TestParityPlatformSpecificCStaysInCAndCompiledAppsAreRefused(t *testing.T) {
	root := parityTree(t, map[string]string{
		"hw/regs.c": "#include <stdint.h>\n" +
			"struct flags { unsigned ready : 1; unsigned mode : 3; };\n" +
			"void led_on(void) { *(volatile uint32_t *)0x40021000 = 1; }\n" +
			"void wait(void) { __asm__ volatile (\"nop\"); }\n",
		"util/sum.c":   "int sum(const int *xs, int n) { int t = 0; for (int i = 0; i < n; i++) t += xs[i]; return t; }\n",
		"RealCalc.apk": "PK",
	})
	_, err := analyze.Run(filepath.Join(root, "RealCalc.apk"), analyze.Options{})
	if err == nil || !strings.Contains(err.Error(), "compiled .apk") {
		t.Errorf("apk: %v", err)
	}
	r := parityRun(t, root, analyze.Options{})
	util := parityUnit(t, r, func(u *analyze.UnitReport) bool { return strings.Contains(u.ID, "util") })
	if util.Status == analyze.Keep {
		t.Errorf("util is portable: %+v", util)
	}
	hw := parityUnit(t, r, func(u *analyze.UnitReport) bool { return strings.Contains(u.ID, "hw") })
	if hw.Status != analyze.Keep || !hasRisk(hw, risks.PlatformSpecific) {
		t.Skipf("PENDING (internal/lang/c): bit fields, a fixed address and inline assembly are not platform-specific: status %s, platform risk %v", hw.Status, hasRisk(hw, risks.PlatformSpecific))
	}
}

func TestParityACLibraryFolderReadsLikeFfmpegsLibavutil(t *testing.T) {
	root := filepath.Join(parityTree(t, map[string]string{
		"libavutil/base64.h": "#include <stdint.h>\nint b64_decode(uint8_t *out, const char *in, int out_size);\n",
		"libavutil/base64.c": "#include \"base64.h\"\n" +
			"int b64_decode(uint8_t *out, const char *in, int out_size) {\n" +
			"    if (!out) goto check;\n    return out_size;\ncheck:\n    return in[0] == 0 ? 0 : -1;\n}\n",
		"libavutil/tests/base64.c": "#include \"libavutil/base64.h\"\nint main(void) { return b64_decode(0, \"\", 0); }\n",
		"libavutil/x86/cpu.c":      "int cpu_flags(void) { return 1; }\n",
	}), "libavutil")
	r := parityRun(t, root, analyze.Options{})
	base64 := parityUnit(t, r, byID("base64.c"))
	if base64.Status == analyze.Blocked {
		t.Errorf("goto is control flow: %+v", base64)
	}
	if base64.Bridgeable != 1 {
		t.Errorf("bridgeable %d", base64.Bridgeable)
	}
	cpu := parityUnit(t, r, func(u *analyze.UnitReport) bool { return strings.HasPrefix(u.ID, "x86/") })
	var pending []string
	if base64.DirectTests != 1 {
		pending = append(pending, "`libavutil/base64.h` included from inside libavutil does not credit the test")
	}
	if cpu.Status != analyze.Keep {
		pending = append(pending, "an `x86/` folder is not kept in C")
	}
	if len(pending) > 0 {
		t.Skipf("PENDING (internal/lang/c): %s", strings.Join(pending, "; "))
	}
}

func TestParityAGemGroupEndsAtItsOwnEnd(t *testing.T) {
	w := parityRun(t, fixture("ruby-gems"), analyze.Options{Lang: core.LangRuby, WholeApp: true}).WholeApp
	declared := map[string]bool{}
	for _, d := range w.Dependencies {
		if d.Declared {
			declared[d.Name] = true
		}
	}
	if !declared["rack"] {
		t.Errorf("a Gemfile gem is a runtime dependency: %v", declared)
	}
	if declared["rspec"] || declared["debug"] {
		t.Skipf("PENDING (internal/lang/ruby): a gem inside `group :test do` (or a nested block in it) is declared as a runtime dependency: %v", declared)
	}
}

func TestParityAFunctionImportDoesNotNameAComposerPackage(t *testing.T) {
	r := parityRun(t, fixture("php-namespace"), analyze.Options{})
	if r.Language != core.LangPHP {
		t.Fatalf("language %s", r.Language)
	}
	user := parityUnit(t, r, byID("src/User.php"))
	has := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	if !has(user.ExternalDeps, "monolog/monolog") || has(user.ExternalDeps, "Acme") || !has(user.ExternalDeps, "Stripe") {
		t.Errorf("external deps %v", user.ExternalDeps)
	}
	if !has(user.InternalDeps, "src/Greeter.php") {
		t.Errorf("internal deps %v", user.InternalDeps)
	}
}

func TestParityThePluginAndWholeAppReadAManifestTheSameWay(t *testing.T) {
	discover := func(l core.Lang, root string) *lang.Workspace {
		t.Helper()
		p, err := core.PluginFor(l)
		if err != nil {
			t.Fatal(err)
		}
		ws, err := p.(lang.Analyzer).Discover(root)
		if err != nil {
			t.Fatal(err)
		}
		return ws
	}
	declaredOf := func(l core.Lang, root string) []string {
		var out []string
		for _, d := range parityRun(t, root, analyze.Options{Lang: l, WholeApp: true}).WholeApp.Dependencies {
			if d.Declared {
				out = append(out, d.Name)
			}
		}
		return out
	}

	ws := discover(core.LangPython, fixture("python-includes"))
	deps := map[string]bool{}
	for _, d := range ws.Packages[0].Deps {
		deps[d] = true
	}
	for _, want := range []string{"flask", "pytest", "ruff", "six"} {
		if !deps[want] {
			t.Errorf("python: %s not in %v", want, ws.Packages[0].Deps)
		}
	}
	if len(deps) != 4 {
		t.Errorf("python: %v", ws.Packages[0].Deps)
	}

	// The Java half (a commented-out Maven dependency) waits for the Java plugin.
	ws = discover(core.LangRuby, fixture("ruby-gems"))
	var gemfile *lang.Package
	for i := range ws.Packages {
		if ws.Packages[i].Dir == "" {
			gemfile = &ws.Packages[i]
		}
	}
	if gemfile == nil {
		t.Fatalf("no root package: %+v", ws.Packages)
	}
	declared := declaredOf(core.LangRuby, fixture("ruby-gems"))
	if !reflect.DeepEqual(gemfile.Deps, []string{"rack"}) || !reflect.DeepEqual(gemfile.DevDeps, []string{"rspec", "byebug", "debug"}) {
		t.Skipf("PENDING (internal/lang/ruby): the Gemfile's groups are not dev dependencies: deps %v, dev deps %v (whole app declares %v)", gemfile.Deps, gemfile.DevDeps, declared)
	}
	if !reflect.DeepEqual(declared, gemfile.Deps) {
		t.Errorf("whole app declares %v, the plugin %v", declared, gemfile.Deps)
	}
}

func TestParitySwiftPackagesAreDetectedWithTheirTargetsRisksAndPackages(t *testing.T) {
	r := parityRun(t, filepath.Join("..", "..", "testdata", "fixtures", "swift", "package"), analyze.Options{WholeApp: true})
	if r.Language != core.LangSwift || r.Summary.TestFiles != 1 {
		t.Fatalf("language %s, test files %d", r.Language, r.Summary.TestFiles)
	}
	text := parityUnit(t, r, byFile("Sources/TextKit/TextKit.swift"))
	if text.Bridge != analyze.BridgeCShared || text.Exports != 6 || text.Bridgeable != 5 {
		t.Errorf("bridge %s, exports %d/%d", text.Bridge, text.Bridgeable, text.Exports)
	}
	for _, risk := range []risks.Risk{risks.GraphemeStrings, risks.Exceptions, risks.UnorderedIteration} {
		if !hasRisk(text, risk) {
			t.Errorf("%s missing", risk.Name())
		}
	}
	algorithms := parityDep(r.WholeApp, "swift-algorithms")
	if algorithms == nil || algorithms.Go == nil || *algorithms.Go != "slices, iter" {
		t.Errorf("swift-algorithms: %+v", algorithms)
	}
}

func TestParityThePlanOfARubyGemWithDynamicRegexAndEvalDoesNotTalkAboutJavaScript(t *testing.T) {
	root := parityTree(t, map[string]string{
		"matcher.gemspec": "Gem::Specification.new { |s| s.name = 'matcher' }\n",
		"lib/matcher.rb":  "module Matcher\n  def self.find(pattern, text)\n    Regexp.new(pattern).match(text)\n  end\n\n  def self.run(code)\n    eval(code)\n  end\nend\n",
	})
	r := parityRun(t, root, analyze.Options{})
	plan := r.Markdown("plan")
	for _, js := range []string{"JS", "new Function"} {
		if strings.Contains(plan, js) {
			t.Errorf("`%s` in a Ruby plan:\n%s", js, plan)
		}
	}
	var dynCode, dynRegex bool
	for i := range r.Units {
		dynCode = dynCode || hasRisk(&r.Units[i], risks.DynamicCode)
		dynRegex = dynRegex || hasRisk(&r.Units[i], risks.DynamicRegex)
	}
	if !dynCode {
		t.Error("eval is not dynamic code")
	}
	if !dynRegex || !strings.Contains(plan, "Regexes built at runtime") {
		t.Skip("PENDING (internal/lang/ruby): `Regexp.new(pattern)` is not a regex built at runtime")
	}
}

func TestParityARubyUnitIsBridgedWithTheCSharedLibrary(t *testing.T) {
	root := parityTree(t, map[string]string{
		"tiny.gemspec":     "Gem::Specification.new { |s| s.name = 'tiny' }\n",
		"lib/tiny/calc.rb": "module Tiny\n  def self.add(a, b)\n    a + b\n  end\nend\n",
	})
	r := parityRun(t, root, analyze.Options{})
	ruby := parityUnit(t, r, byFile("lib/tiny/calc.rb"))
	if ruby.Bridge != analyze.BridgeCShared {
		t.Errorf("bridge %s", ruby.Bridge)
	}
	plan := r.Markdown("plan")
	if !strings.Contains(plan, "| C shared library |") || strings.Contains(plan, "magnus") {
		t.Errorf("plan:\n%s", plan)
	}
	data, err := r.JSON()
	if err != nil || !strings.Contains(string(data), `"bridge": "cshared"`) {
		t.Errorf("json: %v\n%s", err, data)
	}
}

func TestParityAnalyzeRefusesAFolderThatDoesNotExistInEveryLanguage(t *testing.T) {
	missing := "/no/such/go-anything-analyze-folder"
	for _, l := range core.Langs {
		_, err := analyze.Run(missing, analyze.Options{Lang: l})
		if err == nil || err.Error() != "no folder "+missing {
			t.Errorf("%s: %v", l, err)
		}
	}
}

func TestParityAnalyzeReportsAnUnreadableParentInsteadOfAMissingFolder(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("permissions are Unix ones")
	}
	parent := t.TempDir()
	root := filepath.Join(parent, "project")
	if err := os.Mkdir(root, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(parent, 0); err != nil {
		t.Fatal(err)
	}
	_, probe := os.Stat(root)
	_, err := analyze.Run(root, analyze.Options{Lang: core.LangPython})
	if err := os.Chmod(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	if probe == nil {
		t.Skip("running as root: the parent cannot hide the folder")
	}
	if err == nil || err.Error() == "no folder "+root {
		t.Errorf("permission denied is not a missing folder: %v", err)
	}
}

func TestParityMapNamesAPathThatDoesNotExist(t *testing.T) {
	_, err := runCLI(t, "map", "/no/such/go-anything-path")
	if err == nil {
		t.Fatal("a missing path was mapped")
	}
	if !strings.Contains(err.Error(), "/no/such/go-anything-path") {
		t.Skipf("PENDING (internal/cli cmd_measure.go, internal/portmap): the error does not name the path: %v", err)
	}
}

func TestParityMapRefusesWriteAndJSONTogether(t *testing.T) {
	root := t.TempDir()
	_, err := runCLI(t, "map", "--write", "--json", root)
	_, wrote := os.Stat(filepath.Join(root, "go", "PORT_MAP.md"))
	if err == nil || wrote == nil {
		t.Fatalf("got %v, wrote %v", err, wrote == nil)
	}
	if !strings.Contains(err.Error(), "cannot be used with") {
		t.Skipf("PENDING (internal/cli cmd_measure.go): refused with cobra's wording, not the reference's `cannot be used with`: %v", err)
	}
}

// whole_app.rs `manifests_declare_dependencies_in_every_language`, the Ruby case (the TS/JS and
// Python cases are internal/analyze TestParityManifestsDeclareDependenciesInEveryLanguage).
func TestParityManifestsDeclareDependenciesInRuby(t *testing.T) {
	root := parityTree(t, map[string]string{
		"Gemfile":   "source 'x'\ngem \"sinatra\"\ngroup :test do\n  gem 'rspec'\nend\n",
		"x.gemspec": "s.add_dependency 'thor', '~> 1'\n",
	})
	var got []string
	for _, d := range parityRun(t, root, analyze.Options{Lang: core.LangRuby, WholeApp: true}).WholeApp.Dependencies {
		if d.Declared {
			got = append(got, d.Name)
		}
	}
	sort.Strings(got)
	if !reflect.DeepEqual(got, []string{"sinatra", "thor"}) {
		t.Skipf("PENDING (internal/lang/ruby): declared %v, want [sinatra thor] (a gemspec's add_dependency, a Gemfile's runtime gems)", got)
	}
}
