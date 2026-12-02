package pack

import (
	"context"
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/gate"
	_ "github.com/boracomet/go-anything/internal/harness" // registers the harness the smoke run calls
)

func TestVersions(t *testing.T) {
	for _, ok := range []string{"1.2.3", "0.1.0", "1.2.3-beta.1", "10.0.0-rc-1", "1.0.0-0"} {
		if err := validateVersion(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "bogus", "1.0", " 1.0.0", "1.0.0 ", "1.2.3.4", "01.2.3", "1.2.3-", "1.2.3-beta..1", "1.2.3-01", "v1.2.3"} {
		if validateVersion(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
	for in, want := range map[string]string{"1.2.3": "1.2.3", "1.2.0-rc.1": "1.2.0rc1", "2.0.0-beta2": "2.0.0b2", "3.0.0-alpha.4": "3.0.0a4"} {
		if got, err := pep440(in); err != nil || got != want {
			t.Errorf("pep440(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	if _, err := pep440("1.0.0-banana"); err == nil {
		t.Error("a prerelease PEP 440 has no word for was accepted")
	}
}

func TestNames(t *testing.T) {
	for _, ok := range []string{"textkit-go", "@scope/fuzzy", "a.b", "x_y"} {
		if err := validateNPMName(ok); err != nil {
			t.Errorf("npm %q: %v", ok, err)
		}
	}
	for _, bad := range []string{"Fuzzy", "@scope/", "@scope", "@/fuzzy", "@scope/.hidden", "@scope/_private", "@scope/a/b", "a/b", "a@1", ".hidden", "_private", ""} {
		if validateNPMName(bad) == nil {
			t.Errorf("npm %q was accepted", bad)
		}
	}
	if validatePyPIName("textkit-go") != nil || validatePyPIName("a.b_c") != nil {
		t.Error("a valid PyPI name was refused")
	}
	for _, bad := range []string{"", "-x", "x-", "a b", "é"} {
		if validatePyPIName(bad) == nil {
			t.Errorf("PyPI %q was accepted", bad)
		}
	}
}

func TestSafeRelative(t *testing.T) {
	for _, ok := range []string{"npm/darwin-arm64/package.json", "a"} {
		if !safeRelative(ok) {
			t.Errorf("%q refused", ok)
		}
	}
	for _, bad := range []string{"../x", "/etc/passwd", "", "a/../b", "a//b", "./a"} {
		if safeRelative(bad) {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPythonModuleNames(t *testing.T) {
	root := t.TempDir()
	for _, f := range []string{"src/textkit/__init__.py", "src/textkit/words.py", "flat.py", "pkg/__init__.py", "pkg/sub/__init__.py", "pkg/sub/leaf.py"} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, f)), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, f), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	module := filepath.Join(root, "go", "x-go")
	for unit, want := range map[string]string{
		"src/textkit/": "textkit", "src/textkit/words.py": "textkit.words", "flat.py": "flat",
		"pkg/sub/leaf.py": "pkg.sub.leaf", "src/gone/": "gone", "lib/gone.py": "gone",
	} {
		m := &core.Manifest{Unit: unit, Root: "../..", ModuleName: "x-go"}
		if got := pythonModule(module, m); got != want {
			t.Errorf("%s: %q, want %q", unit, got, want)
		}
	}
}

func TestOriginalVersion(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "go", "x-go")
	write := func(rel, text string) {
		t.Helper()
		path := filepath.Join(root, rel)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("packages/a/package.json", `{"name": "a", "version": "2.3.4"}`)
	write("packages/a/src/u.ts", "")
	write("package.json", `{"version": "9.9.9"}`)
	write("other/u.ts", "")
	ts := func(unit string) string {
		return originalVersion(module, &core.Manifest{Unit: unit, Root: "../..", Language: core.LangTS})
	}
	if got := ts("packages/a/src/u.ts"); got != "2.3.4" {
		t.Errorf("nearest package.json: %q", got)
	}
	if got := ts("other/u.ts"); got != "9.9.9" {
		t.Errorf("package.json of the root: %q", got)
	}
	py := func() string {
		return originalVersion(module, &core.Manifest{Unit: "m.py", Root: "../..", Language: core.LangPython})
	}
	write("m.py", "__version__ = '0.4.2'\n")
	if got := py(); got != "0.4.2" {
		t.Errorf("__version__: %q", got)
	}
	write("setup.cfg", "[options]\nversion = 7\n[metadata]\nname = m\nversion = 1.5.0\n")
	if got := py(); got != "1.5.0" {
		t.Errorf("setup.cfg: %q", got)
	}
	write("pyproject.toml", "[project]\nname = 'm'\nversion = '3.1.0'\n")
	if got := py(); got != "3.1.0" {
		t.Errorf("pyproject.toml: %q", got)
	}
}

func TestFallbackFiles(t *testing.T) {
	root := t.TempDir()
	module := filepath.Join(root, "go", "x-go")
	cases := map[string]struct{ text, why string }{
		"plain.cjs":   {"exports.f = () => 1\n", ""},
		"plain.js":    {"function f() {}\nmodule.exports = { f }\n", ""},
		"typed.ts":    {"export const f = 1\n", "TypeScript"},
		"imports.js":  {"const x = require('y')\n", "imports"},
		"esimport.js": {"import x from 'y'\n", "imports"},
		"esm.js":      {"export function f() {}\n", "ES module"},
		"mod.mjs":     {"function f() {}\n", "ES module"},
		"data.json":   {"{}", "not a JS file"},
	}
	for name, c := range cases {
		if err := os.WriteFile(filepath.Join(root, name), []byte(c.text), 0o644); err != nil {
			t.Fatal(err)
		}
		p := &plan{moduleDir: module, m: &core.Manifest{Unit: name, Root: "../.."}}
		_, _, why := p.originalFallback()
		if (c.why == "") != (why == "") || !strings.Contains(why, c.why) {
			t.Errorf("%s: %q, want %q", name, why, c.why)
		}
	}
}

func TestWriteTakesOverAHalfWrittenFolder(t *testing.T) {
	out := filepath.Join(t.TempDir(), "pkg")
	src := filepath.Join(filepath.Dir(out), "lib.txt")
	if err := os.WriteFile(src, []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	files := func(copy string) []file {
		return []file{text("a.txt", "a\n"), file_("sub/b.txt", copy), text("c.txt", "c\n")}
	}
	if _, err := write(out, NPM, "x", "1.0.0", files(filepath.Join(filepath.Dir(out), "missing.txt"))); err == nil {
		t.Fatal("a missing source was not an error")
	}
	if _, err := os.Stat(filepath.Join(out, Stamp)); err != nil {
		t.Fatal("the run that stopped halfway left no stamp, so the next run would refuse the folder")
	}
	if _, err := write(out, NPM, "x", "1.0.0", files(src)); err != nil {
		t.Fatal(err)
	}
	var st stamp
	data, _ := os.ReadFile(filepath.Join(out, Stamp))
	if err := json.Unmarshal(data, &st); err != nil || strings.Join(st.Files, ",") != "a.txt,sub/b.txt,c.txt" {
		t.Fatalf("stamp %+v, %v", st, err)
	}
	if err := os.WriteFile(filepath.Join(out, "mine.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := write(out, NPM, "x", "1.0.0", []file{text("a.txt", "a2\n")}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "mine.txt")); err != nil {
		t.Error("a file the run did not write was removed")
	}
	if _, err := os.Stat(filepath.Join(out, "c.txt")); err == nil {
		t.Error("a file of the earlier run stayed")
	}
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := write(other, NPM, "x", "1.0.0", files(src)); err == nil || !strings.Contains(err.Error(), "not empty") {
		t.Errorf("a folder that is not ours was written into: %v", err)
	}
}

// ---- real tools: the demo port modules, packaged and installed -------------------------------

var (
	demoOnce  = map[string]*sync.Once{"py-textkit": {}, "ts-textkit": {}}
	demoDirs  sync.Map
	demoErrs  sync.Map
	scratchMu sync.Mutex
	scratches []string
)

func TestMain(m *testing.M) {
	code := m.Run()
	for _, dir := range scratches {
		os.RemoveAll(dir)
	}
	os.Exit(code)
}

// demo is a built copy of demo/<name>, made once per test run; the copy is the original's
// repository with its port module, so the original's root (../..) is inside it.
func demo(t *testing.T, name string) string {
	t.Helper()
	demoOnce[name].Do(func() {
		scratchMu.Lock()
		dir, err := os.MkdirTemp("", "go-anything-pack-"+name+"-")
		scratches = append(scratches, dir)
		scratchMu.Unlock()
		if err != nil {
			demoErrs.Store(name, err)
			return
		}
		if err := copyDemo(filepath.Join("..", "..", "demo", name), dir); err != nil {
			demoErrs.Store(name, err)
			return
		}
		module := filepath.Join(dir, "go", "textkit-go")
		if _, err := build.Build(context.Background(), module); err != nil {
			demoErrs.Store(name, err)
			return
		}
		demoDirs.Store(name, dir)
	})
	if err, ok := demoErrs.Load(name); ok {
		t.Skipf("the %s demo could not be built here: %v", name, err)
	}
	dir, _ := demoDirs.Load(name)
	return dir.(string)
}

func copyDemo(from, to string) error {
	return filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == ".go-anything" || d.Name() == "package" || d.Name() == "__pycache__" {
				return fs.SkipDir
			}
			return os.MkdirAll(filepath.Join(to, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(to, rel), data, 0o644)
	})
}

// fresh copies the built demo into a new folder, so a test can change it.
func fresh(t *testing.T, name string) string {
	t.Helper()
	built := demo(t, name)
	dir := t.TempDir()
	err := filepath.WalkDir(built, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(built, path)
		if d.Name() == "package" || d.Name() == "__pycache__" {
			return fs.SkipDir
		}
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(dir, rel), 0o755)
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, rel), data, info.Mode().Perm())
	})
	if err != nil {
		t.Fatal(err)
	}
	return filepath.Join(dir, "go", "textkit-go")
}

func need(t *testing.T, tools ...string) {
	t.Helper()
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func run(t *testing.T, dir string, env []string, name string, args ...string) string {
	t.Helper()
	cmd := exec.Command(name, args...)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s %s: %v\n%s", name, strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func hasNote(o *Outcome, prefix string) bool {
	for _, n := range o.Notes {
		if strings.HasPrefix(n, prefix) {
			return true
		}
	}
	return false
}

func parseWorkflow(t *testing.T, path string) {
	t.Helper()
	if _, err := exec.LookPath("ruby"); err != nil {
		t.Log("ruby is not installed: the workflow was not parsed as YAML")
		return
	}
	run(t, "", nil, "ruby", "-ryaml", "-e", "doc = YAML.safe_load(File.read(ARGV[0]), aliases: false); abort 'no jobs' unless doc['jobs'].is_a?(Hash)", path)
}

func TestWheelOfThePythonDemo(t *testing.T) {
	need(t, "python3")
	module := fresh(t, "py-textkit")
	out := filepath.Join(t.TempDir(), "out")
	o, err := Package(context.Background(), Options{ModuleDir: module, Out: out, Version: "1.4.0"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Layout != Wheel || o.Module != "textkit" || o.Name != "textkit-go" || o.Version != "1.4.0" {
		t.Fatalf("outcome %+v", o)
	}
	host, ok := Host()
	if !ok {
		t.Skip("this machine is not a platform packages are built for")
	}
	wantWheel := "dist/textkit_go-1.4.0-py3-none-" + host.WheelTag + ".whl"
	if o.Wheel != wantWheel {
		t.Fatalf("wheel %q, want %q", o.Wheel, wantWheel)
	}
	if !hasNote(o, "Verified: all ") {
		t.Fatalf("the recorded cases were not run through the wheel:\n%s", strings.Join(o.Notes, "\n"))
	}
	for _, want := range []string{"src/textkit/__init__.py", "src/textkit/_port.py", "src/textkit/_original.py", "build_wheel.py", "go/go.mod", "go/port/port.go", "go/main.go"} {
		if _, err := os.Stat(filepath.Join(out, want)); err != nil {
			t.Errorf("missing %s", want)
		}
	}
	parseWorkflow(t, filepath.Join(out, ".github", "workflows", "textkit-go-wheels.yml"))

	// Install it as a user would, outside every source folder, and call it.
	venv := filepath.Join(t.TempDir(), "venv")
	run(t, "", nil, "python3", "-m", "venv", venv)
	python := filepath.Join(venv, "bin", "python")
	run(t, "", nil, python, "-m", "pip", "install", "--no-index", "--no-deps", "-q", filepath.Join(out, wantWheel))
	script := "import textkit; print(textkit.title_case.__module__, textkit.title_case('hello wORLD'), textkit.format_number(1234567.891, 2))"
	if got := run(t, venv, nil, python, "-c", script); got != "textkit._port Hello World 1,234,567.89" {
		t.Errorf("installed wheel answered %q", got)
	}
	if got := run(t, venv, []string{core.EnvMode + "=old"}, python, "-c", script); got != "textkit._original Hello World 1,234,567.89" {
		t.Errorf("%s=old answered %q", core.EnvMode, got)
	}

	// A rerun replaces what it wrote and keeps what it did not.
	if err := os.WriteFile(filepath.Join(out, "mine.txt"), []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Package(context.Background(), Options{ModuleDir: module, Out: out, Version: "1.4.1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(out, "mine.txt")); err != nil {
		t.Error("a rerun removed a file it did not write")
	}
	if _, err := os.Stat(filepath.Join(out, wantWheel)); err == nil {
		t.Error("the wheel of the earlier version stayed")
	}
}

func TestDryRunWritesNothing(t *testing.T) {
	module := fresh(t, "py-textkit")
	out := filepath.Join(t.TempDir(), "out")
	o, err := Package(context.Background(), Options{ModuleDir: module, Out: out, DryRun: true})
	if err != nil {
		t.Fatal(err)
	}
	if !o.DryRun || len(o.Files) < 10 {
		t.Errorf("outcome %+v", o)
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("--dry-run created the output folder")
	}
}

func TestRefusals(t *testing.T) {
	module := fresh(t, "py-textkit")
	ctx := context.Background()
	refused := func(name string, opts Options, want string) {
		t.Helper()
		opts.ModuleDir = module
		if opts.Out == "" {
			opts.Out = filepath.Join(t.TempDir(), "out")
		}
		_, err := Package(ctx, opts)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want an error naming %q", name, err, want)
		}
	}
	refused("a bad version", Options{Version: "bogus"}, "not a valid package version")
	refused("a bad name", Options{Name: "-bad"}, "invalid Python package name")
	refused("--fallback for Python", Options{Fallback: "x"}, "--fallback is for TypeScript")
	refused("an output inside the port", Options{Out: filepath.Join(module, "port", "x")}, "inside the port module")

	notEmpty := t.TempDir()
	if err := os.WriteFile(filepath.Join(notEmpty, "x"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	refused("a folder that is not ours", Options{Out: notEmpty}, "was not written by")

	portGo := filepath.Join(module, "port", "port.go")
	original, _ := os.ReadFile(portGo)
	stub := string(original) + "\nfunc stub() { panic(\"" + core.StubMarker + ": stub\") }\n"
	if err := os.WriteFile(portGo, []byte(stub), 0o644); err != nil {
		t.Fatal(err)
	}
	refused("a port with a stub", Options{}, "is not a port yet")
	if _, err := Package(ctx, Options{ModuleDir: module, Out: filepath.Join(t.TempDir(), "out"), DryRun: true}); err != nil {
		t.Errorf("--dry-run refused a port with a stub: %v", err)
	}
	if err := os.WriteFile(portGo, original, 0o644); err != nil {
		t.Fatal(err)
	}

	m, err := core.ReadManifest(module)
	if err != nil {
		t.Fatal(err)
	}
	m.Kept = []core.Kept{{Name: "helper", File: "textkit.py", Reason: "x"}}
	if err := m.Write(module); err != nil {
		t.Fatal(err)
	}
	refused("an export kept in the original", Options{}, "helper stay in the original")
	m.Kept = nil
	m.Kind = core.BridgeWasm
	if err := m.Write(module); err != nil {
		t.Fatal(err)
	}
	refused("a wasm bridge", Options{}, "C shared library bridge")
	m.Kind = core.BridgeCShared
	m.Language = core.LangRuby
	if err := m.Write(module); err != nil {
		t.Fatal(err)
	}
	refused("a Ruby port", Options{}, "Python and TypeScript/JavaScript")
}

func TestNPMPackageOfTheTypeScriptDemo(t *testing.T) {
	need(t, "node", "npm", "tar")
	module := fresh(t, "ts-textkit")
	root := filepath.Join(filepath.Dir(filepath.Dir(module)))
	host, ok := Host()
	if !ok {
		t.Skip("this machine is not a platform packages are built for")
	}

	// The original is TypeScript: no fallback, and the package says so.
	out := filepath.Join(t.TempDir(), "typed")
	o, err := Package(context.Background(), Options{ModuleDir: module, Out: out, Version: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if o.Layout != NPM || len(o.Platforms) != len(Platforms) || !hasNote(o, "Verified: all ") || !hasNote(o, "No fallback: `textkit.ts` is TypeScript") {
		t.Fatalf("outcome %+v\n%s", o, strings.Join(o.Notes, "\n"))
	}
	parseWorkflow(t, filepath.Join(out, ".github", "workflows", "textkit-go-npm.yml"))

	// Plain JS original: the fallback ships, and the same recorded cases pass through the package.
	js, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "package", "textkit.cjs"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "textkit.cjs"), js, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := core.ReadManifest(module)
	if err != nil {
		t.Fatal(err)
	}
	m.Unit = "textkit.cjs"
	if err := m.Write(module); err != nil {
		t.Fatal(err)
	}
	out = filepath.Join(t.TempDir(), "plain")
	o, err = Package(context.Background(), Options{ModuleDir: module, Out: out, Version: "2.0.0"})
	if err != nil {
		t.Fatal(err)
	}
	if !hasNote(o, "Verified: all ") || hasNote(o, "No fallback") {
		t.Fatalf("notes:\n%s", strings.Join(o.Notes, "\n"))
	}
	var main mainJSON
	data, _ := os.ReadFile(filepath.Join(out, "package.json"))
	if err := json.Unmarshal(data, &main); err != nil {
		t.Fatal(err)
	}
	if strings.Join(main.Files, ",") != "index.cjs,binding.cjs,native.cjs,fallback/" || main.Dependencies["koffi"] == "" ||
		main.OptionalDependencies["textkit-go-"+host.Key] != "2.0.0" || len(main.OptionalDependencies) != len(Platforms) {
		t.Errorf("package.json: %+v", main)
	}
	for _, pl := range Platforms {
		var platform platformJSON
		data, err := os.ReadFile(filepath.Join(out, "npm", pl.Key, "package.json"))
		if err != nil || json.Unmarshal(data, &platform) != nil || platform.OS[0] != pl.OS || platform.CPU[0] != pl.CPU || platform.Files[0] != pl.LibFile(m) {
			t.Errorf("platform package %s: %+v, %v", pl.Key, platform, err)
		}
	}

	// Pack both packages as npm does (no registry involved) and install them by unpacking, the way
	// npm lays out node_modules, with koffi beside them.
	tarballs := t.TempDir()
	run(t, "", nil, "npm", "pack", "--silent", "--pack-destination", tarballs, filepath.Join(out, "npm", host.Key))
	run(t, "", nil, "npm", "pack", "--silent", "--pack-destination", tarballs, out)
	project := t.TempDir()
	modules := filepath.Join(project, "node_modules")
	for pkg, tgz := range map[string]string{"textkit-go": "textkit-go-2.0.0.tgz", "textkit-go-" + host.Key: "textkit-go-" + host.Key + "-2.0.0.tgz"} {
		dir := filepath.Join(modules, pkg)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		run(t, "", nil, "tar", "-xzf", filepath.Join(tarballs, tgz), "-C", dir, "--strip-components=1")
	}
	if err := os.Symlink(filepath.Join(module, "node_modules", "koffi"), filepath.Join(modules, "koffi")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(modules, "textkit-go", "npm")); err == nil {
		t.Error("the main package carries the platform packages")
	}
	script := "const m = require('textkit-go'); console.log(m[Symbol.for('go-anything.backend')], m.slugify('Crème Brûlée'), m.formatBytes(1536, 1))"
	if got := run(t, project, nil, "node", "-e", script); got != "go creme-brulee 1.5 KB" {
		t.Errorf("installed package answered %q", got)
	}
	if got := run(t, project, []string{core.EnvMode + "=old"}, "node", "-e", script); got != "original creme-brulee 1.5 KB" {
		t.Errorf("%s=old answered %q", core.EnvMode, got)
	}
	// A platform with no library: the original answers, and =new refuses.
	if err := os.RemoveAll(filepath.Join(modules, "textkit-go-"+host.Key)); err != nil {
		t.Fatal(err)
	}
	if got := run(t, project, nil, "node", "-e", script); got != "original creme-brulee 1.5 KB" {
		t.Errorf("without a library the answer was %q", got)
	}
	cmd := exec.Command("node", "-e", script)
	cmd.Dir, cmd.Env = project, append(os.Environ(), core.EnvMode+"=new")
	if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "does not fall back to the original") {
		t.Errorf("%s=new without a library: %v\n%s", core.EnvMode, err, out)
	}
}

// gate reads every Go file of a port module except the ones under build/, and the package holds a
// copy of the port: written anywhere else in the module, it would be checked as if it were the
// port. The default folder keeps gate passing.
func TestGateStillPassesAfterPackaging(t *testing.T) {
	need(t, "python3")
	module := fresh(t, "py-textkit")
	o, err := Package(context.Background(), Options{ModuleDir: module})
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(module, "build", "package"); o.Out != want {
		t.Fatalf("default output %s, want %s", o.Out, want)
	}
	outcome, err := gate.Run(context.Background(), module, gate.Options{}, gate.DefaultDeps())
	if err != nil {
		t.Fatal(err)
	}
	if !outcome.Passed {
		t.Fatalf("gate failed after package: %v", outcome.Failed)
	}
}
