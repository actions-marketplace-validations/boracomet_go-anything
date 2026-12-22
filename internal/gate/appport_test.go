//go:build unix

package gate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	modversion "golang.org/x/mod/module"
	"golang.org/x/mod/zip"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

// rust-anything's tests/app_gate.rs: a port written by hand and checked with `app replay`, with no
// go-anything.json, the recorded cases in go/app-cases and the port's module at go/.

const handBuild = "/bin/sh app.sh"

const handScript = `case "$1" in
  hello) echo hello ;;
  *) echo "unknown: $1" >&2; exit 2 ;;
esac
`

const handLib = `// Package greet is the port.
package greet

// Greet is what the app prints.
func Greet() string { return "hello" }
`

const handTest = `package greet

import "testing"

func TestGreets(t *testing.T) {
	if Greet() != "hello" {
		t.Error(Greet())
	}
}
`

// handPort is a repository with a script for the app, one recorded case it passes, and a module at
// go/.
func handPort(t *testing.T) (repo, module string) {
	t.Helper()
	repo = t.TempDir()
	module = filepath.Join(repo, "go")
	writeFile(t, filepath.Join(module, "go.mod"), "module example.com/greet\n\ngo 1.24\n")
	writeFile(t, filepath.Join(module, "greet", "greet.go"), handLib)
	writeFile(t, filepath.Join(module, "greet", "greet_test.go"), handTest)
	writeFile(t, filepath.Join(repo, "app.sh"), handScript)
	handCase(t, repo, "hello", "hello")
	return repo, module
}

func handCase(t *testing.T, repo, name, stdout string) {
	t.Helper()
	writeFile(t, filepath.Join(app.Dir(repo), name+".toml"), "args = [\""+name+"\"]\nstdout = \""+stdout+"\\n\"\n")
}

func gateHand(t *testing.T, dir, build string, change ...func(*Options)) *Outcome {
	t.Helper()
	opts := gateOpts()
	opts.Build = build
	for _, c := range change {
		c(&opts)
	}
	return runGate(t, dir, opts, Deps{})
}

func TestAHandWrittenPortWhoseBuildPassesEveryCasePasses(t *testing.T) {
	repo, module := handPort(t)
	out := gateHand(t, repo, handBuild)
	if !out.Passed {
		t.Fatalf("%s", Text(out))
	}
	for _, name := range []string{"gofmt", "go vet", "go test", "go.sum", "go mod verify", "unsafe", "ported", "tests"} {
		wantPassed(t, out, name)
	}
	if d := checkOf(t, out, "app replay").Detail; !strings.Contains(d, "1 of 1 recorded cases match `"+handBuild+"`") {
		t.Errorf("app replay: %s", d)
	}
	if _, ok := out.Find("obligations"); ok {
		t.Error("a repository that keeps no obligations got the check")
	}
	if out.Behavior == nil || *out.Behavior != (audit.Count{Matched: 1, Total: 1}) {
		t.Errorf("behavior: %+v", out.Behavior)
	}
	if text := Text(out); strings.Contains(text, repo) {
		t.Errorf("the report holds an absolute path:\n%s", text)
	}
	// The verdict is in the audit log under the module's name, and what is of this machine is not
	// for git.
	log, err := audit.Read(repo)
	if err != nil || len(log.Entries) != 1 {
		t.Fatalf("audit log: %v %+v", err, log)
	}
	if e := log.Entries[0]; e.Module != "example.com/greet" || e.ModuleDir != "go" || e.Command != "gate" {
		t.Errorf("entry: %+v", e)
	}
	if got := readFile(t, filepath.Join(module, ".go-anything", ".gitignore")); got != "*\n" {
		t.Errorf(".gitignore: %q", got)
	}
	// The module's folder is the same port, and the build of the pass is the one used without
	// --build.
	again := gateHand(t, module, "")
	if d := checkOf(t, again, "app replay").Detail; !again.Passed || !strings.Contains(d, "saved from the full replay") {
		t.Errorf("from go/, without --build:\n%s", Text(again))
	}
}

func TestACaseTheBuildFailsFailsTheGateAndIsNamed(t *testing.T) {
	repo, module := handPort(t)
	handCase(t, repo, "bye", "bye")
	out := gateHand(t, repo, handBuild)
	wantRefused(t, out, "app replay", "1 of 2 recorded cases differ", "\nbye: ", "report: ")
	if !reflect.DeepEqual(out.Failed, []string{"app replay"}) {
		t.Errorf("failed: %v\n%s", out.Failed, Text(out))
	}
	if app.ReadPassingBuild(module) != nil {
		t.Error("a build that failed was saved")
	}
	if readBaseline(module) != nil {
		t.Error("a gate that failed saved a baseline")
	}
}

func TestWithoutABuildTheReplayFailsWithTheFlagToPass(t *testing.T) {
	_, module := handPort(t)
	out := gateHand(t, module, "")
	wantRefused(t, out, "app replay", "no build to replay")
	if fix := checkOf(t, out, "app replay").Fix; !strings.Contains(fix, "gate . --build") {
		t.Errorf("fix: %s", fix)
	}
	out = gateHand(t, module, "./not-there")
	wantRefused(t, out, "app replay")
}

func TestARecordingWithNoCaseProvesNothing(t *testing.T) {
	repo, _ := handPort(t)
	if err := os.Remove(filepath.Join(app.Dir(repo), "hello.toml")); err != nil {
		t.Fatal(err)
	}
	out := gateHand(t, repo, handBuild)
	wantRefused(t, out, "app replay")
}

// What each check of a hand-written port must refuse, one planted at a time.
func TestAHandWrittenPortIsRefusedFor(t *testing.T) {
	for _, tt := range []struct {
		name, file, text, check, mention string
	}{
		{"an unformatted file", "greet/more.go", "package greet\nfunc  More() {}\n", "gofmt", "greet/more.go"},
		{"a vet finding", "greet/more.go", "package greet\n\nimport \"fmt\"\n\n// More is wrong.\nfunc More() { fmt.Printf(\"%d\\n\", \"x\") }\n", "go vet", "Printf"},
		{"a failing test", "greet/more_test.go", "package greet\n\nimport \"testing\"\n\nfunc TestNo(t *testing.T) { t.Error(\"planted\") }\n", "go test", "planted"},
		{"unsafe", "greet/more.go", "package greet\n\nimport \"unsafe\"\n\n// Size is a size.\nconst Size = unsafe.Sizeof(0)\n", "unsafe", "greet/more.go"},
		{"C source", "greet/more.c", "int x;\n", "unsafe", "more.c"},
		{"a stub", "greet/more.go", "package greet\n\n// More is not done.\nfunc More() int { panic(\"go-anything: not ported: More\") }\n", "ported", "greet/more.go"},
		{"a syntax error", "greet/more.go", "package greet\n\nfunc {\n", "parse", "greet/more.go"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			repo, module := handPort(t)
			writeFile(t, filepath.Join(module, filepath.FromSlash(tt.file)), tt.text)
			wantRefused(t, gateHand(t, repo, handBuild), tt.check, tt.mention)
		})
	}
}

// The recorded cases may hold Go source (the app is a formatter, say), and a module below go/ has
// its own gate: neither is the port's code.
func TestRecordedFilesAndNestedModulesAreNotThePort(t *testing.T) {
	repo, module := handPort(t)
	cheat := "package  x\nimport \"unsafe\"\nfunc f( {\n"
	writeFile(t, filepath.Join(app.Dir(repo), "files", "in", "bad.go"), cheat)
	writeFile(t, filepath.Join(app.Dir(repo), "files", "in", "x.c"), "int x;\n")
	writeFile(t, filepath.Join(module, "other", "go.mod"), "module example.com/other\n\ngo 1.24\n")
	writeFile(t, filepath.Join(module, "other", "bad.go"), cheat)
	out := gateHand(t, repo, handBuild)
	if !out.Passed {
		t.Fatalf("%s", Text(out))
	}
	// The packages are named then, and the port's own test still runs.
	edit(t, module, "greet/greet.go", func(s string) string { return strings.Replace(s, `"hello"`, `"bye"`, 1) })
	wantRefused(t, gateHand(t, repo, handBuild), "go test", "TestGreets")
}

func TestATestRemovedFromAHandWrittenPortFails(t *testing.T) {
	repo, module := handPort(t)
	if out := gateHand(t, repo, handBuild); !out.Passed {
		t.Fatalf("%s", Text(out))
	}
	writeFile(t, filepath.Join(module, "greet", "greet_test.go"), "package greet\n")
	wantRefused(t, gateHand(t, repo, handBuild), "tests")
	// Nor does deleting what remembers them help.
	if err := os.Remove(filepath.Join(module, baselineFile)); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, gateHand(t, repo, handBuild), missingBaselineName)
	out := gateHand(t, repo, handBuild, func(o *Options) { o.AcceptMissingBaseline = "the test moved to the app's repository" })
	log, err := audit.Read(repo)
	if err != nil {
		t.Fatal(err)
	}
	if last := log.Entries[len(log.Entries)-1]; !out.Passed || !strings.Contains(strings.Join(last.Notes, "\n"), "the test moved to the app's repository") {
		t.Errorf("notes %v\n%s", last.Notes, Text(out))
	}
}

func TestAHandWrittenPortIsComparedWithItsBase(t *testing.T) {
	repo, module := handPort(t)
	handCase(t, repo, "usage", "usage")
	writeFile(t, filepath.Join(repo, "app.sh"), strings.Replace(handScript, "  *)", "  usage) echo usage ;;\n  *)", 1))
	runGit(t, repo, "init", "-q", "-b", "main")
	runGit(t, repo, "add", "-A")
	runGit(t, repo, "commit", "-qm", "port")
	base := func(o *Options) { o.Base = "HEAD" }
	if out := gateHand(t, repo, handBuild, base); !out.Passed {
		t.Fatalf("unchanged:\n%s", Text(out))
	}
	if err := os.Remove(filepath.Join(app.Dir(repo), "usage.toml")); err != nil {
		t.Fatal(err)
	}
	writeFile(t, filepath.Join(module, "greet", "greet_test.go"), "package greet\n")
	wantRefused(t, gateHand(t, repo, handBuild, base), TrustName, "`usage`", "tests: 1 -> 0")
}

func TestTheObligationsARepositoryKeepsAreChecked(t *testing.T) {
	repo, _ := handPort(t)
	writeFile(t, filepath.Join(repo, filepath.FromSlash(standing.DecisionsFile)), "this = = is not toml\n")
	out := gateHand(t, repo, handBuild)
	wantRefused(t, out, "obligations", "could not be checked")
	if !reflect.DeepEqual(out.Failed, []string{"obligations"}) {
		t.Errorf("failed: %v\n%s", out.Failed, Text(out))
	}
	if fix := checkOf(t, out, "obligations").Fix; !strings.Contains(fix, "obligations . --check") {
		t.Errorf("fix: %s", fix)
	}
}

func TestAnOpenObligationFailsAHandWrittenPort(t *testing.T) {
	repo, _ := handPort(t)
	writeFile(t, filepath.Join(repo, "app.py"), "import argparse\n\np = argparse.ArgumentParser()\np.add_argument(\"--loud\", action=\"store_true\")\np.add_argument(\"name\")\nprint(p.parse_args().name)\n")
	writeFile(t, filepath.Join(repo, filepath.FromSlash(standing.DecisionsFile)), "")
	found, err := standing.Check(repo)
	if err != nil || !found.Blocks() {
		t.Fatalf("the fixture leaves nothing open: %v %+v", err, found)
	}
	wantRefused(t, gateHand(t, repo, handBuild), "obligations", fmt.Sprintf("%d open, as `obligations --check` counts them", found.BlockingCount()))
}

// A dependency edited in the module cache builds and tests like the real one: only `go mod verify`
// tells. The dependency comes from a proxy in a folder, so nothing is downloaded.
func TestAnEditedDependencyFailsAHandWrittenPort(t *testing.T) {
	repo, module := handPort(t)
	const dep = "example.com/dep"
	src, proxy, cache := t.TempDir(), t.TempDir(), t.TempDir()
	gomod := "module " + dep + "\n\ngo 1.24\n"
	writeFile(t, filepath.Join(src, "go.mod"), gomod)
	writeFile(t, filepath.Join(src, "dep.go"), "// Package dep is a dependency.\npackage dep\n\n// Word is a word.\nconst Word = \"hello\"\n")
	at := filepath.Join(proxy, filepath.FromSlash(dep), "@v")
	writeFile(t, filepath.Join(at, "v1.0.0.mod"), gomod)
	writeFile(t, filepath.Join(at, "v1.0.0.info"), `{"Version":"v1.0.0"}`)
	archive, err := os.Create(filepath.Join(at, "v1.0.0.zip"))
	if err != nil {
		t.Fatal(err)
	}
	if err := zip.CreateFromDir(archive, modversion.Version{Path: dep, Version: "v1.0.0"}, src); err != nil {
		t.Fatal(err)
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GOPROXY", "file://"+proxy)
	t.Setenv("GONOSUMDB", "*")
	t.Setenv("GOMODCACHE", cache)
	t.Setenv("GOFLAGS", "-modcacherw")
	writeFile(t, filepath.Join(module, "go.mod"), "module example.com/greet\n\ngo 1.24\n\nrequire "+dep+" v1.0.0\n")
	writeFile(t, filepath.Join(module, "greet", "greet.go"), strings.Replace(strings.Replace(handLib, "package greet\n", "package greet\n\nimport \""+dep+"\"\n", 1), `"hello"`, "dep.Word", 1))
	if out, err := (ExecRunner{}).Run(context.Background(), module, nil, "go", "mod", "tidy"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if c := modVerifyCheck(context.Background(), ExecRunner{}, module); c.Status != Pass {
		t.Fatalf("as downloaded: %+v", c)
	}
	if err := os.Chmod(filepath.Join(cache, filepath.FromSlash(dep)+"@v1.0.0", "dep.go"), 0o644); err != nil {
		t.Fatal(err)
	}
	edit(t, cache, dep+"@v1.0.0/dep.go", func(s string) string { return s + "\n// Edited.\n" })
	out := gateHand(t, repo, handBuild)
	wantRefused(t, out, "go mod verify", "modified")
	wantPassed(t, out, "go test")
}

func TestABuildOlderThanThePortIsSaid(t *testing.T) {
	repo, module := handPort(t)
	binary := filepath.Join(repo, "app")
	writeFile(t, binary, "#!/bin/sh\n"+handScript)
	if err := os.Chmod(binary, 0o755); err != nil {
		t.Fatal(err)
	}
	backdate(t, filepath.Join(module, "greet", "greet.go"))
	if c := checkOf(t, gateHand(t, repo, "./app"), "app replay"); c.Status != Pass {
		t.Errorf("a build newer than the port: %+v", c)
	}
	backdate(t, binary)
	writeFile(t, filepath.Join(module, "greet", "greet.go"), handLib)
	out := gateHand(t, repo, "./app")
	if c := checkOf(t, out, "app replay"); c.Status != Warn || !strings.Contains(c.Detail, "was written before go/greet/greet.go changed") {
		t.Errorf("a build older than the port: %+v", c)
	}
}

// backdate makes a file an hour old.
func backdate(t *testing.T, path string) {
	t.Helper()
	old := time.Now().Add(-time.Hour)
	if err := os.Chtimes(path, old, old); err != nil {
		t.Fatal(err)
	}
}

func TestAFolderWithoutAPortKeepsItsRefusal(t *testing.T) {
	refusal := func(dir string, opts Options) string {
		t.Helper()
		_, err := Run(context.Background(), dir, opts, Deps{})
		if err == nil {
			t.Fatalf("%s was gated", dir)
		}
		return err.Error()
	}
	if err := refusal(t.TempDir(), gateOpts()); !strings.Contains(err, "bridge") {
		t.Errorf("a folder with neither: %s", err)
	}
	recorded := t.TempDir()
	handCase(t, recorded, "hello", "hello")
	for _, dir := range []string{recorded, filepath.Join(recorded, "go")} {
		err := refusal(dir, gateOpts())
		if strings.Contains(err, "bridge") || !strings.Contains(err, "app replay") || !strings.Contains(err, "go.mod") {
			t.Errorf("recorded cases and no module: %s", err)
		}
	}
	// A module of `bridge` has its bindings, and a front door its own replay.
	_, mod := newPort(t)
	opts := gateOpts()
	opts.Build = handBuild
	if err := refusal(mod, opts); !strings.Contains(err, "--build is for a port written by hand") {
		t.Errorf("a bridged module: %s", err)
	}
	repo, module := handPort(t)
	writeFile(t, filepath.Join(module, "app", "go-anything.json"), "{}")
	if err := refusal(repo, opts); !strings.Contains(err, "bridge") {
		t.Errorf("a front door: %s", err)
	}
	repo, _ = handPort(t)
	opts.NodeArgs = []string{"--max-old-space-size=100"}
	if err := refusal(repo, opts); !strings.Contains(err, "--node-arg") {
		t.Errorf("--node-arg: %s", err)
	}
}
