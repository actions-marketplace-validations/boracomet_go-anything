# Parity with rust-anything after 6.2: 83ce49c to f7624f8

Upstream's changelog between its commits 83ce49c (2026-12-16) and f7624f8 (2026-12-21, version 6.3.0
and what came after) has 170 new entries, as a script that compares the two files counts them. This page says which of them go-anything
0.5.0 has. The table lists the features. The fixes to single languages were **not** compared one by
one: a fix that is not named here may be missing. Back to [parity 6.2](parity-6.2.md).

| Upstream | Here | Note |
| --- | --- | --- |
| CommonJS export forms, `require` paths from fixed parts, reasons for exports that stay, top-level `return` | have | An ES `export default f` is not bridged. Reasons are TypeScript/JavaScript only |
| `analyze --sarif` | have | |
| `gate`: `canary`, `function results`, `side effects`, each error path | have | TypeScript, JavaScript and Python for the last two |
| `gate --base`, `--accept-missing-baseline`, `--build`, `--summary-file` | have | `--accept-missing-baseline` also counts a last gate that failed on `tests` |
| `app handoff`, `app record --dumped`, `brief` | have | |
| `projects` | in part | No `--results` and no `--target` |
| `obligations` scope | have | A plain `obligations` still lists everything; upstream leaves private packages, demos and docs out |
| Limits of the effect sinks | have for HTTP | |
| `worth-it`, `equiv`, `mutate --hunt`, a failing input of `fuzz` made smaller | have | The speed-up range needs five recorded functions per language; none has them yet |
| `profile --hotpath` | have | Go's own CPU and memory profile over the recorded cases |
| `drift`, `gate` asking the original every input again | have | `drift` works for every language; `gate` asks TS/JS and Python |
| `enable` after a failed gate, freshness by content, MCP `owner_decision_required` and limits | have | A gate counts for the same port, recording, library and go-anything version |
| Integers outside int64, `ord()` constants, named arguments, the 64 MiB limit, type aliases, enum members (Python) | have | `*big.Int` is this port's own type for it |
| Personal data warning | have | Names the line, never the value |
## Left out

- The plain answer at the end of `gate` (`answer`, `say`, `claims`), `outcome` and `verifier_id` in saved results.
- `gate`'s `runtime` check, for a port that reads the arguments of the process replaying it.
- The search in `record` for inputs that reach a condition's other outcome, and the `selftest` row `drops-a-rare-error` that tests it.
- A waiver that opens again when the code it was made on changes.
- `bridge --allocator`, `bench --counts` and `--instructions`, `js-compat`: they are about Rust.
