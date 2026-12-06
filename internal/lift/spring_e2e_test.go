package lift

// End to end, `app front-door --spring` on a Spring app whose jar is stood in for by a single
// Java file on the JDK's own HTTP server (testdata/fixtures/frontdoor/spring-server): recorded,
// scaffolded at 100% fallback, ported route by route on the standard library's http.ServeMux,
// then lifted, and the lifted binary replays at 100% with the original hidden.

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/app"
	"github.com/boracomet/go-anything/internal/frontdoor"
	"github.com/boracomet/go-anything/internal/obligations"
	"github.com/boracomet/go-anything/internal/obligations/standing"

	_ "github.com/boracomet/go-anything/internal/obligations/java"
)

func TestASpringAppMovesToNetHTTPRouteByRouteThenLifts(t *testing.T) {
	if testing.Short() {
		t.Skip("runs real servers")
	}
	for _, tool := range []string{"go", "java"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skipf("%s is not installed", tool)
		}
	}
	root, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	repo := filepath.Join(root, "notes")
	if err := app.CopyTree(fixtures("spring-server"), repo); err != nil {
		t.Fatal(err)
	}
	http := true
	if _, err := app.Record(app.RecordOptions{Repo: repo, Run: []string{"java", "standin/Original.java", "--server.port={port}"}, HTTP: &http, Inputs: filepath.Join(repo, "inputs.jsonl"), Name: "notes", Traps: true}); err != nil {
		t.Fatal(err)
	}
	door, err := frontdoor.FrontDoor(frontdoor.Options{Repo: repo, Spring: true, Check: true})
	if err != nil {
		t.Fatal(err)
	}
	if r := door.Replay; r == nil || r.Passed != r.Total || r.Fallback == nil || r.Fallback.Cases != r.Total {
		t.Fatalf("the fresh front door answers every case through the jar: %+v", r)
	}
	state, err := frontdoor.LoadState(repo)
	if err != nil {
		t.Fatal(err)
	}
	routes := filepath.Join(repo, "go", "app", "routes", "routes.go")
	replay := func() *app.ReplayOutcome {
		t.Helper()
		exe, err := frontdoor.Build(repo, state)
		if err != nil {
			t.Fatal(err)
		}
		out, err := app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(exe)})
		if err != nil {
			t.Fatal(err)
		}
		if out.Passed != out.Total {
			t.Fatalf("%d/%d cases pass (see %s)", out.Passed, out.Total, out.Report)
		}
		return out
	}

	// The four routes in Go; the paths no route takes still go to the jar: refused.
	copyGlue(t, "spring-routes", routes)
	some := replay()
	if some.Fallback == nil || some.Fallback.Cases == 0 || some.Fallback.Cases == some.Total {
		t.Fatalf("some cases in Go, some in the jar: %+v", some.Fallback)
	}
	out, err := Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if out.Lifted || !hasBlocker(out, "still fall back to the original") {
		t.Fatalf("a request that falls back must block: %v", out.Blockers)
	}

	// Every request in Go, the requests no route takes too (routes.Unmatched).
	copyGlue(t, "spring-routes-all", routes)
	if all := replay(); all.Fallback == nil || all.Fallback.Cases != 0 {
		t.Fatalf("nothing falls back: %+v", all.Fallback)
	}
	s, err := standing.Check(repo)
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, u := range s.Blocking.Uncovered {
		ids = append(ids, u.ID)
	}
	if len(ids) > 0 {
		if _, err := standing.Waive(repo, ids, "the main methods start the jar; the Go main replaces them"); err != nil {
			t.Fatal(err)
		}
	}
	var families []obligations.Family
	for _, f := range []string{"export", "command", "flag", "route", "env", "error-path"} {
		fam, err := obligations.ParseFamily(f)
		if err != nil {
			t.Fatal(err)
		}
		families = append(families, fam)
	}
	if _, err := standing.Attest(repo, families, "four routes and no environment; read by hand"); err != nil {
		t.Fatal(err)
	}
	out, err = Lift(Options{Repo: repo})
	if err != nil {
		t.Fatal(err)
	}
	if !out.Lifted {
		t.Fatalf("refused: %v", out.Blockers)
	}
	if out.Replay == nil || out.Replay.Total == 0 || out.Replay.Passed != out.Replay.Total {
		t.Fatalf("the lifted binary replays at 100%%: %+v", out.Replay)
	}
	for _, gone := range []string{"original", "routes/original.go"} {
		if _, err := os.Stat(filepath.Join(repo, "go", "app", filepath.FromSlash(gone))); !os.IsNotExist(err) {
			t.Errorf("%s is still in go/app: %v", gone, err)
		}
	}
	// The lifted binary answers on its own, with the stand-in gone for good.
	if err := os.Rename(filepath.Join(repo, "standin"), filepath.Join(repo, "standin.gone")); err != nil {
		t.Fatal(err)
	}
	again, err := app.Replay(app.ReplayOptions{Repo: repo, Build: app.ShellQuote(out.Binary)})
	if err != nil {
		t.Fatal(err)
	}
	if again.Passed != again.Total {
		t.Fatalf("the lifted app without the original: %d/%d", again.Passed, again.Total)
	}
}
