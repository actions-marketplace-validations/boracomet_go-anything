package cli

import (
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/enable"
	"github.com/boracomet/go-anything/internal/enable/enabletest"
)

// The tests of rust-anything's tests/switch.rs that drive `enable`, `disable` and `log` as a person
// types them, on real port modules (enabletest builds them; nothing is a fake).

// switch.rs: disable_after_enable_only_reports_only_what_was_on.
func TestParitySwitchDisableAfterEnableOnlyReportsOnlyWhatWasOn(t *testing.T) {
	defer enabletest.Cleanup()
	u := enabletest.New(t, core.LangTS)
	before := u.Read()
	if _, err := enable.Enable(u.Module, enable.Options{Only: []string{u.Match}}); err != nil {
		t.Fatal(err)
	}
	out, err := switchRun("disable", u.Module)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "Off: "+u.Match+" runs in the original again") || strings.Contains(out, "side") {
		t.Errorf("disable printed:\n%s", out)
	}
	if u.Read() != before {
		t.Fatal("not byte for byte")
	}

	// The JSON form reports the same list.
	if _, err := enable.Enable(u.Module, enable.Options{Only: []string{u.Match}}); err != nil {
		t.Fatal(err)
	}
	out, err = switchRun("disable", "--json", u.Module)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	var got struct {
		Functions []string `json:"functions"`
		On        bool     `json:"on"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if !slices.Equal(got.Functions, []string{u.Match}) || got.On {
		t.Errorf("disable --json: %s", out)
	}
	if u.Read() != before {
		t.Fatal("not byte for byte")
	}
}

// switch.rs: enable_checks_the_recording_before_it_edits_a_source_file, on the command line: the
// fingerprint file is gone, so the recording cannot be verified; `enable` refuses before it edits
// a file, and `--force` goes on and says what it went past, in its output and in the audit log.
func TestParitySwitchEnableChecksTheRecordingBeforeItEditsASourceFile(t *testing.T) {
	defer enabletest.Cleanup()
	u := enabletest.New(t, core.LangPython)
	original := u.Read()
	if err := os.Remove(filepath.Join(u.Module, core.RecordedFromFile)); err != nil {
		t.Fatal(err)
	}
	out, err := switchRun("enable", u.Module)
	if err == nil || !strings.Contains(err.Error(), "cannot be verified") {
		t.Fatalf("enable: %v\n%s", err, out)
	}
	if u.Read() != original {
		t.Fatal("a refused enable edited the file")
	}
	out, err = switchRun("enable", "--force", u.Module)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if !strings.Contains(out, "FORCED past a failing check") || !strings.Contains(out, "comparison: exact") {
		t.Errorf("enable --force printed:\n%s", out)
	}
	log, err := switchRun("log", u.Repo)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(log, "note: FORCED past a failing check") {
		t.Errorf("`log`:\n%s", log)
	}
	if _, err := switchRun("disable", u.Module); err != nil {
		t.Fatal(err)
	}
}

// switch.rs: enable_on_a_go_crate_says_use_the_shadow_module_before_any_build. Go is the target
// here; its counterpart is a port `enable` cannot switch in place (Ruby, C, Swift, PHP): every
// form of the command says to use the shadow module, before any build or diff.
func TestParitySwitchEnableOnAPortItCannotSwitchSaysUseTheShadowModuleBeforeAnyBuild(t *testing.T) {
	src := filepath.Join("..", "..", "demo", "ruby-shellwords")
	repo := t.TempDir()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if d.Name() == "build" || d.Name() == ".go-anything" {
				return filepath.SkipDir
			}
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
	dir := filepath.Join(repo, "go", "shellwords-go")
	m, err := core.ReadManifest(dir)
	if err != nil || m.Language != core.LangRuby {
		t.Fatalf("%v %+v", err, m)
	}
	for _, extra := range [][]string{nil, {"--force"}, {"--only", m.Exports[0].Name}, {"--partial"}} {
		out, err := switchRun(append([]string{"enable", dir}, extra...)...)
		if err == nil {
			t.Fatalf("%v: enable went on:\n%s", extra, out)
		}
		msg := err.Error()
		if !strings.Contains(msg, "for Ruby") || !strings.Contains(msg, "use the shadow module") || !strings.Contains(msg, "GO_ANYTHING_MODE=old|shadow|new") {
			t.Errorf("%v: %s", extra, msg)
		}
		if strings.Contains(msg, "recorded cases match") {
			t.Errorf("%v: it diffed first: %s", extra, msg)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, "build")); err == nil {
		t.Error("enable built the module")
	}
}
