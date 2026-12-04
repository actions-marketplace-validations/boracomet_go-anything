package laravel

import (
	"os"
	"path/filepath"
	"testing"
)

// Tree writes files under a new temporary folder and returns it.
func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	for name, text := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

const composer = `{"require": {"php": "^8.2", "laravel/framework": "^11.9", "laravel/sanctum": "^4.0", "livewire/livewire": "^3.0", "inertiajs/inertia-laravel": "^1.0"}}`

func TestDetectNeedsTheFrameworkAndArtisanOrRoutes(t *testing.T) {
	app := Detect(tree(t, map[string]string{"composer.json": composer, "artisan": "#!/usr/bin/env php\n", "routes/api.php": "<?php\n"}))
	if app == nil || app.Version != "^11.9" || len(app.RouteFiles) != 1 || len(app.Evidence) != 3 {
		t.Fatalf("a Laravel app was not recognised: %+v", app)
	}
	for name, files := range map[string]map[string]string{
		// Planted: the framework is required, but there is no artisan and no route file.
		"no artisan, no routes": {"composer.json": composer},
		// Planted: route files and artisan, but only one of Laravel's components.
		"illuminate only": {"composer.json": `{"require": {"illuminate/support": "^11"}}`, "artisan": "", "routes/web.php": "<?php\n"},
		// Planted: a package whose name only starts like the framework's.
		"lookalike":            {"composer.json": `{"require": {"laravel/framework-extras": "^1"}}`, "artisan": ""},
		"broken composer.json": {"composer.json": `{"require": `, "artisan": ""},
		"no composer.json":     {"artisan": "", "routes/web.php": "<?php\n"},
	} {
		if app := Detect(tree(t, files)); app != nil {
			t.Errorf("%s: recognised as Laravel: %+v", name, app)
		}
	}
}

func TestPartsSayWhatLaravelGoHasNot(t *testing.T) {
	root := tree(t, map[string]string{
		"composer.json":      composer,
		"artisan":            "",
		"routes/api.php":     "<?php\nRoute::get('/a', fn() => 1);\nRoute::apiResource('posts', PostController::class);\n",
		"routes/console.php": "<?php\nArtisan::command('inspire', function () {});\nSchedule::command('inspire')->hourly();\n",
		"app/Http/Controllers/PostController.php": "<?php\nclass PostController { public function index() {} }\n",
		"app/Models/Post.php":                     "<?php\nclass Post extends Model {}\n",
		"app/Jobs/Send.php":                       "<?php\n",
		"resources/views/home.blade.php":          "{{ $x }}",
		"config/app.php":                          "<?php return ['name' => env('APP_NAME')];",
	})
	parts := Parts(root, Detect(root))
	byName := map[string]Part{}
	for _, p := range parts {
		byName[p.Part] = p
	}
	for name, fit := range map[string]string{
		"routes": "good", "controllers": "good", "Eloquent models": "partial", "queued jobs": "good",
		"Blade views": "none", "Sanctum API tokens": "none", "Livewire components": "none", "Inertia": "good",
		"artisan commands": "good", "scheduled tasks": "good", "config and env": "partial",
	} {
		p, ok := byName[name]
		if !ok {
			t.Errorf("no part %q in %+v", name, parts)
			continue
		}
		if p.Fit != fit {
			t.Errorf("%s: fit %s, want %s", name, p.Fit, fit)
		}
		if fit == "none" && p.Go != "" {
			t.Errorf("%s has no Laravel Go counterpart but names %s", name, p.Go)
		}
	}
	if byName["routes"].Found != "2 route calls in 2 files" {
		t.Errorf("routes: %q", byName["routes"].Found)
	}
	if parts[0].Fit != "none" {
		t.Errorf("the parts with no counterpart come first: %+v", parts[0])
	}
	if _, ok := byName["mail"]; ok {
		t.Error("a part the app does not have is listed")
	}
}
