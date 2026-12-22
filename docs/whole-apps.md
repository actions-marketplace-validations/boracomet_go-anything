# Port a whole app

Port a whole CLI, server or library, unit by unit, until it is pure Go. Back to the
[README](../README.md). What each command does today and what was run to check it is in
[STATUS](STATUS.md); the unit loop is in [How it works](how-it-works.md). Every command and flag
below was read from `--help` in this tree; `go-anything app <command> --help` shows the same text.

## Check a rewrite in any language

`app record` and `app replay` only run programs: the recording is what the original did from the
outside (arguments, stdin, files, HTTP, what left the process), and `app replay --build
"<command>"` runs any build against it. A rewrite in Go, or by hand, is checked the same way:

```sh
go-anything app record . -- java -jar app.jar    # what the original does
go-anything app replay . --build "./app-go"      # does the rewrite do the same?
```

The app is a black box: `app record` needs the command that runs the original, not its source.

## Record and replay a CLI

```sh
go-anything app record . -- python3 cli.py       # record what the original does
go-anything app replay .                          # the original must pass 100%
go-anything app replay . --build "./mybin"        # and so must the rewrite
```

- `app record` runs the original on the examples in its own docs (`$ tool ...` lines in its
  Markdown and shell files), the `--inputs` JSONL lines and the semantic traps, twice each, and
  stores what each run did as trycmd files in `go/app-cases/`: the exit code, stdout, stderr, the
  files it wrote and removed. What differs between the two runs becomes a `[..]` wildcard (or `...`
  for a different number of lines); `--normalize` names what changes on purpose.
- `--inputs FILE` reads extra cases as JSONL: `{"name", "args": [...], "stdin", "env": {...},
  "files": {path: text}, "remove": [paths]}`. `remove` deletes paths from the `--fresh` copy before
  the case runs. `--no-traps` leaves out the semantic-trap cases (non-ASCII, negative division,
  overflow, float extremes, map order, by default on).
- `--fresh PATH` (repeatable) snapshots a file or folder of the repository into `files/` and copies
  it into a fresh working directory before every case, so a case that writes `data/x.json` starts
  from the snapshot, not from the previous case's leftovers. `--no-fresh` clears the list and
  removes the saved snapshot.
- `--normalize timestamps|uuids|key-order` or `--normalize name=regex` adds normalizers, saved with
  the cases. `--timeout SECONDS` (30 by default) is how long a run may take.
- A case is `<case>.toml` (argv, env, exit code, files), with `.stdin`, `.stdout`, `.stderr`,
  `.in/` (files in), `.out/` (files written), `.removed` (paths the case deleted) and `.effects`
  (what reached the `--effects` sinks) beside it.
- `go/app-cases/go-anything.cases.json` is what `app record` wrote for each case: a digest of the
  case's files, the fields whose `[..]` and `...` lines are the recording's own wildcards, and the
  runtime the original ran as. `go/app-cases/go-anything.json` holds how to run the original and how
  its output is compared, and is read by `app replay` on every run.
- `app replay` runs any build against the cases, prints `passed/total`, writes
  `go/app-cases/replay-report.md` with a diff per failing case, and exits 1 on any mismatch. The
  report has no timings or temporary paths: two replays of the same build write the same file.
- `app replay --case NAME` reruns one case by the name the report gives it, the fast repeatable
  loop for fixing a mismatch. `--redact` writes the report and prints mismatches as shapes only (no
  outputs or arguments), for a report you can share. `--build` names the command line of the build
  to test (the original when omitted); `--timeout` overrides the saved one.

**Gating a Go port written by hand.** When the port is a Go module at `go/` that `bridge` did not make
(no `go-anything.json` in it, no front door at `go/app`), `gate` on the repository checks it whole:

```sh
go build -C go -o ../app-go ./cmd/app
go-anything gate . --build "./app-go"
```

It runs gofmt, go vet, staticcheck, go test, `go.sum`, `go mod verify`, the `unsafe`, stub and tests
checks, then `app replay` of every recorded case against the build, and `obligations --check` when the
repository keeps obligations under `go/`. A full `app replay . --build …` that passes saves its command
in `go/.go-anything/app-replay-build.json`, and `gate .` without `--build` uses it. `gate` runs the
command and does not build it; it warns when the file it names is older than the port's source.

## Side effects: email, webhooks and databases

A rewrite can answer with the same JSON and still send an email twice or write different rows.
`app record` can record what leaves the process too, per case, and `app replay` compares it:

```sh
go-anything app record . --effects http,smtp --effect-env WEBHOOK_URL=http-url \
  --db-reset "sh scripts/reset-db.sh" --db-dump "sqlite3 app.db .dump" -- python3 app.py
```

- **`--effects http`** runs a local HTTP sink and records each request as method, URL, content type
  and body. **`--effects smtp`** runs a local mail server and records sender, recipients and the
  message; **`--effects smtp-raw`** records the raw, unparsed MIME `DATA` instead. Pass both
  (`--effects smtp,smtp-raw`) to store each case both ways. The flags are comma-separated or
  repeated and are saved with the cases.
  The HTTP sink answers a request it cannot take whole without recording it: 431 when the request line
  and headers pass 256 KiB, 413 when the body passes 16 MiB, and 400 when a chunked body or a
  `Content-Length` is malformed or cut short.
- **`--effect-env VAR=KIND`** points one of the app's own settings at a sink: `http-url`,
  `smtp-host`, `smtp-port` or `smtp-url`. Repeatable.
- **`--effect-response 'METHOD /path=STATUS [BODY|@FILE]'`** (repeatable) makes the HTTP sink answer
  matching requests with that status and body instead of its default; the first rule that matches
  wins, `*` is a wildcard, and giving the flag again replaces the saved rules.
- **`--db-reset` and `--db-dump`** are shell commands: reset puts the database in a known state
  before each case (each server start), and dump prints its state after each case (each request,
  for servers), recorded with the effects. A `--db-dump` that fails, or prints more than 64 MiB,
  makes `app record` fail.
- **`--dumped data/app.db`** (CLIs, repeatable, with `--db-dump`) compares a SQLite file the cases
  write by what the dump prints instead of by its bytes. Two SQLite versions write another header
  for the same rows, so without it a correct port with its own SQLite fails every case that writes.
  Replay still checks that the build wrote the file in the cases where the original did, and in no
  others; the `-wal`, `-shm` and `-journal` files next to it are not compared. `app record` also
  tries the dump on each file as it was before the case, and refuses the setting when the command
  never shows what changed (it prints something else, only a count, or only the time), and for a
  file that is not SQLite. Cases whose write it does not show are named, since nothing compares
  what they wrote. A table the command leaves out is not compared either: print them all. A case
  recorded without a dump is still compared byte for byte. `app replay` names the files it did not
  compare byte for byte, and `--no-dumped` clears the setting.
- What reached the sinks is stored as `<case>.effects` next to the case and compared like stdout:
  the count and order of effects matter, values that differed between the original's two runs
  become wildcards, and effects the original sends in varying order are compared in any order.
  The settings are saved with the cases, so replay starts the same sinks for every build.

## Servers

`--http` says the command starts a server; it takes its port from `PORT` or `{port}` in the
command (`--port` for one that always listens on the same port):

```sh
go-anything app record . --http -- node server.js
go-anything app replay .
go-anything app replay . --http --build "./server-go"
go-anything app front-door .
go-anything app wire . api --route 'GET /users/{id}' --route '*'
```

- Requests come from `curl` lines in the app's docs, from `--inputs` and from traps. Each run
  starts the server fresh and sends the requests in name order, so state between requests is kept.
- A server that keeps state in files gets a fresh copy for every start: `--fresh db.json` (a file
  or folder, repeatable) is snapshotted and copied into a new working directory each time the
  original, the front door or a build starts; `--arg db.json` is an argument every start gets after
  its command, so the Go binary is started as the original is. `--no-args` clears the saved server
  arguments.
- `--pace MS` waits that many milliseconds after each response, for work a server does after
  answering. `--ready-timeout SECONDS` gives a slow start longer, and `--ready "GET /health"` makes
  record and replay send that request until it answers 2xx, for a framework that opens its port
  before its routes work (both imply `--http`). `--port` fixes the port.
- Cases are `go/app-cases/http/<case>.toml` (the request, the status and the headers that matter)
  and `<case>.body` (the response body, with `[..]` where two runs differed).
- `app replay` of a server reports the fallback per route: the route of `go/OBLIGATIONS.json`
  (`obligations --write`) a request fits, the most literal one first, else the request itself; the
  report has the same table.
- `app replay --http` says the recording is a server's: the build is started once and sent every
  request; `--port` fixes its port.
- `app replay --case <name>` records the filtered scope in `selection` (`{"kind":"cases","selected":1,"available":N}`),
  prints `Selected 1 of N cases (--case).` in the terminal and report, and writes `All selected comparisons match.`
  rather than `Every case matches.` JSON key-order normalization and structural diffing preserve duplicate JSON
  object members instead of silently collapsing repeated keys.
- `--no-http` drops a saved server recording and records as a CLI again.

### Capture HTTP traffic from one server

You can start before you have a Go build. Point `app capture` at a running local HTTP/1.x server on
loopback. Each request is forwarded once; writes execute on the original, so use a disposable
environment.

```sh
go-anything app capture --upstream 127.0.0.1:3000 --listen 8080 --out trace-01
go-anything app capture --upstream 127.0.0.1:3000 --listen 8080 --out sample-01 --requests 2 --save-cases
```

- By default `<out>/trace.jsonl` records only fixed metadata (index, method category, status, body
  sizes, elapsed milliseconds, outcome) with no URLs, headers or bodies.
- `--out` must be a new path; it gets owner-only permissions on Unix and a `.gitignore`.
- `--save-cases` writes plaintext replay cases to `<out>/go/app-cases/http/` (synthetic data only;
  requests containing credential markers, non-UTF-8/encoded/upgrade payloads, unsupported methods or
  wildcard header text are skipped). Replay them with `go-anything app replay sample-01 --build '<cmd>'`.

### Inspect a capture offline

Inspect a capture directory locally without starting either server:

```sh
go-anything app inspect trace-01 --method GET --status 404 --min-ms 10 --limit 5 --json
go-anything app inspect sample-01 --show-case 2 --json
```

Counts by status and outcome and `slowest_ms` cover the whole filtered selection even when `--limit`
caps printed rows. `--show-case N` is required to read and display one saved plaintext fixture.

### Shadow live traffic

`app shadow` puts a proxy in front of the original server and a build, always answering the client
from the original while comparing selected responses as shapes only:

```sh
go-anything app shadow . --build ./server-go --listen 8080
go-anything app shadow . --build ./server-go --path-prefix /catalog --sample-every 20 --requests 1000 --json
```

- Either `--path-prefix` or `--sample-every` restricts build comparisons to read methods (`GET`,
  `HEAD`, `OPTIONS`) and matches whole raw path segments (excluding query strings).
- Separate counters (`requests`, `eligible`, `selected`, `compared`, `matched`, `original_errors`,
  `build_errors`) distinguish total traffic from compared response pairs. A run with `compared == 0`
  or any mismatch exits 1.
- When a downstream dependency can return different answers across calls, use
  [app shadow-replay](shadow-replay.md) to verify requests before replaying recorded replies, and
  `app client-check` to test HTTP/SDK client ports offline. See [app-http.md](app-http.md) for the
  full reference.

## Move the entry point to Go

```sh
go-anything app front-door .                            # go/app: every command runs the original
go-anything app wire . textkit --command upper          # after textkit-go passes gate
# write the glue in go/app/units/textkit/textkit.go, then:
go-anything app wire . textkit                          # 100% again, lower fallback rate
```

- `app front-door` scaffolds `go/app` from the cases `app record` saved. For a CLI it is a Go
  program with a parser for the recorded commands and flags, where every command runs the original
  with the same argv, stdin and environment and passes its output and exit code through. For a
  server it starts the original on a port of its own and proxies every request no unit answers.
  Each fallback is counted (`GO_ANYTHING_FALLBACK_LOG`) and journaled
  (`GO_ANYTHING_FALLBACK_JOURNAL`), so replaying the fresh front door gives 100% passed at 100%
  fallback. It builds and replays to show it; `--no-check` only writes the files. It never
  overwrites `go/app`: the code is yours from then on. `--command` names the subcommands when it
  cannot infer them.
- `--laravel-go` makes a server's front door a Laravel Go application (`go.laravel.com`): its
  router answers the routes ported to Go and the original answers the rest; `app wire` does not
  apply, a route is ported as a handler in `go/app/handlers`. See [Laravel → Laravel Go](laravel.md).
- `--spring` makes a recorded Spring Boot server's front door a plain Go server on the standard
  library: the `http.ServeMux` of `go/app/routes/routes.go` answers the routes ported to Go and the
  original jar answers the rest; `app wire` does not apply, a route is a handler and a line in
  `routes/routes.go`. See [Spring → Go](spring.md).
- A library (nothing recorded, and `analyze --whole-app` finds no main and no server; or
  `--library`) gets `go/app` as a Go module for its public API: `go-anything.json` lists each unit
  with its exports (`api`), and `lib.go` names the units still only in the original. Its replay is
  0/0 cases with every export falling back; with no export found it says what to check instead.
- `app wire <repo> <unit>` runs `gate` on the unit's port module (`--skip-gate` if it just passed),
  makes `go/app` require it, writes `units/<unit>/<unit>.go` once for you or your agent to fill in
  (read the arguments or the request, call the port, answer what the original answers), routes the
  commands (`--command`) or a server's routes (`--route 'GET /users/{id}'`, `/path` for any method,
  `*` for everything else) to it, then builds and replays. `GO_ANYTHING_UNIT_<NAME>=original` sends a
  wired unit back to the original. Wire the app's own name as a command for argv that names no
  command (no arguments, unknown commands, usage errors).

## Check that both versions read each other's files

Every case of `app replay` starts from the same files, so no case reads what another build wrote.
`app handoff` does that, for a CLI whose data is in the folder the cases run in (`--fresh`):

```sh
go-anything app handoff .                                  # the original against itself: no difference
go-anything app handoff . --build go/app/bin/tcli          # both directions
```

- Each recorded case that writes runs in the original and in the build. The recorded cases then
  read what is left, with the other program: the build reads the original's files (a rollout one
  command at a time), and the original reads the build's files (a rollback). Exit code, standard
  output, standard error and what reaches the sinks of `--effects` must be what the original
  answers to its own files.
- Only pairs where the original's answer shows the write count: it answers the same case another
  way on the starting files. The output names the writes no recorded case reads back: nothing was
  checked for those.
- The original writes and reads twice, more than a second apart, so a clock is a wildcard here too,
  and a difference is reported only when it comes back in a second run from the start. One that
  does not come back is left out of the count and named.
- It exits 1 on a difference, or when the build does not exit as the original did on a write, and
  stops with an error when nothing was handed over. It uses at most 100 writes, 3,000 reads to find
  the pairs and 500 pairs, and says when it left some out.
- It finds only what the recorded cases can show. A port that cannot read a negative number is
  found when some case writes one: add it with `--inputs`. One write is followed by one read, so a
  longer history, two programs running at once, servers and data outside the folder are not
  covered. With `--db-reset` it refuses.

It is a command only: there is no MCP tool for it.

## Keep up with the original

The original keeps changing after the port starts. `app drift` checks both sides at once:

```sh
go-anything app drift .                                # the build is go/app, built with go build
go-anything app drift . --build ./mybin                # or any build
```

- It replays the original against `go/app-cases`: a case the original no longer matches changed
  upstream (record again, then port what changed).
- It lists the examples in the original's docs (shell lines for a CLI, curl lines for a server)
  that no case records yet (`app record` adds them).
- It replays the build (`--build`, `-- <command>`, or `go/app` built with `go build` when it has a
  `go.mod`): a case it no longer matches while the original still does is a port regression.

It writes `go/app-cases/drift-report.md`, leaves `replay-report.md` as it was, and exits 1 on any
change. After a change upstream: `app record` again, then port what changed until `app replay`
passes.

## Obligations: what the original offers

`obligations` lists what the original offers, read from its source: exports, commands, flags,
routes, environment variables and the places where it fails on purpose. A family that could not be
listed in full says so, and only exports are ever called complete: commands, flags, routes and
environment variables list what the detectors recognise, for a person to attest; a family no
detector reads is unknown, never none-found. Inventory only: the exit status is 0, except with
`--check`. `--write` writes the ledger to `go/OBLIGATIONS.json`; `--json` prints it (schema
`go-anything/obligations@1`); `--lang` picks the source language (`python`, `ts`), detected when
omitted. An executable script with no extension is read by its `#!` line.

When the repository does not say what the original is (an ignored `reference/` folder, a script
with no extension), `go/obligations-source.toml` says it, for `obligations`, `--check` and
`app lift` alike:

```toml
lang = "python"
entry = ["reference/src/src"]
commands = ["status", "commit"]          # optional
flags = ["--verbose", "commit --message"] # optional
```

`lang` forces the language. Each `entry` is read for its commands, flags, environment and error
paths even when ignored or extensionless, and the app counts as a CLI; its functions are not
exports. An entry where no command or flag is detected gets an unresolved site saying so, unless
`commands` or `flags` list what no detector can see; those become obligations with the file as
their detector. The file is read strictly and every fault is reported at once. `--check --lang X`
is accepted when the file says `lang = "X"`, and points to the file otherwise.

A repository that holds more than the app being ported (data scripts next to a published CLI) can
limit the ledger: `--package` (a name or a folder), `--include` and `--exclude` (gitignore-style
patterns), as for `analyze`. The ledger then says what it left out. `package`, `include` and
`exclude` in `go/obligations-source.toml` do the same for `obligations`, `--check`, `app lift` and the
summary `app record` prints; an option replaces the file's three, and `--check` takes only the scope
the file holds, since `app lift` reads the file:

```toml
package = ["tool"]
exclude = ["src/generated/"]
```

A file outside the scope is still read when a file inside it imports it, and so is a declared
`entry`. Without a scope everything is listed.

- `--evidence` links each obligation to the recorded cases that exercise it and lists the ones with
  no case, each with a candidate input (`--json`: schema `go-anything/evidence@1`; `--write` also
  writes `go/OBLIGATIONS.evidence.json`). Only recorded files are read and nothing runs.
- `--check` says what blocks `app lift` and how to unblock it, and exits 1 when anything does: an
  obligation no recorded case exercises that nobody waived, a family that is not complete and that
  nobody attested (or whose attestation no longer matches the ledger), an expected output file with
  a `...` line that matches any number of lines or that cannot be opened, and an entry of
  `go/obligations-fallbacks.jsonl` that no recorded case, no registry entry and no waiver covers. It
  is an error when `go/obligations-bindings.toml` or `go/obligations-decisions.toml` is invalid.
  With `--json` it prints the standing (schema `go-anything/standing@1`).
- `obligations waive <id>... --reason <why>` records that an obligation needs no recorded case, in
  an ADR in `go/DECISIONS.md` and an entry in `go/obligations-decisions.toml`. An item is an exact
  id or a pattern with `*`, expanded now into the ids that block today. It refuses (and writes
  nothing) an item that is not blocking, that is already waived, or that names a file that could not
  be opened, and a reason that is empty or on several lines.
- `obligations attest <family>... --reason <why>` attests a family the ledger cannot prove complete
  (export, command, flag, route, env or error-path). It writes an ADR and an entry that holds the
  state and a fingerprint of the family, so it stops holding when the ledger of that family changes.
  It refuses a family that is complete, one already attested with the current ledger, and an empty
  reason.
- `obligations fallbacks <journal>...` reads the fallback journals a front door wrote (run it with
  `GO_ANYTHING_FALLBACK_JOURNAL` set to a file) and sorts each distinct command line or request:
  refused by the original, already recorded, explained by the registry, or outside the registry.
  `--write` stores the entries outside the registry in `go/obligations-fallbacks.jsonl`; `--inputs
  FILE` writes the lines `app record --inputs` reads.

`obligations waive` and `obligations attest` record decisions that are a person's to make.

## Package

Once a port passes `gate`, `go-anything package <module>` lays it out the way the original's users
install code: an npm package for a TypeScript/JavaScript port, a wheel for a Python port. It writes
the files, builds the wheel for this machine when the module is built, and replays the recorded
cases through what it wrote; it never builds for another platform and never publishes. The flags
and the layout are in [Ship a port as a package](packaging.md).

## Saved settings (`go/app-cases/go-anything.json`)

`app record` saves its configuration in `go/app-cases/go-anything.json`, and `app replay` reads it
on every run. Editing the file by hand is supported, for example to remove a sticky setting.

| Flag | On re-record |
| --- | --- |
| `--name` | Replaces if passed; keeps saved otherwise |
| `-- <cmd>` | Replaces if passed; keeps saved otherwise |
| `--timeout` | Replaces if passed; keeps saved (30 by default) otherwise |
| `--normalize NAME` | Merges (appends new built-in normalizer names) |
| `--normalize NAME=REGEX` | Merges (inserts or updates by `NAME`) |
| `--http`, `--port`, `--arg`, `--pace`, `--ready-timeout`, `--ready` | Sticky once set; `--no-http` drops it and records as a CLI again |
| `--fresh` | Replaces if passed; `--no-fresh` clears it and removes the saved snapshot; keeps saved otherwise |
| `--effects`, `--effect-env`, `--effect-response`, `--db-reset`, `--db-dump` | Merges with saved sink and database settings; `--effect-response` replaces the saved rules |
| `--dumped` | Replaces if passed; `--no-dumped` clears it; keeps saved otherwise. Needs a `--db-dump` |
| `--float-tolerance` | Replaces if passed; above `1e-6` needs `--allow-large-tolerance`; `0` clears it |
| `--float-file` | Replaces if passed; keeps saved otherwise |

`app record` also writes `unordered` and `across_lines` (what the original's own two runs disagreed
on, which `replay` compares in any order or skips), and `recorded` (the generated case names, so the
next `app record` can remove stale cases).

## Not built yet

- **`app lift`**: `app --help` lists no `lift`; `obligations --check` already says what would block
  it. `internal/lift` exists, but no command is registered.
- **`app shadow`** (live traffic through a proxy): not a command. `app --help` lists `drift`,
  `front-door`, `record`, `replay` and `wire` only.
- **Wiring a library's units**: `app front-door` scaffolds a library's front door, but `app wire`
  refuses a library (the reference wires a library unit through its bindings and shadow drop-in,
  and replays each wired unit's recorded cases), and `app lift` only reports that no unit is wired.
- **`analyze --whole-app`**: `analyze --help` has no `--whole-app` flag.
- **A CLI front door in `package`**: `package` covers a port module, not a whole app.
