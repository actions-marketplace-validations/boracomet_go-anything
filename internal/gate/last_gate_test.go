package gate

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/build"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/state"
)

// gate.rs `a_saved_gate_stops_a_switch_on_only_while_it_holds_and_only_for_wrong_answers`.
func TestASavedGateStopsASwitchOnlyWhileItHoldsAndOnlyForWrongAnswers(t *testing.T) {
	_, mod := newPort(t)
	m, err := core.ReadManifest(mod)
	if err != nil {
		t.Fatal(err)
	}
	library := build.Library(mod, m)
	built := func(text string) {
		t.Helper()
		writeFile(t, library, text)
		if err := build.Record(mod); err != nil {
			t.Fatal(err)
		}
	}
	built("built")
	save := func(change func(*Outcome), failed ...string) {
		t.Helper()
		out := &Outcome{Schema: Schema, Version: "1", Port: state.PortVersion(mod), Passed: len(failed) == 0, Result: "failed", Failed: failed}
		for _, name := range failed {
			out.Checks = append(out.Checks, fail(name, name+" said\nmore"))
		}
		out.stamp(mod, m)
		if change != nil {
			change(out)
		}
		if err := writeJSON(filepath.Join(mod, lastGateFile), out); err != nil {
			t.Fatal(err)
		}
	}
	verdict := func(whole bool) (string, string) { return LastGateVerdict(mod, m, "1", whole) }
	none := func(why string) {
		t.Helper()
		if problem, note := verdict(true); problem != "" || !strings.HasPrefix(note, "no current `gate` result for this port") {
			t.Errorf("%s: %q %q", why, problem, note)
		}
	}
	none("never gated")

	for _, name := range answerChecks {
		save(nil, "gofmt", name)
		if problem, note := verdict(true); problem != "the last `gate` of this port failed on "+name+"\n  "+name+" said" || note != "" {
			t.Errorf("%s: %q %q", name, problem, note)
		}
		if problem, note := verdict(false); problem != "" || !strings.Contains(note, "failed on "+name+". ") || strings.Contains(note, "said") {
			t.Errorf("%s, some functions: %q %q", name, problem, note)
		}
	}
	save(nil, "gofmt", "size")
	if problem, note := verdict(true); problem != "" || !strings.Contains(note, "failed on gofmt, size;") {
		t.Errorf("style: %q %q", problem, note)
	}
	save(nil)
	if problem, note := verdict(true); problem != "" || note != "" {
		t.Errorf("passed: %q %q", problem, note)
	}

	save(func(o *Outcome) { o.Version = "0" }, "behavior")
	none("another version of the tool")
	save(func(o *Outcome) { o.Port = "" }, "behavior")
	none("a verdict saved by the release before")
	save(nil, "behavior")
	edit(t, mod, core.PortFile, func(s string) string { return s + "\n// changed\n" })
	none("the port changed")
	save(nil, "behavior")
	none("the port changed and was not built")
	built("built")
	save(nil, "behavior")
	if problem, _ := verdict(true); problem == "" {
		t.Error("a gate of this port counts for nothing")
	}
	built("built again")
	none("the library changed")
	if err := os.WriteFile(filepath.Join(mod, lastGateFile), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	none("an unreadable verdict")
}

// What gate saves is what the verdict reads.
func TestGateStampsWhatItsVerdictIsAbout(t *testing.T) {
	_, mod := newPort(t)
	port := state.PortVersion(mod)
	if _, err := Run(t.Context(), mod, Options{Version: "1"}, Deps{Harness: func() (core.Harness, error) { return nil, core.ErrNotImplemented }}); err != nil {
		t.Fatal(err)
	}
	var saved map[string]any
	if err := json.Unmarshal([]byte(readFile(t, filepath.Join(mod, lastGateFile))), &saved); err != nil {
		t.Fatal(err)
	}
	if saved["port"] != port || saved["at"] == nil || saved["version"] != "1" {
		t.Errorf("port %v at %v version %v, want port %s", saved["port"], saved["at"], saved["version"], port)
	}
}
