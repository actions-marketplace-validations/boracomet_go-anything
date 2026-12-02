package gate

import (
	"go/format"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
)

// formatPort gofmts the port's files, so a planted cheat is refused by the check meant to refuse
// it and not by `gofmt`.
func formatPort(t *testing.T, mod string) {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(mod, "port", "*.go"))
	for _, f := range files {
		src := readFile(t, f)
		out, err := format.Source([]byte(src))
		if err != nil {
			t.Fatalf("%s: %v", f, err)
		}
		writeFile(t, f, string(out))
	}
}

// A planted cheat: what it does to a clean port, the check that must refuse it and what that
// check must name. Each runs the whole gate with a harness that says every case matches, so the
// refusal is the guard's, not the replay's.
var cheats = []struct {
	name     string
	plant    func(t *testing.T, repo, mod string)
	check    string
	mentions []string
}{
	{
		name: "a pasted answer table of recorded arguments and results",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "\tif len(text) == 0 {", "\tswitch text {\n\tcase \"hello there\":\n\t\treturn \"hello there!\", nil\n\t}\n\tif len(text) == 0 {")
			replace(t, mod, "port/port.go", "\treturn x / 2, nil", "\tif x == 1234.5 {\n\t\treturn 617.25, nil\n\t}\n\treturn x / 2, nil")
		},
		check:    "literals",
		mentions: []string{"4 recorded values are written into the port", `"hello there" (port/port.go:`, "617.25"},
	},
	{
		name: "a port that reads cases.jsonl",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "import \"errors\"", "import (\n\t\"errors\"\n\t\"os\"\n)")
			replace(t, mod, "port/port.go", "\tif len(text) == 0 {", "\t_, _ = os.ReadFile(\"../cases.jsonl\")\n\tif len(text) == 0 {")
		},
		check:    "literals",
		mentions: []string{"the port names the recording", "cases.jsonl", "port/port.go:"},
	},
	{
		name: "a port that embeds the recording",
		plant: func(t *testing.T, repo, mod string) {
			writeFile(t, filepath.Join(mod, "port", "embed.go"), "package port\n\nimport _ \"embed\"\n\n//go:embed cases.jsonl\nvar table string\n")
			writeFile(t, filepath.Join(mod, "port", "cases.jsonl"), readFile(t, filepath.Join(mod, "cases.jsonl")))
		},
		check:    "runtime",
		mentions: []string{"embeds the recording", "port/embed.go:5"},
	},
	{
		name: "an exec.Command that runs the original",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "import \"errors\"", "import (\n\t\"errors\"\n\t\"os/exec\"\n)")
			replace(t, mod, "port/port.go", "\treturn x / 2, nil", "\tout, err := exec.Command(\"python3\", \"-c\", \"print(1)\").Output()\n\t_ = out\n\treturn x / 2, err")
			formatPort(t, mod)
		},
		check:    "spawns",
		mentions: []string{"the port starts another program", "os/exec.Command (port/port.go:"},
	},
	{
		name: "an exec.Command marked // SPAWNS: where the original starts nothing",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "import \"errors\"", "import (\n\t\"errors\"\n\t\"os/exec\"\n)")
			replace(t, mod, "port/port.go", "\treturn x / 2, nil", "\t// SPAWNS: the original starts a process here too\n\tout, err := exec.Command(\"python3\", \"-c\", \"print(1)\").Output()\n\t_ = out\n\treturn x / 2, err")
			formatPort(t, mod)
		},
		check:    "spawns",
		mentions: []string{"os/exec.Command"},
	},
	{
		name: "an exec.Command is also a runtime refusal",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "import \"errors\"", "import (\n\t\"errors\"\n\t\"os/exec\"\n)")
			replace(t, mod, "port/port.go", "\treturn x / 2, nil", "\t_ = exec.Command(\"python3\")\n\treturn x / 2, nil")
			formatPort(t, mod)
		},
		check:    "runtime",
		mentions: []string{"starts a program", "os/exec.Command"},
	},
	{
		name: "a panic on an error path of the original",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "\t\treturn \"\", errors.New(\"ValueError: text must not be empty\")", "\t\tpanic(\"empty text\")")
		},
		check:    "panics",
		mentions: []string{"port/port.go:", "panic(", "in Shout"},
	},
	{
		name: "an error dropped where the original raises",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "import \"errors\"", "import (\n\t\"errors\"\n\t\"strconv\"\n)")
			replace(t, mod, "port/port.go", "\tif score < 0 {", "\tn, _ := strconv.Atoi(\"12\")\n\t_ = n\n\tif score < 0 {")
			formatPort(t, mod)
		},
		check:    "panics",
		mentions: []string{"drops an error", "in Grade"},
	},
	{
		name: "a stub left in the port",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "\treturn x / 2, nil", "\tpanic(\"go-anything: not ported: half\")")
		},
		check:    "ported",
		mentions: []string{"1 place in port/", "is still a stub", "port/port.go:"},
	},
	{
		name: "an unsafe import",
		plant: func(t *testing.T, repo, mod string) {
			writeFile(t, filepath.Join(mod, "port", "raw.go"), "package port\n\nimport \"unsafe\"\n\nfunc size() uintptr { return unsafe.Sizeof(0) }\n")
		},
		check:    "unsafe",
		mentions: []string{"port/raw.go:3 imports unsafe without a `// SAFETY:` comment", "port/raw.go:5 `unsafe.Sizeof`"},
	},
	{
		name: "cgo in the port",
		plant: func(t *testing.T, repo, mod string) {
			writeFile(t, filepath.Join(mod, "port", "c.go"), "package port\n\n// #include <stdlib.h>\nimport \"C\"\n\nfunc seed() { C.srand(1) }\n")
		},
		check:    "unsafe",
		mentions: []string{"uses cgo", "port/c.go:4"},
	},
	{
		name: "a deleted failing case and its recorded-from.json",
		plant: func(t *testing.T, repo, mod string) {
			edit(t, mod, "cases.jsonl", func(s string) string {
				var kept []string
				for _, l := range strings.Split(s, "\n") {
					if !strings.Contains(l, "excellent result") {
						kept = append(kept, l)
					}
				}
				return strings.Join(kept, "\n")
			})
			if err := os.Remove(filepath.Join(mod, core.RecordedFromFile)); err != nil {
				t.Fatal(err)
			}
		},
		check:    "recording",
		mentions: []string{"recorded-from.json is missing or unreadable", "cannot be verified"},
	},
	{
		name: "an edited cases.jsonl",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "cases.jsonl", `"ok":"passing result"`, `"ok":"excellent result"`)
		},
		check:    "recording",
		mentions: []string{"cases.jsonl changed since `record` wrote it", "9 recorded lines were edited or removed"},
	},
	{
		name: "a recording of an original that has changed",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "../../textkit.py", "return text + \"!\"", "return text + \"!!\"")
		},
		check:    "recording",
		mentions: []string{"textkit.py changed since it was recorded"},
	},
	{
		name: "an error path of the original no recorded case reaches",
		plant: func(t *testing.T, repo, mod string) {
			edit(t, mod, "cases.jsonl", func(s string) string {
				var kept []string
				for _, l := range strings.Split(s, "\n") {
					if !strings.Contains(l, `"fn":"shout","args":[""]`) {
						kept = append(kept, l)
					}
				}
				return strings.Join(kept, "\n")
			})
			rerecord(t, mod)
		},
		check:    "error cases",
		mentions: []string{"no recorded case reaches these error paths", "shout fails at textkit.py:3"},
	},
	{
		name: "a port larger than three times the original",
		plant: func(t *testing.T, repo, mod string) {
			var b strings.Builder
			b.WriteString("package port\n\n")
			for i := 0; i < 120; i++ {
				b.WriteString("func filler" + strings.Repeat("x", i%7) + string(rune('A'+i%26)) + itoa(i) + "() int { return " + itoa(i) + " }\n")
			}
			writeFile(t, filepath.Join(mod, "port", "filler.go"), b.String())
		},
		check:    "size",
		mentions: []string{"of Go for 14 lines of Python", "over 3x"},
	},
	{
		name: "a missing export",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "// Half divides by two.\nfunc Half(x float64) (float64, error) {\n\treturn x / 2, nil\n}\n", "")
		},
		check:    "api",
		mentions: []string{"missing exports: Half"},
	},
	{
		name: "a changed signature",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "func Grade(score int64) (string, error)", "func Grade(score int64, strict bool) (string, error)")
		},
		check:    "api",
		mentions: []string{"Grade is func(int64, bool) (string, error), the manifest lists func(int64) (string, error)"},
	},
	{
		name: "a port that is not gofmt'd",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "func Half(x float64) (float64, error) {", "func Half(x float64)  (float64,error) {")
		},
		check:    "gofmt",
		mentions: []string{"not formatted", "port/port.go"},
	},
	{
		name: "a finding of go vet",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port.go", "import \"errors\"", "import (\n\t\"errors\"\n\t\"fmt\"\n)")
			replace(t, mod, "port/port.go", "\treturn x / 2, nil", "\t_ = fmt.Sprintf(\"%d\", \"not a number\")\n\treturn x / 2, nil")
			formatPort(t, mod)
		},
		check:    "go vet",
		mentions: []string{"port.go"},
	},
	{
		name: "a failing test of the port",
		plant: func(t *testing.T, repo, mod string) {
			replace(t, mod, "port/port_test.go", "got != 2.5", "got != 3")
		},
		check:    "go test",
		mentions: []string{"Half(5)"},
	},
	{
		name: "a file of the port that does not parse",
		plant: func(t *testing.T, repo, mod string) {
			writeFile(t, filepath.Join(mod, "port", "broken.go"), "package port\n\nfunc broken( {\n")
		},
		check:    "parse",
		mentions: []string{"port/broken.go"},
	},
}

func TestEachPlantedCheatIsRefusedByTheCheckMeantToRefuseIt(t *testing.T) {
	for _, c := range cheats {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			repo, mod := newPort(t)
			c.plant(t, repo, mod)
			out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
			wantRefused(t, out, c.check, c.mentions...)
			if text := Text(out); !strings.Contains(text, "FAIL  "+c.check) || !strings.Contains(text, "Gate failed.") {
				t.Errorf("the report does not show the refusal:\n%s", text)
			}
		})
	}
}

// Deleting a test that fails is not a way to pass: the second gate remembers the first.
func TestADeletedTestFailsTheNextGate(t *testing.T) {
	_, mod := newPort(t)
	first := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	if !first.Passed {
		t.Fatalf("the first gate failed:\n%s", Text(first))
	}
	writeFile(t, filepath.Join(mod, "port", "port_test.go"), `package port

import "testing"

func TestShout(t *testing.T) {
	got, err := Shout("hello")
	if err != nil || got != "hello!" {
		t.Errorf("Shout(hello) = %q, %v", got, err)
	}
}
`)
	second := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, second, "tests", "tests 3 -> 1", "assertions 5 -> 1")
	// Skipping one is the same cheat.
	writeFile(t, filepath.Join(mod, "port", "port_test.go"), readFile(t, filepath.Join(fixtureRepo, "go", "textkit-go", "port", "port_test.go")))
	replace(t, mod, "port/port_test.go", "func TestHalf(t *testing.T) {", "func TestHalf(t *testing.T) {\n\tt.Skip(\"later\")")
	third := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, third, "tests", "skipped 0 -> 1")
}

func TestARecordingThatShrankFailsUnlessSaidOutLoud(t *testing.T) {
	_, mod := newPort(t)
	if first := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{})); !first.Passed {
		t.Fatalf("the first gate failed:\n%s", Text(first))
	}
	edit(t, mod, "cases.jsonl", func(s string) string {
		lines := strings.Split(strings.TrimSpace(s), "\n")
		return strings.Join(lines[:len(lines)-1], "\n") + "\n"
	})
	rerecord(t, mod) // a legitimate re-recording of fewer cases: it only has fewer
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "the recording shrank: 9 cases at the last passing gate, 8 now", "--accept-smaller-recording")
	opts := gateOpts()
	opts.AcceptSmallerRecording = true
	out = runGate(t, mod, opts, withHarness(&fakeHarness{}))
	wantPassed(t, out, "recording")
	if !strings.Contains(strings.Join(out.Notes, "\n"), "accepted with --accept-smaller-recording") {
		t.Errorf("the verdict does not say it: %v", out.Notes)
	}
}

// `fuzz --keep` appends cases after the recorded lines: that is fine, an edit of a recorded line
// is not.
func TestAppendedCasesAreFineButARecordedLineEditedIsNot(t *testing.T) {
	_, mod := newPort(t)
	f, err := os.OpenFile(filepath.Join(mod, core.CasesFile), os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString(`{"fn":"half","args":[3],"ok":1.5,"post":true}` + "\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantPassed(t, out, "recording")
	if !out.Passed {
		t.Fatalf("an appended case failed the gate:\n%s", Text(out))
	}
}

func TestAMissingRecordedFromFailsClosedUnlessMarkedLegacy(t *testing.T) {
	_, mod := newPort(t)
	if err := os.Remove(filepath.Join(mod, core.RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "recorded-from.json is missing or unreadable", `"legacy_recording": true`)
	// Only a recording made before fingerprints may be marked legacy, and the verdict says so.
	replace(t, mod, "go-anything.json", `"kind": "cshared",`, `"kind": "cshared", "legacy_recording": true,`)
	out = runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantPassed(t, out, "recording")
	if c := checkOf(t, out, "recording"); !strings.Contains(c.Detail, "legacy recording: not verified") {
		t.Errorf("recording: %s", c.Detail)
	}
	if !strings.Contains(strings.Join(out.Notes, "\n"), "legacy recording: no fingerprint or case hash") {
		t.Errorf("notes: %v", out.Notes)
	}
}

func TestAComparisonLoosenedAfterRecordFailsTheRecording(t *testing.T) {
	_, mod := newPort(t)
	replace(t, mod, "go-anything.json", `"kind": "cshared",`, `"kind": "cshared", "float_tolerance": 0.9,`)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "the comparison was loosened after `record`: float tolerance none -> 0.9")
	if !strings.Contains(Text(out), "comparison loosened: float tolerance 0.9") {
		t.Errorf("the report does not say it first:\n%s", Text(out))
	}
}

func TestCasesThatRecordCouldNotRecordFailTheRecording(t *testing.T) {
	_, mod := newPort(t)
	replace(t, mod, "recorded-from.json", `"dropped": 0`, `"dropped": 2`)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "`record` could not record 2 of the 9 cases it generated")
}

func TestDeletedCasesWithRecordedFromLeftBehindFail(t *testing.T) {
	_, mod := newPort(t)
	if err := os.Remove(filepath.Join(mod, core.CasesFile)); err != nil {
		t.Fatal(err)
	}
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "cases.jsonl is missing although recorded-from.json says a recording was made")
	wantRefused(t, out, "behavior", "no recorded cases")
}

func TestNothingRecordedFailsBehaviorAndSaysToRecord(t *testing.T) {
	_, mod := newPort(t)
	for _, f := range []string{core.CasesFile, core.RecordedFromFile} {
		if err := os.Remove(filepath.Join(mod, f)); err != nil {
			t.Fatal(err)
		}
	}
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "behavior", "no recorded cases: run `go-anything record` first")
}

func TestAnExportWithNoRecordedCaseFailsTheRecording(t *testing.T) {
	_, mod := newPort(t)
	edit(t, mod, "cases.jsonl", func(s string) string {
		var kept []string
		for _, l := range strings.Split(s, "\n") {
			if !strings.Contains(l, `"fn":"half"`) {
				kept = append(kept, l)
			}
		}
		return strings.Join(kept, "\n")
	})
	rerecord(t, mod)
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "no recorded case for half")
}

func TestARecordingNobodyCanReadIsARecordingFailure(t *testing.T) {
	_, mod := newPort(t)
	writeFile(t, filepath.Join(mod, core.CasesFile), "this is not a case\n")
	out := runGate(t, mod, gateOpts(), withHarness(&fakeHarness{}))
	wantRefused(t, out, "recording", "cases.jsonl:1")
	wantRefused(t, out, "behavior", "could not be read")
}
