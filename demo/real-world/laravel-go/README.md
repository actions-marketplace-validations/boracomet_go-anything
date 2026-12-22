# laravel-go

[realworld-laravel-layered-architecture](https://github.com/yukicountry/realworld-laravel-layered-architecture)
(MIT, commit `49fb3b2`, Laravel 11.9, PHP 8.2+) moved to the official Laravel Go framework
(`go.laravel.com` v0.2.0) route by route, every step checked against the running PHP app, then
lifted. It is a [RealWorld](https://github.com/gothinkster/realworld) ("Conduit") backend: users,
JWT login, profiles and follows, articles with tags, favorites and comments, 21 routes in
`routes/api.php` plus Laravel's `/up`. How the path works: [docs/laravel.md](../../../docs/laravel.md).

| Folder or file | What it is |
| --- | --- |
| `go/app` | the Laravel Go app, as it stands before the lift: `handlers/` (one package per controller), `conduit/` (what they share), `routes/`, `bootstrap/`, and the front door's `original/` |
| `go/app-cases` | what `app record --http` recorded from the PHP app: 58 requests, each with the SQLite dump after it |
| `go/OBLIGATIONS.json`, `go/DECISIONS.md`, `go/obligations-*.toml` | the obligations ledger, and the waivers, attestations and one case binding the lift needed |
| `inputs.jsonl` | the 58 requests given to `app record --inputs` |
| `seed.sql` | the state every recorded request starts from: three users, three articles, comments, a favorite, a follow |
| `sqlite.patch` | four `(bool)` casts: the app targets PostgreSQL (see below) |
| `check.sh` | the whole demo from a fresh clone; `BENCH=1` adds the benchmark |
| `bench/` | `bench.sh` (requests per second, both servers) and `inprocess.php` (Laravel's kernel in process); `go/app/bench` times the Go handlers in process |
| `LICENSE-realworld-laravel`, `LICENSE-laravel-framework` | the original's MIT licence (the port is derived from its code) and Laravel's (the `/up` page is its view) |

The PHP app is not copied here: this folder is laid out as the `go/` folder of a clone of it.

## The results

`check.sh` on 2026-12-04 (macOS 27 arm64, Apple M2 Pro, PHP 8.4.26, Go 1.27.4, a fresh clone)
printed (the work folder's path left out):

```
laravel-go demo at 49fb3b2c902475373dc4251a664af1962efe9c90:
  1. PHP app: 58/58 cases passed
  2. fresh Laravel Go front door: 58/58 cases passed, Fallback rate: 100.0% (58/58)
  3. ported front door: 58/58 cases passed, Fallback rate: 0.0% (0/58)
  4. obligations: Standing of the original's obligations (PHP): nothing blocks `app lift`.
  5. lift: 58/58 cases pass against the lifted binary with the original hidden (moved away for the run: artisan); 0 cases fell back to the original
```

Each case compares the status, the headers that matter, the body, and the whole SQLite database
after the request (`sqlite3 database/database.sqlite .dump`), so a port that answered the same JSON
and wrote a different row would fail. It took 33 seconds. The dump leaves out three lines that only
some versions of `sqlite3` print (`PRAGMA writable_schema=ON` and `=OFF`, and the `CREATE TABLE` of
`sqlite_sequence`): with them, the recording made on macOS passed nowhere but there.

### Route by route

The routes were ported in four steps; at each step the PHP app answered every request not ported
yet, both apps writing the same SQLite file, and the replay passed 58/58:

| Ported | Routes in Go | Fallback rate |
| --- | ---: | ---: |
| nothing (`app front-door --laravel-go`) | 0/22 | 100.0% (58/58) |
| `/up`, `/api/health`, `/api/tags` | 3/22 | 91.4% (53/58) |
| and the reads: articles, feed, an article, comments, profiles | 8/22 | 53.4% (31/58) |
| and users: register, login, current user, settings | 12/22 | 32.8% (19/58) |
| and the writes: articles, favorites, comments, follows | 21/22 | 1.7% (1/58) |
| and Laravel's 404 for an unknown `/api` path | 22/22 | 0.0% (0/58) |

(The 22nd "route" is the unknown path `GET /api/nope`.) `app lift` on the first step's app was
refused: `53 of 58 cases still fall back to the original (...): port their routes to go/app/routes`.

### Benchmark

`bench/bench.sh`, three runs on 2026-12-04, Apple M2 Pro (12 cores, 32 GB), macOS 27, PHP 8.4.26
with opcache, Go 1.27.4, the same seeded SQLite file. Other work kept the machine's load average
between 12 and 25 during the runs; the medians of the three runs:

| Request | PHP, `php -S`, 1 worker | PHP, `php -S`, 8 workers | Laravel Go | Laravel Go / PHP 8 workers |
| --- | ---: | ---: | ---: | ---: |
| `GET /api/articles` (3 articles, tags, authors) | 251 req/s | 1,317 req/s | 3,173 req/s | 2.4x |
| `GET /api/articles/{slug}` | 298 req/s | 1,411 req/s | 9,233 req/s | 6.5x |
| `GET /api/tags` | 342 req/s | 1,623 req/s | 20,907 req/s | 12.9x |

ApacheBench, 4,000 requests, 8 at a time, a new connection for each (PHP's built-in server closes
every connection, so keep-alive would favor Go). Each PHP request boots Laravel again, as PHP-FPM
does; Laravel Octane, which keeps it booted, was not measured, nor was PHP-FPM behind a web server.
In process, with no network (Laravel's HTTP kernel handling a built request in a loop, against
`ServeHTTP` of the Laravel Go app in a Go benchmark):

| Request | Laravel (PHP) | Laravel Go | |
| --- | ---: | ---: | ---: |
| `GET /api/articles` | 779 µs | 279 µs | 2.8x |
| `GET /api/articles/{slug}` | 474 µs | 143 µs | 3.3x |
| `GET /api/tags` | 246 µs | 38.5 µs | 6.4x |

## How it was made

```sh
git clone https://github.com/yukicountry/realworld-laravel-layered-architecture app && cd app
git checkout 49fb3b2 && composer install && git apply sqlite.patch   # and the .env check.sh writes
php artisan migrate && sqlite3 database/database.sqlite < seed.sql && cp database/database.sqlite database/seeded.sqlite
go-anything analyze --whole-app .
go-anything app record . --http --no-traps --inputs inputs.jsonl \
  --db-reset "cp database/seeded.sqlite database/database.sqlite" \
  --db-dump "sqlite3 database/database.sqlite .dump | grep -v -e writable_schema -e 'EXISTS sqlite_sequence'" \
  --normalize timestamps \
  --normalize 'jwt=eyJ[A-Za-z0-9_-]+\.eyJ[A-Za-z0-9_-]+\.[A-Za-z0-9_-]+' \
  --normalize 'uuid7=0(?:19[2-9a-f]|1[a-f][0-9a-f])[0-9a-f]{4}-[0-9a-f]{4}-7[0-9a-f]{3}-[0-9a-f]{4}-[0-9a-f]{12}' \
  -- php artisan serve --port '{port}'
go-anything obligations . --write
go-anything app front-door . --laravel-go
# port routes in go/app, then: (cd go/app && go build -o bin/artisan .) && go-anything app replay . --build go/app/bin/artisan
go-anything obligations waive ... / attest ... (see go/DECISIONS.md)
go-anything app lift .
```

- The requests send `Accept: application/json`, so Laravel answers errors as JSON. They carry JWTs
  for the three seeded users, signed with the demo's test `APP_KEY` and valid until 2100.
- The normalizers: `timestamps` for the times the app writes; `jwt` for the tokens it returns (each
  has its own expiry); `uuid7` for the ids it makes (their first digits are the time). The seeded
  ids are UUIDv7s from 2024 (`0191...`), which the pattern leaves alone, so a wrong author id in a
  row would show.
- `--no-traps`: the requests are the inputs; the semantic traps are for CLIs and functions.

## What the port had to carry

Each of these was a difference the replay showed, or one that reading the PHP made clear:

- **The bugs.** `?tag=` and `?favorited=` answer 500: the query builder writes `order by "slug"`
  after a join with a second `slug` column, which SQLite refuses as ambiguous. The port runs the same
  SQL and answers the same 500. An update without `tagList` deletes the article's tags: the
  repository loads tags with `where('slug')` and no value, so it always starts from none, and saving
  writes none back. The port keeps that too, and the replay's database dump checks it.
- **PHP's JSON.** Laravel's `JsonResponse` writes `\/` for `/` and `ü` for `ü`; an
  `HttpException` renders pretty-printed with neither escape; a validation error is
  `{"message": "<first> (and N more errors)", "errors": {...}}` with Laravel's wording, attributes in
  snake case with spaces (`article.tag list`).
- **Laravel's middleware.** `TrimStrings` and `ConvertEmptyStringsToNull` reach into the JSON body
  (an empty username is null, so it is "required", not "must be a string"); the CORS middleware sends
  an empty `Access-Control-Allow-Origin` on every `/api` answer (`CORS_ALLOWED_ORIGINS` unset); every
  answer has `Cache-Control: no-cache, private`; a 401 has an empty `WWW-Authenticate`.
- **The rest of the PHP.** `htmlspecialchars` on article bodies, not on comments or titles; bcrypt
  hashes written `$2y$`; firebase/php-jwt's checks (three segments, an HS256 header, `exp`, `nbf`),
  with the key being the `APP_KEY` string itself; Carbon's `2024-09-12T08:00:00.000000Z`; a deleted
  article or comment that was never there answers `[]`; a policy that does not find its article lets
  the request through to the 404 of the service.
- **Laravel Go's defaults.** Its security headers, host check, `Vary: Origin` and `X-Request-Id`
  are not the PHP app's: the generated front door removes them (docs/laravel.md).

## Why the SQLite patch

The app was written for PostgreSQL, whose driver returns `true`/`false` for its
`CASE ... THEN FALSE ELSE TRUE END` columns; SQLite returns 0 and 1, and the app's read models take
`bool` under `strict_types`, so every article and profile read is a `TypeError` on SQLite.
`sqlite.patch` casts those four reads with `(bool)`, nothing else. PostgreSQL is not installed on
the machine the demo was made on; with it, the patch is not needed and Laravel Go's `postgres`
driver is already in the generated options.

## What is not covered

- Only what the 58 requests exercise is compared. The token a login returns is checked for its
  shape only (the `jwt` normalizer), not used for a later request; the seeded tokens are.
- `GET /up` renders Laravel's page with the time it took; the time is a wildcard.
- One person's decisions are in `go/DECISIONS.md`: the 124 `env()` reads of Laravel's config files
  and the skeleton's `inspire` command are waived; so are the app's 12 static factories and policy
  functions that `obligations` lists as PHP exports (ADR-004): exports block an app's lift as they
  do a library's, and these are reached only through the recorded routes. The families are attested.
