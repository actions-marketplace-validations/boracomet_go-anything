# A Laravel app to Laravel Go

Use this when the user wants a Laravel (PHP) application moved to the official Laravel Go
framework (`go.laravel.com`). The PHP app keeps answering whatever is not ported; every step is
checked against what it recorded. The full reference is `docs/laravel.md` in the go-anything
repository; a worked example is `demo/real-world/laravel-go`.

Laravel Go is beta (built against v0.2.0). Never guess its API from Laravel PHP: read the docs in
the module (`$(go env GOMODCACHE)/go.laravel.com@v0.2.0/docs/*.md`), and the `AGENTS.md` that the
front door writes in `go/app`.

Laravel Go has its own agent skills (writing, testing and upgrading Laravel Go apps, among others)
in the `.agents/skills` folder of [github.com/laravel/go](https://github.com/laravel/go/tree/0.x/.agents/skills).
`go-anything setup` run in a Laravel app points to them and installs none: suggest them to the
user once the Go app grows past the front door, and read them as Laravel Go's guidance on its own
API, not as go-anything's steps.

## 1. Plan and record

```sh
go-anything analyze --whole-app .      # the Framework table: what goes where, what Laravel Go lacks
```

Put the decisions of the plan to the user, one at a time: above all each part with no Laravel Go
counterpart (Blade, Sanctum, Livewire, ...): rewrite it, or keep it in PHP behind the front door.

Record the PHP app as a server. Work on a copy and a test database. Send `Accept: application/json`
if the clients do (Laravel then answers errors as JSON). Reset the database before each start and
dump it after each request, so writes are compared too:

```sh
go-anything app record . --http --inputs requests.jsonl \
  --db-reset "cp database/seeded.sqlite database/database.sqlite" \
  --db-dump "sqlite3 database/database.sqlite .dump" --normalize timestamps \
  -- php artisan serve --port '{port}'
go-anything app replay .                 # the PHP app must pass 100%
go-anything obligations . --write        # every route, artisan command, env() read
```

Requests run in name order against one server start: name them `001-...`, `002-...`. A value the
app makes fresh (ids, tokens, times) becomes `[..]` when it differs between the two recording runs;
one that only differs over time (a UUIDv7's first digits, a JWT's expiry) needs a
`--normalize name=regex`, written narrowly so fixed seed values stay compared.

## 2. The front door

```sh
go-anything app front-door . --laravel-go
```

`go/app` is now a Laravel Go app (`module app`) answering 100% of the recorded cases at 100%
fallback. `routes/api.go` and `routes/web.go` list, in comments, the routes still to port.

## 3. Port one route at a time

1. Read the controller action, its form request, its middleware and what they call.
2. Write the handler in `go/app/handlers/<resource>/` (`func(*web.Request) *web.Response`) and the
   middleware as `web.MiddlewareFunc`. Answer what the PHP app answers: status, the headers it sends
   (`Cache-Control: no-cache, private`, CORS), the body byte for byte (Laravel's JSON escapes `/`
   and non-ASCII; HTTP exceptions are pretty-printed; validation errors have Laravel's wording), and
   the same rows in the database.
3. Register it in `routes/api.go` (paths without `/api`) or `routes/web.go`, and delete its comment
   line.
4. `(cd go/app && go build -o bin/<binary> .)` and
   `go-anything app replay . --build go/app/bin/<binary>`: every case must pass, and the route must
   leave the "still falling back" list. `--case <name>` reruns one case.

Keep the original's bugs: a 1:1 port answers what the original answers, and the replay shows it.
When every route of `routes/api.php` is ported, replace the `ToOriginal(route, cfg)` line at the end
of `routes/api.go` with a fallback of your own (the original's 404 for unknown `/api` paths). Do not
touch `routes/original.go`, the other `ToOriginal` line or `main.go`: `app lift` removes them.

## 4. Lift

```sh
go-anything obligations . --check        # what still blocks the lift
go-anything app lift .
```

Waivers and attestations are the user's to decide: show them what `--check` lists and ask, then run
`obligations waive` or `obligations attest` with their reason. `app lift` refuses while any case
fails or falls back; when it lifts, the binary is replayed with `artisan` moved away. Report the
fallback rate at each step and what was measured, never more.
