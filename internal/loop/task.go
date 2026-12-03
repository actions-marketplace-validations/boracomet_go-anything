package loop

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/boracomet/go-anything/internal/codegen"
	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/harness"
	"github.com/boracomet/go-anything/internal/rules"
)

// TaskFile is the task `go` writes into the port module and hands to the agent.
const TaskFile = "TASK.md"

// Task is what the port of the pick asks for: the function, the rules the port follows, the
// repository's own rules, and the loop that checks it.
func Task(root, moduleDir string, p *Pick, command []string) string {
	section := rules.Section(root)
	if section != "" {
		section += "\n"
	}
	batch := ""
	if p.Batch != nil {
		batch = fmt.Sprintf("\nThe port module also has a batch class for `%s`, which runs `%s` over many items kept in Go. "+
			"A `%sIndex` type in `%s` can prepare the items once; `%s go` runs `%s refresh` before building, so the batch class uses it.\n",
			*p.Batch, batchFunction(p), codegen.GoExported(batchFunction(p)), core.PortFile, core.Name, core.Name)
	}
	return fmt.Sprintf("# Port `%[1]s` to Go\n\n"+
		"`%[1]s` (`%[2]s:%[3]d`) took %.0[4]f%% of `%[5]s`. Port it, and only it, in `%[6]s` of this "+
		"port module (%[7]s). The cgo side (`main.go`, `wire.go`, `goany/`), the wrapper the original's "+
		"callers load, the recorded cases and `%[8]s` are generated: leave them as they are.\n%[9]s\n"+
		"## Rules\n\n"+
		"- Match the original exactly on every recorded case in `%[10]s`: values, errors and their "+
		"messages, edge cases (empty input, Unicode, large numbers). Read the original first; port its "+
		"behavior, not a cleaner idea of it.\n"+
		"- Where the original raises or throws, return an error whose text is \"Class: message\". No "+
		"`panic` outside tests and no dropped `err` (unless marked `%[11]s <why>`); no `unsafe`, cgo or "+
		"new processes in `%[12]s/`.\n"+
		"- Keep helpers unexported; only the unit's functions are exported.\n"+
		"- Do not create or edit `%[13]s`, `go.mod`, the generated files or the recording: a difference "+
		"accepted there is not a port, and `go` does not switch a unit on over one.\n"+
		"- Never hard-code recorded outputs or weaken tests; gate checks both.\n"+
		"- Keep the port within 3x the original's lines plus 50 (gate's `size` check). If matching the "+
		"original needs more, say so instead of dropping behavior: only the user can allow more, with a "+
		"size decision; do not write one.\n\n"+
		"%[14]s"+
		"## Loop\n\n"+
		"```sh\n"+
		"%[15]s build .\n"+
		"%[15]s diff .     # every recorded case must match\n"+
		"%[15]s gate .     # gofmt, vet, tests, unsafe, API, diff\n"+
		"```\n\n"+
		"Done when `diff` matches every case and `gate` passes. Do not switch the port on; `%[15]s go` "+
		"does that once both pass.\n",
		p.Function, p.File, p.Line, float64(p.TotalPct), strings.Join(command, " "), core.PortFile,
		moduleDir, core.ManifestFile, batch, core.CasesFile, core.InfallibleMarker, core.PortDir,
		core.KnownDiffsFile, section, core.Name)
}

// waitingForPort is what a run that stops before a port says: what still fails and what to do.
func waitingForPort(function, port, task, agent string, turns int) ([]string, string) {
	if agent == "" {
		return []string{}, fmt.Sprintf("Port `%s` in %s as %s says (or pass --agent claude), then run the same `%s go` again.",
			function, port, task, core.Name)
	}
	return []string{fmt.Sprintf("%s still has `panic(\"%s: ...\")` stubs or functions that only panic after %s of `%s`",
			port, core.StubMarker, count(turns, "turn"), agent)},
		fmt.Sprintf("Finish `%s` in %s as %s says, then run the same `%s go` again (a higher `--rounds` gives `%s` more turns).",
			function, port, task, core.Name, agent)
}

// AgentCommand is the agent's command line: `claude` and `codex` run headless with edits allowed
// in the port module; anything else runs as given, reading the prompt on stdin.
func AgentCommand(agent string) (*exec.Cmd, error) {
	words := strings.Fields(agent)
	if len(words) == 0 {
		return nil, errors.New("--agent is empty")
	}
	program, args := words[0], words[1:]
	switch {
	case program == "claude" && len(args) == 0:
		args = []string{"-p", "--permission-mode", "acceptEdits", "--allowedTools", "Bash(go:*)", "Bash(" + core.Name + ":*)"}
	case program == "codex" && len(args) == 0:
		args = []string{"exec", "--full-auto", "-"}
	}
	return exec.Command(program, args...), nil
}

// stubs are the places in port/ that are not ported yet: a `panic("go-anything: not ported: ...")`
// that `bridge` wrote, or a function whose body only panics (gate's `ported` check).
func stubs(moduleDir string) []string {
	dir := filepath.Join(moduleDir, core.PortDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return []string{core.PortFile + " is missing"}
	}
	var out []string
	fset := token.NewFileSet()
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(fset, filepath.Join(dir, name), nil, 0)
		if err != nil {
			continue // a file that does not parse is the build's to report
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			stub := len(fn.Body.List) == 1 && isPanic(fn.Body.List[0])
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
					if s, err := strconv.Unquote(lit.Value); err == nil && strings.HasPrefix(s, core.StubMarker) {
						stub = true
					}
				}
				return true
			})
			if stub {
				out = append(out, fmt.Sprintf("%s/%s:%d %s", core.PortDir, name, fset.Position(fn.Pos()).Line, fn.Name.Name))
			}
		}
	}
	return out
}

func isPanic(s ast.Stmt) bool {
	expr, ok := s.(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := expr.X.(*ast.CallExpr)
	if !ok {
		return false
	}
	id, ok := call.Fun.(*ast.Ident)
	return ok && id.Name == "panic"
}

// diffLine is the diff's own line: accepted cases are counted apart from the cases that match.
func diffLine(d *harness.Outcome) string {
	if d.Accepted > 0 {
		return fmt.Sprintf("diff: %d/%d cases match exactly, %d accepted as known differences (%s)",
			d.Passed-min(d.Accepted, d.Passed), d.Total, d.Accepted, core.KnownDiffsFile)
	}
	return fmt.Sprintf("diff: %d/%d cases match", d.Passed, d.Total)
}

func gateLine(failed int) string {
	switch failed {
	case 0:
		return "gate passed"
	case 1:
		return "gate: 1 check fails"
	}
	return fmt.Sprintf("gate: %d checks fail", failed)
}

func capturedLine(calls int) string {
	return "captured " + count(calls, "real call") + " from the workload"
}

// RecordingFacts are where the recorded cases came from.
type RecordingFacts struct {
	Cases int `json:"cases"`
	// Generated cases `record` made; nil for a recording kept from an earlier run.
	Generated *int `json:"generated,omitempty"`
	// Captured calls the workload made, recorded as cases; nil when none were captured (or the
	// recording was kept).
	Captured *int `json:"captured,omitempty"`
	// Threw counts the cases whose original threw.
	Threw int `json:"threw"`
}

func recordedLine(f RecordingFacts) string {
	source := ""
	switch {
	case f.Generated != nil && f.Captured != nil:
		source = fmt.Sprintf("%d generated, %d captured from the workload; ", *f.Generated, *f.Captured)
	case f.Generated != nil:
		source = fmt.Sprintf("%d generated, none captured from the workload; ", *f.Generated)
	}
	return fmt.Sprintf("recorded %s (%s%d threw in the original)", count(f.Cases, "case"), source, f.Threw)
}

// keptFacts counts the cases of a recording kept from an earlier run, and those that threw.
func keptFacts(moduleDir string) RecordingFacts {
	var f RecordingFacts
	cases, err := core.ReadCases(moduleDir)
	if err != nil {
		return f
	}
	for _, c := range cases {
		f.Cases++
		threw := c.Error != nil
		for _, r := range c.Results {
			if _, ok := r.Get("error"); ok {
				threw = true
			}
		}
		if threw {
			f.Threw++
		}
	}
	return f
}

// differences is what still differs, for the agent's next turn: each distinct difference with
// one example and where it starts, or the first mismatches when there are no groups.
func differences(d *harness.Outcome) string {
	missing := ""
	if len(d.Missing) > 0 {
		missing = "; missing from Go: " + strings.Join(d.Missing, ", ")
	}
	head := fmt.Sprintf("%d of %d recorded cases differ%s.", d.Total-d.Passed, d.Total, missing)
	example := func(s harness.Shown) string {
		v := s.Value()
		var b strings.Builder
		b.WriteString("{")
		for _, m := range v.Members() {
			if m.Key == "at" {
				continue
			}
			if b.Len() > 1 {
				b.WriteString(",")
			}
			b.WriteString(strconv.Quote(m.Key) + ":" + m.Value.String())
		}
		b.WriteString("}")
		return b.String()
	}
	if len(d.Groups) == 0 {
		var shown []string
		for i, m := range d.Mismatches {
			if i == 5 {
				break
			}
			shown = append(shown, example(m))
		}
		return head + " First mismatches:\n" + strings.Join(shown, "\n")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s %s, most cases first:", head, count(len(d.Groups), "distinct difference"))
	for i, g := range d.Groups {
		if i == 5 {
			break
		}
		fmt.Fprintf(&b, "\n- %s (%s, id %s)", g.Label(), count(g.Cases, "case"), g.ID)
		if g.First >= 0 && g.First < len(d.Mismatches) {
			m := d.Mismatches[g.First]
			fmt.Fprintf(&b, "\n  example: %s\n  %s", example(m), m.At.Describe())
		}
	}
	return b.String()
}
