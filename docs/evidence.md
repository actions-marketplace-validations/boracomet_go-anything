# Evidence commands

These commands turn saved port artifacts into CI reports, offline comparisons, mutation checks,
whole-app summaries, next-step guidance, and Go-specific porting advice. Every command runs locally
and offline with no external assets or services, and none of the reporting commands forward raw
recorded inputs.

## 1. JUnit XML for CI (`gate --junit`, `gate --junit-from`)

Emit a JUnit `<testsuite>` containing only check names and pass/fail outcomes — never check details,
fix hints, notes, absolute paths, or recorded inputs:

```bash
# Run gate and write JUnit XML alongside normal output
go-anything gate --junit reports/gate.xml go/myunit-go

# Convert a saved `gate --json` file to JUnit XML without rerunning gate
go-anything gate --json go/myunit-go > gate.json
go-anything gate --junit-from gate.json > reports/gate.xml
```

`--junit-from` validates the saved JSON schema (`go-anything/gate@1`), stamp, check names, verdict
consistency, required checks, and behavior counts before emitting XML, and never echoes raw payload
bytes in parse errors.

**MCP tool:** `gate` accepts `junit` (`--junit <file>`).

## 2. Offline benchmark comparison (`bench --compare`)

Compare two saved `bench --json` reports by function without running either program:

```bash
go-anything bench --json go/myunit-go > before.json
# ... optimize port ...
go-anything bench --json go/myunit-go > after.json
go-anything bench --compare before.json after.json
go-anything bench --compare before.json after.json --json
```

Each function is compared on Go execution time independently of speedup (speedup can stay flat when
both sides regress). Rows are classified as `compared`, `added`, `removed`, `failing`,
`cases_changed`, `no_cases`, or `invalid_time`; only matching, non-failing, valid positive timings
receive a `change_pct`.

**MCP tool:** `bench` accepts `compare: ["before.json", "after.json"]`.

## 3. Mutation testing (`mutate`)

Plant small deliberate AST changes into a temporary copy of `port/*.go` using `go/ast`, build each
mutant, and replay the recording against it:

```bash
go-anything mutate go/myunit-go
go-anything mutate --limit 20 --seed 42 --timeout 60 --json go/myunit-go
```

- **Mutations:** comparison and logical operators (`<`/`<=`, `==`/`!=`, `&&`/`||`), off-by-one
  integer and `+/-`/`++`/`--` edits, unary/condition negation, boolean/float/string constants, and
  dropped early `return` statements.
- **Safety:** refuses to start unless the unchanged port builds and passes `diff`; executes solely
  in a temporary copy and never modifies the user's port files.
- **Bounds and determinism:** capped by `--limit` (1–64, default 20) and `--timeout` (seconds,
  default 60), deterministic for a given `--seed` (default 1).
- **Output:** reports `killed`, `survived`, `invalid` (compile error), and `inconclusive` with
  `file:line`, exits `1` when any mutation survives, and saves `.go-anything/last-mutate.json` when
  the port version did not change during the run.

**MCP tool:** `mutate` (`module`, `limit`, `seed`, `timeout`, `node_args`).

## 4. Saved evidence summary and next step (`confidence`, `next`)

Inspect saved evidence for a port module without building or running it, and diagnose one concrete
next step:

```bash
go-anything confidence go/myunit-go
go-anything confidence --json go/myunit-go
go-anything next go/myunit-go
go-anything next --json .
```

- Summarizes recording freshness (`fresh`, `stale`, `tampered`, `unverified`, `dropped`, `absent`),
  last `diff`, last `gate`, last `mutate`, fallback rate (kept/missing exports), and `shadow`
  presence.
- **No invented score:** reports only factual artifact statuses and counts.
- `next <module|repo>` returns one concrete action as an argument vector (`argv`) or sets
  `review_required: true` when a person must inspect failures, surviving mutants, or cut-over.

**MCP tools:** `confidence` (`module`), `next` (`target`).

## 5. Whole-app evidence report (`app report`)

Build one self-contained printable HTML (or `--json`) evidence report across every unit discovered
by `internal/portmap`:

```bash
go-anything app report --out evidence.html .
go-anything app report --json .
```

Includes for every unit: recorded cases, matched count, accepted differences (`known-diffs.jsonl`),
dropped cases, stale recordings, gate result and date, mutation status, fallback rate, enabled
state, plus repo-wide unmet obligations (`obligations --check`), everything that has no evidence
(including unported units and broken manifests), and concrete rollback steps (`disable`,
`GO_ANYTHING_MODE=old`, `GO_ANYTHING_UNIT_<NAME>=original`, `log`).

- Zero external assets (inline CSS only, light/dark `prefers-color-scheme`, and `@media print`).
- All strings escaped with `html/template`; no raw recorded inputs included.
- Missing or stale evidence is always listed as missing/stale, never as a pass.

**MCP tool:** `app_report` (`repo`).

## 6. Offline Go porting pitfalls (`explain`)

Print offline guidance on common Go mistakes made when porting code, each with concrete things to
test:

```bash
go-anything explain
go-anything explain slice-aliasing
go-anything explain --json typed-nil
```

Topics: `shadowed-err`, `typed-nil`, `map-order`, `integer-wrap`, `goroutine-races`,
`slice-aliasing`, `defer-in-loops`, `bytes-vs-runes`, `time-zones`, and `float-formatting`.

**MCP tool:** `explain` (`topic`, optional).

## 7. One screen about a port module (`brief`)

For someone who comes to a port module they did not bridge:

```bash
go-anything brief go/myunit-go
```

It prints the unit and its files, every export with its signature in the original and in `port/`, what
stays in the original and why, the batches, how results are compared, the recorded cases and errors per
function (the lines `cases` prints), whether the recording still describes the original (`up to date`,
`stale`, `altered`, or `unknown` when that cannot be checked), the last `diff` and whether it was of this
version of the port, and the stubs left, counted as `gate`'s `ported` check counts them. It reads only.

There is no MCP tool: `cases`, `confidence` and `report` give an agent the same facts as data.
