package php

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"

	_ "github.com/boracomet/go-anything/internal/lang/php"
)

func TestTheLedgerOfALaravelApp(t *testing.T) {
	root := filepath.Join("..", "..", "..", "testdata", "fixtures", "analyze", "laravel")
	l, err := obligations.Build(root, obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if l.Language != core.LangPHP || l.Shape != "server" {
		t.Fatalf("language %s, shape %s", l.Language, l.Shape)
	}
	var got []string
	for _, o := range l.Of(obligations.Route) {
		got = append(got, o.Name)
	}
	same(t, "routes", got, []string{"GET /api/health", "GET /api/posts", "POST /api/posts", "GET /api/posts/{post}", "PUT /api/posts/{post}", "PATCH /api/posts/{post}", "DELETE /api/posts/{post}"})
	if r := l.Family(obligations.Route); r.Completeness != obligations.Enumerated {
		t.Errorf("routes: %s (%v)", r.Completeness, r.Reason)
	}
	// Planted: a route file with a URI the detector cannot read leaves the family partial.
	tmp := t.TempDir()
	for name, text := range map[string]string{
		"composer.json":  `{"require": {"laravel/framework": "^11.0"}}`,
		"artisan":        "",
		"routes/api.php": "<?php\nRoute::get('/a', fn () => 1);\nRoute::get($dynamic, fn () => 2);\n",
	} {
		p := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l, err = obligations.Build(tmp, obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	if r := l.Family(obligations.Route); r.Completeness != obligations.Partial || r.Count != 1 {
		t.Errorf("an unread route form: %s, %d routes", r.Completeness, r.Count)
	}
}

// Laravel's bootstrap/cache holds PHP that artisan writes, ignored by the folder's own .gitignore:
// not source. Planted: the same folder without that .gitignore is a site.
func TestGeneratedCachesAreNotSites(t *testing.T) {
	for _, ignored := range []bool{true, false} {
		tmp := t.TempDir()
		files := map[string]string{
			"composer.json":                `{"require": {"laravel/framework": "^11.0"}}`,
			"artisan":                      "",
			"bootstrap/app.php":            "<?php\nreturn 1;\n",
			"bootstrap/cache/services.php": "<?php return [];\n",
			"routes/api.php":               "<?php\nRoute::get('/a', fn () => 1);\n",
		}
		if ignored {
			files["bootstrap/cache/.gitignore"] = "*\n!.gitignore\n"
		}
		for name, text := range files {
			p := filepath.Join(tmp, filepath.FromSlash(name))
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		l, err := obligations.Build(tmp, obligations.Options{})
		if err != nil {
			t.Fatal(err)
		}
		if got := l.Family(obligations.Route).Completeness; ignored && got != obligations.Enumerated || !ignored && got != obligations.Partial {
			t.Errorf("bootstrap/cache ignored=%v: routes %s (%v)", ignored, got, l.Unresolved)
		}
	}
}

// Laravel's `artisan` (`#!/usr/bin/env php`, no extension) is the framework's console entry: read
// with the PHP grammar and recognised, it is no site. Planted: another PHP script with a shebang
// that reads $argv by hand is still read as PHP, and still no Laravel entry.
func TestArtisanIsLaravelsEntryNotAnUnreadSite(t *testing.T) {
	tmp := t.TempDir()
	for name, text := range map[string]string{
		"composer.json": `{"require": {"laravel/framework": "^11.0"}}`,
		"artisan": "#!/usr/bin/env php\n<?php\n\nuse Symfony\\Component\\Console\\Input\\ArgvInput;\n\n" +
			"require __DIR__.'/vendor/autoload.php';\n$app = require_once __DIR__.'/bootstrap/app.php';\n" +
			"$status = $app->handleCommand(new ArgvInput);\nexit($status);\n",
		"routes/web.php": "<?php\nRoute::get('/a', fn () => 1);\n",
		"bin/tool":       "#!/usr/bin/env php\n<?php\necho getenv('TOOL_HOME');\n",
	} {
		p := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	l, err := obligations.Build(tmp, obligations.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for _, u := range l.Unresolved {
		if u.Site == "artisan:1" {
			t.Errorf("artisan is a site: %+v", u)
		}
	}
	for _, f := range []obligations.Family{obligations.Command, obligations.Flag} {
		if r := l.Family(f); r.Completeness != obligations.NoneFound {
			t.Errorf("%s: %s (%v)", f, r.Completeness, r.Reason)
		}
	}
	var env []string
	for _, o := range l.Of(obligations.Env) {
		env = append(env, o.Name)
	}
	same(t, "env read by bin/tool", env, []string{"TOOL_HOME"})
}
