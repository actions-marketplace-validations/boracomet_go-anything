package frontdoor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"

	_ "github.com/boracomet/go-anything/internal/lang/java"
)

// springRepo is the Spring front door fixture with a recorded server (the stand-in jar), one
// case written by hand: no JDK is needed to scaffold.
func springRepo(t *testing.T, server bool) string {
	t.Helper()
	repo := t.TempDir()
	if err := app.CopyTree(filepath.Join("..", "..", "testdata", "fixtures", "frontdoor", "spring-server"), repo); err != nil {
		t.Fatal(err)
	}
	http := `,
  "http": {}`
	if !server {
		http = ""
	}
	files := map[string]string{
		"go/app-cases/go-anything.json": `{
  "schema": "go-anything/app-cases@1",
  "name": "notes",
  "run": ["java", "standin/Original.java", "--server.port={port}"],
  "timeout_secs": 30` + http + `
}
`,
		"go/app-cases/http/001-health.toml": "[request]\nmethod = \"GET\"\npath = \"/health\"\n\n[response]\nstatus = 200\n",
		"go/app-cases/http/001-health.body": "ok",
	}
	for name, text := range files {
		p := filepath.Join(repo, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return repo
}

func TestTheSpringFrontDoorIsAStandardLibraryServer(t *testing.T) {
	repo := springRepo(t, true)
	out, err := FrontDoor(Options{Repo: repo, Spring: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Kind != "spring" {
		t.Errorf("kind %q", out.Kind)
	}
	dir := AppDirOf(repo)
	gomod := read(t, filepath.Join(dir, "go.mod"))
	if !strings.Contains(gomod, "module notes\n") || strings.Contains(gomod, "require") {
		t.Errorf("go.mod: a module of its own with no dependency:\n%s", gomod)
	}
	routes := read(t, filepath.Join(dir, "routes", "routes.go"))
	for _, want := range []string{"func Register(mux *http.ServeMux)", `mux.HandleFunc("GET /api/notes/{id}"`, `mux.HandleFunc("POST /api/notes"`, "NoteController.show", `"GET /health"`} {
		if !strings.Contains(routes, want) {
			t.Errorf("routes/routes.go lacks %q:\n%s", want, routes)
		}
	}
	if !strings.Contains(read(t, filepath.Join(dir, "main.go")), "routes.WithOriginal(mux, http.HandlerFunc(orig.Proxy))") {
		t.Error("main.go does not fall back to the original")
	}
	for _, f := range []string{"routes/original.go", "routes/serve.go", "original/original.go", "original/journal.go", "AGENTS.md"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("no %s", f)
		}
	}
	s, err := LoadState(repo)
	if err != nil || !s.IsSpring() || !s.IsFramework() || s.Module != "notes" {
		t.Fatalf("state %+v %v", s, err)
	}
	if _, err := Wire(WireOptions{Repo: repo, Unit: "x", SkipGate: true}); !errors.Is(err, errSpringWire) {
		t.Errorf("wire on a Spring front door: %v", err)
	}
	if _, err := FrontDoor(Options{Repo: repo, Spring: true}); err == nil {
		t.Error("a second front door overwrote the first")
	}
}

func TestSpringNeedsARecordedServerAndNotLaravelGoToo(t *testing.T) {
	if _, err := FrontDoor(Options{Repo: springRepo(t, false), Spring: true}); err == nil || !strings.Contains(err.Error(), "--spring is for a recorded server") {
		t.Errorf("a CLI recording: %v", err)
	}
	if _, err := FrontDoor(Options{Repo: springRepo(t, true), Spring: true, LaravelGo: true}); err == nil || !strings.Contains(err.Error(), "pick one") {
		t.Errorf("both kinds: %v", err)
	}
}

func TestGoPatternFromASpringRoute(t *testing.T) {
	for route, want := range map[string]string{
		"GET /api/notes/{id}":      "GET /api/notes/{id}",
		"ANY /any":                 "/any",
		`GET /a/{id:\d+}`:          "GET /a/{id}",
		`GET /a/{id:[a-z]{2,3}}/b`: "GET /a/{id}/b",
		"GET /files/{*path}":       "GET /files/{path...}",
		"GET /static/**":           "GET /static/{rest...}",
		"GET /x/*/y":               "GET /x/{segment1}/y",
		"GET /docs/{name}.pdf":     "",
		"GET /a/{*path}/b":         "",
		"DELETE /api/notes/{id}":   "DELETE /api/notes/{id}",
		"GET /":                    "GET /",
	} {
		got, checks, ok := GoPattern(route)
		if want == "" {
			if ok {
				t.Errorf("%s: %q, want refused", route, got)
			}
			continue
		}
		if !ok || got != want {
			t.Errorf("%s: %q %v, want %q", route, got, ok, want)
		}
		if strings.Contains(route, ":") && len(checks) != 1 {
			t.Errorf("%s: the regexp is not a check: %v", route, checks)
		}
	}
}

func TestTheSpringLiftRemovesTheFallbackAndRefusesWhatStillReachesIt(t *testing.T) {
	repo := springRepo(t, true)
	if _, err := FrontDoor(Options{Repo: repo, Spring: true}); err != nil {
		t.Fatal(err)
	}
	dir := AppDirOf(repo)
	s, err := LoadState(repo)
	if err != nil {
		t.Fatal(err)
	}
	same := func(s string) string { return s }
	if b := FrameworkLiftBlockers(dir, s, same); len(b) != 0 {
		t.Errorf("the generated front door has blockers: %v", b)
	}
	// Planted: a handler that still hands requests to the original.
	handler := filepath.Join(dir, "notes", "notes.go")
	if err := os.MkdirAll(filepath.Dir(handler), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(handler, []byte("package notes\n\nimport \"notes/original\"\n\nvar _ = original.Start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b := FrameworkLiftBlockers(dir, s, same); len(b) != 1 || !strings.Contains(b[0], "notes/notes.go") {
		t.Errorf("want the handler as the blocker, got %v", b)
	}
	if err := os.Remove(handler); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(t.TempDir(), "app")
	if err := app.CopyTree(dir, stage); err != nil {
		t.Fatal(err)
	}
	if err := LiftApp(stage, s); err != nil {
		t.Fatal(err)
	}
	for _, gone := range []string{"original", "routes/original.go"} {
		if _, err := os.Stat(filepath.Join(stage, filepath.FromSlash(gone))); err == nil {
			t.Errorf("%s is still there after the lift", gone)
		}
	}
	if _, err := os.Stat(filepath.Join(stage, "routes", "serve.go")); err != nil {
		t.Error("routes/serve.go went with the fallback; the lifted app serves through it")
	}
	main := read(t, filepath.Join(stage, "main.go"))
	if strings.Contains(main, "original") || !strings.Contains(main, "routes.Handler(mux)") {
		t.Errorf("lifted main.go:\n%s", main)
	}
	if state := read(t, filepath.Join(stage, StateFile)); !strings.Contains(state, `"lifted": true`) {
		t.Errorf("the state is not marked lifted:\n%s", state)
	}
}
