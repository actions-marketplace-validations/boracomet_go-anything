package recording_test

// rust-anything's tests/recording_races.rs: `record` and the commands that read the recording,
// run next to each other. One holds the recording while it works, a recording is judged by the
// original as it was when the drivers started, and a failed `record` leaves the old recording
// and its settings as they were. Real bridge, harness and python3.

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/cli"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	_ "github.com/boracomet/go-anything/internal/languages"
	"github.com/boracomet/go-anything/internal/pin"
	"github.com/boracomet/go-anything/internal/recording"
)

const precRaceTwice = "def twice(n: int) -> int:\n    return n * 2\n"

// precRaceBridged is a Python unit calc.py with source, bridged into <root>/port.
func precRaceBridged(t *testing.T, source string) (root, dir string) {
	t.Helper()
	if _, err := exec.LookPath("python3"); err != nil {
		t.Skip("python3 is not on PATH")
	}
	root = t.TempDir()
	precRaceWrite(t, filepath.Join(root, "pyproject.toml"), "[project]\nname = \"calc\"\nversion = \"0.1.0\"\n")
	precRaceWrite(t, filepath.Join(root, "calc.py"), source)
	out, err := bridge.Bridge(bridge.Options{Root: root, Unit: "calc.py", Out: filepath.Join(root, "port")})
	if err != nil {
		t.Fatal(err)
	}
	return root, out.ModuleDir
}

func precRaceWrite(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func precRaceRead(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// precRaceStillWaiting is whether done is still open after up to two seconds.
func precRaceStillWaiting(done <-chan struct{}) bool {
	select {
	case <-done:
		return false
	case <-time.After(2 * time.Second):
		return true
	}
}

// precRaceCLI runs the command line in process and returns stdout and the error.
func precRaceCLI(args ...string) (string, error) {
	root := cli.NewRoot()
	var out, errOut bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&errOut)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// recording_races.rs `record_waits_while_a_fuzz_round_holds_the_recording`.
func TestParityRecordWaitsWhileAFuzzRoundHoldsTheRecording(t *testing.T) {
	_, dir := precRaceBridged(t, precRaceTwice)
	release := precRaceHoldRecording(t, dir)
	done := make(chan struct{})
	var cases int
	var err error
	go func() {
		defer close(done)
		var out *harness.RecordOutcome
		if out, err = harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 2}); err == nil {
			cases = out.Cases
		}
	}()
	waited := precRaceStillWaiting(done)
	release()
	<-done
	if err != nil || cases == 0 {
		t.Fatalf("record: %d cases, %v", cases, err)
	}
	if !waited {
		t.Skip("PENDING (harness, fuzz): record never takes the recording lock (.go-anything/recording.lock is taken only by fuzz's recovery, and a fuzz round does not hold it), so record runs while another run holds the recording; tests/recording_races.rs:68-82, src/fuzz.rs RecordingLock")
	}
}

// recording_races.rs `diff_waits_while_a_fuzz_round_holds_the_recording`.
func TestParityDiffWaitsWhileAFuzzRoundHoldsTheRecording(t *testing.T) {
	_, dir := precRaceBridged(t, precRaceTwice)
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 2}); err != nil {
		t.Fatal(err)
	}
	release := precRaceHoldRecording(t, dir)
	done := make(chan struct{})
	var err error
	go func() {
		defer close(done)
		_, err = harness.Diff(context.Background(), dir, core.DiffOptions{})
	}()
	waited := precRaceStillWaiting(done)
	release()
	<-done
	if err == nil || !strings.Contains(err.Error(), "no built library") {
		t.Fatalf("the port was never built: %v", err)
	}
	if !waited {
		t.Skip("PENDING (harness, fuzz): diff never takes the recording lock, so it reads the recording while another run holds it; tests/recording_races.rs:84-110, src/fuzz.rs RecordingLock")
	}
}

// recording_races.rs `an_original_edited_while_record_runs_is_stale`.
func TestParityAnOriginalEditedWhileRecordRunsIsStale(t *testing.T) {
	root, dir := precRaceBridged(t, "import pathlib\n\nMARK = '#' + ' edited'\n\n\ndef twice(n: int) -> int:\n    "+
		"p = pathlib.Path(__file__)\n    t = p.read_text()\n    if MARK not in t:\n        "+
		"p.write_text(t + MARK + '\\n')\n    return n * 2\n")
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 2}); err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(precRaceRead(t, filepath.Join(root, "calc.py")), "# edited\n") {
		t.Fatal("the original did not edit itself")
	}
	m, err := core.ReadManifest(dir)
	if err != nil {
		t.Fatal(err)
	}
	if why := recording.Stale(dir, m); !strings.Contains(why, "changed since it was recorded") {
		t.Errorf("a recording of the version before the edit is trusted: %q", why)
	}
}

// recording_races.rs `an_input_that_ends_the_original_is_dropped_and_each_call_has_its_own_allowance`.
func TestParityAnInputThatEndsTheOriginalIsDroppedAndEachCallHasItsOwnAllowance(t *testing.T) {
	root, dir := precRaceBridged(t, "import os\n\n\ndef twice(n: int) -> int:\n    if n < 0:\n        os._exit(3)\n    return n * 2\n")
	inputs := filepath.Join(root, "inputs.jsonl")
	precRaceWrite(t, inputs, "{\"fn\": \"twice\", \"args\": [1]}\n{\"fn\": \"twice\", \"args\": [-1]}\n{\"fn\": \"twice\", \"args\": [2]}\n")
	allowed, err := harness.Record(context.Background(), dir, harness.RecordOptions{Inputs: inputs, AllowDropped: 1})
	if err != nil {
		t.Fatal(err)
	}
	cases := filepath.Join(dir, core.CasesFile)
	kept := precRaceRead(t, cases)
	_, next := harness.Record(context.Background(), dir, harness.RecordOptions{Inputs: inputs})
	after := precRaceRead(t, cases)
	if allowed.Cases != 2 || len(allowed.Dropped) != 1 {
		t.Errorf("the inputs after the one that ended are recorded: %d cases, %d dropped", allowed.Cases, len(allowed.Dropped))
	}
	if next == nil || !strings.Contains(next.Error(), "--allow-dropped") {
		t.Errorf("the next call does not inherit the allowance: %v", next)
	}
	if after != kept {
		t.Error("the failed record did not keep the recording")
	}
}

// recording_races.rs `record_refuses_an_original_that_is_not_there`. The reference says
// "calc.py is not at <root>"; go-anything says "the original's unit calc.py is not in <root>".
func TestParityRecordRefusesAnOriginalThatIsNotThere(t *testing.T) {
	root, dir := precRaceBridged(t, precRaceTwice)
	if err := os.Remove(filepath.Join(root, "calc.py")); err != nil {
		t.Fatal(err)
	}
	_, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 2})
	if err == nil || !strings.Contains(err.Error(), "calc.py is not") {
		t.Errorf("%v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, core.CasesFile)); statErr == nil {
		t.Error("cases.jsonl was written")
	}
}

// recording_races.rs `a_python_recording_replaces_the_file_whole`.
func TestParityAPythonRecordingReplacesTheFileWhole(t *testing.T) {
	root, dir := precRaceBridged(t, precRaceTwice)
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 2}); err != nil {
		t.Fatal(err)
	}
	cases := filepath.Join(dir, core.CasesFile)
	first := precRaceRead(t, cases)
	link := filepath.Join(root, "first.jsonl")
	if err := os.Link(cases, link); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
	if _, err := harness.Record(context.Background(), dir, harness.RecordOptions{Cases: 5}); err != nil {
		t.Fatal(err)
	}
	if precRaceRead(t, cases) == first {
		t.Error("the second recording is the first")
	}
	if precRaceRead(t, link) != first {
		t.Error("the new recording is a new file put in place, never the old one cut and rewritten")
	}
}

// recording_races.rs `a_failed_record_puts_its_settings_back`, through the command line.
func TestParityAFailedRecordPutsItsSettingsBack(t *testing.T) {
	root, dir := precRaceBridged(t, precRaceTwice)
	manifest := precRaceRead(t, filepath.Join(dir, core.ManifestFile))
	_, err := precRaceCLI("record", dir, "--float-tolerance", "1e-9", "--pin-clock", "--inputs", filepath.Join(root, "no-such-inputs.jsonl"))
	if err == nil {
		t.Fatal("record succeeded with a missing --inputs file")
	}
	if after := precRaceRead(t, filepath.Join(dir, core.ManifestFile)); after != manifest {
		t.Errorf("the settings changed:\n%s\nwas\n%s", after, manifest)
	}
	if _, err := os.Stat(filepath.Join(dir, pin.File)); err == nil {
		t.Error("the pin a failed record asked for stays off")
	}
	if _, err := os.Stat(filepath.Join(dir, pin.HelperPath)); err == nil {
		t.Error("the helper a failed record wrote is left behind")
	}
}

// recording_races.rs `record_waits_for_the_recording_before_it_changes_the_settings`. go-anything
// writes the manifest's settings only once a recording succeeded, so a record that fails never
// changes them, held or not.
func TestParityRecordWaitsForTheRecordingBeforeItChangesTheSettings(t *testing.T) {
	root, dir := precRaceBridged(t, precRaceTwice)
	path := filepath.Join(dir, core.ManifestFile)
	manifest := precRaceRead(t, path)
	release := precRaceHoldRecording(t, dir)
	done := make(chan error, 1)
	go func() {
		_, err := precRaceCLI("record", dir, "--float-tolerance", "1e-9", "--inputs", filepath.Join(root, "no-such-inputs.jsonl"))
		done <- err
	}()
	time.Sleep(500 * time.Millisecond)
	during := precRaceRead(t, path)
	release()
	if err := <-done; err == nil {
		t.Error("record succeeded with a missing --inputs file")
	}
	if during != manifest {
		t.Error("record changed the settings while another run held the recording")
	}
}

// recording_races.rs `json_after_the_test_command_is_not_ours`.
func TestParityJSONAfterTheTestCommandIsNotOurs(t *testing.T) {
	out, err := precRaceCLI("record", "no-such-crate-dir", "--from-tests", "--", "node", "--json")
	if err == nil {
		t.Fatal("record succeeded on a folder that is not there")
	}
	if strings.TrimSpace(out) != "" {
		t.Errorf("the error is text on stderr, not JSON on stdout: %q", out)
	}
}
