package lift

// End to end, rust-anything's tests/app.rs about the lift, on the front door's Python CLI
// fixture: the lift is refused while a command still falls back and while the obligations are
// open; once every command is wired and the obligations are settled, it lifts, and the lifted
// app replays at 100% with the original moved away.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/frontdoor"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/standing"
)

func fixtures(parts ...string) string {
	return filepath.Join(append([]string{"..", "..", "testdata", "fixtures", "frontdoor"}, parts...)...)
}

func copyGlue(t *testing.T, name, to string) {
	t.Helper()
	data, err := os.ReadFile(fixtures("glue", name+".go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(to, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func hasBlocker(out *Outcome, part string) bool {
	for _, b := range out.Blockers {
		if strings.Contains(b, part) {
			return true
		}
	}
	return false
}

func TestALiftWaitsForEveryCommandAndTheObligationsThenReplaysPureGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs real programs")
	}
	for _, tool := range []string{"go", "python3"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "py-cli")
	if err := app.CopyTree(fixtures("py-cli"), repo); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"python3", "cli.py"}, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "textops", Traps: true}); err != nil {
		t.Fatal(err)
	}
	if _, err := frontdoor.FrontDoor(frontdoor.Options{Repo: repo}); err != nil {
		t.Fatal(err)
	}

	// Nothing wired: refused.
	out, err := Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if out.Lifted || !hasBlocker(out, "no unit is wired yet") {
		t.Fatalf("%+v", out.Blockers)
	}

	// exclaim and reverse in Go, stats and the usage errors still in the original: refused.
	stub, err := frontdoor.Wire(frontdoor.WireOptions{Repo: repo, Unit: "textops", Commands: []string{"exclaim", "reverse"}, SkipGate: true})
	if err != nil {
		t.Fatal(err)
	}
	out, err = Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if out.Lifted || !hasBlocker(out, "is still the generated stub") {
		t.Fatalf("a stub glue must block: %v", out.Blockers)
	}
	copyGlue(t, "py-cli", stub.Glue)
	out, err = Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if out.Lifted || !hasBlocker(out, "still fall back to the original") || !hasBlocker(out, "stats-two") {
		t.Fatalf("a command that falls back must block: %v", out.Blockers)
	}
	if !hasBlocker(out, standing.ListsThemAll) {
		t.Fatalf("open obligations must block: %v", out.Blockers)
	}

	// Every command in Go; the obligations still open: refused for them alone.
	copyGlue(t, "py-cli-all", stub.Glue)
	wired, err := frontdoor.Wire(frontdoor.WireOptions{Repo: repo, Unit: "textops", Commands: []string{"exclaim", "reverse", "stats", "textops"}, SkipGate: true, Check: true})
	if err != nil {
		t.Fatal(err)
	}
	if wired.Replay.Passed != wired.Replay.Total || wired.Replay.Fallback == nil || wired.Replay.Fallback.Cases != 0 {
		t.Fatalf("every command answered in Go: %+v", wired.Replay)
	}
	out, err = Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if out.Lifted || len(out.Blockers) == 0 {
		t.Fatalf("open obligations must block: %+v", out)
	}
	for _, b := range out.Blockers {
		if !IsObligationBlocker(b) {
			t.Errorf("only the obligations block now: %s", b)
		}
	}

	// A person settles them.
	s, err := standing.Check(repo)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, u := range s.Blocking.Uncovered {
		ids = append(ids, u.ID)
	}
	if len(ids) > 0 {
		if _, err := standing.Waive(repo, ids, "the CLI's own entry point, which every recorded case runs"); err != nil {
			t.Fatal(err)
		}
	}
	var families []obligations.Family
	for _, f := range []string{"command", "flag", "route", "env", "error-path"} {
		fam, err := obligations.ParseFamily(f)
		if err != nil {
			t.Fatal(err)
		}
		families = append(families, fam)
	}
	if _, err := standing.Attest(repo, families, "cli.py has three commands and no flags, routes or environment; read by hand"); err != nil {
		t.Fatal(err)
	}

	out, err = Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Lifted {
		t.Fatalf("refused: %v\n%+v", out.Blockers, out.Checklist)
	}
	if out.Replay == nil || out.Replay.Passed != out.Replay.Total || out.Replay.Total == 0 {
		t.Fatalf("the lifted binary replays at 100%%: %+v", out.Replay)
	}
	appDir := filepath.Join(repo, "go", "app")
	if _, err := os.Stat(filepath.Join(appDir, "original")); !os.IsNotExist(err) {
		t.Errorf("original/ is still in go/app: %v", err)
	}
	for _, gone := range []string{"main.go", "wire.go", "python"} {
		if _, err := os.Stat(filepath.Join(repo, "go", "textops-go", gone)); !os.IsNotExist(err) {
			t.Errorf("the unit keeps its binding %s", gone)
		}
	}
	state, err := frontdoor.LoadState(repo)
	if err != nil || !state.Lifted {
		t.Fatalf("state: %+v %v", state, err)
	}
	// The lifted binary answers on its own, with the original gone for good.
	if err := os.Rename(filepath.Join(repo, "cli.py"), filepath.Join(repo, "cli.py.gone")); err != nil {
		t.Fatal(err)
	}
	again, err := app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(out.Binary)})
	if err != nil {
		t.Fatal(err)
	}
	if again.Passed != again.Total {
		t.Fatalf("the lifted app without the original: %d/%d", again.Passed, again.Total)
	}
	if _, err := Lift(Options{Repo: repo}); err == nil || !strings.Contains(err.Error(), "already lifted") {
		t.Errorf("a second lift: %v", err)
	}
}

func TestAServerLiftsOnceEveryRouteIsInGo(t *testing.T) {
	if testing.Short() {
		t.Skip("runs real servers")
	}
	for _, tool := range []string{"go", "node"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "node-server")
	if err := app.CopyTree(fixtures("node-server"), repo); err != nil {
		t.Fatal(err)
	}
	http := true
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"node", "server.ts"}, Traps: true, HTTP: &http}); err != nil {
		t.Fatal(err)
	}
	if _, err := frontdoor.FrontDoor(frontdoor.Options{Repo: repo}); err != nil {
		t.Fatal(err)
	}
	stub, err := frontdoor.Wire(frontdoor.WireOptions{Repo: repo, Unit: "mathops", Routes: []string{"GET /add/{a}/{b}", "GET /greet/{name}"}, SkipGate: true})
	if err != nil {
		t.Fatal(err)
	}
	copyGlue(t, "node-server", stub.Glue)
	out, err := Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if out.Lifted || !hasBlocker(out, "still fall back to the original") {
		t.Fatalf("/health and the 404 still go to Node: %v", out.Blockers)
	}

	copyGlue(t, "node-server-all", stub.Glue)
	if _, err := frontdoor.Wire(frontdoor.WireOptions{Repo: repo, Unit: "mathops", Routes: []string{"GET /add/{a}/{b}", "GET /greet/{name}", "*"}, SkipGate: true}); err != nil {
		t.Fatal(err)
	}
	var families []obligations.Family
	for _, f := range []string{"command", "flag", "route", "env", "error-path"} {
		fam, _ := obligations.ParseFamily(f)
		families = append(families, fam)
	}
	if _, err := standing.Attest(repo, families, "server.ts has three routes and reads PORT only; read by hand"); err != nil {
		t.Fatal(err)
	}
	if s, err := standing.Check(repo); err != nil || s.Blocks() {
		t.Fatalf("obligations still block: %+v %v", s, err)
	}
	out, err = Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Lifted || out.Replay == nil || out.Replay.Passed != out.Replay.Total {
		t.Fatalf("refused: %v\n%+v", out.Blockers, out.Checklist)
	}
	if _, err := os.Stat(filepath.Join(repo, "go", "app", "original")); !os.IsNotExist(err) {
		t.Errorf("original/ is still in go/app: %v", err)
	}
}
