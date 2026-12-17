package harness_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/languages"
)

// powerShellPort is the fixture's port (translated from rust-anything's tests/powershell.rs),
// with a wrong comparison planted when equal is "a == b". The original's case-insensitive
// `-replace '[^a-z0-9]+'` keeps İ where .NET's culture data folds it into [a-z] (macOS) and not
// under invariant globalization (GitHub's Ubuntu runners): the port does what this machine's pwsh
// does, as the reference picks its port (docs/pitfalls.md).
func powerShellPort(equal string) string {
	idot := ""
	if pwshMatchesDottedI() {
		idot = " || c == 0x130"
	}
	return strings.NewReplacer("{{IDOT}}", idot, "{{EQUAL}}", equal).Replace(readFixture("powershell.port.go.tmpl"))
}

// psDiff is diff, run again (up to three times) when a pwsh driver died of a signal. On
// GitHub's Ubuntu runners pwsh with the Go library loaded now and then ends with a segmentation
// fault on a case it answers on the next run (a different case each time, more often under load;
// not seen on macOS nor in Linux containers here): a known gap (docs/STATUS.md), not an answer
// of the port, which is what these tests check.
func psDiff(t *testing.T, dir string) *harness.Outcome {
	t.Helper()
	for try := 1; ; try++ {
		d := diff(t, dir)
		crashed := ""
		for _, m := range d.Mismatches {
			if why, ok := m.Actual.Get("why"); ok && strings.Contains(why.Str(), "signal: ") {
				crashed = m.Fn + m.Args.String() + ": " + why.Str()
			}
		}
		if crashed == "" || try == 3 {
			return d
		}
		t.Logf("pwsh died of a signal, diff runs again: %s", crashed)
	}
}

func psPlant(t *testing.T, dir, src, fn, channel, kind string) {
	t.Helper()
	writePort(t, dir, src)
	mustBuild(t, dir)
	expectRefused(t, psDiff(t, dir), fn, channel, kind)
}

var pwshMatchesDottedI = sync.OnceValue(func() bool {
	out, err := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", "[string]([char]0x130 -match '^[a-z]$')").Output()
	return err == nil && strings.TrimSpace(string(out)) == "True"
})

// rust-anything's a_module_records_diffs_gates_and_switches_on, with real pwsh.
func TestPowerShellModuleRecordsDiffsAndSwitchesOn(t *testing.T) {
	need(t, "pwsh", "go")
	repo := t.TempDir()
	original, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "powershell", "TextTools.psm1"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "TextTools.psm1"), original, 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "TextTools.psm1", Lang: core.LangPowerShell, Name: "texttools-go"})
	if err != nil {
		t.Fatal(err)
	}
	dir := out.ModuleDir
	if len(out.Manifest.Exports) != 6 || len(out.Manifest.Kept) != 3 {
		t.Fatalf("exports %+v kept %+v", out.Manifest.Exports, out.Manifest.Kept)
	}
	rec, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 30, Inputs: filepath.Join("..", "..", "testdata", "fixtures", "port", "powershell", "inputs.jsonl")})
	if err != nil {
		t.Fatal(err)
	}
	cases, _ := os.ReadFile(filepath.Join(dir, "cases.jsonl"))
	for _, line := range []string{
		`{"fn":"Get-WordCount","args":["to be or TO be"],"ok":{"to":2,"be":2,"or":1}`,
		`{"fn":"Measure-Mean","args":[[]],"error":"mean of nothing","error_type":"System.ArgumentException"`,
		`{"fn":"Get-Initials","args":[["ann","bob"],true],"ok":["A","B"]`,
		`{"fn":"Get-Initials","args":[["ann"],false],"ok":"a"`,
		`{"fn":"ConvertTo-Slug","args":["Hello, World",{"$undefined":true},8],"ok":"hello-wo"`,
	} {
		if !strings.Contains(string(cases), line) {
			t.Errorf("not recorded: %s", line)
		}
	}
	right := powerShellPort("mapRunes(a, upper) == mapRunes(b, upper)")
	writePort(t, dir, right)
	mustBuild(t, dir)
	d := psDiff(t, dir)
	expectAllMatch(t, d)
	if d.Total != rec.Cases {
		t.Fatalf("%d cases diffed, %d recorded", d.Total, rec.Cases)
	}
	t.Run("a case-sensitive comparison is refused", func(t *testing.T) {
		psPlant(t, dir, powerShellPort("a == b"), "Test-Equal", "return", "value")
	})
	t.Run("a wrong exception type is refused", func(t *testing.T) {
		psPlant(t, dir, strings.Replace(right, "System.ArgumentException: mean", "System.InvalidOperationException: mean", 1), "Measure-Mean", "throw", "error class")
	})
	t.Run("a panic is refused", func(t *testing.T) {
		psPlant(t, dir, strings.Replace(right, "return sum / float64(len(xs)), nil", `panic("not ported")`, 1), "Measure-Mean", "return vs throw", "type")
	})
	writePort(t, dir, right)
	mustBuild(t, dir)

	check := "Import-Module '" + filepath.Join(repo, "TextTools.psm1") + "' -Force -DisableNameChecking; " +
		"[string]((Get-Command ConvertTo-Slug).Definition -match 'GoAnythingCodec'); " +
		"ConvertTo-Slug -Text 'Hello World' -MaxLength 8; (Get-Initials -Names 'ann', 'bob' -Upper) -join ','"
	run := func(env ...string) string {
		cmd := exec.Command("pwsh", "-NoProfile", "-NonInteractive", "-Command", check)
		cmd.Env = append(os.Environ(), env...)
		b, err := cmd.Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.ReplaceAll(string(b), "\r\n", "\n")
	}
	if _, err := enable.Enable(dir, enable.Options{Only: []string{"Test-Equal"}}); err == nil || !strings.Contains(err.Error(), "partial enable") {
		t.Fatalf("a partial enable: %v", err)
	}
	sw, err := enable.Enable(dir, enable.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if len(sw.Functions) != 6 {
		t.Fatalf("%+v", sw)
	}
	enabled, _ := os.ReadFile(filepath.Join(repo, "TextTools.psm1"))
	at := strings.Index(string(enabled), ">>> go-anything: texttools-go is on")
	if at < strings.Index(string(enabled), "function Invoke-Twice") || at > strings.Index(string(enabled), "Export-ModuleMember") {
		t.Fatalf("block misplaced:\n%s", enabled)
	}
	if got := run(); got != "True\nhello-wo\nA,B\n" {
		t.Fatalf("enabled: %q", got)
	}
	if got := run("GO_ANYTHING_UNIT_TEXTTOOLS=original"); got != "False\nhello-wo\nA,B\n" {
		t.Fatalf("kill switch: %q", got)
	}
	if _, err := enable.Disable(dir); err != nil {
		t.Fatal(err)
	}
	if after, _ := os.ReadFile(filepath.Join(repo, "TextTools.psm1")); string(after) != string(original) {
		t.Fatal("disable did not give the file back byte for byte")
	}
}

// Upstream #1858: a unit that calls a command the recording did not load stops the recording and
// names it, and keeps the previous recording, instead of writing a CommandNotFoundException into
// the cases as the function's behavior.
func TestPowerShellRecordRefusesAnUnloadedCommand(t *testing.T) {
	need(t, "pwsh", "go")
	repo := t.TempDir()
	module := "function Get-Doubled {\n    param([int]$Value)\n    return Get-Helper $Value\n}\n"
	if err := os.WriteFile(filepath.Join(repo, "Calc.psm1"), []byte(module), 0o644); err != nil {
		t.Fatal(err)
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "Calc.psm1", Lang: core.LangPowerShell, Name: "calc-go"})
	if err != nil {
		t.Fatal(err)
	}
	cases := filepath.Join(out.ModuleDir, "cases.jsonl")
	before := "{\"fn\":\"Get-Doubled\",\"args\":[1],\"ok\":2}\n"
	if err := os.WriteFile(cases, []byte(before), 0o644); err != nil {
		t.Fatal(err)
	}
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte("{\"fn\":\"Get-Doubled\",\"args\":[3]}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, err = harness.Record(context.Background(), out.ModuleDir, harness.RecordOptions{Cases: 5, Inputs: inputs})
	if err == nil || !strings.Contains(err.Error(), "Get-Helper") || !strings.Contains(err.Error(), "did not load") {
		t.Fatalf("want an error naming Get-Helper, got %v", err)
	}
	if got, _ := os.ReadFile(cases); string(got) != before {
		t.Errorf("the previous recording changed: %q", got)
	}
}
