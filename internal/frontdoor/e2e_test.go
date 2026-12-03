package frontdoor

// End-to-end tests with real programs, rust-anything's tests/app.rs and http.rs, the parts about
// the front door and wiring: a Python CLI and a Node server, each with a unit already bridged
// and gated (testdata/fixtures/frontdoor). Record the app, scaffold the front door (replay 100%,
// everything falls back and is journaled), wire the unit (replay still 100%, its commands no
// longer fall back), and send it back with the unit's variable.

import (
	"bufio"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	_ "github.com/boracomet/go-anything/internal/apphttp"
)

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("runs real programs")
	}
	for _, tool := range append([]string{"go"}, tools...) {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

// fixture copies a fixture (without what a build left there) into a temporary repository.
func fixture(t *testing.T, name string) string {
	t.Helper()
	repo, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo = filepath.Join(repo, name)
	if err := app.CopyTree(filepath.Join("..", "..", "testdata", "fixtures", "frontdoor", name), repo); err != nil {
		t.Fatal(err)
	}
	return repo
}

func glue(t *testing.T, name, to string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "fixtures", "frontdoor", "glue", name+".go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func journal(t *testing.T, path string) []map[string]any {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var lines []map[string]any
	scan := bufio.NewScanner(f)
	for scan.Scan() {
		var line map[string]any
		if err := json.Unmarshal(scan.Bytes(), &line); err != nil {
			t.Fatalf("journal line %q: %v", scan.Text(), err)
		}
		lines = append(lines, line)
	}
	return lines
}

func allPassed(t *testing.T, what string, out *app.ReplayOutcome) {
	t.Helper()
	if out == nil || out.Total == 0 || out.Passed != out.Total || len(out.Failures) > 0 {
		t.Fatalf("%s: replay did not pass every case: %+v", what, out)
	}
	if out.Fallback == nil {
		t.Fatalf("%s: the front door did not report its fallbacks", what)
	}
}

func TestPythonCLIFrontDoorAndWire(t *testing.T) {
	need(t, "python3")
	repo := fixture(t, "py-cli")
	traps := true
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "textops", Traps: traps}); err != nil {
		t.Fatal(err)
	}

	door, err := FrontDoor(Options{Repo: repo, Check: true})
	if err != nil {
		t.Fatal(err)
	}
	allPassed(t, "front door", door.Replay)
	if door.Replay.Fallback.Cases != door.Replay.Total {
		t.Fatalf("a fresh front door answers nothing itself: %+v", door.Replay.Fallback)
	}
	if got := strings.Join(door.Commands, ","); got != "exclaim,reverse,stats" {
		t.Errorf("commands %s", got)
	}
	if _, err := FrontDoor(Options{Repo: repo}); err == nil || !strings.Contains(err.Error(), "already exists") {
		t.Errorf("a second front-door must refuse to overwrite go/app: %v", err)
	}

	// Every fallback is journaled, in the reference's format.
	exe := filepath.Join(repo, "go", "app", "bin", "textops")
	journalFile := filepath.Join(t.TempDir(), "fallbacks.jsonl")
	run := func(env []string, args ...string) string {
		t.Helper()
		cmd := exec.Command(exe, args...)
		cmd.Env = append(append(os.Environ(), "GO_ANYTHING_FALLBACK_JOURNAL="+journalFile), env...)
		out, _ := cmd.Output()
		return string(out)
	}
	if got := run(nil, "exclaim", "hi"); got != "hi!\n" {
		t.Errorf("exclaim through the original: %q", got)
	}
	lines := journal(t, journalFile)
	if len(lines) != 1 || lines[0]["kind"] != "cli" || lines[0]["status"] != float64(0) || lines[0]["v"] != float64(1) {
		t.Fatalf("journal: %v", lines)
	}
	if args, _ := json.Marshal(lines[0]["args"]); string(args) != `["exclaim","hi"]` {
		t.Errorf("journal args %s", args)
	}

	// The stub first: the glue is pending, gate runs on the unit.
	stub, err := Wire(WireOptions{Repo: repo, Unit: "textops", Commands: []string{"exclaim", "reverse"}})
	if err != nil {
		t.Fatal(err)
	}
	if !stub.GluePending || stub.Gate == nil || !*stub.Gate || stub.Switch != "GO_ANYTHING_UNIT_TEXTOPS" {
		t.Fatalf("stub wire: %+v", stub)
	}
	if _, err := Wire(WireOptions{Repo: repo, Unit: "textops", Commands: []string{"nope"}, SkipGate: true}); err == nil || !strings.Contains(err.Error(), "no command `nope`") {
		t.Errorf("a command the front door does not have: %v", err)
	}

	// The glue written, the commands kept from the last wire: still 100%, fewer fallbacks.
	glue(t, "py-cli", stub.Glue)
	wired, err := Wire(WireOptions{Repo: repo, Unit: "go/textops-go", SkipGate: true, Check: true})
	if err != nil {
		t.Fatal(err)
	}
	allPassed(t, "wired", wired.Replay)
	if wired.GluePending {
		t.Error("the glue is written")
	}
	fb := wired.Replay.Fallback
	if fb.Cases >= door.Replay.Fallback.Cases || fb.Cases == 0 {
		t.Fatalf("the fallback rate must drop, and stats still falls back: %d then %d", door.Replay.Fallback.Cases, fb.Cases)
	}
	for _, name := range fb.Names {
		if strings.HasPrefix(name, "exclaim-") || strings.HasPrefix(name, "reverse-") {
			t.Errorf("%s still falls back", name)
		}
	}
	os.Remove(journalFile)
	if got := run(nil, "reverse", "a", "b"); got != "b a\n" {
		t.Errorf("reverse in Go: %q", got)
	}
	if _, err := os.Stat(journalFile); err == nil {
		t.Errorf("a wired command was journaled: %v", journal(t, journalFile))
	}

	// The unit's switch sends its commands back to the original.
	if got := run([]string{"GO_ANYTHING_UNIT_TEXTOPS=original"}, "reverse", "a", "b"); got != "b a\n" {
		t.Errorf("reverse through the original: %q", got)
	}
	if lines := journal(t, journalFile); len(lines) != 1 {
		t.Errorf("the switched-back command must be journaled: %v", lines)
	}
	t.Setenv("GO_ANYTHING_UNIT_TEXTOPS", "original")
	back, err := app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(exe)})
	if err != nil {
		t.Fatal(err)
	}
	allPassed(t, "switched back", back)
	if back.Fallback.Cases != back.Total {
		t.Errorf("with the switch every case falls back: %+v", back.Fallback)
	}

	data, err := os.ReadFile(filepath.Join(repo, "go", "audit.jsonl"))
	if err != nil || strings.Count(string(data), `"change":"wire"`) != 2 {
		t.Errorf("each wire is logged: %s %v", data, err)
	}
}

func TestNodeServerFrontDoorAndWire(t *testing.T) {
	need(t, "node")
	repo := fixture(t, "node-server")
	http := true
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"node", "server.ts"}, Traps: true, HTTP: &http}); err != nil {
		t.Fatal(err)
	}
	door, err := FrontDoor(Options{Repo: repo, Check: true, Commands: nil})
	if err != nil {
		t.Fatal(err)
	}
	allPassed(t, "front door", door.Replay)
	if door.Replay.Fallback.Cases != door.Replay.Total {
		t.Fatalf("a fresh front door proxies everything: %+v", door.Replay.Fallback)
	}
	if !contains(door.Routes, "GET /add/2/3") || !contains(door.Routes, "GET /health") {
		t.Errorf("recorded routes %v", door.Routes)
	}

	if _, err := Wire(WireOptions{Repo: repo, Unit: "mathops", Commands: []string{"add"}, SkipGate: true}); err == nil || !strings.Contains(err.Error(), "--route") {
		t.Errorf("a server is wired by route: %v", err)
	}
	stub, err := Wire(WireOptions{Repo: repo, Unit: "mathops", SkipGate: true, Routes: []string{"GET /add/{a}/{b}", "get /greet/{name}"}})
	if err != nil {
		t.Fatal(err)
	}
	if !stub.GluePending || strings.Join(stub.Routes, ",") != "GET /add/{a}/{b},GET /greet/{name}" {
		t.Fatalf("stub wire: %+v", stub)
	}
	glue(t, "node-server", stub.Glue)
	wired, err := Wire(WireOptions{Repo: repo, Unit: "mathops", SkipGate: true, Check: true})
	if err != nil {
		t.Fatal(err)
	}
	allPassed(t, "wired", wired.Replay)
	fb := wired.Replay.Fallback
	if fb.Cases == 0 || fb.Cases >= door.Replay.Fallback.Cases {
		t.Fatalf("the fallback rate must drop, and /health still falls back: %d then %d", door.Replay.Fallback.Cases, fb.Cases)
	}

	t.Setenv("GO_ANYTHING_UNIT_MATHOPS", "original")
	exe := filepath.Join(repo, "go", "app", "bin", door.Binary)
	back, err := app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(exe)})
	if err != nil {
		t.Fatal(err)
	}
	allPassed(t, "switched back", back)
	if back.Fallback.Cases != back.Total {
		t.Errorf("with the switch every request is proxied: %+v", back.Fallback)
	}
}
