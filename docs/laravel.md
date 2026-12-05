# Laravel → Laravel Go

Move a Laravel (PHP) application to the official Laravel Go framework, route by route, with the
PHP app answering whatever is not ported yet and every step checked against what the PHP app
recorded. Back to the [README](../README.md); the general whole-app flow is in
[Port a whole app](whole-apps.md), and what was run to check each piece is in [STATUS](STATUS.md).

Laravel Go is `go.laravel.com` ([github.com/laravel/go](https://github.com/laravel/go), MIT). It is
beta: this path was built against v0.2.0 (2026-12-04), read from that release's own `docs/`. A Laravel
Go app is `module app` with `routes/web.go` and `routes/api.go` registering handlers
`func(*web.Request) *web.Response` on a `*routing.Router`, plus `handlers/`, `models/`, `commands/`,
`jobs/`, `database/` and `bootstrap/app.go`.

## The steps

```sh
go-anything analyze --whole-app .
go-anything app record . --http --inputs requests.jsonl --db-reset "..." --db-dump "..." -- php artisan serve --port {port}
go-anything obligations . --write
go-anything app front-door . --laravel-go
# port one route, build, replay; again until nothing falls back
(cd go/app && go build -o bin/artisan .)
go-anything app replay . --build go/app/bin/artisan
go-anything obligations . --check
go-anything app lift .
```

### 1. `analyze --whole-app`: what goes where

A repository is a Laravel app when `composer.json` requires `laravel/framework` and it has an
`artisan` file or a `routes/*.php` file (composer.json alone, `illuminate/*` packages or a lookalike
package name are not enough). The whole-app plan then has a **Framework** table: each part found,
how many, the Laravel Go package it goes to and the fit, the parts with no counterpart first.

| Part | Laravel Go | Fit |
| --- | --- | --- |
| routes (`routes/*.php`) | `go.laravel.com/routing` | good |
| controllers | handlers in `handlers/<resource>` (`go.laravel.com/web`) | good |
| middleware | `web.Middleware` on a route, group or router | good |
| validation (form requests, `validate()`) | `go.laravel.com/validation` | partial: messages and their order deserve a case each |
| Eloquent models | `go.laravel.com/model`: plain structs | partial: accessors, mutators, magic attributes become methods and fields |
| migrations | `go.laravel.com/schema` | partial: the Go app can share the database the PHP migrations made until they are rewritten |
| seeders, factories, jobs, mail, notifications, events, scheduled tasks, policies | `factory`, `queue`, `mail`, `notification`, `event`, `schedule`, `auth` | good |
| artisan commands | `laravel.Command` (`go.laravel.com/console`) | good |
| config and `env()` | a typed `config.Config`; the app's own keys become a settings struct | partial |
| Blade views | none: views are `html/template` or Inertia pages | **none** |
| Sanctum, Passport, tymon/jwt-auth | none: a request guard of your own | **none** |
| Livewire, Horizon, Telescope, Pulse, Nova, Filament, Cashier | none | **none** |
| Inertia, Scout, Reverb, Pennant | `inertia`, `search`, `broadcast`, `feature` | good |
| Socialite, Fortify | `auth` | partial |

The decisions of the plan ask whether to port to Laravel Go route by route, and, for each part with
no counterpart, whether to rewrite it or keep it in PHP behind the front door. Laravel's own
packages (`laravel/*`, `illuminate/*`, `symfony/*`) are not asked about one by one: the framework
table covers them, and `laravel/framework` is mapped to `go.laravel.com` in the dependency table.

### 2. Obligations: what the Laravel app offers

`obligations` reads PHP with three detectors, written as the Python and TypeScript ones are:
closed-world, so a form a detector cannot read is an unenumerated site and leaves the family
`partial`, never silent.

- **Routes** (`php-laravel-routes`): every `Route::` chain: `get`, `post`, `put`, `patch`, `delete`,
  `options`, `any` (`ANY`), `match` (one route per method), `view`, `redirect` and
  `permanentRedirect` (`ANY`), `fallback` (`ANY <prefix>/*`), `resource`, `apiResource`,
  `resources`, `apiResources`, `singleton`, `apiSingleton` (expanded to their actions, with
  `only`, `except` and `parameters`), the groups around them (`prefix`, `name`/`as`, `middleware`,
  `controller`, and the array form of `Route::group`), `{param?}` (one route per length),
  `{post:slug}` (written `{post}`, the binding in the detail) and `whereNumber`/`whereUuid`.
  `routes/api.php` is under `/api`, Laravel's default. `withRouting(health: '/up')` is a route;
  `apiPrefix` other than `api` is a site. A route file mounted with `group(base_path(...))` under
  its default prefix hides nothing; under another prefix it is a site. A URI, a method list, a
  group option or a resource name that is not a literal, `Route::{$m}`, a chain method the
  detector does not know, `$router->get(...)` and `loadRoutesFrom` are sites. Each route's detail
  names its handler (`ArticleController@show`, `closure`), its name and its middleware.
- **Artisan commands** (`php-laravel-artisan`): a class that extends `Command` with a literal
  `$signature` (or `$name`, or `#[AsCommand(name: ...)]`), and `Artisan::command()` in
  `routes/console.php`; the signature's arguments and options are the command's flags. A command
  class whose signature is not a literal is a site.
- **Environment** (`php-env`): `env('X')`, `getenv('X')`, `Env::get('X')`, `$_ENV['X']`. A name
  that is not a literal, `getenv()` and `$_ENV` read whole are sites.

Routes registered by a package's service provider (Sanctum's, Horizon's) are not read; neither are
exports nor error paths of PHP. Those families stay open until a person attests them, as for every
language. A folder whose own `.gitignore` ignores everything in it (Laravel's `bootstrap/cache`)
holds generated files, not source, and is no longer a site.

### 3. The Laravel Go front door

`app front-door --laravel-go` needs a recorded server (`app record --http`) whose command takes its
port from `{port}` or `PORT`. It writes `go/app` as a Laravel Go app:

| File | What it is |
| --- | --- |
| `go.mod` | `module app`, `require go.laravel.com v0.2.0` |
| `main.go` | starts the original (`php artisan serve --port <free port>`) beside Laravel Go; with arguments (`route:list`, `migrate`) it is the plain `laravel` CLI |
| `bootstrap/app.go` | the options: `Web`, `API` and `Bare` routes, the database drivers (SQLite, PostgreSQL, MySQL), the app's own `.env` and base path, and Laravel PHP's default middleware: no security headers, no host check, no CORS middleware of Laravel Go's |
| `bootstrap/port.go` | `Root` (this app's folder), `UsePort` (PORT for SERVER_PORT) and `Serve`, which drops the `X-Request-Id` header Laravel Go's kernel stamps on every answer |
| `routes/api.go`, `routes/web.go` | yours: the routes of `routes/api.php` and `routes/web.php` still to port are listed in comments, from the obligations, without the `/api` prefix Laravel Go adds itself; `api.go` ends with the fallback line |
| `routes/bare.go` | routes outside the groups (`/up`), ending with the fallback line |
| `routes/original.go` | `ToOriginal`, the fallback, and `WithOriginal`, which hands the request to the original |
| `original/` | the HTTP front door's package: starts the original, proxies, counts every fallback |
| `handlers/`, `AGENTS.md` | where the handlers go, and the porting loop for an agent |

`go-anything doctor`, run in the repository (or any folder of it), adds an information row for this
front door: the `go.laravel.com` version `go/app/go.mod` pins and, when the module proxy
(`proxy.golang.org`) answers, the latest release with the `go get` that moves to it. It is never a
failure, and offline or with `GOPROXY=off` the latest release is skipped. `app drift` says the same in its output
and in `drift-report.md` (a `Laravel Go:` line) when a newer release exists; it is news, never
drift, and changes no exit status. The `laravel-go-latest` workflow runs
`demo/real-world/laravel-go/check.sh` every Monday (and on demand) with the ported app moved to the
latest release (`LARAVEL_GO_VERSION`), so a release that breaks the demo shows as a red run.

How a request reaches the original: Laravel Go's router answers every route of `web.go`, `api.go`
and `bare.go`; a request none of them matches reaches `ToOriginal`, registered as a Laravel Go
fallback at the root and under `/api` (Laravel Go otherwise answers an unknown `/api` path with a
JSON 404 of its own). `ToOriginal` only marks the request; `WithOriginal`, wrapped around the whole
app, then sends the request as it came in, before any Laravel Go middleware touched it, to the
original, and nothing Laravel Go wrote reaches the client. Laravel Go answers a known path with an
unknown method 405 before any fallback runs; the original may still have that method's route, so
such a request goes to the original too. Each fallback is one line in `GO_ANYTHING_FALLBACK_LOG`
and the journal, exactly as with the `net/http` front door, so a fresh front door replays 100% at
100% fallback.

`app wire` does not apply: a Laravel Go front door has no port modules. Porting a route is a
handler in `go/app/handlers/<resource>` and a line in `routes/api.go`. Once every route of
`routes/api.php` is ported, replace the fallback line of `api.go` with a fallback of your own (the
original's 404 for an unknown `/api` path).

### 4. Replay, per route

`app replay --build go/app/bin/artisan` replays every recorded request against the Laravel Go app.
Every case must pass at every step; the fallback rate is reported per route: the route of
`go/OBLIGATIONS.json` (`obligations --write`) that the request fits, the most literal one first, or
the request itself when the ledger has none. The report (`replay-report.md`) has the same table.

```
58/58 cases passed
Fallback rate: 53.4% (31/58)
Routes answered in Go: 8/22; still falling back:
  DELETE /api/articles/{slug}  2/2 cases
  ...
```

### 5. Lift

`app lift` on a Laravel Go front door refuses while any recorded case fails or falls back, while
`obligations --check` lists anything, and while code other than the generated fallback lines still
reaches the original (`routes.Original`, `ToOriginal` in another form, `app/original` imported by a
handler). Then, on a copy, it writes the plain Laravel Go `main.go`, removes `original/`,
`routes/original.go` and every fallback line, runs gofmt, `go vet` and `go test`, builds, and
replays the lifted binary with the original's entry point (`artisan`) moved away; only when all of
that passes does it replace `go/app`.

## What the framework does differently, and what the front door does about it

| Difference | What the front door does |
| --- | --- |
| Laravel Go reads `.env` from the module root above the working directory, and the names are Laravel's with other values (`LOG_CHANNEL=stack` is refused) | `Options.Env` is this app's own `.env` (`bootstrap.Root`: the folder above `bin/`); `BasePath` too, so Laravel Go never serves the PHP app's `public/` |
| Laravel Go adds `X-Frame-Options`, `X-Content-Type-Options`, a host check (400 outside `local`) and `Vary: Origin` | `SecurityHeaders`, `TrustHosts` and `HandleCORS` are removed: port the original's CORS by hand |
| every answer carries `X-Request-Id` | `bootstrap.Serve` drops it |
| JSON: Laravel's `JsonResponse` escapes `/` and non-ASCII; HTTP exceptions are pretty-printed; validation messages follow Laravel's wording | the port writes them (the demo's `conduit` package) |
| bcrypt: PHP writes `$2y$`, Go's `x/crypto` `$2a$` | the port writes `$2y$` |
| an app's own fallback under a prefix replaces Laravel Go's | the generated `api.go` ends with the fallback to the original |

Not handled: an `OPTIONS` request for a path Laravel Go knows is answered by Laravel Go (200 with
`Allow`); routes in the `web` group get Laravel Go's session cookie and CSRF check, which the
original's `web` group has too but with other cookie names and values; queues, scheduled tasks and
broadcasting are not proxied (only HTTP is).

## The demo

[demo/real-world/laravel-go](../demo/real-world/laravel-go/README.md) ports
[realworld-laravel-layered-architecture](https://github.com/yukicountry/realworld-laravel-layered-architecture)
(Laravel 11, MIT): 21 routes plus `/up`, recorded as 58 requests with the SQLite database dumped after
each, ported to Laravel Go until the replay is identical at 0% fallback, then lifted. Its `check.sh`
does all of it from a fresh clone in about half a minute. The benchmark and its caveats are in the
demo's README.
