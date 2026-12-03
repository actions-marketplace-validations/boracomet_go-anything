package frontdoor

// rust-anything's front_door.rs tests of what the front door infers from the recorded cases, the
// names it gives and the routing it generates, for the Go front door.

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
)

func pdoorCase(ok bool, args ...string) recordedCase { return recordedCase{args, ok} }

func TestParityCommandsAndFlagsComeFromSuccessfulCases(t *testing.T) {
	commands, flags, note := inferCLI([]recordedCase{
		pdoorCase(true, "div", "7", "2"),
		pdoorCase(true, "show", "--json", "-v", "x"),
		pdoorCase(true, "show", "--width=3"),
		pdoorCase(false, "nope"),
		pdoorCase(true, "--help"),
	}, nil)
	if note != "" {
		t.Errorf("note %q", note)
	}
	if !slices.Equal(commands, []string{"div", "show"}) {
		t.Fatalf("commands %v", commands)
	}
	show := flags["show"]
	if show["json"] == nil || show["json"].TakesValue {
		t.Errorf("--json takes no value: %+v", show["json"])
	}
	if show["width"] == nil || !show["width"].TakesValue {
		t.Errorf("--width=3 takes a value: %+v", show["width"])
	}
	if show["short-v"] == nil || show["short-v"].Short != "v" {
		t.Errorf("-v: %+v", show["short-v"])
	}
	if len(flags["div"]) != 0 {
		t.Errorf("div has no flags: %+v", flags["div"])
	}
	none, root, note := inferCLI([]recordedCase{pdoorCase(true, "-n", "5", "file.txt")}, nil)
	if note != "" || len(none) != 0 || root[""]["short-n"] == nil {
		t.Errorf("%v %+v %q", none, root, note)
	}
}

func TestParityAFreeTextFirstArgumentIsNotACommand(t *testing.T) {
	// `jp.py <expression>`: some expressions look like words, others do not.
	commands, flags, note := inferCLI([]recordedCase{
		pdoorCase(true, "foo"),
		pdoorCase(true, "bar"),
		pdoorCase(true, "foo.bar[0]"),
		pdoorCase(true, "--ast", "foo"),
		pdoorCase(true, "-f", "data.json", "a"),
	}, nil)
	if len(commands) != 0 {
		t.Fatalf("commands %v", commands)
	}
	if flags[""]["ast"] == nil || flags[""]["short-f"] == nil {
		t.Errorf("root flags %+v", flags[""])
	}
	for _, want := range []string{"`foo.bar[0]` is a free first argument", "`bar`, `foo`", "--command bar --command foo"} {
		if !strings.Contains(note, want) {
			t.Errorf("%q not in the note %q", want, note)
		}
	}
}

func TestParityExplicitCommandsKeepSubcommandsAndRootFlags(t *testing.T) {
	commands, flags, note := inferCLI([]recordedCase{
		pdoorCase(true, "data.csv", "--raw"),
		pdoorCase(true, "check", "--strict", "x"),
		pdoorCase(true, "fmt"),
	}, []string{"check", "fmt"})
	if note != "" || !slices.Equal(commands, []string{"check", "fmt"}) {
		t.Fatalf("%v %q", commands, note)
	}
	if flags[""]["raw"] == nil || flags["check"]["strict"] == nil {
		t.Fatalf("%+v", flags)
	}
	cli := cliGo("tool", commands, flags)
	for _, want := range []string{`{ID: "raw", Long: "raw"`, "\t\"check\": {\n", "\t\"fmt\": {\n", `{ID: "strict", Long: "strict"`} {
		if !strings.Contains(cli, want) {
			t.Errorf("%q not in\n%s", want, cli)
		}
	}
}

func TestParityFreeFirstArgumentNoteNamesDroppedWords(t *testing.T) {
	commands, _, note := inferCLI([]recordedCase{
		pdoorCase(true, "data.csv"),
		pdoorCase(true, "check", "x"),
		pdoorCase(true, "fmt"),
	}, nil)
	if len(commands) != 0 {
		t.Fatalf("commands %v", commands)
	}
	if want := "`data.csv` is a free first argument, so `check`, `fmt` are not treated as commands; pass `--command check --command fmt` if they are."; note != want {
		t.Errorf("%q\n%q", note, want)
	}
	_, _, singular := inferCLI([]recordedCase{pdoorCase(true, "data.csv"), pdoorCase(true, "check", "x")}, nil)
	if want := "`data.csv` is a free first argument, so `check` is not treated as a command; pass `--command check` if it is."; singular != want {
		t.Errorf("%q\n%q", singular, want)
	}
}

// TestParityNamesAreValidGo is `names_are_valid_rust`: the binary's name and a unit's package.
func TestParityNamesAreValidGo(t *testing.T) {
	for in, want := range map[string]string{"My Tool": "my-tool", "7zip": "app-7zip"} {
		if got := packageName(in); got != want {
			t.Errorf("packageName(%q) = %q, want %q", in, got, want)
		}
	}
	for in, want := range map[string]string{"text-kit": "text_kit", "func": "unit_func", "type": "unit_type"} {
		if got := ident(in); got != want {
			t.Errorf("ident(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestParityGeneratedFallbackMatchesPythonStemsCaseInsensitively: on Windows the fallback asks
// Python for UTF-8 (unless PYTHONIOENCODING is set), whatever case its program is spelled in.
// The generated package is built for this machine and for Windows.
func TestParityGeneratedFallbackMatchesPythonStemsCaseInsensitively(t *testing.T) {
	code := cliOriginalGo([]string{"Python.EXE"})
	for _, want := range []string{`strings.EqualFold(stem, candidate)`, `os.LookupEnv("PYTHONIOENCODING")`, `runtime.GOOS == "windows"`, `"PYTHONIOENCODING=utf-8"`} {
		if !strings.Contains(code, want) {
			t.Errorf("%q not in\n%s", want, code)
		}
	}
	// The generated isPython, run by a test written beside it.
	check := `package original

import "testing"

func TestIsPython(t *testing.T) {
	for program, want := range map[string]bool{"Python.EXE": true, ` + "`C:\\Python312\\python3.exe`" + `: true, "/usr/bin/py": true, "PY": true, "node": false, "python3.12": true, "pythonista": false} {
		if got := isPython(program); got != want {
			t.Errorf("isPython(%q) = %v", program, got)
		}
	}
}
`
	dir := pdoorBuildsFor(t, map[string]string{"original/original.go": code, "original/journal.go": journalGo, "original/is_python_test.go": check}, "", "windows")
	cmd := exec.Command("go", "test", "./original")
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}

// pdoorBuildsFor builds generated files as module `m` for this machine and each GOOS given.
func pdoorBuildsFor(t *testing.T, files map[string]string, goos ...string) string {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil || testing.Short() {
		t.Skip("builds with go")
	}
	dir := t.TempDir()
	files["go.mod"] = "module m\n\ngo 1.25\n"
	for path, text := range files {
		if err := (genFile{path, text}).write(dir); err != nil {
			t.Fatal(err)
		}
	}
	for _, g := range goos {
		cmd := exec.Command("go", "build", "./...")
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GOWORK=off", "GOFLAGS=-mod=mod")
		if g != "" {
			cmd.Env = append(cmd.Env, "GOOS="+g, "GOARCH=amd64", "CGO_ENABLED=0")
		}
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("GOOS=%q: %v\n%s", g, err, out)
		}
	}
	return dir
}

func TestParityUnitsRouteCommandsBehindKillSwitches(t *testing.T) {
	s := &State{Schema: schema, Name: "tcli", Commands: []string{"div", "words"}, Module: "tcli", Binary: "tcli"}
	if code := cliUnitsGo(s.Module, s); !strings.Contains(code, "return 0, false") || strings.Contains(code, "sentToOriginal") {
		t.Errorf("no unit: nothing is answered\n%s", code)
	}
	s.Units = append(s.Units, WiredUnit{Name: "wordcount", Module: "wordcount_go", Path: "../wordcount-go", Commands: []string{"words"}, Switch: "GO_ANYTHING_UNIT_WORDCOUNT"})
	code := cliUnitsGo(s.Module, s)
	for _, want := range []string{
		`"tcli/units/wordcount"`,
		"\tcase \"words\":\n\t\tif !sentToOriginal(\"WORDCOUNT\") {\n\t\t\treturn wordcount.Run(command, matches), true\n\t\t}\n",
		`os.Getenv("GO_ANYTHING_UNIT_"+unit) == "original"`,
	} {
		if !strings.Contains(code, want) {
			t.Errorf("%q not in\n%s", want, code)
		}
	}
}

// pdoorRecorded is a repository with a saved configuration and CLI cases of the given argv, all
// run successfully, as `app record` writes them.
func pdoorRecorded(t *testing.T, argv ...[]string) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := app.NewConfig("tool").Save(repo); err != nil {
		t.Fatal(err)
	}
	for i, args := range argv {
		quoted := make([]string, len(args))
		for j, a := range args {
			quoted[j] = `"` + a + `"`
		}
		text := "bin.name = \"tool\"\nargs = [" + strings.Join(quoted, ", ") + "]\nstatus = \"success\"\n"
		if err := os.WriteFile(filepath.Join(app.Dir(repo), "case-"+string(rune('0'+i))+".toml"), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func TestParityFrontDoorSavesExplicitCommandsAndEmitsFreeFirstNote(t *testing.T) {
	argv := [][]string{{"data.csv"}, {"check", "x"}, {"fmt"}}
	inferred, err := FrontDoor(Options{Repo: pdoorRecorded(t, argv...)})
	if err != nil {
		t.Fatal(err)
	}
	if len(inferred.Commands) != 0 {
		t.Errorf("commands %v", inferred.Commands)
	}
	want := "`data.csv` is a free first argument, so `check`, `fmt` are not treated as commands; pass `--command check --command fmt` if they are."
	if !slices.Equal(inferred.Notes, []string{want}) {
		t.Errorf("notes %q", inferred.Notes)
	}

	repo := pdoorRecorded(t, argv...)
	explicit, err := FrontDoor(Options{Repo: repo, Commands: []string{"check", "fmt"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(explicit.Notes) != 0 || !slices.Equal(explicit.Commands, []string{"check", "fmt"}) {
		t.Errorf("%q %v", explicit.Notes, explicit.Commands)
	}
	saved, err := LoadState(repo)
	if err != nil || !slices.Equal(saved.Commands, []string{"check", "fmt"}) {
		t.Errorf("saved %+v %v", saved, err)
	}
}
