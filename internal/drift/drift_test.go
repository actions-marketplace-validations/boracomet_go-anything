package drift_test

import (
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/drift"
)

// End-to-end tests with real programs: rust-anything's drift tests in tests/app.rs and
// tests/http.rs, on the fixtures in testdata/fixtures/drift.

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs real programs")
	}
	for _, tool := range tools {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	from := filepath.Join("..", "..", "testdata", "fixtures", "drift", name)
	repo := filepath.Join(t.TempDir(), "repo")
	err := filepath.WalkDir(from, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(from, path)
		if d.IsDir() {
			return os.MkdirAll(filepath.Join(repo, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(repo, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return repo
}

func edit(t *testing.T, path, old, new string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	if !strings.Contains(text, old) {
		t.Fatalf("%s has no %q", path, old)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(text, old, new, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	data, err := os.ReadFile(from)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func run(t *testing.T, opts drift.Options) *drift.Outcome {
	t.Helper()
	out, err := drift.Drift(opts)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func names(list []drift.Drifted) []string {
	out := []string{}
	for _, d := range list {
		out = append(out, d.Case+" "+d.Verdict)
	}
	return out
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCLIDriftFindsAChangedCommandAndANewExample(t *testing.T) {
	need(t, "python3")
	repo := fixture(t, "cli")
	copyFile(t, filepath.Join(repo, "greet.py"), filepath.Join(repo, "greet_copy.py"))
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "greet.py"}}); err != nil {
		t.Fatal(err)
	}
	replayReport := filepath.Join(app.Dir(repo), app.ReportFile)
	os.WriteFile(replayReport, []byte("kept\n"), 0o644)
	opts := drift.Options{Repo: repo, Build: "python3 greet_copy.py"}

	clean := run(t, opts)
	if clean.Drifted || len(clean.Changed)+len(clean.Failing)+len(clean.New) > 0 {
		t.Fatalf("%+v", clean)
	}
	if got := read(t, replayReport); got != "kept\n" {
		t.Fatalf("replay-report.md was written: %q", got)
	}
	report := read(t, clean.Report)
	if !strings.Contains(report, "No drift") || strings.Contains(report, os.TempDir()) {
		t.Fatalf("%s", report)
	}
	if !strings.HasPrefix(report, "# App drift\n\nOriginal: ") || !strings.Contains(report, "Build: `python3 greet_copy.py`: ") {
		t.Fatalf("%s", report)
	}
	// Without a build, the original alone.
	if alone := run(t, drift.Options{Repo: repo}); alone.Drifted || alone.Build != nil {
		t.Fatalf("%+v", alone)
	}

	// The original changes one command's output: drift names that case, and the build still
	// gives the old answer.
	edit(t, filepath.Join(repo, "greet.py"), `f"hello, {args[1]}"`, `f"hi, {args[1]}"`)
	changed := run(t, opts)
	if !changed.Drifted || !slices.Equal(names(changed.Changed), []string{"example-001-hello " + drift.PortStillOld}) || len(changed.Failing) > 0 {
		t.Fatalf("%+v", changed)
	}
	if !slices.Equal(changed.Changed[0].Fields, []string{"stdout"}) || !slices.Equal(changed.Changed[0].Args, []string{"hello", "ada"}) {
		t.Fatalf("%+v", changed.Changed[0])
	}
	if got := read(t, replayReport); got != "kept\n" {
		t.Fatalf("replay-report.md was written: %q", got)
	}
	report = read(t, changed.Report)
	for _, want := range []string{"## Changed upstream", "### example-001-hello (original changed, port still old)", "+ hi, ada", "record again (`go-anything app record`)"} {
		if !strings.Contains(report, want) {
			t.Fatalf("no %q in\n%s", want, report)
		}
	}
	if alone := run(t, drift.Options{Repo: repo}); !slices.Equal(names(alone.Changed), []string{"example-001-hello " + drift.OriginalChanged}) {
		t.Fatalf("%+v", alone)
	}

	// A new example in the docs, and a build that breaks another case.
	edit(t, filepath.Join(repo, "README.md"), "$ greet nope\n", "$ greet nope\n$ greet add 4 4\n")
	edit(t, filepath.Join(repo, "greet_copy.py"), "int(args[1]) + int(args[2])", "int(args[1]) - int(args[2])")
	edit(t, filepath.Join(repo, "greet_copy.py"), `f"hello, {args[1]}"`, `f"hey, {args[1]}"`)
	both := run(t, opts)
	if !slices.Equal(both.New, []string{"greet add 4 4"}) {
		t.Fatalf("%+v", both)
	}
	if !slices.Equal(names(both.Changed), []string{"example-001-hello " + drift.BothDiffer}) {
		t.Fatalf("%+v", both)
	}
	if !slices.Equal(names(both.Failing), []string{"example-001-hello " + drift.BothDiffer, "example-002-add " + drift.PortRegression}) {
		t.Fatalf("%+v", both)
	}
	report = read(t, both.Report)
	for _, want := range []string{"## Port failures", "+ -1", "## New examples", "- `greet add 4 4`"} {
		if !strings.Contains(report, want) {
			t.Fatalf("no %q in\n%s", want, report)
		}
	}
}

func TestServerDriftFindsAChangedStatusAPortRegressionAndANewCurlExample(t *testing.T) {
	need(t, "python3")
	repo := fixture(t, "server")
	copyFile(t, filepath.Join(repo, "server.py"), filepath.Join(repo, "server_copy.py"))
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "server.py"}, HTTP: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	opts := drift.Options{Repo: repo, Command: []string{"python3", "server_copy.py"}}
	clean := run(t, opts)
	if clean.Drifted {
		t.Fatalf("%+v", clean)
	}

	// The original answers one route with another status.
	edit(t, filepath.Join(repo, "server.py"), `self.send(400, "error: division by zero\n")`, `self.send(422, "error: division by zero\n")`)
	changed := run(t, opts)
	if len(changed.Changed) != 1 || len(changed.Failing) != 0 || changed.Changed[0].Verdict != drift.PortStillOld {
		t.Fatalf("%+v", changed)
	}
	c := changed.Changed[0]
	if !strings.Contains(c.Case, "div") || !slices.Contains(c.Fields, "status") || !slices.Equal(c.Args, []string{"GET", "/div/1/0"}) {
		t.Fatalf("%+v", c)
	}
	report := read(t, changed.Report)
	if !strings.Contains(report, "### "+c.Case+" (original changed, port still old)") || !strings.Contains(report, "422") {
		t.Fatalf("%s", report)
	}

	// Back as it was; a build that changes a message, and a new curl line in the docs.
	edit(t, filepath.Join(repo, "server.py"), `self.send(422,`, `self.send(400,`)
	edit(t, filepath.Join(repo, "server_copy.py"), "not a number", "not a numeral")
	edit(t, filepath.Join(repo, "server_copy.py"), "f\"{a // b}\\n\"", "f\"{a / b}\\n\"")
	edit(t, filepath.Join(repo, "README.md"), "$ curl http://localhost:8080/missing\n", "$ curl http://localhost:8080/missing\n$ curl http://localhost:8080/div/9/3\n")
	port := run(t, opts)
	if len(port.Changed) != 0 || len(port.Failing) != 1 || port.Failing[0].Verdict != drift.PortRegression || !slices.Equal(port.Failing[0].Args, []string{"GET", "/div/7/2"}) {
		t.Fatalf("%+v", port)
	}
	if !slices.Equal(port.New, []string{"GET /div/9/3"}) {
		t.Fatalf("%+v", port.New)
	}
}

func TestTheFrontDoorsGoAppIsTheDefaultBuild(t *testing.T) {
	need(t, "python3", "go")
	repo := fixture(t, "cli")
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "greet.py"}}); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(repo, filepath.FromSlash(drift.AppDir))
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module greet\n\ngo 1.25\n"), 0o644)
	os.WriteFile(filepath.Join(dir, "main.go"), []byte(goGreet), 0o644)
	out := run(t, drift.Options{Repo: repo})
	if out.Build == nil || len(out.Build) != 1 || filepath.Base(out.Build[0]) != "app" {
		t.Fatalf("%+v", out)
	}
	if !slices.Equal(names(out.Failing), []string{"example-002-add " + drift.PortRegression}) || len(out.Changed) > 0 {
		t.Fatalf("%+v", out)
	}
	if _, err := os.Stat(out.Build[0]); err == nil {
		t.Fatalf("the scratch build %s was left behind", out.Build[0])
	}
	if strings.Contains(read(t, out.Report), os.TempDir()) {
		t.Fatalf("%s", read(t, out.Report))
	}
}

// goGreet ports greet.py, except that `add` forgets to add.
const goGreet = `package main

import (
	"fmt"
	"os"
)

func main() {
	args := os.Args[1:]
	switch {
	case len(args) == 2 && args[0] == "hello":
		fmt.Printf("hello, %s\n", args[1])
	case len(args) == 3 && args[0] == "add":
		fmt.Println(args[1])
	default:
		fmt.Fprintln(os.Stderr, "usage: greet hello NAME | greet add A B")
		os.Exit(2)
	}
}
`

func TestNoRecordingIsAnError(t *testing.T) {
	if _, err := drift.Drift(drift.Options{Repo: t.TempDir()}); err == nil || !strings.Contains(err.Error(), "app record` first") {
		t.Fatalf("%v", err)
	}
	zero := uint64(0)
	if _, err := drift.Drift(drift.Options{Repo: t.TempDir(), TimeoutSecs: &zero}); err == nil || !strings.Contains(err.Error(), "at least 1 second") {
		t.Fatalf("%v", err)
	}
}

func ptr[T any](v T) *T { return &v }

// A newer Laravel Go release is news in the output and the report, never drift: a clean replay
// stays clean, and the exit status does not change (doctor.LaravelGoNews is tested in doctor).
func TestANewerLaravelGoIsNewsNotDrift(t *testing.T) {
	need(t, "python3")
	repo := fixture(t, "cli")
	copyFile(t, filepath.Join(repo, "greet.py"), filepath.Join(repo, "greet_copy.py"))
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "greet.py"}}); err != nil {
		t.Fatal(err)
	}
	asked := ""
	drift.SetLaravelGoNews(t, func(r string, _ *http.Client) string {
		asked = r
		return "go/app pins go.laravel.com v0.2.0; v0.3.1 is released"
	})
	out := run(t, drift.Options{Repo: repo, Build: "python3 greet_copy.py"})
	if out.Drifted || out.LaravelGo != "go/app pins go.laravel.com v0.2.0; v0.3.1 is released" || asked == "" {
		t.Fatalf("%+v (asked %q)", out, asked)
	}
	report := read(t, out.Report)
	if !strings.Contains(report, "Laravel Go: go/app pins go.laravel.com v0.2.0; v0.3.1 is released\n") || !strings.Contains(report, "No drift") {
		t.Fatalf("%s", report)
	}
}
