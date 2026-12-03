# demo/c-musl: four functions of musl libc, ported to Go

The original is four files of [musl](https://musl.libc.org) 1.2.x, copied unchanged from commit
`7813e9119eb5fe681b6750b8a033a0490bca0941` of its git repository: `strverscmp.c`, `atoi.c`,
`atol.c` and `atoll.c` (68 lines of C). musl is MIT-licensed; its `COPYRIGHT` is in `musl/`.

`go/musl-go` is the port module that `go-anything bridge . musl/` wrote, with the hand-written
port in `port/port.go` and the recording `record --inputs inputs.jsonl` made (1,310 cases).
`build` links the port into `go/musl-go/build/libmusl.dylib` (`.so` on Linux) with the header
`build/musl.h`: a C caller links against it in place of musl's objects.

`./check.sh` builds go-anything and the port, runs `diff` and `gate`, then builds `cli.c`
unchanged twice, with musl's sources and against the Go port's library, and compares what both
print for every line of `calls.txt`.

Left out of the demo, each for a reason the bridge says: `strspn` passes `|=` to a macro, which
the C parser reads as a syntax error (bridge refuses a unit with a parse error); `strcasecmp` and
`strcspn` use musl's internal macros and helpers (`weak_alias`, `__strchrnul`); `strcmp` would
put a second `strcmp` into the library the Go runtime's own C code links with.
