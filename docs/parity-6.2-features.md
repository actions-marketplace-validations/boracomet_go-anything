# Parity with rust-anything 6.2: user-visible features since 5.2.0

Source: upstream CHANGELOG from 5.2.0 to Unreleased, checked against upstream's `docs/tools.md`
(every MCP tool and parameter) and its CLI commands, compared with this repository's `docs/tools.md`
and `go-anything <command> --help`. Bug fixes are not listed. Status is `have`, `n/a` (with why) or
`missing` (with a size: S under a day, M a few days, L a week or more). A parameter that exists here
under another name (`crate` is `module`, `crates` is `modules`, `count` is `cases`) counts as have.
"This package" means the neon/extras branch; "other package" means built on another branch of the
same release and not on this one. Last checked from the 5.2.0 to Unreleased changelog and the tool
tables; the changelog's 749 entries were not each read, so a feature that adds no command, flag or
tool parameter may be missing from this table.

| Feature (upstream) | Status | Note |
| --- | --- | --- |
| `app capture`, `app inspect` (capture local HTTP traffic, inspect offline) | have | `app capture`, `app inspect` |
| `app shadow`, `app shadow-replay` (sampled live comparison, offline replay with recorded dependency replies) | have | `app shadow`, `app shadow-replay` |
| `app client-check` (offline client test plans) | have | |
| `app report` (printable evidence report) | have | |
| `gate --junit`, `--junit-from` | have | |
| `bench --compare` | have | |
| `mutate`, `confidence`, `next`, `explain` | have | `explain` covers Go porting pitfalls, not upstream's inputs/messages/values topics (those are in [inputs](inputs.md)) |
| `deps`, `security`, `skills` (lookups and checks) | have | this port's own offline versions |
| `coverage`, `boundaries` (which exports and input boundaries the recording covers) | other package | not on this branch |
| `profile --pprof`, `--strip-prefix` | have | this package: Pyroscope and Go pprof files, protobuf decoded by hand |
| `cases` (`--stats`, `--minimize [--write]`, `--json`) | have | this package. Sources (`from`) are counted only when a case carries one; this port's `record` does not tag cases, so `--minimize` drops exact duplicates only, never "same shape" cases |
| `contract` (`--check <sha256>`, `--json`) | have | this package. The Go-side run (`--check`) is covered by an existing diff path but was not run end to end here |
| `diff --all` (every mismatch, not the first 20) | have | this package |
| `docs/rollout.md`, `privacy.md`, `inputs.md` | have | this package |
| `analyze --package`, `--include`, `--exclude` (plan only part of a repository) | have | Adapted: only an explicit scope narrows the plan. Upstream also narrows a plain `analyze` to published code from package entry files (package.json `exports`/`main`/`bin`, tsconfig `paths`) and leaves out demo, docs and tool-config folders; this port does not, so a plan without flags is unchanged. `--package` takes a package name or folder; patterns are gitignore-style (no negation); the plan and the JSON `scope` say how many files were planned and what each reason left out |
| `app record --stderr`, `--error-bodies` (`exact` or `status-only` comparison of error output and of 4xx/5xx bodies, saved with the cases) | have | Saved in the recording's config, replaced when passed and kept otherwise; a setting for the other kind of app is not saved and says so. The replay does not yet add upstream's explanatory wording (`stderr (text, error message; exit code 2 matches)`, `1 case fails only on its error text`) |
| `bench --baseline` (time the original before there is a port, TS/JS) | have | this package. Nothing is built and no bench result is saved; other languages are refused with a message. Run end to end on a TS unit |
| `bench --batch-sweep <fn>`, `--batch-sizes` (time a batch function over batch sizes) | have | Adapted: TS/JS units only (the wrapper whose batch class the Node driver can run; other languages refuse, as `bridge --batch` already does for most). Times the original once per item against `new <Fn>Batch(items).run(...)` built inside the timing, in 5 paired trials per size; a size wins at 1.1x or more in 4 of 5, and the smallest sustained win is the smallest size from which every larger size tested also wins. Those thresholds are this port's choice, not copied from upstream. Items repeat when a size exceeds the recording; the pool is the recorded group of calls sharing the most other arguments. Default sizes are 1/2/5 multiples up to the recording (last 16 at most). A custom `<Fn>Index` is timed only as far as the generated class uses it |
| `bench --explain` (which dominates: original, port or the crossing) | have | Adapted: this bench times the port as its callers call it and not the port alone, so it cannot split work from crossing; per row it says faster, tie or slower, the batch and profiling advice, and that the split is not measured. `--json` gives `{rows, explain}` |
| `bench --counts`, `--instructions` (callgrind instruction counts of the Rust port) | n/a | valgrind/callgrind of a Rust binary; Go has `profile --pprof` and `go test -bench` instead |
| `diff --group <id>`, `--show N` (one distinct difference in full) | have | Prints one group's mismatches (5 by default); the verdict stays the whole diff's; not with `--all` |
| `diff --write-known-failures`, `--prune-known-failures`; `gate --accept-known-failures`, `--history` (known-failures.txt, gate progress) | have | Adapted. `known-failures.txt` keys a case by function and the hash `diff --redact` prints, as upstream. Stricter than upstream on one point: without `--accept-known-failures` gate ignores the list and any mismatch fails; with it the verdict reads `passed with N known failures` (`passed` false in JSON, `result` and `known_failures` say so; exit 0), never a clean pass, so `enable` and `app lift` refuse it. `diff` only reports the list and still exits 1 on a listed case. N is the entries added since the last passing gate (all of them when no baseline holds the list). Held-out is skipped while listed cases fail (a `--held-out-seed` then fails). History is in `.go-anything/progress.jsonl` (last 100 gates) |
| `gate --accept-missing-baseline` (fail when the tests baseline is gone although a gate passed) | missing | S. Not ported on purpose: gate here only notes it. `.go-anything/` is not committed, so 17 committed demo audit logs would make every fresh clone and CI gate fail |
| `fuzz --journal` (take inputs from a shadow journal, keep what the port gets wrong) | have | The TS/JS and Python shadow writes the journal (`GO_ANYTHING_SHADOW_JOURNAL`, function calls only); each call runs twice through the original and counts only when both answers agree. Kept cases carry no `from` (this port's cases have no such field). Class scenarios in a journal are refused |
| `fuzz --sandbox`, `--node-arg` | have | The original only is sandboxed; node arguments reach every round's original run |
| `shadow --sample`, `--until`, `--side-effects` (the shadow module compares a share of calls, stops on a date, keeps the port away from side-effect exports) | have | TS/JS and Python; other languages refuse the flags. A side-effect name that is no export or class is refused, and so is a past `--until`. They only bound the comparison in shadow mode (`GO_ANYTHING_MODE=new` still runs the port). The generated Python and TS shadow templates changed for this |
| `go --stop-on-repeat` | have | Needs `--agent`; keyed on port source, built library, recording and mismatches; stage stays `mismatch` |
| `report --min-ms`, `--node-arg`, `--resolve-from` (pass-through to the embedded bench) | have | Adapted: this `report` reads the saved bench result, so `--min-ms` makes it run bench first and report the fresh result; `--node-arg` and `--resolve-from` reach the diff it runs and that bench |
| `bridge --allocator` | n/a | Rust allocator choice for the port |
| `host`, `napi`, `wasm` commands | n/a | Rust build wrappers; `bridge --kind wasm` and `build` do this here |
| `record --count` | have | hidden alias of `--cases` |
| `app front-door` `laravel_go`, `spring` | have, extra | this port adds them; upstream's tool table lacks them |
