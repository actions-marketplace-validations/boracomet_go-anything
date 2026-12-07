# The result budget

An agent's client moves a tool result above about 25,000 tokens out of the model's context, and dense JSON
runs at about 3 bytes per token. `analyze`, `obligations` and `obligations_check` grow with the repository,
so on a large one the model would never read their answer. The MCP tools therefore answer with a **summary
view** when the complete result's compact JSON is over **32,768 bytes** (about 11,000 tokens), and keep the
complete result so that nothing is lost. This is rust-anything's result budget, ported.

The budget only chooses between the complete result and its summary. It never refuses work and never cuts
a result.

## What the summary is

The same JSON as the complete result, with `schema` renamed (`go-anything/analyze-summary@1`,
`go-anything/obligations-summary@1`, `go-anything/standing-summary@1`) and a `delivery` object:

| Field | What it says |
| --- | --- |
| `complete_bytes`, `estimated_complete_tokens` | The size of the complete result. |
| `budget_bytes`, `budget_source` | The budget, and where it came from (`null` when it is off). |
| `omitted` | One entry for each list that lost items: `at` (its JSON pointer), `total`, `listed`. |
| `result_id` | The SHA-256 of the complete result, which is kept (see below). |
| `next` | The `result` call that reads the first list left out. `cli` is the same as a command. |
| `retained`, `note` | Where it is kept, and what to do next. |

Every list of the first two levels keeps its first items (50, then fewer until the whole answer is within
the budget; with `family` fields, the first of each family, so every family shows), and every kept item
carries `at`, its JSON pointer in the complete result. `analyze` also drops what only a port of one unit
needs (file lists, risk samples, notes of units that are not blocked) and counts them instead; `start_here`
units come first, then by priority. When even the smallest summary is over the budget, the answer is the
`delivery` facts alone.

When the complete result cannot be kept (no cache folder), the summary says so in `retention_failure` and
`rerun` names the call that gives everything at once.

## Reading the rest

The `result` tool and `go-anything result <id>` read any part of a kept result:

- `pointer`: a JSON pointer (RFC 6901), such as `/obligations` or `/units/12`. Empty: the whole result.
- `match`: keep the items of a list whose fields equal these values (`{"family": "flag"}`; on the command
  line `--match family=flag`, repeatable, the value read as JSON when it is a number, a boolean, `null` or a
  quoted string).
- `offset` and `limit`: page the list. The answer lists the items that fit the budget, each with its `at`,
  and `next_offset` (`null` on the last page).

An object too large to give gives the outline of its keys instead (`at` and size of each). A string or a
number is always given whole.

## Choosing

- `detail: "auto"` (the tools' default): complete when it fits, the summary otherwise.
- `detail: "summary"`: the summary whatever the size.
- `detail: "complete"`: everything at once. `--detail complete` is the command line's default, so a person at
  a terminal gets everything unless they pass `--detail auto` or `--detail summary` (with `--json`).
- `GO_ANYTHING_RESULT_BUDGET_BYTES` sets the budget in bytes for the server and the commands. `0` turns it
  off (every result complete unless `summary` is asked for), and so does a value that is not a number (the
  summary says so in `budget_source`).

## Where results are kept

In `go-anything/results` in the user cache (`os.UserCacheDir`), a folder only the user can read, one file per
result named by its SHA-256. A result unused for **7 days** is removed (reading one renews it), and the
folder holds at most 256 MiB (the least recently used go first). A file that was changed after it was written
is refused, and a link planted at a name is replaced, never followed.

## Measured

On 2026-12-07, with the MCP server answering the three tools (sizes are the bytes of the text the model
reads: compact JSON):

| Repository | Tool | Before (`complete`) | After (`auto`) |
| --- | --- | --- | --- |
| A 1,519-file ESLint checkout (a local copy, not in this repository) | `analyze` | 110,597 | 14,284 |
| | `obligations` | 380,339 | 23,971 |
| | `obligations_check` | 324,044 | 23,633 |
| `demo/real-world/eslint-go` | `obligations` | 34,838 | 26,469 |
| | `analyze` | 13,790 (the CLI's indented JSON) | unchanged: it fits |
| | `obligations_check` | 5,526 | unchanged: it fits |
