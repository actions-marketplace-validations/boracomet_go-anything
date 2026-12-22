# Rollout

How to move real callers from the original to the Go port so that every step can be undone, and
which check stops each way a defect ships. Writing the port is in [how it works](how-it-works.md).

go-anything does not route production traffic itself. Percentage splits, canaries and sticky
sessions belong to your load balancer or proxy; what follows is what the tool gives you around
them. Every command below was checked to exist in this build (`go-anything <command> --help`);
see [tools](tools.md) for the MCP forms.

## Turn a unit on

```
go-anything enable <module>        # builds and diffs first; refuses while a recorded case differs
go-anything enable <module> --partial   # only the functions whose recorded cases all match
go-anything enable <module> --only f,g  # only the functions you name
```

`enable` puts one marked block in each original source file of the unit (Python or TS/JS; there
are also a PowerShell and a Rust placer in `internal/enable`). The block loads the built Go module
and rebinds the ported functions, so callers keep their imports. It names the module by a path
relative to the file, so it holds no path of your machine. `--force` goes past a failing check;
that is written in the output and in `go/audit.jsonl` with the diff it skipped.

For languages `enable` does not edit, `shadow <module>` writes a drop-in module you import where
the app imported the original, and the front door (`app front-door`) does the same for a whole
app.

## Watch it

- `shadow <module>` writes a module that returns the original's answer on every call, runs the Go
  port beside it and reports a mismatch. Once production shows none, `GO_ANYTHING_MODE=new` makes it
  answer from Go without a code change.
- `app shadow` does this for a server: a proxy answers each client from the original and, for the
  requests it samples (`--sample-every N`, `--path-prefix`), sends the same request to your build
  and compares. Sampling restricts the build to GET, HEAD and OPTIONS. Mismatches are logged as
  shapes only to `go/app-cases/shadow/mismatches.jsonl`; `--keep` also writes the mismatching
  requests to `go/app-cases/shadow/inputs.jsonl` for `app record --inputs`.
- Fallback: a front door hands every command or route no unit answers yet to the original. Run it
  with `GO_ANYTHING_FALLBACK_JOURNAL=<file>` to keep each fallback, then read it with
  `obligations fallbacks`. The fallback rate only goes down; `app lift` refuses while any
  fallback has no recorded case.
- `GO_ANYTHING_SHADOW_JOURNAL=<file>` makes a shadow module append each mismatching call with its
  real arguments, for `fuzz --journal` and `record --inputs`. Off unless set; the file is created
  0600; keep it out of version control and delete it after use (see [privacy](privacy.md)). Set
  `GO_ANYTHING_FALLBACK_JOURNAL` to a file in a private folder: the front door creates it 0644.
- `log [repo]` lists every switch on or off, wire, lift and gate result from `go/audit.jsonl`.
- `app drift` replays the original and the build against the recorded cases and lists what
  changed in the original since; `map --check` does it per unit.

## Roll back

Each of these takes effect without a rebuild or without touching the code, and each is
exercised by the tests in this repository:

| To undo | Do |
| --- | --- |
| one unit, for one run | `GO_ANYTHING_UNIT_<NAME>=original` (NAME is the module name without `-go`, upper case) |
| every unit, for one run | `GO_ANYTHING_MODE=old` |
| a switched-on unit, for good | `go-anything disable <module>`: removes exactly the lines `enable` added; the file is byte for byte what it was |
| a wired unit of a whole app | the same `GO_ANYTHING_UNIT_<NAME>=original`, in the front door |

If the Go module fails to load, the block falls back to the original; `GO_ANYTHING_MODE=new` makes
that an error instead, which is what you want in a test and not in production.

Files and rows the port has already written stay as the port wrote them. After a switch back the
original reads them, and `app replay` does not check that: every case starts from the same files. For
a CLI recorded with `--fresh`, `go-anything app handoff . --build <binary>` tries both directions with
the recorded cases ([what it covers](whole-apps.md#check-that-both-versions-read-each-others-files)).
For a server, for data it cannot reach and for a longer history, try both directions by hand on a
copy of the data before a command or route that writes goes live.

## Rehearse before anything moves

1. Run the way back once: `enable`, then `disable`, and check that `git diff` shows nothing.
2. Send a wired unit back and replay:
   `app replay . --build "env GO_ANYTHING_UNIT_<NAME>=original <the front door binary>"` must still pass.
3. Write down who flips the switch, where, and how long it takes. Do it once under real load.

## One system, not two modes

The kill switch is for the rollout. A flag that keeps both forever doubles every fix and test.
`app lift` removes the fallback once nothing falls back, every unit passes `gate` and the
obligations are settled (it checks on a copy first); a unit bridged with `--end-state replace` has
its original deleted after cut-over.

## Ways a defect ships, and what stops it

| How a defect ships | What stops it |
| --- | --- |
| The port differs on a recorded input | `diff`, `gate`'s behavior check; `app replay` for a whole app |
| It differs on an input nobody recorded | `gate`'s held-out step, `fuzz --keep`, `record --from-tests`, real inputs with `record --inputs` |
| A difference only production shows | `shadow`, `app shadow --keep`, front door fallback journals read by `obligations fallbacks` |
| A wrong error type or message | `diff` compares the error class; `record --messages` adds the message |
| A forgotten side effect | `app record` and `app replay` compare what the app does from the outside |
| The recording or the checks were weakened | `gate` refuses an edited, stale or smaller recording, and `gate --base` names what a branch weakened; `selftest` plants wrong ports and expects each refused; `contract` hashes the recording and re-checks the Go bridge against it |
| The original changed after it was recorded | `gate`'s recording check, `map --check`, `app drift` |
| A correction is lost in the next unit | `rules`: later prompts carry `go/RULES.md` |
| The port is slower as callers call it | `bench`, bridge included |
| A move that cannot be undone | `GO_ANYTHING_UNIT_<NAME>=original`, `disable`, `log` |
| Load, concurrency, memory and failure behavior | Not compared. Use load tests and fault injection |
