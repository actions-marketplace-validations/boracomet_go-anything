# FAQ

Questions people ask about go-anything. Back to the [README](../README.md). Each answer says what is built
today; [STATUS](STATUS.md) has the details.

**Does it rewrite my code automatically?** No. It finds what to move, generates the bridge, records what
the original does, and checks the Go against it. You or your agent write the port in `port/port.go`, and
`diff` and `gate` decide when it is right.

**Does it compare side effects, not just the output?** Not yet. `record` and `diff` compare what each call
returns or raises, its arguments after the call, and what it prints. HTTP calls, email and database writes
are not recorded: the `app` commands that would do that are not built. For TypeScript, JavaScript and Python
`gate` names the direct calls that change a file, use the network or start a program (`side effects`), so
you can check those by hand. See
[how it works](how-it-works.md#not-built-yet).

**What happens when the Go code fails?** The port returns an error whose text is `Class: message`, and the
wrapper raises that class in the caller's language when it can find it. The demos show the result: the
Python original and the Go port raise the same `ValueError` with the same message for `wrap("abc def", 0)`,
and the TypeScript original and the port throw the same `RangeError` for `truncate("abc", 0)`, with the same
message. When the wrapper cannot find the class in Python, it raises `ValueError` with the text. `diff` and
`gate` compare the class, and compare the message only when the unit was recorded with `--messages`.

**Will my app's API change?** No. Callers import the same functions. With `enable`, the original's files
get one marked block that rebinds the functions, so the imports do not change. With the shadow module,
callers import a module with the original's names, which runs both sides and returns the original's result
while you build confidence.

**Is Go always faster?** No, and the tool says so. A small function called once per item is slower in Go
than in Python, because each call crosses the bridge as JSON. On `demo/py-textkit`, `bench` measured the Go
port slower per call on 2026-12-03 (about 33 times, in the geometric mean, with `--min-ms 20`), and printed
that a unit like this should not be shipped for speed. `profile` finds the loops that cost time, and `bench`
gives the verdict before you ship. The binary wire and batches that would change this are not built.

**Can I point it at all my tools and get them all in Go?** Not in one step. Each unit goes through the loop
on its own, and nothing is switched on until its `gate` passes. The `go` command that runs the whole loop for
the hottest function, and the whole-app commands, are not built.

**Will the floats match exactly?** Often not, for numeric code: operation order and the math library differ
between languages. Record with `record --float-tolerance 1e-9` (saved for `diff` and `gate`), and floats
match within that share of the larger value. Above `1e-6` the flag needs `--allow-large-tolerance`. Integers
and text still have to match exactly.

**Can it port an app I only have as a compiled binary?** No. It reads source code: it parses the functions,
records what each one does, and checks the Go against the running original. A compiled program has none of
that to work with.

**Won't the Go be much bigger than the original?** It can be. `gate`'s `size` check fails a port above three
times the original's lines plus 50. The Python demo is 6.6 times, and its port passes because a size decision
(an ADR in `go/DECISIONS.md` and an entry in `go/obligations-decisions.toml`) allows 7 times, with the reason.
The TypeScript demo is 3.3 times and needs no decision. See
[how it works](how-it-works.md#a-larger-port-by-decision).

**Does my code leave my machine?** No. go-anything runs on your machine and sends nothing anywhere. The
`mcp` server talks over standard input and output. `setup` writes the MCP entry and the skill into your
agents' own settings files, and each file it changes is backed up first. `go install` downloads Go modules as
usual, and your agent's model provider sees what your agent sends it, under its own policy.

**What does it need installed?** Go 1.25 or newer, a C compiler for cgo, and the runtime of the language you
port (Python or Node). `go-anything doctor` checks each one and prints the command that installs it. See
[install](install.md#what-the-machine-needs).

**A command was stopped for running too long. Which limit is it?** The `mcp` help describes
`GO_ANYTHING_COMMAND_TIMEOUT`, in seconds, as the limit on a call that runs longer. Set it to a larger number
for a slow test suite, for example `GO_ANYTHING_COMMAND_TIMEOUT=3600 go-anything mcp`.

**Something broke.** Open an issue in the repository, with the command, its output, the platform and the
output of `go-anything --version`.
