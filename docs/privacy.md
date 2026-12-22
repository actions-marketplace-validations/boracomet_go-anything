# Privacy

go-anything runs on your machine. The CLI, its local MCP server and the bundled skill send none of
your code, recordings or results anywhere, collect no telemetry, and need no account, key or
hosted service. Nothing in this repository phones home; the packages that open sockets
(`app shadow`, `app capture`, `app replay`, `security`, the front door) talk to servers you point
them at, on your machine unless you give another address.

What does reach the network is what you or your agent run: `go build` and `go mod` fetch modules,
`npm`, `pip` and other package managers install what the original needs, and the original itself
does whatever it does (use `record --sandbox` to run it with no network, its repository read-only and
a CPU limit). Your agent's model provider sees what your agent sends it, under its own policy.

## What a recording holds

`cases.jsonl` holds, for each call the original answered, the function, its arguments and what it
returned or threw (and stdout, and the arguments after the call when they changed). Those are real
values the original saw, so they can hold whatever your inputs held. Review them before
committing. `recorded-from.json` holds hashes of the original's files and of the cases, the
runtime versions, counts, and for Python the names of the classes that results had. `known-diffs.jsonl` holds differences a person accepted, with their
reasons. `go/audit.jsonl` holds every switch and gate result with a timestamp. None of it holds a
path of your machine that matters to a reader: the enable block and the shadow module use paths
relative to their own files.

`cases` prints kinds and counts only (never argument or result values), and cuts an error message
to its first line and 120 characters.

## What is refused or redacted

- **Environment secrets.** `record` refuses to write a recording that holds the value of an
  environment variable whose name contains SECRET, TOKEN, PASSWORD, PASSWD, PASSPHRASE, CREDENTIAL,
  API_KEY or PRIVATE_KEY (values of 8 or more characters), because `cases.jsonl` is meant to be
  committed. The old recording stays when it holds none; otherwise it is removed too. Only the
  variable's name and the functions that hold it are printed, never the value.
- **Personal data in your inputs.** `record` warns when an argument from `--inputs` or `--from-tests`
  looks like an email address, a card number (its network's prefix and check digit), a private key or
  an access key, and `fuzz --journal --keep` when a call it keeps does. The warning names the line in
  `cases.jsonl` and the function, never the value. Nothing is refused: replace a real one with a
  made-up value (addresses at `example.com` are not reported) and record again. Only common forms
  of these four are looked for, so no warning proves nothing. `app record` does not look.
- **Mismatches as shapes.** To share a failing diff or replay without the data in it, use
  `diff --redact` or `app replay --redact` (`redact: true` over MCP): mismatches come out as
  shapes only (types, lengths, names, and unsalted FNV-64 hashes of values). The hash is not
  anonymisation: a short or guessable value can be found by trying candidates, so read the output
  before you paste it anywhere public.
- **Live traffic.** `app shadow` logs only shapes of what differed to
  `go/app-cases/shadow/mismatches.jsonl`. Request values are written only with `--keep`, to
  `go/app-cases/shadow/inputs.jsonl`; that file can hold what your users sent (headers, cookies,
  bodies), so keep it out of version control unless you have checked it. `app capture` keeps only
  method, status, body sizes and timing by default; `--save-cases` writes paths, headers and bodies in plaintext, so use it only on synthetic traffic.
- **Shadow journal** (`GO_ANYTHING_SHADOW_JOURNAL=<file>`, TS/JS and Python shadow modules).
  It appends each mismatching function call with its raw arguments, as the callers passed them.
  It is off unless the variable is set. The module creates the file readable by its owner only
  (mode 0600) and tightens a looser file left by an earlier run. Never commit it, and delete it
  once `fuzz --journal` or `record --inputs` has read it.
- **Fallback journals** (`GO_ANYTHING_FALLBACK_JOURNAL`) and `go/obligations-fallbacks.jsonl`
  hold command lines and requests as typed. Review them before committing. A generated
  front door creates the journal and its fallback log readable by their owner only (mode 0600);
  before v0.4.1 the log was created 0644. Generate the front door again, or change the mode in its
  `original.go`, to get this in an app you already have.

## What is kept outside the repository

When an answer of `analyze`, `obligations` or `obligations_check` is over the delivery budget, the
complete result is kept so the `result` tool can read it: in `go-anything/results` under your user
cache folder (`os.UserCacheDir`: `~/Library/Caches` on macOS, `$XDG_CACHE_HOME` or `~/.cache` on
Linux, `%LocalAppData%` on Windows), in a folder only you can read, for 7 days and 256 MiB at most.
It holds what the answer held: file paths, function names and, for `obligations`, commands, flags,
routes and environment variable names found in the code. Delete the folder any time;
`GO_ANYTHING_RESULT_BUDGET_BYTES=0` gives every answer whole and keeps nothing unless a summary is
asked for.

Questions: open an issue on the project's GitHub repository.
