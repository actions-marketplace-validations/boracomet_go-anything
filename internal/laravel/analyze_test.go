package laravel_test

// analyze --whole-app on a Laravel fixture: the framework map, the decisions and the
// dependency table that names Laravel Go.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/analyze"

	_ "github.com/boracomet/go-anything/internal/lang/php"
)

func fixture(name string) string {
	return filepath.Join("..", "..", "testdata", "fixtures", "analyze", name)
}

func whole(t *testing.T, root string) (*analyze.Report, *analyze.WholeApp) {
	t.Helper()
	r, err := analyze.Run(root, analyze.Options{WholeApp: true})
	if err != nil {
		t.Fatal(err)
	}
	if r.WholeApp == nil {
		t.Fatal("no whole-app plan")
	}
	return r, r.WholeApp
}

func dep(a *analyze.WholeApp, name string) *analyze.Dependency {
	for i := range a.Dependencies {
		if a.Dependencies[i].Name == name {
			return &a.Dependencies[i]
		}
	}
	return nil
}

func topics(a *analyze.WholeApp) []string {
	var out []string
	for _, d := range a.Decisions {
		out = append(out, d.Topic)
	}
	return out
}

func hasTopic(a *analyze.WholeApp, topic string) bool {
	for _, x := range topics(a) {
		if x == topic {
			return true
		}
	}
	return false
}

func TestWholeAppMapsALaravelAppToLaravelGo(t *testing.T) {
	_, w := whole(t, fixture("laravel"))
	f := w.Framework
	if f == nil || f.Name != "laravel" || f.Version != "^11.9" || f.Module != "go.laravel.com" {
		t.Fatalf("framework: %+v", f)
	}
	fits := map[string]string{}
	for _, p := range f.Parts {
		fits[p.Part] = p.Fit
	}
	for part, fit := range map[string]string{"routes": "good", "controllers": "good", "Eloquent models": "partial", "validation": "partial", "Blade views": "none", "Sanctum API tokens": "none"} {
		if fits[part] != fit {
			t.Errorf("%s: fit %q, want %q (%v)", part, fits[part], fit, fits)
		}
	}
	if d := dep(w, "laravel/framework"); d == nil || d.Go == nil || *d.Go != "go.laravel.com" {
		t.Errorf("laravel/framework is not mapped to Laravel Go: %+v", d)
	}
	for _, want := range []string{"shape", "framework", "laravel Blade views", "laravel Sanctum API tokens"} {
		if !hasTopic(w, want) {
			t.Errorf("no decision %q in %v", want, topics(w))
		}
	}
	for _, topic := range topics(w) {
		if strings.HasPrefix(topic, "dependency laravel/") {
			t.Errorf("Laravel's own package is asked about as a dependency: %s", topic)
		}
	}
	if !strings.Contains(w.Decisions[0].Recommendation, "front-door --laravel-go") {
		t.Errorf("the shape decision does not name the Laravel Go front door: %s", w.Decisions[0].Recommendation)
	}
	artisan := false
	for _, e := range w.EntryPoints {
		artisan = artisan || e.Path == "artisan"
	}
	if !artisan || w.Shape != "server" {
		t.Errorf("entry points %+v, shape %s", w.EntryPoints, w.Shape)
	}
	// A PHP app that is not Laravel has no framework section.
	if _, php := whole(t, fixture("php")); php.Framework != nil {
		t.Errorf("a plain PHP app is called %s", php.Framework.Name)
	}
}
