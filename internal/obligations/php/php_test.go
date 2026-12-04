package php

import (
	"sort"
	"strings"
	"testing"

	"github.com/boracomet/go-anything/internal/core"
	"github.com/boracomet/go-anything/internal/obligations"
)

func detect(t *testing.T, d obligations.Detector, path, src string) obligations.Surface {
	t.Helper()
	f := &obligations.File{Path: path, Source: []byte(src), Lang: core.LangPHP}
	return d.Detect(f)
}

func names(s obligations.Surface, fam obligations.Family) []string {
	var out []string
	for _, f := range s.Found {
		if f.Family == fam {
			name := f.Name
			if f.Scope != "" {
				name = f.Scope + " " + name
			}
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func sites(s obligations.Surface, fam obligations.Family) []string {
	var out []string
	for _, u := range s.Unresolved {
		if u.Family == fam {
			out = append(out, u.Reason)
		}
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	sort.Strings(want)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("%s:\n got  %q\n want %q", what, got, want)
	}
}

func TestLaravelRoutesAreReadWithTheirGroups(t *testing.T) {
	s := detect(t, routes{}, "routes/api.php", `<?php
use Illuminate\Support\Facades\Route;

Route::get('health', fn () => response('OK'));
Route::prefix('articles')->middleware('auth')->name('articles.')->group(function () {
    Route::get('', [ArticleController::class, 'index'])->name('index');
    Route::post('/', [ArticleController::class, 'store']);
    Route::get('{article:slug}', [ArticleController::class, 'show']);
    Route::prefix('{slug}/comments')->group(function () {
        Route::delete('{id}', [CommentController::class, 'destroy'])->whereNumber('id');
    });
});
Route::match(['get', 'post'], '/search', SearchController::class);
Route::any('/hook', fn () => 1);
Route::view('/about', 'about');
Route::redirect('/old', '/new');
Route::group(['prefix' => 'v2', 'middleware' => ['api']], function () {
    Route::put('/me', [UserController::class, 'update']);
});
Route::controller(OrderController::class)->group(function () {
    Route::get('/orders/{id}', 'show');
});
Route::get('/archive/{year?}/{month?}', [ArchiveController::class, 'show']);
Route::fallback(fn () => abort(404));
Route::pattern('id', '[0-9]+');
`)
	same(t, "routes", names(s, obligations.Route), []string{
		"GET /api/health", "GET /api/articles", "POST /api/articles", "GET /api/articles/{article}",
		"DELETE /api/articles/{slug}/comments/{id:int}", "GET /api/search", "POST /api/search", "ANY /api/hook",
		"GET /api/about", "ANY /api/old", "PUT /api/v2/me", "GET /api/orders/{id}",
		"GET /api/archive", "GET /api/archive/{year}", "GET /api/archive/{year}/{month}", "ANY /api/*",
	})
	if len(s.Unresolved) != 0 {
		t.Errorf("unexpected sites: %+v", s.Unresolved)
	}
	for _, f := range s.Found {
		if f.Name == "GET /api/articles" && f.Detail != "handler ArticleController@index; name articles.index; middleware auth" {
			t.Errorf("detail: %q", f.Detail)
		}
		if f.Name == "GET /api/orders/{id}" && !strings.Contains(f.Detail, "OrderController@show") {
			t.Errorf("a controller group's handler: %q", f.Detail)
		}
		if f.Name == "GET /api/articles/{article}" && !strings.Contains(f.Detail, "binds article by slug") {
			t.Errorf("a bound parameter: %q", f.Detail)
		}
	}
}

func TestLaravelResourcesExpandToTheirActions(t *testing.T) {
	s := detect(t, routes{}, "routes/web.php", `<?php
Route::resource('photos', PhotoController::class)->only(['index', 'show']);
Route::apiResource('categories', CategoryController::class)->except('destroy');
Route::resource('posts.comments', CommentController::class)->only('store');
Route::apiSingleton('profile', ProfileController::class);
Route::apiResources(['tags' => TagController::class]);
`)
	same(t, "resources", names(s, obligations.Route), []string{
		"GET /photos", "GET /photos/{photo}",
		"GET /categories", "POST /categories", "GET /categories/{category}", "PUT /categories/{category}", "PATCH /categories/{category}",
		"POST /posts/{post}/comments",
		"GET /profile", "PUT /profile", "PATCH /profile",
		"GET /tags", "POST /tags", "GET /tags/{tag}", "PUT /tags/{tag}", "PATCH /tags/{tag}", "DELETE /tags/{tag}",
	})
}

// Planted: every form the detector cannot read must be a site, never silence.
func TestLaravelRouteFormsItCannotReadAreSites(t *testing.T) {
	s := detect(t, routes{}, "routes/web.php", `<?php
Route::get($uri, fn () => 1);
Route::get('/a/' . $x, fn () => 1);
Route::{$method}('/b', fn () => 1);
Route::prefix($p)->group(function () { Route::get('/hidden', fn () => 1); });
Route::middleware('web')->prefix('admin')->group(base_path('routes/admin.php'));
Route::group($options, function () {});
Route::macroed('/c');
$router->get('/d', fn () => 1);
Route::resource($name, PhotoController::class);
Route::match($methods, '/e', fn () => 1);
`)
	if got := names(s, obligations.Route); len(got) != 0 {
		t.Errorf("unreadable forms gave routes: %v", got)
	}
	if got := sites(s, obligations.Route); len(got) != 10 {
		t.Errorf("%d sites, want 10:\n%s", len(got), strings.Join(got, "\n"))
	}
	boot := detect(t, routes{}, "bootstrap/app.php", `<?php
return Application::configure(basePath: dirname(__DIR__))
    ->withRouting(web: __DIR__.'/../routes/web.php', api: __DIR__.'/../routes/api.php', apiPrefix: 'v1', health: '/up')
    ->create();
`)
	same(t, "health route", names(boot, obligations.Route), []string{"GET /up"})
	if got := sites(boot, obligations.Route); len(got) != 1 || !strings.Contains(got[0], "apiPrefix") {
		t.Errorf("a non-default apiPrefix is not a site: %v", got)
	}
	// A provider that mounts a file under its default prefix hides nothing.
	ok := detect(t, routes{}, "app/Providers/RouteServiceProvider.php", `<?php
Route::middleware('api')->prefix('api')->group(base_path('routes/api.php'));
Route::middleware('web')->group(base_path('routes/web.php'));
`)
	if len(ok.Unresolved) != 0 || len(ok.Found) != 0 {
		t.Errorf("default mounts: %+v", ok)
	}
	broken := detect(t, routes{}, "routes/web.php", "<?php\nRoute::get('/x', fn () => 1\n")
	if len(sites(broken, obligations.Route)) == 0 {
		t.Error("a route file with syntax errors is not a site")
	}
}

func TestArtisanCommandsAndTheirFlags(t *testing.T) {
	s := detect(t, artisan{}, "app/Console/Commands/SendMail.php", `<?php
namespace App\Console\Commands;
use Illuminate\Console\Command;
class SendMail extends Command
{
    protected $signature = 'mail:send {user : The user} {targets?*} {--Q|queue=} {--force}';
    public function handle() {}
}
class Dynamic extends Command
{
    protected $signature = self::NAME . ' {x}';
}
class NotACommand extends Model {}
`)
	same(t, "commands", names(s, obligations.Command), []string{"mail:send"})
	same(t, "flags", names(s, obligations.Flag), []string{"mail:send --force", "mail:send --queue", "mail:send targets", "mail:send user"})
	if got := sites(s, obligations.Command); len(got) != 1 {
		t.Errorf("a signature that is not a literal must be a site: %v", got)
	}
	console := detect(t, artisan{}, "routes/console.php", `<?php
Artisan::command('inspire', function () {})->purpose('x');
Artisan::command($sig, function () {});
`)
	same(t, "closure commands", names(console, obligations.Command), []string{"inspire"})
	if len(sites(console, obligations.Command)) != 1 {
		t.Errorf("Artisan::command with a variable is not a site: %+v", console.Unresolved)
	}
}

func TestEnvReads(t *testing.T) {
	s := detect(t, env{}, "config/app.php", `<?php
return [
    'name' => env('APP_NAME', 'Laravel'),
    'key' => getenv("APP_KEY"),
    'url' => Env::get('APP_URL'),
    'db' => $_ENV['DB_URL'],
    'x' => env($name),
    'all' => getenv(),
    'dump' => $_ENV,
    'not' => environment('X'),
];
`)
	same(t, "env", names(s, obligations.Env), []string{"APP_NAME", "APP_KEY", "APP_URL", "DB_URL"})
	if got := sites(s, obligations.Env); len(got) != 3 {
		t.Errorf("want 3 sites (a variable name, getenv(), $_ENV whole): %v", got)
	}
}
