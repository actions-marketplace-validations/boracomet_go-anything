package enable_test

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/audit"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/recording"
)

func TestMain(m *testing.M) {
	code := m.Run()
	enabletest.Cleanup()
	os.Exit(code)
}

var langs = []core.Lang{core.LangPython, core.LangTS}

func forEachLang(t *testing.T, f func(t *testing.T, u *enabletest.Unit)) {
	for _, lang := range langs {
		t.Run(string(lang), func(t *testing.T) { f(t, enabletest.New(t, lang)) })
	}
}

// The files an original can be: with and without a final newline, with CRLF line endings, empty
// lines at the end. Enable then disable must give every one back byte for byte, and the file must
// still run while it is on.
func TestEnableThenDisableLeavesTheFileByteForByte(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		original := u.Read()
		variants := map[string]string{
			"LF":                    original,
			"no final newline":      strings.TrimRight(original, "\n"),
			"CRLF":                  strings.ReplaceAll(original, "\n", "\r\n"),
			"CRLF, no newline":      strings.TrimRight(strings.ReplaceAll(original, "\n", "\r\n"), "\r\n"),
			"two final newlines":    original + "\n",
			"a comment at the end":  original + "// end",
			"UTF-8 byte order mark": "\ufeff" + original,
		}
		if u.Lang == core.LangPython {
			variants["a comment at the end"] = original + "# end"
			variants["main guard"] = original + "\n\nif __name__ == \"__main__\":\n    print(side())\n"
		}
		for name, text := range variants {
			t.Run(name, func(t *testing.T) {
				u.Write(text)
				on, err := enable.Enable(u.Module, enable.Options{})
				if err != nil {
					t.Fatal(err)
				}
				if len(on.Files) != 1 || !on.On {
					t.Fatalf("Enable = %+v", on)
				}
				text2 := u.Read()
				if text2 == text || !strings.Contains(text2, "go-anything: util-go is on.") {
					t.Fatalf("the file has no block:\n%s", text2)
				}
				if strings.Contains(text2, u.Repo) || strings.Contains(text2, "/private/") {
					t.Fatalf("the block holds a path of this machine:\n%s", text2)
				}
				if got := u.Answers(); got != enabletest.GoSide+" go" {
					t.Fatalf("callers get %q while enabled", got)
				}
				// Enabling a unit that is on adds nothing: the block is replaced by itself.
				again, err := enable.Enable(u.Module, enable.Options{})
				if err != nil {
					t.Fatal(err)
				}
				if len(again.Files) != 0 || u.Read() != text2 {
					t.Fatalf("enabled twice: %+v, file changed: %v", again, u.Read() != text2)
				}
				off, err := enable.Disable(u.Module)
				if err != nil {
					t.Fatal(err)
				}
				if !reflect.DeepEqual(off.Files, []string{u.File}) {
					t.Fatalf("Disable files = %v", off.Files)
				}
				if got := u.Read(); got != text {
					t.Fatalf("disable did not give the file back:\n got %q\nwant %q", got, text)
				}
				if got := u.Answers(); got != enabletest.OrigSide+" original" {
					t.Fatalf("callers get %q after disable", got)
				}
				none, err := enable.Disable(u.Module)
				if err != nil || len(none.Files) != 0 {
					t.Fatalf("disabling a unit that is off: %+v, %v", none, err)
				}
			})
		}
	})
}

func TestCallersGetGoUntilDisabledAndTheSwitchesSendThemBack(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		before := u.Read()
		if got := u.Answers(); got != enabletest.OrigSide+" original" {
			t.Fatalf("before enable: %q", got)
		}
		// side() differs on purpose, so the unit goes on function by function.
		on, err := enable.Run(context.Background(), u.Module, enable.RunOptions{Only: []string{u.Match, u.Mutate}})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(on.Functions, []string{u.Match, u.Mutate}) && !slices.Equal(sorted(on.Functions), sorted([]string{u.Match, u.Mutate})) {
			t.Fatalf("functions = %v", on.Functions)
		}
		if on.Switch != "GO_ANYTHING_UNIT_UTIL" {
			t.Fatalf("switch = %s", on.Switch)
		}
		if ok, err := enable.IsEnabled(u.Module); err != nil || !ok {
			t.Fatalf("IsEnabled = %v, %v", ok, err)
		}
		// The ported function is Go's; side() was not switched on and is still the original's.
		if got := u.Answers(); got != enabletest.GoSide+" original" {
			t.Fatalf("enabled: %q", got)
		}
		// One unit back to the original for one run, and every unit with the mode.
		if got := u.Answers("GO_ANYTHING_UNIT_UTIL=original"); got != enabletest.OrigSide+" original" {
			t.Fatalf("with the unit's switch: %q", got)
		}
		if got := u.Answers("GO_ANYTHING_MODE=old"); got != enabletest.OrigSide+" original" {
			t.Fatalf("with GO_ANYTHING_MODE=old: %q", got)
		}
		if got := u.Answers("GO_ANYTHING_MODE=new"); got != enabletest.GoSide+" original" {
			t.Fatalf("with GO_ANYTHING_MODE=new: %q", got)
		}
		off, err := enable.DisableAndLog(u.Module)
		if err != nil {
			t.Fatal(err)
		}
		if len(off.Files) != 1 || u.Read() != before || !onlyNamed(off.Functions, u.Match, u.Mutate) {
			t.Fatalf("Disable = %+v, the file is as it was: %v", off, u.Read() == before)
		}
		if ok, _ := enable.IsEnabled(u.Module); ok {
			t.Fatal("still enabled after disable")
		}
		if got := u.Answers(); got != enabletest.OrigSide+" original" {
			t.Fatalf("after disable: %q", got)
		}

		// Every switch is logged, with files relative to the repository.
		log, err := audit.Read(u.Module)
		if err != nil {
			t.Fatal(err)
		}
		var commands []string
		for _, e := range log.Entries {
			commands = append(commands, e.Command+"/"+e.Change)
			for _, f := range e.Files {
				if filepath.IsAbs(f) {
					t.Errorf("the log holds an absolute path: %s", f)
				}
			}
		}
		if !reflect.DeepEqual(commands, []string{"enable/on", "disable/off"}) {
			t.Fatalf("log = %v", commands)
		}
		if e := log.Entries[0]; e.Selection != "only" || e.Forced || e.Cases == nil || e.Cases.Total == 0 {
			t.Fatalf("the enable entry: %+v", e)
		}
	})
}

func sorted(list []string) []string {
	out := slices.Clone(list)
	slices.Sort(out)
	return out
}

func onlyNamed(list []string, names ...string) bool { return slices.Equal(sorted(list), sorted(names)) }

// A recorded case that differs refuses the switch, and --force goes on and logs what it skipped.
func TestAFailingDiffRefusesEnableAndForceLogsIt(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		before := u.Read()
		_, err := enable.Run(context.Background(), u.Module, enable.RunOptions{})
		if err == nil || !strings.Contains(err.Error(), "recorded cases match") {
			t.Fatalf("Run = %v", err)
		}
		if u.Read() != before {
			t.Fatal("a refused enable edited the file")
		}
		if log, _ := audit.Read(u.Module); len(log.Entries) != 0 {
			t.Fatalf("a refused enable was logged: %+v", log.Entries)
		}

		on, err := enable.Run(context.Background(), u.Module, enable.RunOptions{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		if got := u.Answers(); got != enabletest.GoSide+" go" {
			t.Fatalf("forced on: callers get %q", got)
		}
		joined := strings.Join(on.Notes, "\n")
		if !strings.Contains(joined, "FORCED past a failing diff") {
			t.Fatalf("notes = %q", joined)
		}
		log, err := audit.Read(u.Module)
		if err != nil || len(log.Entries) != 1 {
			t.Fatalf("log = %+v, %v", log, err)
		}
		e := log.Entries[0]
		if !e.Forced || e.Change != "on" || e.Cases == nil || e.Cases.Matched >= e.Cases.Total || e.Cases.Total == 0 {
			t.Fatalf("the forced entry: %+v", e)
		}
		if !strings.Contains(strings.Join(e.Notes, "\n"), "FORCED past a failing diff") {
			t.Fatalf("the entry's notes: %v", e.Notes)
		}
		if text := audit.Text(log); !strings.Contains(text, "FORCED") {
			t.Fatalf("`log` does not show it:\n%s", text)
		}
		if _, err := enable.DisableAndLog(u.Module); err != nil {
			t.Fatal(err)
		}
		if u.Read() != before {
			t.Fatal("disable did not give the file back")
		}
	})
}

func TestPartialSwitchesOnTheFunctionsWhoseCasesAllMatch(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		on, err := enable.Run(context.Background(), u.Module, enable.RunOptions{Partial: true})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(on.Functions, u.Match) || slices.Contains(on.Functions, "side") || slices.Contains(on.Functions, "refuse") {
			t.Fatalf("functions = %v", on.Functions)
		}
		var side string
		for _, s := range on.Skipped {
			if strings.HasPrefix(s, "side: ") {
				side = s
			}
		}
		if !strings.Contains(side, "match, kept in the original") || !strings.Contains(side, "0/") {
			t.Fatalf("skipped = %v", on.Skipped)
		}
		if got := u.Answers(); got != enabletest.GoSide+" original" {
			t.Fatalf("callers get %q", got)
		}
		// --only a function that does not match is refused, with the count.
		if _, err := enable.DisableAndLog(u.Module); err != nil {
			t.Fatal(err)
		}
		_, err = enable.Run(context.Background(), u.Module, enable.RunOptions{Only: []string{"side"}})
		if err == nil || !strings.Contains(err.Error(), "requested function does not match all recorded cases") {
			t.Fatalf("--only side: %v", err)
		}
		_, err = enable.Run(context.Background(), u.Module, enable.RunOptions{Only: []string{"nope", "nada"}})
		if err == nil || !strings.Contains(err.Error(), "unknown exports in util-go: nope, nada") || !strings.Contains(err.Error(), "(exports: ") {
			t.Fatalf("--only nope: %v", err)
		}
	})
}

// `disable` reports what was on, and reads it from the block: the word `old` is in every Python
// block, and a longer name holds a shorter one.
func TestDisableAfterAPartialEnableReportsOnlyWhatWasOn(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		before := u.Read()
		if _, err := enable.Enable(u.Module, enable.Options{Only: []string{u.Match}}); err != nil {
			t.Fatal(err)
		}
		off, err := enable.Disable(u.Module)
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(off.Functions, []string{u.Match}) || u.Read() != before {
			t.Fatalf("Disable = %+v", off)
		}
		// Growing the selection updates the block in place.
		if _, err := enable.Enable(u.Module, enable.Options{Only: []string{u.Match}}); err != nil {
			t.Fatal(err)
		}
		if _, err := enable.Enable(u.Module, enable.Options{}); err != nil {
			t.Fatal(err)
		}
		if got := u.Answers(); got != enabletest.GoSide+" go" {
			t.Fatalf("after enabling everything: %q", got)
		}
		if n := strings.Count(u.Read(), "go-anything: util-go is on."); n != 1 {
			t.Fatalf("%d blocks", n)
		}
		off, err = enable.Disable(u.Module)
		if err != nil || len(off.Functions) != 5 {
			t.Fatalf("Disable = %+v, %v", off, err)
		}
		if u.Read() != before {
			t.Fatal("not byte for byte")
		}
	})
}

// The recording of an enabled unit is the recording of the original: a block in the original is
// not a change to it.
func TestSwitchingAUnitOnDoesNotMakeItsRecordingLookStale(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		m, err := core.ReadManifest(u.Module)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := enable.Enable(u.Module, enable.Options{}); err != nil {
			t.Fatal(err)
		}
		if why := recording.Stale(u.Module, m); why != "" {
			t.Fatalf("an enabled unit is stale: %s", why)
		}
		if notes, err := enable.Guard(u.Module, m, false, true); err != nil {
			t.Fatalf("Guard: %v (%v)", err, notes)
		}
		if _, err := enable.Disable(u.Module); err != nil {
			t.Fatal(err)
		}
		if why := recording.Stale(u.Module, m); why != "" {
			t.Fatalf("a disabled unit is stale: %s", why)
		}
	})
}

// While a unit is on, `record`, `diff` and the held-out `Replay` still reach the original.
func TestAnEnabledUnitIsStillRecordedAndDiffedAgainstTheOriginal(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		ctx := context.Background()
		first, err := os.ReadFile(filepath.Join(u.Module, core.CasesFile))
		if err != nil {
			t.Fatal(err)
		}
		// Everything goes on, forced: side() is Go's now for every caller of the original's module.
		if _, err := enable.Run(ctx, u.Module, enable.RunOptions{Force: true}); err != nil {
			t.Fatal(err)
		}
		if got := u.Answers(); got != enabletest.GoSide+" go" {
			t.Fatalf("callers get %q", got)
		}

		// record: the original answers, not Go. Recording it again gives what it gave before.
		if _, err := harness.Record(ctx, u.Module, harness.RecordOptions{Cases: 30}); err != nil {
			t.Fatal(err)
		}
		again, err := os.ReadFile(filepath.Join(u.Module, core.CasesFile))
		if err != nil {
			t.Fatal(err)
		}
		cases, _ := core.ReadCases(u.Module)
		var sides int
		for _, c := range cases {
			if c.Fn == "side" {
				sides++
				if c.OK == nil || c.OK.Str() != "original" {
					t.Fatalf("side was recorded as %s while the unit was on", c.Line())
				}
			}
		}
		if sides == 0 {
			t.Fatal("side() was not recorded")
		}
		if string(first) != string(again) {
			t.Errorf("the recording made while enabled is not the one made before")
		}

		// diff: replays the recording against the port; the recording is still this original's.
		d, err := harness.Diff(ctx, u.Module, core.DiffOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if len(d.Problems) != 0 {
			t.Fatalf("diff problems while enabled: %v", d.Problems)
		}
		for _, s := range d.Mismatches {
			if s.Fn != "side" && s.Fn != "refuse" {
				t.Fatalf("an unexpected mismatch while enabled: %s", s.Value())
			}
		}
		if d.Failed == 0 {
			t.Fatal("the planted differences were not found")
		}

		// held-out inputs: the expected side is the original.
		r, err := harness.Replay(ctx, u.Module, []core.Case{{Fn: "side", Args: nil}}, core.DiffOptions{})
		if err != nil {
			t.Fatal(err)
		}
		if len(r.Mismatches) != 1 || !strings.Contains(r.Mismatches[0].Expected.String(), "original") || !strings.Contains(r.Mismatches[0].Actual.String(), "go") {
			t.Fatalf("Replay: %+v", r.Mismatches)
		}
	})
}

func TestEnableChecksTheRecordingBeforeItEditsASourceFile(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		m, err := core.ReadManifest(u.Module)
		if err != nil {
			t.Fatal(err)
		}
		original := u.Read()
		refused := func(why string) {
			t.Helper()
			unchanged := u.Read()
			_, err := enable.Guard(u.Module, m, false, true)
			if err == nil || !strings.Contains(err.Error(), why) {
				t.Fatalf("Guard(no force) = %v, want %q", err, why)
			}
			notes, err := enable.Guard(u.Module, m, true, true)
			if err != nil {
				t.Fatalf("Guard(force): %v", err)
			}
			if !strings.Contains(strings.Join(notes, "\n"), "FORCED past a failing check") {
				t.Fatalf("notes = %v", notes)
			}
			if _, err := enable.Run(context.Background(), u.Module, enable.RunOptions{}); err == nil {
				t.Fatalf("Run went on")
			}
			if u.Read() != unchanged {
				t.Fatal("a source file was edited")
			}
		}
		if notes, err := enable.Guard(u.Module, m, false, true); err != nil {
			t.Fatalf("a recording as `record` wrote it: %v %v", err, notes)
		}

		// A case removed from the recording.
		cases, _ := os.ReadFile(filepath.Join(u.Module, core.CasesFile))
		lines := strings.SplitAfter(string(cases), "\n")
		os.WriteFile(filepath.Join(u.Module, core.CasesFile), []byte(strings.Join(lines[1:], "")), 0o644)
		refused("edited or removed")
		os.WriteFile(filepath.Join(u.Module, core.CasesFile), cases, 0o644)

		// The original changed after it was recorded.
		u.Write(original + "\n# upstream change\n")
		refused("changed since it was recorded")
		u.Write(original)

		// The fingerprint file is gone: nothing says what the recording came from.
		saved, _ := os.ReadFile(filepath.Join(u.Module, core.RecordedFromFile))
		os.Remove(filepath.Join(u.Module, core.RecordedFromFile))
		refused("cannot be verified")
		os.WriteFile(filepath.Join(u.Module, core.RecordedFromFile), saved, 0o644)

		// A function with no recorded case.
		os.WriteFile(filepath.Join(u.Module, core.CasesFile), []byte(strings.Join(filterOut(lines, `"fn":"side"`), "")), 0o644)
		_, err = enable.Guard(u.Module, m, false, true)
		if err == nil {
			t.Fatal("a recording without cases of one function passed (and the recording was edited)")
		}
		os.WriteFile(filepath.Join(u.Module, core.CasesFile), cases, 0o644)
	})
}

func filterOut(lines []string, what string) []string {
	var out []string
	for _, l := range lines {
		if !strings.Contains(l, what) {
			out = append(out, l)
		}
	}
	return out
}

// A module that is not built does not load, and enable says so instead of printing "On".
func TestEnableSaysTheModuleDoesNotLoadInsteadOfPrintingOn(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		before := u.Read()
		if err := os.RemoveAll(filepath.Join(u.Module, "build")); err != nil {
			t.Fatal(err)
		}
		_, err := enable.Enable(u.Module, enable.Options{})
		if err == nil || !strings.Contains(err.Error(), "does not load") || !strings.Contains(err.Error(), "go-anything build") {
			t.Fatalf("Enable = %v", err)
		}
		if u.Read() != before {
			t.Fatal("a file was edited")
		}
		// A module that lacks one of the functions would rebind it to nothing.
		if u.Lang == core.LangPython {
			os.WriteFile(filepath.Join(u.Module, "python", "util_go", "__init__.py"), []byte("def _library():\n    pass\n\n\ndef rem(x):\n    return 0\n"), 0o644)
		} else {
			os.MkdirAll(filepath.Join(u.Module, "build"), 0o755)
			os.WriteFile(filepath.Join(u.Module, "build", "libutil_go.dylib"), nil, 0o644)
			os.WriteFile(filepath.Join(u.Module, "build", "libutil_go.so"), nil, 0o644)
			os.WriteFile(filepath.Join(u.Module, "index.cjs"), []byte("exports.double = () => 0\n"), 0o644)
		}
		_, err = enable.Enable(u.Module, enable.Options{})
		if err == nil || !strings.Contains(err.Error(), "does not provide") {
			t.Fatalf("Enable with an incomplete module = %v", err)
		}
		if u.Read() != before {
			t.Fatal("a file was edited")
		}
	})
}

// With the block in place, a module that disappears falls back to the original; with
// GO_ANYTHING_MODE=new that is an error.
func TestTheBlockFallsBackWhenTheModuleIsGoneAndNewMakesThatAnError(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		if _, err := enable.Enable(u.Module, enable.Options{Only: []string{u.Match}}); err != nil {
			t.Fatal(err)
		}
		if got := u.Answers(); got != enabletest.GoSide+" original" {
			t.Fatalf("enabled: %q", got)
		}
		if err := os.RemoveAll(filepath.Join(u.Module, "build")); err != nil {
			t.Fatal(err)
		}
		if got := u.Answers(); got != enabletest.OrigSide+" original" {
			t.Fatalf("the library is gone and callers get %q, want the original", got)
		}
		call := caller(u)
		if out, err := u.Try([]string{"GO_ANYTHING_MODE=new"}, call[0], call[1:]...); err == nil {
			t.Fatalf("GO_ANYTHING_MODE=new with the library gone ran: %s", out)
		} else if !strings.Contains(out, "no built Go library") {
			t.Fatalf("the error does not say why: %s", out)
		}
	})
}

func caller(u *enabletest.Unit) []string {
	if u.Lang == core.LangPython {
		return []string{"python3", "-c", "import util"}
	}
	return []string{"node", "--input-type=module", "-e", "await import('./util.ts')"}
}

func TestEnableReportsAndLogsTheFilesItChanged(t *testing.T) {
	forEachLang(t, func(t *testing.T, u *enabletest.Unit) {
		on, err := enable.Run(context.Background(), u.Module, enable.RunOptions{Force: true})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(on.Files, []string{u.File}) {
			t.Fatalf("files = %v, want %v", on.Files, u.File)
		}
		data, _ := os.ReadFile(filepath.Join(u.Repo, core.AuditFile))
		var e map[string]any
		if err := json.Unmarshal([]byte(strings.TrimSpace(string(data))), &e); err != nil {
			t.Fatalf("the log line: %v: %s", err, data)
		}
		if e["forced"] != true || e["command"] != "enable" || e["module"] != "util-go" || e["module_dir"] != "go/util-go" {
			t.Fatalf("the log line: %s", data)
		}
		if strings.Contains(string(data), u.Repo) {
			t.Fatalf("an absolute path in the log: %s", data)
		}
	})
}

func TestEnableOnAnUnsupportedPortSaysUseTheShadowModule(t *testing.T) {
	m := &core.Manifest{Language: core.LangRuby, Kind: core.BridgeCShared}
	err := enable.Supported(m)
	if err == nil || !strings.Contains(err.Error(), "use the shadow module") || !strings.Contains(err.Error(), "GO_ANYTHING_MODE=old|shadow|new") {
		t.Fatalf("Supported = %v", err)
	}
}

// A CommonJS file finds the module from `__dirname`, and an object it exports after the block
// holds the Go functions.
func TestACommonJSFileIsRebound(t *testing.T) {
	u := enabletest.New(t, core.LangTS)
	cjs := "function double(x) {\n  return x * 2\n}\n\nfunction side() {\n  return 'original'\n}\n\nfunction bump(list) {\n  list.push(1)\n  return list.length\n}\n\nfunction loud(s) {\n  console.log('loud', s)\n  return s\n}\n\nfunction refuse(x) {\n  return x\n}\n\nmodule.exports = { double, side, bump, loud, refuse }\n"
	u.Write(cjs)
	// No "type": "module": Node reads util.ts as CommonJS.
	if err := os.WriteFile(filepath.Join(u.Repo, "package.json"), []byte("{\"name\":\"fx\",\"version\":\"1.0.0\",\"private\":true}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	script := "const u = require('./util.ts'); console.log(u.double.toString().includes('call(') ? 'go' : 'original', u.double(21), u.side())"
	if got := u.Exec(nil, "node", "-e", script); got != "original 42 original" {
		t.Fatalf("before enable: %q", got)
	}
	if _, err := enable.Enable(u.Module, enable.Options{Only: []string{"double"}}); err != nil {
		t.Fatal(err)
	}
	text := u.Read()
	if !strings.Contains(text, "__dirname") || strings.Contains(text, "import.meta") {
		t.Fatalf("a CommonJS file's block must use __dirname:\n%s", text)
	}
	if got := u.Exec(nil, "node", "-e", script); got != "go 42 original" {
		t.Fatalf("enabled: %q", got)
	}
	if got := u.Exec([]string{"GO_ANYTHING_UNIT_UTIL=original"}, "node", "-e", script); got != "original 42 original" {
		t.Fatalf("with the switch: %q", got)
	}
	if _, err := enable.Disable(u.Module); err != nil {
		t.Fatal(err)
	}
	if u.Read() != cjs {
		t.Fatal("not byte for byte")
	}
}
