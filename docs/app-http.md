# Whole-app HTTP tools

This guide covers the offline and live HTTP verification commands under `go-anything app`:

- `app capture` (`app_capture`) — trace traffic to one running loopback HTTP server without a second build.
- `app inspect` (`app_inspect`) — filter and summarize offline captures without contacting any server.
- `app shadow` (`app_shadow`) — compare live traffic against a candidate build, with optional path-prefix and deterministic read-only sampling.
- `app shadow-replay` (`app_shadow_replay`) — check requests and replay recorded dependency replies through an isolated adapter.
- `app client-check` (`app_client_check`) — offline conformance plans and dual-capture checks for HTTP/SDK client ports.
- `app replay --case` (`app_replay`) — filtered replay with explicit `selection` counts and duplicate JSON member preservation.

## Capture HTTP traffic from one server (`app capture`)

Point `app capture` at one running local HTTP/1.x server on a loopback `IP:PORT`:

```sh
go-anything app capture --upstream 127.0.0.1:3000 --listen 8080 --out trace-01
go-anything app capture --upstream 127.0.0.1:3000 --listen 8080 --out sample-01 --requests 2 --save-cases
```

- **Metadata-only default**: `<out>/trace.jsonl` stores only fixed metadata (`index`, method category `GET`/`POST`/`PUT`/`DELETE`/`PATCH`/`HEAD`/`OPTIONS`/`OTHER`, `status`, `request_bytes`, `response_bytes`, `elapsed_ms`, `result`, and `case` when saved). URLs, headers, and bodies are omitted.
- **New private directory**: `--out` must not already exist. It is created with mode `0700` on Unix and a `.gitignore` containing `*`.
- **`--save-cases` (synthetic data only)**: writes plaintext replay cases to `<out>/go/app-cases/http/capture-NNNNNNNNNN.{toml,body}` and `<out>/go/app-cases/go-anything.json`, using atomic body-before-TOML renames so interrupted runs cannot produce status-only cases. Requests with credential markers, non-UTF-8/compressed/upgrade payloads, unsupported methods, or response header wildcards are skipped with an explicit reason (`sensitive`, `opaque_payload`, `unsupported_method`, `ambiguous_header`).
- Replay saved cases with:

```sh
go-anything app replay sample-01 --build "node /absolute/path/to/server.js"
```

- Exits 1 when any upstream error or skipped case occurred.

## Inspect a capture offline (`app inspect`)

Inspect `trace.jsonl` offline without running either server:

```sh
go-anything app inspect trace-01
go-anything app inspect trace-01 --method GET --status 404 --min-ms 10 --limit 5 --json
go-anything app inspect trace-01 --limit 0
go-anything app inspect sample-01 --show-case 2 --json
```

- Strict validation rejects unknown JSON fields, overlong trace lines (> 4 KiB), symlinks inside the capture directory, forged case names, and saved fixtures that disagree with `trace.jsonl`.
- Status histograms, outcome counts, and `slowest_ms` cover the full filtered selection even when `--limit` truncates printed rows.
- `--show-case N` (mutually exclusive with filters) is required to read and print the saved plaintext TOML and response body of exchange `N`.

## Shadow live traffic with scope and sampling (`app shadow`)

```sh
go-anything app shadow . --build ./server-go --path-prefix /catalog --sample-every 20 --requests 1000 --json
```

- Setting `--path-prefix` or `--sample-every` restricts build comparisons to read methods (`GET`, `HEAD`, `OPTIONS`).
- `--path-prefix` matches whole raw path segments (excluding query strings), so `/catalog` matches `/catalog` and `/catalog/items` but not `/catalogue`.
- `--sample-every N` selects every `N`th eligible request, starting with `N`.
- Outcome JSON reports separate counters: `requests`, `eligible`, `selected`, `compared`, `matched`, `original_errors`, and `build_errors`.
- Exits 1 if `compared == 0` or any mismatch occurred.

## Replay recorded dependency replies (`app shadow-replay`)

When downstream dependencies are non-deterministic or side-effecting, record each call once and verify the port's requests before disclosing the recorded reply. See [shadow-replay.md](shadow-replay.md) for the full adapter protocol and producer API.

```sh
go-anything app shadow-replay --inputs demo.jsonl --expected 2 --build 'python3 -I adapter.py'
```

## Check HTTP/SDK client ports (`app client-check`)

Emit deterministic offline conformance plans or verify separate original and candidate observation files against each suite's oracle:

```sh
go-anything app client-check retry > plan.json
go-anything app client-check retry --original original.json --candidate candidate.json
go-anything app client-check transport --local
```

Supported suites: `sse`, `retry`, `cancel`, `schema`, `credentials`, `memory`, `transport`. Both captures must be separate files within 1 MiB with unique JSON keys, and both must independently satisfy the oracle.

## Filtered replay selection and duplicate JSON members (`app replay --case`)

- Running `app replay --case <name>` includes `"selection": {"kind": "cases", "selected": 1, "available": N}` in the JSON outcome, prints `Selected 1 of N cases (--case).` in terminal and Markdown reports, and writes `All selected comparisons match.` instead of `Every case matches.` when all selected cases pass.
- JSON normalization (`--normalize key-order`) and structural diffing reject duplicate JSON object keys (including Unicode-escaped duplicates such as `\u0061`) rather than silently dropping earlier members, preserving duplicate members for exact comparison.
