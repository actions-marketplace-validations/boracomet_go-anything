package frontdoor

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/app"

	_ "github.com/boracomet/go-anything/internal/lang/php"
)

// laravelRepo is the Laravel fixture with a recorded server: `php artisan serve`, one case.
func laravelRepo(t *testing.T, server bool) string {
	t.Helper()
	repo := t.TempDir()
	src := filepath.Join("..", "..", "testdata", "fixtures", "analyze", "laravel")
	if err := app.CopyTree(src, repo); err != nil {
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
  "name": "artisan",
  "run": ["php", "artisan", "serve", "--port", "{port}"],
  "timeout_secs": 30` + http + `
}
`,
		"go/app-cases/http/001-posts.toml": "[request]\nmethod = \"GET\"\npath = \"/api/posts\"\n\n[response]\nstatus = 200\n",
		"go/app-cases/http/001-posts.body": "[]",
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

func read(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestTheLaravelGoFrontDoorIsALaravelGoApp(t *testing.T) {
	repo := laravelRepo(t, true)
	out, err := FrontDoor(Options{Repo: repo, LaravelGo: true})
	if err != nil {
		t.Fatal(err)
	}
	if out.Kind != "laravel-go" {
		t.Errorf("kind %q", out.Kind)
	}
	dir := AppDirOf(out.Dir[:len(out.Dir)-len("/go/app")])
	gomod := read(t, filepath.Join(dir, "go.mod"))
	if !strings.Contains(gomod, "module app\n") || !strings.Contains(gomod, "require go.laravel.com v0.2.0") {
		t.Errorf("go.mod:\n%s", gomod)
	}
	api := read(t, filepath.Join(dir, "routes", "api.go"))
	for _, want := range []string{"func API(route *routing.Router, cfg *config.Config)", "GET     /posts/{post}", "DELETE  /posts/{post}", "GET     /health"} {
		if !strings.Contains(api, want) {
			t.Errorf("routes/api.go lacks %q:\n%s", want, api)
		}
	}
	if !strings.Contains(api, "\tToOriginal(route, cfg) // go-anything") {
		t.Errorf("routes/api.go does not end with the fallback to the original:\n%s", api)
	}
	if strings.Contains(api, "/api/posts") {
		t.Error("routes/api.go keeps the /api prefix Laravel Go adds itself")
	}
	boot := read(t, filepath.Join(dir, "bootstrap", "app.go"))
	if !strings.Contains(boot, "Bare: routes.Bare,") || !strings.Contains(boot, "config.ReadEnv(Root())") || !strings.Contains(read(t, filepath.Join(dir, "routes", "bare.go")), "ToOriginal(route, cfg)") {
		t.Errorf("bootstrap/app.go:\n%s", boot)
	}
	for _, f := range []string{"main.go", "routes/original.go", "routes/web.go", "original/original.go", "bootstrap/port.go", "AGENTS.md"} {
		if _, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f))); err != nil {
			t.Errorf("no %s", f)
		}
	}
	s, err := LoadState(filepath.Dir(filepath.Dir(dir)))
	if err != nil || !s.IsLaravelGo() || s.Module != "app" {
		t.Fatalf("state %+v %v", s, err)
	}
	// Planted: app wire has no unit to wire in a Laravel Go front door.
	if _, err := Wire(WireOptions{Repo: filepath.Dir(filepath.Dir(dir)), Unit: "x", SkipGate: true}); !errors.Is(err, errLaravelWire) {
		t.Errorf("wire on a Laravel Go front door: %v", err)
	}
	if _, err := FrontDoor(Options{Repo: repo, LaravelGo: true}); err == nil {
		t.Error("a second front door overwrote the first")
	}
}

func TestLaravelGoNeedsARecordedServer(t *testing.T) {
	// Planted: a CLI recording.
	if _, err := FrontDoor(Options{Repo: laravelRepo(t, false), LaravelGo: true}); err == nil || !strings.Contains(err.Error(), "--laravel-go is for a recorded server") {
		t.Errorf("a CLI recording: %v", err)
	}
	// Planted: nothing recorded.
	bare := t.TempDir()
	if err := app.CopyTree(filepath.Join("..", "..", "testdata", "fixtures", "analyze", "laravel"), bare); err != nil {
		t.Fatal(err)
	}
	if _, err := FrontDoor(Options{Repo: bare, LaravelGo: true}); err == nil {
		t.Error("no recording, and a Laravel Go front door was made")
	}
}

func TestTheLaravelGoLiftRemovesTheFallbackAndRefusesWhatStillReachesIt(t *testing.T) {
	repo := laravelRepo(t, true)
	if _, err := FrontDoor(Options{Repo: repo, LaravelGo: true}); err != nil {
		t.Fatal(err)
	}
	dir := AppDirOf(repo)
	s, err := LoadState(repo)
	if err != nil {
		t.Fatal(err)
	}
	if b := LaravelLiftBlockers(dir, s, func(s string) string { return s }); len(b) != 0 {
		t.Errorf("the generated front door has blockers: %v", b)
	}
	// Planted: a handler that still hands requests to the original, and a fallback mounted in a
	// form the lift does not know.
	handler := filepath.Join(dir, "handlers", "posts", "posts.go")
	if err := os.MkdirAll(filepath.Dir(handler), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(handler, []byte("package posts\n\nimport \"app/routes\"\n\nvar _ = routes.Original\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	boot := filepath.Join(dir, "routes", "bare.go")
	text := read(t, boot)
	if err := os.WriteFile(boot, []byte(strings.Replace(text, "\tToOriginal(route, cfg)", "\tToOriginal(route.Prefix(\"/x\"), cfg)", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	blockers := LaravelLiftBlockers(dir, s, func(s string) string { return s })
	if len(blockers) != 2 {
		t.Fatalf("want 2 blockers, got %v", blockers)
	}
	if err := os.WriteFile(boot, []byte(text), 0o644); err != nil {
		t.Fatal(err)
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
	if a := read(t, filepath.Join(stage, "routes", "api.go")); strings.Contains(a, "ToOriginal") || !strings.Contains(a, "func API(") {
		t.Errorf("the lifted api.go still falls back:\n%s", a)
	}
	if b := read(t, filepath.Join(stage, "routes", "bare.go")); strings.Contains(b, "ToOriginal") || !strings.Contains(b, "func Bare(") {
		t.Errorf("the lifted bootstrap still mounts the fallback:\n%s", b)
	}
	main := read(t, filepath.Join(stage, "main.go"))
	if strings.Contains(main, "original") || !strings.Contains(main, "bootstrap.Serve(ctx, app)") {
		t.Errorf("lifted main.go:\n%s", main)
	}
	if state := read(t, filepath.Join(stage, StateFile)); !strings.Contains(state, `"lifted": true`) {
		t.Errorf("the state is not marked lifted:\n%s", state)
	}
}
