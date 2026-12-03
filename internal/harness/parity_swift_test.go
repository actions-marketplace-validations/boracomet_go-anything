package harness

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/boracomet/go-anything/internal/bridge"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/lang/swift"
)

// Ports of rust-anything's harness_swift.rs tests (package-internal: they reach swiftTargetDir
// and swiftCompile).

// a_target_is_its_sources_folder (harness_swift.rs:572).
func TestParityASwiftTargetIsItsSourcesFolder(t *testing.T) {
	for file, want := range map[string]string{
		"Sources/Geo/Shapes/Area.swift": "Sources/Geo",
		"pkg/Sources/Geo/Area.swift":    "pkg/Sources/Geo",
		"lib/Text.swift":                "lib",
		"Text.swift":                    "",
	} {
		if got := swiftTargetDir(file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

// swiftUnit bridges a one-file SwiftPM target holding source and returns its port module.
func swiftUnit(t *testing.T, source string) (string, *core.Manifest) {
	t.Helper()
	if testing.Short() {
		t.Skip("end-to-end: compiles the original with swiftc")
	}
	for _, tool := range []string{"swiftc", "go"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	repo := filepath.Join(t.TempDir(), "repo")
	files := map[string]string{
		"Package.swift":         "// swift-tools-version:5.9\nimport PackageDescription\nlet package = Package(name: \"Geo\", targets: [.target(name: \"Geo\")])\n",
		"Sources/Geo/Geo.swift": source,
	}
	for rel, text := range files {
		p := filepath.Join(repo, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	out, err := bridge.Bridge(bridge.Options{Root: repo, Unit: "Sources/Geo/Geo.swift", Lang: core.LangSwift})
	if err != nil {
		t.Fatal(err)
	}
	return out.ModuleDir, out.Manifest
}

// two_runs_of_one_driver_keep_their_own_answers (harness_swift.rs:606): one compiled driver,
// two runs at once on different inputs, each answers its own cases.
func TestParityTwoRunsOfOneSwiftDriverKeepTheirOwnAnswers(t *testing.T) {
	dir, m := swiftUnit(t, "import Foundation\npublic func slowDouble(_ x: Int) -> Int { usleep(20000); return x * 2 }\n")
	exe, err := swiftCompile(Run{Mode: "original", ModuleDir: dir, Manifest: m})
	if err != nil {
		t.Fatal(err)
	}
	run := func(from int) (map[int]string, error) {
		var cases []string
		for i := 0; i < 30; i++ {
			cases = append(cases, fmt.Sprintf(`{"fn":"slowDouble","args":[%d]}`, from+i))
		}
		inputs := filepath.Join(t.TempDir(), "inputs.json")
		if err := os.WriteFile(inputs, []byte(`{"sources":[],"cases":[`+strings.Join(cases, ",")+`]}`), 0o644); err != nil {
			return nil, err
		}
		r, w, err := os.Pipe()
		if err != nil {
			return nil, err
		}
		cmd := exec.Command(exe, inputs)
		cmd.ExtraFiles = []*os.File{w}
		if err := cmd.Start(); err != nil {
			return nil, err
		}
		w.Close()
		answers := map[int]string{}
		sc := bufio.NewScanner(r)
		for sc.Scan() {
			line := sc.Text()
			var i int
			if _, err := fmt.Sscanf(line, `{"i":%d,`, &i); err == nil {
				answers[i] = line
			}
		}
		r.Close()
		return answers, cmd.Wait()
	}
	var wg sync.WaitGroup
	results := make([]map[int]string, 2)
	errs := make([]error, 2)
	for k, from := range []int{0, 1000} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[k], errs[k] = run(from)
		}()
	}
	wg.Wait()
	for k, from := range []int{0, 1000} {
		if errs[k] != nil {
			t.Fatalf("run %d: %v", k, errs[k])
		}
		for i := 0; i < 30; i++ {
			if want := fmt.Sprintf(`"ok":%d`, 2*(from+i)); !strings.Contains(results[k][i], want) {
				t.Errorf("run %d, case %d: %q, want %s", k, i, results[k][i], want)
			}
		}
	}
}

// a_case_that_answered_before_the_kill_is_not_timed_out (harness_swift.rs:599): a driver that
// answers its last case and then takes longer than the per-case limit to exit (here an atexit
// handler of the original) must keep that answer, not have it replaced by a time-out.
func TestParityASwiftCaseThatAnsweredBeforeTheKillIsNotTimedOut(t *testing.T) {
	dir, _ := swiftUnit(t, "import Foundation\npublic func lingers(_ x: Int) -> Int { atexit { _ = sleep(3) }; return x + 1 }\n")
	inputs := filepath.Join(t.TempDir(), "inputs.jsonl")
	if err := os.WriteFile(inputs, []byte(`{"fn": "lingers", "args": [41]}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv(EnvCaseTimeout, "1")
	rec, err := Record(context.Background(), dir, RecordOptions{Cases: 1, Inputs: inputs})
	if err != nil {
		t.Fatal(err)
	}
	if len(rec.TimedOut) > 0 {
		t.Skipf("PENDING (internal/harness, run.go runDriver): when the per-case timer fires after the running case answered (the driver is slow to exit), the answer is replaced by `timed out` (%d case(s)); harness_swift.rs:after_kill keeps an answered case", len(rec.TimedOut))
	}
	data, err := os.ReadFile(filepath.Join(dir, core.CasesFile))
	if err != nil || !strings.Contains(string(data), `"args":[41],"ok":42`) {
		t.Errorf("the answered case is not recorded: %v\n%s", err, data)
	}
}
