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

## Upstream fixes of 2026-12-22

Four fixes upstream made the day after f7624f8. They came here after 0.5.0.

| Upstream | Here | Note |
| --- | --- | --- |
| 57ffa09 (#2860): Python functions that take an instance of the module's `Enum` or class stay | have | A subclass of a `TypedDict` still crosses here, because it is a dict; upstream keeps it in Python |
| f58cbec (#2858, #2859): the `runtime` check and what the original spells out | have | For `//go:embed`, this port's `include_str!`. UTF-16 originals need a byte order mark, as in `bridge` |
| 498f52a (#2855): function names that are not ASCII | have, another gap | Go is the target here, so C needs no exception: the library exports `é`. What failed was a first letter without upper case, which Go does not export |
| d603290 (#2841): Go struct maps with defined string keys | does not apply | Go is no source language here. TypeScript and Python carry such maps, also inside an object or a dataclass. C# has the nearest gap, wider than maps: no `using` alias is read inside a record, so the function stays in C#. Kotlin, Swift and Rust read no type alias and pass no struct |

## Older upstream fixes found later

| Upstream | Here | Note |
| --- | --- | --- |
| 4d49891, 52a7026, bcc32c9 (2026-12-13): Python functions that return an instance of the module's class stay, and so do classes with a keyword-only parameter of a constructor or method, or a public attribute set by any method | have | A method that returns another class of the file keeps its class in Python here; upstream refuses only the class itself and `Self`. Attribute writes upstream does not read count too: `self.a, self.b = ...`, `for self.a in ...`, `with ... as self.a`, `object.__setattr__` and `self.__dict__.update(...)`. A write of a private name through `self.__dict__` (`self.__dict__["_a"] = ...`) does not count here. A returned `TypedDict` crosses here, because it is a dict, unless a field holds an instance; upstream keeps every one. An alias written without `TypeAlias` (`Users = list[User]`) is read here too |

## Left out

- The plain answer at the end of `gate` (`answer`, `say`, `claims`), `outcome` and `verifier_id` in saved results.
- `gate`'s `runtime` check, for a port that reads the arguments of the process replaying it.
- The search in `record` for inputs that reach a condition's other outcome, and the `selftest` row `drops-a-rare-error` that tests it.
- A waiver that opens again when the code it was made on changes.
- `bridge --allocator`, `bench --counts` and `--instructions`, `js-compat`: they are about Rust.
