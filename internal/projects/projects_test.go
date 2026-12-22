package projects

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	_ "github.com/boracomet/go-anything/internal/languages"
)

// rust-anything's tests/projects.rs, without the answers of `worth-it`, plus the limits.

const lev = `def lev(a: str, b: str) -> int:
    dp = list(range(len(b) + 1))
    for i, ca in enumerate(a, 1):
        prev = dp[0]
        dp[0] = i
        for j, cb in enumerate(b, 1):
            cur = dp[j]
            if ca == cb:
                dp[j] = prev
            else:
                dp[j] = 1 + min(prev, dp[j], dp[j - 1])
            prev = cur
    return dp[-1]
`

type folder struct {
	*testing.T
	dir string
}

func newFolder(t *testing.T) folder {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return folder{t, dir}
}

func (f folder) at(path string) string { return filepath.Join(f.dir, filepath.FromSlash(path)) }

func (f folder) write(path, text string) {
	f.Helper()
	if err := os.MkdirAll(filepath.Dir(f.at(path)), 0o755); err != nil {
		f.Fatal(err)
	}
	if err := os.WriteFile(f.at(path), []byte(text), 0o644); err != nil {
		f.Fatal(err)
	}
}

func (f folder) python(names ...string) {
	f.Helper()
	for _, name := range names {
		f.write(name+"/pyproject.toml", "[project]\nname = \"x\"\n")
		f.write(name+"/text.py", lev)
	}
}

func (f folder) link(to, path string) {
	f.Helper()
	if err := os.Symlink(to, f.at(path)); err != nil {
		f.Skip(err)
	}
}

func (f folder) list(max limits, depth int, folders ...string) *List {
	f.Helper()
	if len(folders) == 0 {
		folders = []string{f.dir}
	}
	list, err := find(Options{Folders: folders, Depth: depth}, max)
	if err != nil {
		f.Fatal(err)
	}
	return list
}

func (f folder) named(list *List, want ...string) {
	f.Helper()
	got := []string{}
	for _, p := range list.Projects {
		got = append(got, p.Name)
	}
	if !reflect.DeepEqual(got, append([]string{}, want...)) {
		f.Errorf("projects %v, want %v; skipped %v", got, want, list.Skipped)
	}
}

func (f folder) skips(list *List, path, why string) {
	f.Helper()
	for _, s := range list.Skipped {
		if s.Path == path {
			if !strings.Contains(s.Why, why) {
				f.Errorf("%s is skipped for %q, want %q", path, s.Why, why)
			}
			return
		}
	}
	f.Errorf("%s is not in %v", path, list.Skipped)
}

func TestNestedProjectsAreListedOnceAndDepthIsRespected(t *testing.T) {
	f := newFolder(t)
	f.python("shop", "shop/packages/inner", "group/api", "a/b/deep", "a/b/c/deeper", "node_modules/dep", "vendor/dep", ".hidden/secret")
	f.write("git-only/.git/HEAD", "ref: refs/heads/main\n")
	f.write("git-only/one.py", lev)
	f.write("loose/notes.txt", "nothing here\n")
	f.write("port/go-anything.json", "{}")
	f.write("port/pyproject.toml", "")
	list := f.list(standard, DefaultDepth)
	f.named(list, "api", "deep", "git-only", "shop")
	if !list.Complete || len(list.Skipped) != 0 || list.Schema != "go-anything/projects@1" {
		t.Errorf("%+v", list)
	}
	shop, gitOnly := list.Projects[3], list.Projects[2]
	if shop.Git || !gitOnly.Git || shop.Commit != nil || shop.Units.Ready != 2 || !reflect.DeepEqual(shop.StartHere, []string{"packages/inner/text.py", "text.py"}) {
		t.Errorf("shop %+v\ngit-only %+v", shop, gitOnly)
	}
	f.named(f.list(standard, 1), "git-only", "shop")
	f.named(f.list(standard, 4), "api", "deep", "deeper", "git-only", "shop")
	f.named(f.list(standard, 0, f.at("shop")), "shop")
	f.named(f.list(standard, DefaultDepth, f.dir, f.at("shop")), "api", "deep", "git-only", "shop")
	// A folder that was only just reached from the first one is looked in again from itself.
	f.named(f.list(standard, 2, f.dir, f.at("a/b")), "api", "deep", "deeper", "git-only", "shop")
}

// Installed code that no ignore rule hides is not the project's.
func TestInstalledCodeIsNotCounted(t *testing.T) {
	f := newFolder(t)
	f.python("shop", "shop/vendor/dep", "shop/lib/vendor/dep", "shop/node_modules/dep")
	f.write("only/setup.cfg", "")
	f.write("only/vendor/dep/text.py", lev)
	list := f.list(standard, DefaultDepth)
	f.named(list, "shop")
	f.skips(list, f.at("only"), "no source files outside node_modules and vendor")
	if p := list.Projects[0]; p.Units != (Units{Ready: 1}) || !reflect.DeepEqual(p.StartHere, []string{"text.py"}) {
		t.Errorf("%+v", p)
	}
}

func TestAProjectThatCannotBeReadDoesNotStopTheOthers(t *testing.T) {
	f := newFolder(t)
	f.python("good")
	f.write("empty/pyproject.toml", "[project]\nname = \"x\"\n")
	f.write("go-already/.git/HEAD", "ref: refs/heads/main\n")
	f.write("go-already/main.go", "package main\n")
	f.write("file.txt", "x\n")
	list := f.list(standard, DefaultDepth, f.dir, f.at("gone"), f.at("file.txt"))
	f.named(list, "good")
	f.skips(list, f.at("empty"), "no source files")
	f.skips(list, f.at("go-already"), "no source files")
	f.skips(list, f.at("gone"), "no folder")
	f.skips(list, f.at("file.txt"), "takes folders")
	if _, err := Find(Options{}); err == nil {
		t.Error("no folder given is not an error")
	}
	if _, err := Find(Options{Folders: []string{f.dir}, Depth: -1}); err == nil {
		t.Error("a negative depth is not an error")
	}
}

func TestAFolderWithoutPermissionIsSkippedWithTheReason(t *testing.T) {
	f := newFolder(t)
	f.python("good", "locked")
	os.Chmod(f.at("locked"), 0)
	defer os.Chmod(f.at("locked"), 0o755)
	if _, err := os.ReadDir(f.at("locked")); err == nil {
		t.Skip("this user reads a folder without permission")
	}
	list := f.list(standard, DefaultDepth)
	f.named(list, "good")
	f.skips(list, f.at("locked"), "could not be read")
}

func TestLinksAreNotFollowed(t *testing.T) {
	outside, f := newFolder(t), newFolder(t)
	outside.python("other")
	f.python("good")
	f.link(outside.at("other"), "out")
	f.link(f.at("good"), "again")
	f.link(f.dir, "loop")
	f.link(f.at("nowhere"), "broken")
	list := f.list(standard, DefaultDepth)
	f.named(list, "good")
	if len(list.Skipped) != 1 {
		t.Errorf("%v", list.Skipped)
	}
	f.skips(list, f.at("out"), "links are not followed")
	// The folder given may be a link itself: the person named it.
	f.link(f.at("good"), "again2")
	f.named(f.list(standard, 0, f.at("again2")), "good")
}

func TestAHomeFolderIsNotOneProject(t *testing.T) {
	f := newFolder(t)
	f.python("work/shop", "Library/app", "AppData/app")
	f.write(".git/HEAD", "ref: refs/heads/main\n")
	f.write("package.json", "{}")
	f.write("stray.js", "export function add(a, b) { return a + b }\n")
	t.Setenv("HOME", f.dir)
	t.Setenv("USERPROFILE", f.dir)
	list := f.list(standard, DefaultDepth)
	f.skips(list, f.dir, "your home folder, not one project although it has .git")
	switch runtime.GOOS {
	case "darwin":
		f.skips(list, f.at("Library"), "not looked in")
		f.named(list, "app", "shop")
	case "windows":
		f.named(list, "app", "shop")
	default:
		f.named(list, "app", "app", "shop")
	}
	// For everyone else it is a project, also with a home folder inside it, as sandboxes have.
	t.Setenv("HOME", f.at("work"))
	t.Setenv("USERPROFILE", f.at("work"))
	if list := f.list(standard, DefaultDepth); len(list.Projects) != 1 || list.Projects[0].Root != f.dir {
		t.Errorf("%+v", list)
	}
}

func TestWhatALimitLeavesOutIsNamed(t *testing.T) {
	f := newFolder(t)
	f.python("a", "b", "c", "x/y/deep")
	all := limits{folders: 100, projects: 100, files: 100}

	few := all
	few.folders = 5 // the folder itself, a, b, c, x
	list := f.list(few, DefaultDepth)
	f.named(list, "a", "b", "c")
	f.skips(list, f.dir, "the limit is 5 folders")
	if list.Complete || !strings.Contains(list.Text(), "This is not everything") {
		t.Error("a list that was cut calls itself complete")
	}

	few = all
	few.projects = 2
	list = f.list(few, DefaultDepth)
	f.named(list, "a", "b")
	f.skips(list, f.at("c"), "like 1 project found after it: the limit is 2 projects")
	if list.Complete {
		t.Error("complete with 2 of 4 projects")
	}

	few = all
	few.files = 3
	f.write("b/two.py", lev)
	f.write("b/node_modules/x/three.py", lev)
	f.write("c/two.py", lev)
	f.write("c/three.py", lev)
	list = f.list(few, DefaultDepth)
	f.named(list, "a", "b", "deep")
	f.skips(list, f.at("c"), "more than 3 files")

	if list = f.list(all, DefaultDepth); !list.Complete || len(list.Projects) != 4 {
		t.Errorf("%+v", list)
	}
}

func TestCommandsLeaveOutScriptsThatChangeSomething(t *testing.T) {
	f := newFolder(t)
	f.write("web/package.json", `{ "name": "web", "scripts": {
		"start": "node server.js", "test": "node --test", "bench": "node bench.mjs", "build": "tsc",
		"deploy": "x", "publish": "x", "release": "x", "migrate": "x",
		"test:deploy": "x", "bench:publish": "x", "start:prod": "x", "testRelease": "x",
		"test:e2e": "playwright test && npm publish",
		"test:hooked": "node --test", "posttest:hooked": "git push", "test:none": "echo no test specified", "test:odd": 1
	} }`)
	f.write("web/index.js", "export function add(a, b) { return a + b }\n")
	f.write("web/bench.mjs", "import './index.js'\n")
	f.python("py")
	f.write("py/bench.py", "print(1)\n")
	f.write("py/bench_deploy.py", "print(1)\n")
	f.write("py/benchmarks/bench parse.py", "print(1)\n")
	f.write("py/lib/bench.py", "print(1)\n")
	f.write("py/pytest.ini", "[pytest]\n")
	list := f.list(standard, DefaultDepth)
	f.named(list, "py", "web")
	for i, want := range [][]string{
		{"python3 bench.py <bench.py", "python3 benchmarks/bench parse.py <benchmarks/bench parse.py", "python3 -m pytest <pytest.ini"},
		{"npm run bench <package.json", "node bench.mjs <bench.mjs", "npm run test <package.json", "npm run start <package.json"},
	} {
		var got []string
		for _, c := range list.Projects[i].Commands {
			got = append(got, strings.Join(c.Command, " ")+" <"+c.From)
		}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("%s:\n got %q\nwant %q", list.Projects[i].Name, got, want)
		}
	}
	if next := list.Projects[1].Next; !strings.HasSuffix(next, "`go-anything profile "+f.at("web")+" -- npm run bench`.") {
		t.Error(next)
	}
}

func TestCodeThatCannotBePortedComesLastAndKeepsTheOriginal(t *testing.T) {
	f := newFolder(t)
	f.write("a-ui/package.json", `{ "name": "ui" }`)
	f.write("a-ui/App.tsx", "export default function App() { return <p>hi</p> }\n")
	f.python("shop")
	list := f.list(standard, DefaultDepth)
	f.named(list, "shop", "a-ui")
	if ui := list.Projects[1]; ui.Portable() || !strings.HasPrefix(ui.Next, "Keep the original.") {
		t.Errorf("%+v", ui)
	}
}

func TestProjectsWritesNothingAndRunsNoProjectCommand(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the planted tools are shell scripts")
	}
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip(err)
	}
	tools, f := newFolder(t), newFolder(t)
	ran := tools.at("ran")
	for _, name := range []string{"node", "npm", "npx", "pnpm", "yarn", "bun", "python", "python3", "pytest", "ruby", "bundle", "make",
		"java", "javac", "mvn", "gradle", "kotlinc", "dotnet", "php", "composer", "swift", "cargo", "rustc", "cc", "pwsh", "go"} {
		tools.write(name, fmt.Sprintf("#!/bin/sh\necho %s >> '%s'\n", name, ran))
		os.Chmod(tools.at(name), 0o755)
	}
	if err := os.Symlink(git, tools.at("git")); err != nil {
		t.Fatal(err)
	}
	f.write("web/package.json", `{ "scripts": { "bench": "touch ran", "test": "touch ran", "pretest": "touch ran" } }`)
	f.write("web/index.js", "export function add(a, b) { return a + b }\n")
	f.python("py")
	f.write("py/bench.py", "open('ran', 'w').write('x')\n")
	f.write("py/setup.py", "open('ran', 'w').write('x')\n")
	f.write("rb/Gemfile", "File.write('ran', 'x')\n")
	f.write("rb/lib/a.rb", "def add(a, b)\n  a + b\nend\n")
	f.write("java/pom.xml", "<project/>\n")
	f.write("java/src/main/java/A.java", "public class A { public static int add(int a, int b) { return a + b; } }\n")
	f.write("cs/a.csproj", "<Project/>\n")
	f.write("cs/A.cs", "public static class A { public static int Add(int a, int b) { return a + b; } }\n")
	f.write("php/composer.json", "{}\n")
	f.write("php/a.php", "<?php\nfunction add(int $a, int $b): int { return $a + $b; }\n")
	f.write("swift/Package.swift", "// swift-tools-version:5.9\n")
	f.write("swift/Sources/A/a.swift", "public func add(_ a: Int, _ b: Int) -> Int { a + b }\n")
	// `commit` starts `git maintenance` in the background, whose lock file could come or go between
	// the two snapshots below.
	for _, args := range [][]string{{"init", "-q"}, {"add", "."}, {"-c", "user.name=T", "-c", "user.email=t@example.com", "commit", "-qm", "x"}} {
		if out, err := exec.Command(git, append([]string{"-C", f.at("py"), "-c", "maintenance.auto=false", "-c", "gc.auto=0"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	snapshot := func() map[string]string {
		out := map[string]string{}
		filepath.WalkDir(f.dir, func(path string, d os.DirEntry, err error) error {
			if err != nil {
				t.Fatal(err)
			}
			info, _ := d.Info()
			out[path] = fmt.Sprint(info.Size(), info.ModTime(), info.Mode())
			return nil
		})
		return out
	}
	before := snapshot()
	t.Setenv("PATH", tools.dir)
	list := f.list(standard, DefaultDepth)
	list.Text()
	f.named(list, "cs", "java", "php", "py", "rb", "swift", "web")
	if list.Projects[3].Commit == nil {
		t.Error("the commit of a git project is missing")
	}
	if text, err := os.ReadFile(ran); err == nil {
		t.Errorf("it ran %s", text)
	}
	if after := snapshot(); !reflect.DeepEqual(before, after) {
		t.Errorf("before %v\nafter %v", before, after)
	}
}

func TestTheTextNamesEachProjectOnceAndKeepsControlCharactersOut(t *testing.T) {
	f := newFolder(t)
	f.python("one/api", "two/api", "shop", "web", "a\x1b[31mb")
	list := f.list(standard, DefaultDepth)
	text := list.Text()
	for _, want := range []string{"5 projects. No project code was run.\n", f.at("one/api") + "  Python  1 ready, 0 caution, 0 blocked, 0 keep; start with text.py\n",
		"\na?[31mb", "- 2 more: `--json` has the next step of each.\n"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in\n%s", want, text)
		}
	}
	if strings.ContainsRune(text, '\x1b') {
		t.Errorf("%q", text)
	}
	data, err := json.Marshal(list)
	if err != nil || !strings.Contains(string(data), `"commit":null`) || !strings.Contains(string(data), `"skipped":[]`) {
		t.Errorf("%s %v", data, err)
	}
	if text := newFolder(t).list(standard, 1).Text(); !strings.HasPrefix(text, "No projects found.") {
		t.Error(text)
	}
}

func TestNamesOfScriptsThatChangeTheWorldAreRisky(t *testing.T) {
	for _, name := range []string{"deploy", "predeploy", "test:deploy", "deployTest", "publish", "release", "test-release", "db:migrate",
		"migration:test", "start:prod", "bench-push", "test_seed", "clean", "testReset"} {
		if !riskyName(name) {
			t.Errorf("%s is not risky", name)
		}
	}
	for _, name := range []string{"bench", "test", "test:unit", "start", "benchmark-parse", "producer-test"} {
		if riskyName(name) {
			t.Errorf("%s is risky", name)
		}
	}
	for _, text := range []string{"jest && npm publish", "node x.js; git push", "npm run deploy", "knex migrate:latest && jest", "./scripts/release.sh"} {
		if !riskyText(text) {
			t.Errorf("%s is not risky", text)
		}
	}
	for _, text := range []string{"cargo bench --release", "node bench.mjs", "vitest run --coverage"} {
		if riskyText(text) {
			t.Errorf("%s is risky", text)
		}
	}
	for name, want := range map[string]int{"bench:parse": 0, "testUnit": 1, "start": 2, "build": -1, "lint": -1, "latest": -1, "restart": -1, "contest": -1} {
		if got := purpose(name); got != want {
			t.Errorf("%s: %d, want %d", name, got, want)
		}
	}
}
