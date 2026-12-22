package loop

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/agentruns"
	"github.com/boracomet/go-anything/internal/core"
	_ "github.com/boracomet/go-anything/internal/harness" // installs core.Harness for gate
	"github.com/boracomet/go-anything/internal/state"
)

// The loop end to end, on the fixture apps in testdata/fixtures/loop, with the real python3,
// node and Go toolchain. The agent is always a shell script that copies a prepared port into
// port/port.go; no coding agent is started.

func need(t *testing.T, tools ...string) {
	t.Helper()
	if testing.Short() {
		t.Skip("end to end: profiles, records, builds and gates")
	}
	for _, tool := range append(tools, "go", "sh") {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
}

func fixtureDir(name string) string {
	return filepath.Join("..", "..", "testdata", "fixtures", "loop", name)
}

// app copies the fixture app into a temporary repository, without its prepared ports.
func app(t *testing.T, name string) string {
	t.Helper()
	src := fixtureDir(name)
	dst := filepath.Join(t.TempDir(), name)
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		if d.IsDir() {
			if d.Name() == "ports" {
				return filepath.SkipDir
			}
			return os.MkdirAll(filepath.Join(dst, rel), 0o755)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dst, rel), data, 0o644)
	})
	if err != nil {
		t.Fatal(err)
	}
	return dst
}

// scriptAgent is a shell script that reads the prompt, keeps it as prompt-<turn>.txt in its own
// folder, and writes the turn's port: ports[turn-1], or the last one past the end.
type scriptAgent struct {
	dir string
}

func newAgent(t *testing.T, fixture string, ports ...string) (*scriptAgent, string) {
	t.Helper()
	a := &scriptAgent{dir: t.TempDir()}
	var b strings.Builder
	b.WriteString("n=$(cat \"$AGENT_DIR/turns\" 2>/dev/null || echo 0)\nn=$((n + 1))\necho $n > \"$AGENT_DIR/turns\"\n")
	b.WriteString("cat > \"$AGENT_DIR/prompt-$n.txt\"\ncase $n in\n")
	for i, p := range ports {
		abs, err := filepath.Abs(filepath.Join(fixtureDir(fixture), "ports", p+".go.txt"))
		if err != nil {
			t.Fatal(err)
		}
		pattern := fmt.Sprint(i + 1)
		if i == len(ports)-1 {
			pattern = "*"
		}
		fmt.Fprintf(&b, "  %s) cp '%s' port/port.go ;;\n", pattern, abs)
	}
	b.WriteString("esac\n")
	script := filepath.Join(a.dir, "agent.sh")
	if err := os.WriteFile(script, []byte(strings.ReplaceAll(b.String(), "$AGENT_DIR", a.dir)), 0o755); err != nil {
		t.Fatal(err)
	}
	return a, "sh " + script
}

func (a *scriptAgent) turns() int {
	data, _ := os.ReadFile(filepath.Join(a.dir, "turns"))
	var n int
	fmt.Sscan(string(data), &n)
	return n
}

func (a *scriptAgent) prompt(t *testing.T, turn int) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(a.dir, fmt.Sprintf("prompt-%d.txt", turn)))
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func run(t *testing.T, opts Options) (*Outcome, string) {
	t.Helper()
	var progress bytes.Buffer
	opts.Progress = &progress
	if opts.MinCases == 0 {
		opts.MinCases = DefaultMinCases
	}
	out, err := Run(context.Background(), opts)
	if err != nil {
		t.Fatalf("%v\n%s", err, progress.String())
	}
	return out, progress.String()
}

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func auditLines(t *testing.T, repo string) []map[string]any {
	t.Helper()
	data, _ := os.ReadFile(filepath.Join(repo, core.AuditFile))
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var e map[string]any
		if json.Unmarshal([]byte(line), &e) == nil {
			out = append(out, e)
		}
	}
	return out
}

// switchedOnByGo is whether the audit log's last switch of the module is go's "on".
func switchedOnByGo(t *testing.T, repo string) bool {
	t.Helper()
	for _, e := range auditLines(t, repo) {
		if e["command"] == "go" && e["change"] == "on" {
			return true
		}
	}
	return false
}

func expectOn(t *testing.T, out *Outcome, progress, repo, original string) {
	t.Helper()
	if out.Stage != On || out.Speedup == nil || *out.Speedup < 1 || *out.Cases == 0 || *out.Matched != *out.Cases {
		t.Fatalf("stage %s, outcome %+v\n%s", out.Stage, out, progress)
	}
	if !strings.Contains(read(t, filepath.Join(repo, original)), ">>> go-anything:") {
		t.Errorf("%s holds no enable block", original)
	}
	if !switchedOnByGo(t, repo) {
		t.Error("no `go` line switching the unit on in go/audit.jsonl")
	}
	var last struct {
		state.Stamp
		Stage Stage `json:"stage"`
	}
	if !state.Load(out.ModuleDir, state.LastGo, &last) || last.Stage != On || last.Port != state.PortVersion(out.ModuleDir) {
		t.Errorf("last-go.json: %+v", last)
	}
}

// A script agent writes a correct port on its first turn: the loop ends with the unit on.
func TestAnAgentThatPortsItRightEndsWithTheUnitOn(t *testing.T) {
	for _, c := range []struct{ fixture, tool, original string }{
		{"python", "python3", "primes.py"},
		{"ts", "node", "primes.ts"},
	} {
		t.Run(c.fixture, func(t *testing.T) {
			need(t, c.tool)
			repo := app(t, c.fixture)
			agent, cmd := newAgent(t, c.fixture, "right")
			workload := []string{"python3", "app.py"}
			if c.tool == "node" {
				workload = []string{"node", "app.ts"}
			}
			out, progress := run(t, Options{Root: repo, Command: workload, Agent: cmd})
			expectOn(t, out, progress, repo, c.original)
			if agent.turns() != 1 {
				t.Errorf("%d agent turns", agent.turns())
			}
			prompt := agent.prompt(t, 1)
			for _, want := range []string{"# Port `", "## Rules", "## Loop", "go-anything diff ."} {
				if !strings.Contains(prompt, want) {
					t.Errorf("the prompt lacks %q:\n%s", want, prompt)
				}
			}
			if prompt != read(t, out.Task) {
				t.Error("the prompt is not TASK.md")
			}
			// The file's other export stays in the original, with go's reason.
			m, _ := core.ReadManifest(out.ModuleDir)
			if len(m.Exports) != 1 || len(m.Kept) != 1 || !strings.Contains(m.Kept[0].Reason, "not hot in the profiled run") {
				t.Errorf("exports %v, kept %v", m.Exports, m.Kept)
			}
			for _, want := range []string{"captured ", "real calls from the workload", "gate passed", "switched on: "} {
				if !strings.Contains(progress, want) {
					t.Errorf("progress lacks %q:\n%s", want, progress)
				}
			}
		})
	}
}

// Wrong on its first turn, right on its second: the second prompt carries the difference.
func TestAnAgentThatIsWrongFirstGetsTheDifferenceAndFixesIt(t *testing.T) {
	need(t, "python3")
	repo := app(t, "python")
	agent, cmd := newAgent(t, "python", "wrong", "right")
	out, progress := run(t, Options{Root: repo, Command: []string{"python3", "app.py"}, Agent: cmd})
	expectOn(t, out, progress, repo, "primes.py")
	if agent.turns() != 2 {
		t.Fatalf("%d turns", agent.turns())
	}
	second := agent.prompt(t, 2)
	for _, want := range []string{"Your last port does not pass yet. Fix it:", "recorded cases differ", "distinct difference", "example: ", "count_primes: return $"} {
		if !strings.Contains(second, want) {
			t.Errorf("the second prompt lacks %q:\n%s", want, second)
		}
	}
	if !strings.Contains(progress, "(turn 2 of 3)") {
		t.Errorf("%s", progress)
	}
}

// An agent that never gets it right stops after --rounds turns, and nothing is switched on.
func TestAnAgentThatNeverGetsItRightStopsAfterItsRounds(t *testing.T) {
	need(t, "python3")
	repo := app(t, "python")
	original := read(t, filepath.Join(repo, "primes.py"))
	agent, cmd := newAgent(t, "python", "wrong")
	two := 2
	out, progress := run(t, Options{Root: repo, Command: []string{"python3", "app.py"}, Agent: cmd, Rounds: &two})
	if out.Stage != Mismatch || agent.turns() != 2 || !out.Stage.Verdict() {
		t.Fatalf("stage %s after %d turns\n%s", out.Stage, agent.turns(), progress)
	}
	if *out.Matched >= *out.Cases || len(out.FailedChecks) != 1 || !strings.Contains(out.FailedChecks[0], "recorded cases differ") {
		t.Errorf("%+v", out)
	}
	if !strings.Contains(out.Next, "The unit stays off.") {
		t.Error(out.Next)
	}
	if read(t, filepath.Join(repo, "primes.py")) != original || switchedOnByGo(t, repo) {
		t.Error("the unit was switched on")
	}
}

// Without --agent: TASK.md and a stop. Ported by hand, the second run keeps every finished step
// and ends with the unit on.
func TestWithoutAnAgentTheTaskIsWrittenAndASecondRunAfterAHandPortFinishes(t *testing.T) {
	need(t, "python3")
	repo := app(t, "python")
	workload := []string{"python3", "app.py"}
	out, progress := run(t, Options{Root: repo, Command: workload})
	if out.Stage != WaitingForPort || out.Stage.Verdict() || len(out.FailedChecks) != 0 || !strings.Contains(out.Next, "--agent claude") {
		t.Fatalf("%+v\n%s", out, progress)
	}
	task := read(t, out.Task)
	if !strings.Contains(task, "# Port `count_primes` to Go") || !strings.Contains(task, "primes.py:4") ||
		!strings.Contains(task, "% of `python3 app.py`") || strings.Contains(task, "%!") {
		t.Errorf("%s", task)
	}
	cases := read(t, filepath.Join(out.ModuleDir, core.CasesFile))

	// By hand: the port, then the same command.
	port := read(t, filepath.Join(fixtureDir("python"), "ports", "right.go.txt"))
	if err := os.WriteFile(filepath.Join(out.ModuleDir, core.PortFile), []byte(port), 0o644); err != nil {
		t.Fatal(err)
	}
	again, progress := run(t, Options{Root: repo, Command: workload})
	expectOn(t, again, progress, repo, "primes.py")
	for _, want := range []string{"kept the port module at ", "kept the recorded cases ("} {
		if !strings.Contains(progress, want) {
			t.Errorf("the second run did not keep a finished step (%q):\n%s", want, progress)
		}
	}
	if strings.Contains(progress, "bridged ") || strings.Contains(progress, "handing the port") {
		t.Errorf("the second run did a finished step again:\n%s", progress)
	}
	if read(t, filepath.Join(out.ModuleDir, core.CasesFile)) != cases {
		t.Error("the recording was made again")
	}
}

// A correct port that is slower as its callers call it stays off, with the sentence that says
// where the speed is.
func TestACorrectButSlowerPortStaysOff(t *testing.T) {
	need(t, "python3")
	repo := app(t, "python-slow")
	original := read(t, filepath.Join(repo, "calc.py"))
	_, cmd := newAgent(t, "python-slow", "right")
	out, progress := run(t, Options{Root: repo, Command: []string{"python3", "main.py"}, Agent: cmd})
	if out.Stage != Slower || out.Speedup == nil || *out.Speedup >= 1 || *out.Matched != *out.Cases {
		t.Fatalf("%+v\n%s", out, progress)
	}
	for _, want := range []string{"Every case matches, but the port is ", "slower than the original as `<module>` (main.py:1) calls it", "It stays off.", "--function"} {
		if !strings.Contains(out.Next, want) {
			t.Errorf("%q not in %q", want, out.Next)
		}
	}
	if read(t, filepath.Join(repo, "calc.py")) != original || switchedOnByGo(t, repo) {
		t.Error("a slower port was switched on")
	}
}

// loop.rs `go_lets_its_agent_run_diff_while_it_holds_the_recording`: the agent builds and diffs
// with go-anything itself during its turn, and the loop goes on.
func TestTheAgentCanBuildAndDiffDuringItsTurn(t *testing.T) {
	need(t, "python3")
	bin := filepath.Join(t.TempDir(), "go-anything")
	if out, err := exec.Command("go", "build", "-o", bin, "../../cmd/go-anything").CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	repo := app(t, "python")
	right, _ := filepath.Abs(filepath.Join(fixtureDir("python"), "ports", "right.go.txt"))
	script := filepath.Join(t.TempDir(), "agent.sh")
	os.WriteFile(script, []byte(fmt.Sprintf("cat > /dev/null\ncp '%s' port/port.go\n('%s' build . && '%s' diff .) > /dev/null 2>&1\necho $? > diffed\n", right, bin, bin)), 0o755)
	out, progress := run(t, Options{Root: repo, Command: []string{"python3", "app.py"}, Agent: "sh " + script})
	if diffed := strings.TrimSpace(read(t, filepath.Join(out.ModuleDir, "diffed"))); diffed != "0" {
		t.Errorf("the agent's diff exited %s", diffed)
	}
	if out.Stage != On && out.Stage != Slower {
		t.Errorf("stage %s\n%s", out.Stage, progress)
	}
}

// go.rs `go_refuses_zero_rounds_and_rounds_without_agent`.
func TestGoRefusesZeroRoundsAndRoundsWithoutAnAgent(t *testing.T) {
	zero, two := 0, 2
	for _, c := range []struct {
		opts Options
		want string
	}{
		{Options{Root: ".", Rounds: &zero}, "`--rounds` must be at least 1"},
		{Options{Root: ".", Rounds: &zero, Agent: "claude"}, "`--rounds` must be at least 1"},
		{Options{Root: ".", Rounds: &two}, "`--rounds` needs `--agent`: rounds are agent turns"},
	} {
		if _, err := Run(context.Background(), c.opts); err == nil || err.Error() != c.want {
			t.Errorf("%+v: %v", c.opts, err)
		}
	}
}

// --stop-on-repeat: an agent that hands in the same wrong port every turn is stopped on the
// second identical failed check, well before the turn limit; without the flag it takes them all.
func TestStopOnRepeatEndsAnAgentThatSendsTheSameWrongPort(t *testing.T) {
	need(t, "python3")
	five := 5
	repo := app(t, "python")
	agent, cmd := newAgent(t, "python", "wrong")
	out, progress := run(t, Options{Root: repo, Command: []string{"python3", "app.py"}, Agent: cmd, Rounds: &five, StopOnRepeat: true})
	if out.Stage != Mismatch || agent.turns() != 2 {
		t.Fatalf("stage %s after %d turns, want mismatch after 2\n%s", out.Stage, agent.turns(), progress)
	}
	if !strings.Contains(progress, "same failure on the same port") || !strings.Contains(out.Next, "No progress") || !strings.Contains(out.Next, "The unit stays off.") {
		t.Errorf("%s\n%s", progress, out.Next)
	}
	if switchedOnByGo(t, repo) {
		t.Error("the unit was switched on")
	}

	repo = app(t, "python")
	agent, cmd = newAgent(t, "python", "wrong")
	out, progress = run(t, Options{Root: repo, Command: []string{"python3", "app.py"}, Agent: cmd, Rounds: &five})
	if out.Stage != Mismatch || agent.turns() != 5 {
		t.Fatalf("without the flag: stage %s after %d turns, want 5\n%s", out.Stage, agent.turns(), progress)
	}
}

func TestStopOnRepeatNeedsAnAgent(t *testing.T) {
	if _, err := Run(context.Background(), Options{Root: ".", StopOnRepeat: true}); err == nil || err.Error() != "`--stop-on-repeat` needs `--agent`" {
		t.Errorf("%v", err)
	}
}

// The tokens the agent reports are kept per port next to the audit log: two turns, then the line
// that says the port was finished.
func TestTheTokensOfAPortAreRecordedNextToTheAuditLog(t *testing.T) {
	need(t, "python3")
	root := app(t, "python")
	_, cmd := newAgent(t, "python", "wrong", "right")
	bin := t.TempDir()
	script := "#!/bin/sh\n" + cmd + "\necho '{\"type\":\"result\",\"result\":\"done\",\"num_turns\":3,\"usage\":{\"input_tokens\":100,\"output_tokens\":10}}'\n"
	if err := os.WriteFile(filepath.Join(bin, "claude"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	out, progress := run(t, Options{Root: root, Command: []string{"python3", "app.py"}, Agent: "claude"})
	if !strings.Contains(progress, "done\n") {
		t.Errorf("what the agent said is not shown:\n%s", progress)
	}
	ports, unknown, err := agentruns.Finished(root)
	if err != nil || unknown != 0 || len(ports) != 1 {
		t.Fatalf("%+v %d %v, stage %s\n%s", ports, unknown, err, out.Stage, read(t, filepath.Join(root, "go", "agent-runs.jsonl")))
	}
	if p := ports[0]; p.Rounds != 2 || p.Function != out.Pick.Function || p.Language != "python" || p.Tokens != (agentruns.Tokens{Input: 200, Output: 20}) {
		t.Errorf("%+v", p)
	}
}
